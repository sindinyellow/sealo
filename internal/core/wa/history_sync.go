package wa

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sort"
	"strings"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/proto/waHistorySync"
	"go.mau.fi/whatsmeow/proto/waWeb"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"

	"github.com/sindinyellow/sealo/internal/core/inbox"
	"github.com/sindinyellow/sealo/internal/model"
)

type historyMediaTask struct {
	msgID  uint
	rawMsg *waE2E.Message
}

type onDemandSyncResult struct {
	Inserted     int
	TotalInChunk int
	EndOfHistory bool
}

// OnDemandSyncOutcome reports the result of an on-demand older history pull from the primary phone.
type OnDemandSyncOutcome struct {
	SyncedCount   int
	TotalReceived int
	EndOfHistory  bool
	Pending       bool
}

func hasDownloadableMedia(msg *waE2E.Message) bool {
	if msg == nil {
		return false
	}
	return msg.GetImageMessage() != nil ||
		msg.GetVideoMessage() != nil ||
		msg.GetAudioMessage() != nil ||
		msg.GetDocumentMessage() != nil ||
		msg.GetStickerMessage() != nil
}

func (m *Manager) enqueueHistoryMedia(inst *channelInstance, msgID uint, rawMsg *waE2E.Message) {
	if inst == nil || inst.historyMediaQueue == nil || msgID == 0 || rawMsg == nil {
		return
	}
	select {
	case inst.historyMediaQueue <- historyMediaTask{msgID: msgID, rawMsg: rawMsg}:
	default:
		// Drop softly when queue is saturated so HistorySync ingestion never stalls
	}
}

func (m *Manager) runHistoryMediaWorker(ctx context.Context, inst *channelInstance) {
	if inst == nil || inst.historyMediaQueue == nil {
		return
	}
	for {
		select {
		case <-ctx.Done():
			return
		case task := <-inst.historyMediaQueue:
			if ctx.Err() != nil {
				return
			}
			if inst.client == nil || !inst.client.IsConnected() {
				continue
			}
			if downloadedURL := m.tryDownloadInboundMedia(inst, task.rawMsg); downloadedURL != "" {
				m.pipeline.AttachInboundMedia(task.msgID, downloadedURL)
			}
			if !sleepWithContext(ctx, cryptoRandDuration(900*time.Millisecond, 1800*time.Millisecond)) {
				return
			}
		}
	}
}

func normalizeJIDString(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	parsed, err := types.ParseJID(trimmed)
	if err != nil || parsed.User == "" {
		return ""
	}
	return parsed.ToNonAD().String()
}

func parseHistoryWebMessage(cli *whatsmeow.Client, chatJID types.JID, webMsg *waWeb.WebMessageInfo) (*events.Message, error) {
	if webMsg == nil {
		return nil, errors.New("nil web message")
	}
	if cli != nil {
		evt, err := cli.ParseWebMessage(chatJID, webMsg)
		if err == nil {
			return evt, nil
		}
		if !errors.Is(err, whatsmeow.ErrNotLoggedIn) {
			return nil, err
		}
	}

	var err error
	if chatJID.IsEmpty() {
		chatJID, err = types.ParseJID(webMsg.GetKey().GetRemoteJID())
		if err != nil {
			return nil, fmt.Errorf("no chat JID provided and failed to parse remote JID: %w", err)
		}
	}
	info := types.MessageInfo{
		MessageSource: types.MessageSource{
			Chat:     chatJID,
			IsFromMe: webMsg.GetKey().GetFromMe(),
			IsGroup:  chatJID.Server == types.GroupServer,
		},
		ID:        types.MessageID(webMsg.GetKey().GetID()),
		PushName:  webMsg.GetPushName(),
		Timestamp: time.Unix(int64(webMsg.GetMessageTimestamp()), 0),
	}
	if info.IsFromMe {
		if origSelf := strings.TrimSpace(webMsg.GetOriginalSelfAuthorUserJIDString()); origSelf != "" {
			info.Sender, err = types.ParseJID(origSelf)
		} else if cli != nil && cli.Store != nil && cli.Store.ID != nil {
			info.Sender = cli.Store.ID.ToNonAD()
		}
	} else if chatJID.Server == types.DefaultUserServer || chatJID.Server == types.HiddenUserServer || chatJID.Server == types.NewsletterServer || chatJID.Server == types.BotServer {
		info.Sender = chatJID
	} else if p := strings.TrimSpace(webMsg.GetParticipant()); p != "" {
		info.Sender, err = types.ParseJID(p)
	} else if p := strings.TrimSpace(webMsg.GetKey().GetParticipant()); p != "" {
		info.Sender, err = types.ParseJID(p)
	} else {
		return nil, fmt.Errorf("couldn't find sender of message %s", info.ID)
	}
	if err != nil {
		return nil, fmt.Errorf("failed to parse sender of message %s: %v", info.ID, err)
	}
	if pk := webMsg.GetCommentMetadata().GetCommentParentKey(); pk != nil {
		info.MsgMetaInfo.ThreadMessageID = pk.GetID()
		info.MsgMetaInfo.ThreadMessageSenderJID, _ = types.ParseJID(pk.GetParticipant())
	}
	evt := &events.Message{
		RawMessage:   webMsg.GetMessage(),
		SourceWebMsg: webMsg,
		Info:         info,
	}
	evt.UnwrapRaw()
	if evt.Message.GetProtocolMessage().GetType() == waE2E.ProtocolMessage_MESSAGE_EDIT {
		evt.Info.ID = types.MessageID(evt.Message.GetProtocolMessage().GetKey().GetID())
		evt.Message = evt.Message.GetProtocolMessage().GetEditedMessage()
	}
	return evt, nil
}

func (m *Manager) registerOnDemandWaiter(inst *channelInstance, chatJIDs ...string) (chan onDemandSyncResult, func()) {
	ch := make(chan onDemandSyncResult, 1)
	if inst == nil {
		return ch, func() {}
	}
	keys := make([]string, 0, len(chatJIDs))
	seen := make(map[string]struct{}, len(chatJIDs))
	for _, raw := range chatJIDs {
		norm := normalizeJIDString(raw)
		if norm == "" {
			continue
		}
		if _, ok := seen[norm]; !ok {
			seen[norm] = struct{}{}
			keys = append(keys, norm)
		}
	}
	if len(keys) == 0 {
		return ch, func() {}
	}

	inst.onDemandMu.Lock()
	if inst.onDemandWaiters == nil {
		inst.onDemandWaiters = make(map[string][]chan onDemandSyncResult)
	}
	for _, k := range keys {
		inst.onDemandWaiters[k] = append(inst.onDemandWaiters[k], ch)
	}
	inst.onDemandMu.Unlock()

	cleanup := func() {
		inst.onDemandMu.Lock()
		for _, k := range keys {
			list := inst.onDemandWaiters[k]
			filtered := list[:0]
			for _, item := range list {
				if item != ch {
					filtered = append(filtered, item)
				}
			}
			if len(filtered) == 0 {
				delete(inst.onDemandWaiters, k)
			} else {
				inst.onDemandWaiters[k] = filtered
			}
		}
		inst.onDemandMu.Unlock()
	}
	return ch, cleanup
}

func (m *Manager) notifyOnDemandWaiters(inst *channelInstance, res onDemandSyncResult, chatJIDs ...string) {
	if inst == nil {
		return
	}
	inst.onDemandMu.Lock()
	var matched []chan onDemandSyncResult
	seenCh := make(map[chan onDemandSyncResult]struct{})
	for _, raw := range chatJIDs {
		norm := normalizeJIDString(raw)
		if norm == "" {
			continue
		}
		for _, ch := range inst.onDemandWaiters[norm] {
			if _, ok := seenCh[ch]; !ok {
				seenCh[ch] = struct{}{}
				matched = append(matched, ch)
			}
		}
	}
	inst.onDemandMu.Unlock()

	for _, ch := range matched {
		select {
		case ch <- res:
		default:
		}
	}
}

func (m *Manager) handleHistorySyncEvent(inst *channelInstance, evt *events.HistorySync) {
	if inst == nil || evt == nil {
		return
	}
	inst.historySyncMu.Lock()
	defer inst.historySyncMu.Unlock()
	m.processHistorySyncBlob(inst.channelID, inst, evt)
}

// HandleHistorySyncData ingests a whatsmeow HistorySync payload for a channel (also used by automated tests).
func (m *Manager) HandleHistorySyncData(channelID uint, evt *events.HistorySync) (int, []uint) {
	return m.processHistorySyncBlob(channelID, nil, evt)
}

func (m *Manager) processHistorySyncBlob(channelID uint, inst *channelInstance, evt *events.HistorySync) (int, []uint) {
	if m == nil || evt == nil || evt.Data == nil || m.pipeline == nil {
		return 0, nil
	}
	syncType := evt.Data.GetSyncType()
	log.Printf("[WA#%d] HistorySync received: type=%s progress=%d chunk=%d conversations=%d pushnames=%d lidMappings=%d",
		channelID, syncType.String(), evt.Data.GetProgress(), evt.Data.GetChunkOrder(),
		len(evt.Data.GetConversations()), len(evt.Data.GetPushnames()), len(evt.Data.GetPhoneNumberToLidMappings()))
	if syncType == waHistorySync.HistorySync_INITIAL_STATUS_V3 {
		return 0, nil
	}

	var cli *whatsmeow.Client
	if inst != nil {
		cli = inst.client
	}

	pushNameMap := make(map[string]string, len(evt.Data.GetPushnames()))
	for _, pn := range evt.Data.GetPushnames() {
		name := strings.TrimSpace(pn.GetPushname())
		if name == "" {
			continue
		}
		if norm := normalizeJIDString(pn.GetID()); norm != "" {
			pushNameMap[norm] = name
		}
	}

	lidToPN := make(map[string]string, len(evt.Data.GetPhoneNumberToLidMappings()))
	pnToLID := make(map[string]string, len(evt.Data.GetPhoneNumberToLidMappings()))
	recordPNLID := func(pnRaw, lidRaw string) {
		pnNorm := normalizeJIDString(pnRaw)
		lidNorm := normalizeJIDString(lidRaw)
		if pnNorm != "" && lidNorm != "" && strings.HasSuffix(pnNorm, "@"+types.DefaultUserServer) && strings.HasSuffix(lidNorm, "@"+types.HiddenUserServer) {
			lidToPN[lidNorm] = pnNorm
			pnToLID[pnNorm] = lidNorm
		}
	}
	for _, mp := range evt.Data.GetPhoneNumberToLidMappings() {
		recordPNLID(mp.GetPnJID(), mp.GetLidJID())
	}
	for _, conv := range evt.Data.GetConversations() {
		recordPNLID(conv.GetPnJID(), conv.GetLidJID())
	}

	totalInserted := 0
	affectedSet := make(map[uint]struct{})

	for _, conv := range evt.Data.GetConversations() {
		if conv == nil {
			continue
		}
		chatJID, err := types.ParseJID(strings.TrimSpace(conv.GetID()))
		if err != nil || chatJID.User == "" {
			continue
		}
		if chatJID.Server == types.BroadcastServer || chatJID.Server == types.NewsletterServer {
			continue
		}
		isGroup := chatJID.Server == types.GroupServer
		if !isGroup && chatJID.Server != types.DefaultUserServer && chatJID.Server != types.HiddenUserServer {
			continue
		}

		cleanChatJID := chatJID.ToNonAD().String()

		var groupName, groupTopic string
		var memberCount int
		var convPNJID, convLIDJID, convPushName string

		if isGroup {
			groupName = strings.TrimSpace(conv.GetName())
			if groupName == "" {
				groupName = strings.TrimSpace(conv.GetDisplayName())
			}
			groupTopic = strings.TrimSpace(conv.GetDescription())
			memberCount = len(conv.GetParticipant())
			if groupName == "" && inst != nil {
				gName, gTopic, gCount := m.resolveGroupMeta(inst, chatJID)
				if groupName == "" {
					groupName = gName
				}
				if groupTopic == "" {
					groupTopic = gTopic
				}
				if memberCount == 0 {
					memberCount = gCount
				}
			}
		} else {
			if chatJID.Server == types.DefaultUserServer {
				convPNJID = cleanChatJID
			} else if chatJID.Server == types.HiddenUserServer {
				convLIDJID = cleanChatJID
			}
			if pn := normalizeJIDString(conv.GetPnJID()); pn != "" && strings.HasSuffix(pn, "@"+types.DefaultUserServer) {
				convPNJID = pn
			}
			if lid := normalizeJIDString(conv.GetLidJID()); lid != "" && strings.HasSuffix(lid, "@"+types.HiddenUserServer) {
				convLIDJID = lid
			}
			if convPNJID == "" && convLIDJID != "" {
				if mapped := lidToPN[convLIDJID]; mapped != "" {
					convPNJID = mapped
				}
			}
			if convLIDJID == "" && convPNJID != "" {
				if mapped := pnToLID[convPNJID]; mapped != "" {
					convLIDJID = mapped
				}
			}
			convPushName = strings.TrimSpace(conv.GetName())
			if convPushName == "" {
				convPushName = strings.TrimSpace(conv.GetDisplayName())
			}
			if convPushName == "" && convPNJID != "" {
				convPushName = pushNameMap[convPNJID]
			}
			if convPushName == "" && convLIDJID != "" {
				convPushName = pushNameMap[convLIDJID]
			}
			if convPushName == "" {
				convPushName = pushNameMap[cleanChatJID]
			}
		}

		rawHistMsgs := conv.GetMessages()
		histMsgs := make([]*waHistorySync.HistorySyncMsg, 0, len(rawHistMsgs))
		for _, hm := range rawHistMsgs {
			if hm != nil && hm.GetMessage() != nil {
				histMsgs = append(histMsgs, hm)
			}
		}
		sort.SliceStable(histMsgs, func(i, j int) bool {
			tsI := histMsgs[i].GetMessage().GetMessageTimestamp()
			tsJ := histMsgs[j].GetMessage().GetMessageTimestamp()
			if tsI != tsJ {
				return tsI < tsJ
			}
			return histMsgs[i].GetMsgOrderID() < histMsgs[j].GetMsgOrderID()
		})

		convInserted := 0
		convTotalValid := 0

		for _, histMsg := range histMsgs {
			webMsg := histMsg.GetMessage()
			parsedEvt, pErr := parseHistoryWebMessage(cli, chatJID, webMsg)
			if pErr != nil || parsedEvt == nil || parsedEvt.Message == nil {
				continue
			}
			if pm := parsedEvt.Message.GetProtocolMessage(); pm != nil && pm.GetType() == waE2E.ProtocolMessage_REVOKE {
				continue
			}
			if parsedEvt.Message.GetReactionMessage() != nil {
				continue
			}

			text, msgType := extractMessageContent(parsedEvt.Message)
			if text == "" {
				continue
			}

			direction := "in"
			source := "customer"
			if parsedEvt.Info.IsFromMe {
				direction = "out"
				source = "mobile_app"
			}

			sentAt := parsedEvt.Info.Timestamp
			if sentAt.Unix() <= 0 {
				if ts := conv.GetConversationTimestamp(); ts > 0 {
					sentAt = time.Unix(int64(ts), 0)
				} else if ts := conv.GetLastMsgTimestamp(); ts > 0 {
					sentAt = time.Unix(int64(ts), 0)
				} else {
					sentAt = time.Now()
				}
			}

			in := inbox.IngestMsgInput{
				ChannelID:     channelID,
				WAMsgID:       string(parsedEvt.Info.ID),
				PushName:      strings.TrimSpace(parsedEvt.Info.PushName),
				Direction:     direction,
				Source:        source,
				MsgType:       msgType,
				Content:       text,
				SentAt:        sentAt,
				IsHistorySync: true,
			}

			if isGroup {
				senderJID, senderPhone := classifyGroupParticipant(parsedEvt.Info.MessageSource)
				if !parsedEvt.Info.IsFromMe && senderPhone == "" && strings.HasSuffix(senderJID, "@"+types.HiddenUserServer) {
					if mappedPN := lidToPN[senderJID]; mappedPN != "" {
						senderJID = mappedPN
						if parsedPN, err := types.ParseJID(mappedPN); err == nil && parsedPN.User != "" {
							senderPhone = "+" + parsedPN.User
						}
					}
				}
				participantName := strings.TrimSpace(parsedEvt.Info.PushName)
				if !parsedEvt.Info.IsFromMe {
					if participantName == "" && senderJID != "" {
						participantName = pushNameMap[senderJID]
					}
					if participantName == "" && parsedEvt.Info.Sender.User != "" {
						participantName = pushNameMap[parsedEvt.Info.Sender.ToNonAD().String()]
					}
					if participantName == "" {
						if senderPhone != "" {
							participantName = senderPhone
						} else if senderJID != "" {
							userPart := strings.Split(senderJID, "@")[0]
							if len(userPart) > 6 {
								userPart = userPart[len(userPart)-6:]
							}
							participantName = "群成员 " + userPart
						} else {
							participantName = "群成员"
						}
					}
				}
				in.GroupJID = cleanChatJID
				in.GroupName = groupName
				in.GroupTopic = groupTopic
				in.MemberCount = memberCount
				in.ParticipantName = participantName
				in.SenderPhone = senderPhone
				in.SenderJID = senderJID
			} else {
				pnJID, lidJID := classifyJIDPair(parsedEvt.Info.MessageSource)
				if pnJID == "" {
					pnJID = convPNJID
				}
				if lidJID == "" {
					lidJID = convLIDJID
				}
				if pnJID == "" && lidJID != "" {
					pnJID = lidToPN[lidJID]
				}
				if lidJID == "" && pnJID != "" {
					lidJID = pnToLID[pnJID]
				}
				pushName := convPushName
				if pushName == "" && !parsedEvt.Info.IsFromMe {
					pushName = strings.TrimSpace(parsedEvt.Info.PushName)
				}
				if pushName == "" && pnJID != "" {
					pushName = pushNameMap[pnJID]
				}
				if pushName == "" && lidJID != "" {
					pushName = pushNameMap[lidJID]
				}
				in.PNJID = pnJID
				in.LIDJID = lidJID
				in.PushName = pushName
			}

			msg, contact, inserted, ingestErr := m.pipeline.IngestHistoryMessage(in)
			if ingestErr == nil && contact != nil {
				convTotalValid++
				affectedSet[contact.ID] = struct{}{}
				if inserted {
					totalInserted++
					convInserted++
				}
				if inst != nil && msg != nil && msg.MediaURL == "" && hasDownloadableMedia(parsedEvt.Message) {
					m.enqueueHistoryMedia(inst, msg.ID, parsedEvt.Message)
				}
			}
		}

		if inst != nil && syncType == waHistorySync.HistorySync_ON_DEMAND {
			m.notifyOnDemandWaiters(inst, onDemandSyncResult{
				Inserted:     convInserted,
				TotalInChunk: convTotalValid,
				EndOfHistory: conv.GetEndOfHistoryTransfer(),
			}, cleanChatJID, convPNJID, convLIDJID)
		}
	}

	affectedIDs := make([]uint, 0, len(affectedSet))
	for cid := range affectedSet {
		affectedIDs = append(affectedIDs, cid)
	}
	log.Printf("[WA#%d] HistorySync processed: type=%s inserted=%d affected_contacts=%d",
		channelID, syncType.String(), totalInserted, len(affectedIDs))
	if totalInserted > 0 || len(affectedIDs) > 0 {
		m.pipeline.NotifyHistorySynced(channelID, affectedIDs, syncType.String(), totalInserted)
	}
	return totalInserted, affectedIDs
}

func (m *Manager) syncJoinedGroups(inst *channelInstance) {
	if inst == nil || inst.ctx == nil {
		return
	}
	if !sleepWithContext(inst.ctx, cryptoRandDuration(1500*time.Millisecond, 3000*time.Millisecond)) {
		return
	}
	_, _ = m.syncJoinedGroupsNow(inst.ctx, inst)
}

// SyncChannelGroups fetches joined WhatsApp groups for an online personal_qr channel and registers them.
func (m *Manager) SyncChannelGroups(ctx context.Context, channelID uint) (int, error) {
	if m == nil {
		return 0, errors.New("WhatsApp 引擎未初始化")
	}
	m.mu.RLock()
	inst, ok := m.instances[channelID]
	m.mu.RUnlock()
	if !ok || inst == nil || inst.client == nil || !inst.client.IsConnected() {
		return 0, errors.New("该 WhatsApp 通道当前未在线，无法同步群列表")
	}
	return m.syncJoinedGroupsNow(ctx, inst)
}

func (m *Manager) syncJoinedGroupsNow(ctx context.Context, inst *channelInstance) (int, error) {
	if m == nil || m.pipeline == nil || inst == nil || inst.client == nil || !inst.client.IsConnected() {
		return 0, errors.New("WhatsApp 通道未连接")
	}
	if ctx == nil {
		ctx = inst.ctx
	}
	if ctx == nil {
		ctx = context.Background()
	}
	gCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	groups, err := inst.client.GetJoinedGroups(gCtx)
	if err != nil {
		log.Printf("[WA#%d] GetJoinedGroups failed: %v", inst.channelID, err)
		return 0, err
	}

	newGroupIDs := make([]uint, 0)
	total := 0
	for _, g := range groups {
		if g == nil || g.JID.User == "" || g.JID.Server != types.GroupServer {
			continue
		}
		cleanJID := g.JID.ToNonAD().String()
		name := strings.TrimSpace(g.Name)
		topic := strings.TrimSpace(g.Topic)
		memberCount := g.ParticipantCount
		if memberCount == 0 && len(g.Participants) > 0 {
			memberCount = len(g.Participants)
		}

		m.groupMu.Lock()
		m.groupChecked[cleanJID] = cachedGroupMeta{
			Name:        name,
			Topic:       topic,
			MemberCount: memberCount,
			FetchedAt:   time.Now(),
		}
		m.groupMu.Unlock()

		contact, isNew, syncErr := m.pipeline.SyncJoinedGroup(inbox.SyncGroupInput{
			ChannelID:   inst.channelID,
			GroupJID:    cleanJID,
			GroupName:   name,
			GroupTopic:  topic,
			MemberCount: memberCount,
			CreatedAt:   g.GroupCreated,
		})
		if syncErr == nil && contact != nil {
			total++
			if isNew {
				newGroupIDs = append(newGroupIDs, contact.ID)
			}
		}
	}

	log.Printf("[WA#%d] SyncJoinedGroups completed: total_groups=%d new_groups=%d", inst.channelID, total, len(newGroupIDs))
	if len(newGroupIDs) > 0 {
		m.pipeline.NotifyHistorySynced(inst.channelID, newGroupIDs, "JOINED_GROUPS", 0)
	}
	return total, nil
}

// RequestOlderHistory sends an ON_DEMAND history sync peer request to the primary phone and waits briefly for results.
func (m *Manager) RequestOlderHistory(ctx context.Context, channelID uint, chatJIDStr string, anchor model.Message, count int) (OnDemandSyncOutcome, error) {
	if m == nil {
		return OnDemandSyncOutcome{}, errors.New("WhatsApp 引擎未初始化")
	}
	var ch model.WAChannel
	if err := m.db.First(&ch, channelID).Error; err != nil {
		return OnDemandSyncOutcome{}, errors.New("未找到该 WhatsApp 通道")
	}
	if ch.CircuitState == model.CircuitTripped {
		return OnDemandSyncOutcome{}, fmt.Errorf("该通道代理已触发硬熔断保护 (%s)，禁止发送同步请求", ch.CircuitReason)
	}
	if ch.DeviceNote == "SIMULATED" {
		return OnDemandSyncOutcome{}, errors.New("演练模拟通道不支持从真实手机拉取历史")
	}
	if strings.TrimSpace(anchor.WAMsgID) == "" {
		return OnDemandSyncOutcome{}, errors.New("缺少可用的锚点消息 ID")
	}

	m.mu.RLock()
	inst, ok := m.instances[channelID]
	m.mu.RUnlock()
	if !ok || inst == nil || inst.client == nil || !inst.client.IsConnected() {
		return OnDemandSyncOutcome{}, errors.New("该 WhatsApp 通道当前未在线，请先确认通道在线")
	}

	if count <= 0 {
		count = 50
	} else if count < 10 {
		count = 10
	} else if count > 100 {
		count = 100
	}

	chatJID, err := types.ParseJID(strings.TrimSpace(chatJIDStr))
	if err != nil || chatJID.User == "" {
		return OnDemandSyncOutcome{}, fmt.Errorf("无效的目标 JID: %w", err)
	}
	chatJID = chatJID.ToNonAD()

	waitCandidates := []string{chatJID.String()}
	if m.db != nil && anchor.ContactID != 0 {
		var idents []model.ContactIdentity
		m.db.Where("contact_id = ?", anchor.ContactID).Find(&idents)
		for _, id := range idents {
			if id.IDValue != "" {
				waitCandidates = append(waitCandidates, id.IDValue)
			}
		}
	}
	waitCh, cleanup := m.registerOnDemandWaiter(inst, waitCandidates...)
	defer cleanup()

	msgInfo := &types.MessageInfo{
		MessageSource: types.MessageSource{
			Chat:     chatJID,
			IsFromMe: anchor.Direction == "out",
			IsGroup:  chatJID.Server == types.GroupServer,
		},
		ID:        types.MessageID(anchor.WAMsgID),
		Timestamp: anchor.SentAt,
	}

	reqMsg := inst.client.BuildHistorySyncRequest(msgInfo, count)
	sendCtx, sendCancel := context.WithTimeout(ctx, 10*time.Second)
	defer sendCancel()
	if _, sendErr := inst.client.SendPeerMessage(sendCtx, reqMsg); sendErr != nil {
		return OnDemandSyncOutcome{}, m.tripCircuitIfProxyFailed(ctx, inst, fmt.Errorf("向主手机发送历史同步请求失败: %w", sendErr))
	}

	waitTimer := time.NewTimer(12 * time.Second)
	defer waitTimer.Stop()

	select {
	case res := <-waitCh:
		return OnDemandSyncOutcome{
			SyncedCount:   res.Inserted,
			TotalReceived: res.TotalInChunk,
			EndOfHistory:  res.EndOfHistory,
			Pending:       false,
		}, nil
	case <-waitTimer.C:
		return OnDemandSyncOutcome{Pending: true}, nil
	case <-ctx.Done():
		return OnDemandSyncOutcome{Pending: true}, nil
	}
}
