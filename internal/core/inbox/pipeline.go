package inbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"

	"github.com/sindinyellow/sealo/internal/core/ai"
	"github.com/sindinyellow/sealo/internal/core/identity"
	"github.com/sindinyellow/sealo/internal/core/masker"
	"github.com/sindinyellow/sealo/internal/core/notify"
	"github.com/sindinyellow/sealo/internal/core/shield"
	"github.com/sindinyellow/sealo/internal/core/ws"
	"github.com/sindinyellow/sealo/internal/model"
)

// TimelineMessagePayload matches the timeline message JSON shape expected by the web workbench.
type TimelineMessagePayload struct {
	model.Message
	ChannelName string `json:"channel_name"`
	ChannelType string `json:"channel_type"`
	ShareMode   string `json:"share_mode"`
	SenderName  string `json:"sender_name,omitempty"`
}

// CollectTargetUsers deduplicates non-nil, non-zero user ID pointers.
func CollectTargetUsers(ids ...*uint) []uint {
	out := make([]uint, 0, len(ids))
	seen := make(map[uint]struct{}, len(ids))
	for _, ptr := range ids {
		if ptr == nil || *ptr == 0 {
			continue
		}
		if _, ok := seen[*ptr]; !ok {
			seen[*ptr] = struct{}{}
			out = append(out, *ptr)
		}
	}
	return out
}

// FormatShortTimestamp formats timestamps consistently with contact list summaries ("15:04" or "01/02 15:04").
func FormatShortTimestamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	now := time.Now()
	nowY, nowM, nowD := now.In(now.Location()).Date()
	localT := t.In(now.Location())
	y, m, d := localT.Date()
	if y == nowY && m == nowM && d == nowD {
		return localT.Format("15:04")
	}
	return localT.Format("01/02 15:04")
}

// BuildMessageNewPayloads constructs Admin (unmasked) and Agent (masked, omitting blocked/revoked) WS payloads.
func BuildMessageNewPayloads(db *gorm.DB, ch model.WAChannel, contact model.Contact, msg model.Message, preview string, senderName string) (map[string]any, map[string]any) {
	lastMsgAt := FormatShortTimestamp(msg.SentAt)
	lastMsgSentAt := ""
	if !msg.SentAt.IsZero() {
		lastMsgSentAt = msg.SentAt.Format(time.RFC3339Nano)
	}
	adminItem := TimelineMessagePayload{
		Message:     msg,
		ChannelName: ch.Name,
		ChannelType: ch.ChannelType,
		ShareMode:   ch.ShareMode,
		SenderName:  senderName,
	}
	qualStatus := model.NormalizeQualStatus(contact.QualStatus)
	adminPayload := map[string]any{
		"message_id":       msg.ID,
		"contact_id":       contact.ID,
		"is_group":         contact.IsGroup,
		"channel_id":       ch.ID,
		"channel_name":     ch.Name,
		"channel_type":     ch.ChannelType,
		"share_mode":       ch.ShareMode,
		"owner_user_id":    contact.OwnerUserID,
		"qual_status":      qualStatus,
		"ai_takeover":      contact.AITakeover,
		"last_msg_preview": preview,
		"last_msg_at":      lastMsgAt,
		"last_msg_sent_at": lastMsgSentAt,
		"sender_name":      senderName,
		"message":          adminItem,
	}

	if msg.AckStatus == "blocked" || msg.IsRevoked {
		return adminPayload, nil
	}

	maskEnabled := masker.IsMaskingEnabled(db, model.RoleAgent)
	agentMsg := msg
	agentMsg.Content = masker.MaskTextWithEnabled(maskEnabled, msg.Content)
	agentMsg.TranslatedText = masker.MaskTextWithEnabled(maskEnabled, msg.TranslatedText)
	agentMsg.ParticipantName = masker.MaskParticipantNameWithEnabled(maskEnabled, msg.ParticipantName)
	agentMsg.SenderPhone = masker.MaskPhoneWithEnabled(maskEnabled, msg.SenderPhone)
	agentMsg.SenderJID = masker.MaskIdentityValueWithEnabled(maskEnabled, "", msg.SenderJID)
	agentMsg.Reactions = MaskMessageReactions(maskEnabled, msg.Reactions)
	agentPreview := masker.MaskTextWithEnabled(maskEnabled, preview)
	agentItem := TimelineMessagePayload{
		Message:     agentMsg,
		ChannelName: ch.Name,
		ChannelType: ch.ChannelType,
		ShareMode:   ch.ShareMode,
		SenderName:  senderName,
	}
	agentPayload := map[string]any{
		"message_id":       msg.ID,
		"contact_id":       contact.ID,
		"is_group":         contact.IsGroup,
		"channel_id":       ch.ID,
		"channel_name":     ch.Name,
		"channel_type":     ch.ChannelType,
		"share_mode":       ch.ShareMode,
		"owner_user_id":    contact.OwnerUserID,
		"qual_status":      qualStatus,
		"ai_takeover":      contact.AITakeover,
		"last_msg_preview": agentPreview,
		"last_msg_at":      lastMsgAt,
		"last_msg_sent_at": lastMsgSentAt,
		"sender_name":      senderName,
		"message":          agentItem,
	}
	return adminPayload, agentPayload
}

// Pipeline processes inbound/outbound WhatsApp events, LID-PN identity resolution,
// round-robin routing, anti-revoke blackbox archiving, AI auto-reply scheduling, and realtime WebSocket notifications.
type Pipeline struct {
	db           *gorm.DB
	hub          *ws.Hub
	transport    TextTransport
	sandboxCheck func() bool

	mu            sync.Mutex
	convSummaryMu sync.Mutex
	timers        map[string]*time.Timer
	closed        bool
	stopCh        chan struct{}
	wg            sync.WaitGroup
}

func NewPipeline(db *gorm.DB, hub *ws.Hub) *Pipeline {
	return &Pipeline{
		db:     db,
		hub:    hub,
		timers: make(map[string]*time.Timer),
		stopCh: make(chan struct{}),
	}
}

// SetTextTransport injects the outbound WhatsApp delivery transport used by SendOutboundText and AI auto-reply.
func (p *Pipeline) SetTextTransport(t TextTransport) {
	if p == nil {
		return
	}
	p.mu.Lock()
	p.transport = t
	p.mu.Unlock()
}

// SetSandboxChecker injects the runtime check for whether sandbox simulation channels are enabled.
func (p *Pipeline) SetSandboxChecker(fn func() bool) {
	if p == nil {
		return
	}
	p.mu.Lock()
	p.sandboxCheck = fn
	p.mu.Unlock()
}

// Close cancels all pending AI auto-reply debounce timers and waits for active background tasks to exit cleanly.
func (p *Pipeline) Close() {
	if p == nil {
		return
	}
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return
	}
	p.closed = true
	if p.stopCh != nil {
		close(p.stopCh)
	}
	for k, t := range p.timers {
		if t != nil {
			t.Stop()
		}
		delete(p.timers, k)
	}
	p.mu.Unlock()
	p.wg.Wait()
}

func (p *Pipeline) isClosed() bool {
	if p == nil {
		return true
	}
	p.mu.Lock()
	c := p.closed
	p.mu.Unlock()
	return c
}

func (p *Pipeline) tryStartTask() bool {
	if p == nil {
		return false
	}
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return false
	}
	p.wg.Add(1)
	p.mu.Unlock()
	return true
}

func (p *Pipeline) isSandboxSimEnabled() bool {
	p.mu.Lock()
	fn := p.sandboxCheck
	p.mu.Unlock()
	if fn != nil {
		return fn()
	}
	if p.db == nil {
		return false
	}
	var st model.SystemSetting
	if err := p.db.Where("key = ?", model.SettingEnableSandboxSim).Limit(1).Find(&st).Error; err == nil && st.Key != "" {
		return strings.EqualFold(strings.TrimSpace(st.ValueJSON), "true")
	}
	return false
}

func (p *Pipeline) excludedSimChannelIDs() map[uint]bool {
	if p.isSandboxSimEnabled() || p.db == nil {
		return nil
	}
	var channels []model.WAChannel
	p.db.Select("id, name, jid, phone, device_note").Find(&channels)
	out := make(map[uint]bool)
	for _, ch := range channels {
		if model.IsSandboxSimChannel(ch) {
			out[ch.ID] = true
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func (p *Pipeline) cancelAutoReplyTimersForContact(contactID uint) {
	if p == nil || contactID == 0 {
		return
	}
	prefix := fmt.Sprintf("%d:", contactID)
	p.mu.Lock()
	for k, t := range p.timers {
		if strings.HasPrefix(k, prefix) {
			if t != nil {
				t.Stop()
			}
			delete(p.timers, k)
		}
	}
	p.mu.Unlock()
}

// IngestMsgInput represents a normalized chat message from whatsmeow or Simulation Lab.
type IngestMsgInput struct {
	ChannelID       uint
	WAMsgID         string
	PNJID           string
	LIDJID          string
	GroupJID        string
	GroupName       string
	GroupTopic      string
	MemberCount     int
	RawPhone        string
	PushName        string
	ParticipantName string
	SenderPhone     string
	SenderJID       string
	Direction       string // "in" or "out"
	Source          string // "customer", "workbench", "mobile_app", "ai"
	SenderUserID    *uint
	MsgType         string // "text", "image", "audio", "document", "vcard", "gap_marker"
	Content         string
	MediaURL        string
	SentAt          time.Time
	IsHistorySync   bool
}

// SyncGroupInput carries metadata for a joined WhatsApp group discovered on connect.
type SyncGroupInput struct {
	ChannelID   uint
	GroupJID    string
	GroupName   string
	GroupTopic  string
	MemberCount int
	CreatedAt   time.Time
}

// IngestMessage resolves customer identity across channels, assigns conversations, persists messages,
// runs post-send mobile audit when Source == "mobile_app", and broadcasts via WebSocket.
func (p *Pipeline) IngestMessage(in IngestMsgInput) (*model.Message, *model.Contact, error) {
	msg, contact, _, err := p.ingestMessage(in)
	return msg, contact, err
}

// IngestHistoryMessage silently persists a historical message without triggering unread badges,
// AI auto-replies, translation jobs, real-time Shield alerts, or per-message WebSocket broadcasts.
func (p *Pipeline) IngestHistoryMessage(in IngestMsgInput) (*model.Message, *model.Contact, bool, error) {
	in.IsHistorySync = true
	return p.ingestMessage(in)
}

type wsMsgOrderKey struct {
	hub   *ws.Hub
	msgID uint
}

type liveMsgPublishEntry struct {
	done chan struct{}
	once sync.Once
}

func (e *liveMsgPublishEntry) finish() {
	e.once.Do(func() {
		close(e.done)
	})
}

var (
	wsCreateOrderMu sync.Mutex
	wsCreatePending = make(map[wsMsgOrderKey]*liveMsgPublishEntry)
)

func registerLiveMsgPublish(hub *ws.Hub, msgID uint) func() {
	if hub == nil || msgID == 0 {
		return func() {}
	}
	key := wsMsgOrderKey{hub: hub, msgID: msgID}
	entry := &liveMsgPublishEntry{done: make(chan struct{})}

	wsCreateOrderMu.Lock()
	prev := wsCreatePending[key]
	wsCreatePending[key] = entry
	wsCreateOrderMu.Unlock()

	if prev != nil {
		prev.finish()
	}

	return func() {
		wsCreateOrderMu.Lock()
		if cur, ok := wsCreatePending[key]; ok && cur == entry {
			delete(wsCreatePending, key)
		}
		wsCreateOrderMu.Unlock()
		entry.finish()
	}
}

func waitLiveMsgPublish(hub *ws.Hub, msgID uint) {
	if hub == nil || msgID == 0 {
		return
	}
	key := wsMsgOrderKey{hub: hub, msgID: msgID}
	wsCreateOrderMu.Lock()
	entry := wsCreatePending[key]
	wsCreateOrderMu.Unlock()
	if entry != nil {
		<-entry.done
	}
}

// lockContactIngestionTx serializes message ingestion per logical Contact across goroutines,
// multiple Pipeline instances, and multi-process DB deployments without requiring unique schema changes
// on wa_msg_id (which would fail on legacy databases or empty/cross-group IDs).
func lockContactIngestionTx(tx *gorm.DB, contactID uint) error {
	if tx == nil || contactID == 0 {
		return nil
	}
	switch strings.ToLower(tx.Dialector.Name()) {
	case "postgres", "postgresql":
		const pgAdvisoryLockContactBase int64 = 0x5345 << 48
		lockKey := pgAdvisoryLockContactBase | (int64(contactID) & 0x0000FFFFFFFFFFFF)
		return tx.Exec("SELECT pg_advisory_xact_lock(?)", lockKey).Error
	default:
		// SQLite WAL: write-first statement promotes the deferred transaction to an immediate write lock
		// before any SELECT executes, ensuring fresh post-commit visibility and honoring busy_timeout.
		return tx.Exec("UPDATE contacts SET is_group = is_group WHERE id = ?", contactID).Error
	}
}

const (
	ingestOutcomeCreated = iota
	ingestOutcomeUpgraded
	ingestOutcomeDeduplicated
)

func (p *Pipeline) ingestMessage(in IngestMsgInput) (*model.Message, *model.Contact, bool, error) {
	var ch model.WAChannel
	if err := p.db.First(&ch, in.ChannelID).Error; err != nil {
		return nil, nil, false, fmt.Errorf("channel %d not found: %w", in.ChannelID, err)
	}

	hasWAMsgID := strings.TrimSpace(in.WAMsgID) != ""
	normGroupJID := identity.NormalizeJID(in.GroupJID)
	if normGroupJID == "" {
		normPNJID := identity.NormalizeJID(in.PNJID)
		if strings.HasSuffix(normPNJID, "@g.us") {
			normGroupJID = normPNJID
		}
	}
	isGroupInput := strings.HasSuffix(normGroupJID, "@g.us")

	// Fast-path deduplication for non-group messages only.
	// Group chats must resolve the target group contact first so two different groups on the same channel
	// carrying the same non-empty wa_msg_id never collide.
	if hasWAMsgID && !isGroupInput {
		var existing model.Message
		if err := p.db.Joins("LEFT JOIN contacts c ON c.id = messages.contact_id").
			Where("messages.channel_id = ? AND messages.wa_msg_id = ? AND (c.id IS NULL OR c.is_group = ?)", in.ChannelID, in.WAMsgID, false).
			Order("messages.id asc").
			Limit(1).
			Find(&existing).Error; err != nil {
			return nil, nil, false, err
		} else if existing.ID != 0 {
			var c model.Contact
			_ = p.db.First(&c, existing.ContactID).Error
			return &existing, &c, false, nil
		}
	}

	contact, err := identity.ResolveOrMerge(p.db, identity.ResolveInput{
		PNJID:       in.PNJID,
		LIDJID:      in.LIDJID,
		GroupJID:    in.GroupJID,
		GroupName:   in.GroupName,
		GroupTopic:  in.GroupTopic,
		MemberCount: in.MemberCount,
		RawPhone:    in.RawPhone,
		PushName:    in.PushName,
		ChannelID:   ch.ID,
		OwnerID:     ch.OwnerUserID,
	})
	if err != nil {
		return nil, nil, false, err
	}

	if hasWAMsgID && contact.IsGroup {
		var existing model.Message
		if err := p.db.Where("contact_id = ? AND channel_id = ? AND wa_msg_id = ?", contact.ID, ch.ID, in.WAMsgID).
			Order("id asc").
			Limit(1).
			Find(&existing).Error; err != nil {
			return nil, contact, false, err
		} else if existing.ID != 0 && !(existing.Direction == "in" && in.Direction == "out" && in.Source == "mobile_app") {
			return &existing, contact, false, nil
		}
	}

	var priorMsgCount int64
	if in.IsHistorySync {
		p.db.Model(&model.Message{}).Where("contact_id = ?", contact.ID).Count(&priorMsgCount)
	}

	if !in.IsHistorySync && in.Direction == "in" && !contact.IsGroup && !contact.AITakeover {
		var existingConvCnt int64
		p.db.Model(&model.Conversation{}).Where("contact_id = ?", contact.ID).Count(&existingConvCnt)
		if existingConvCnt == 0 {
			aiCfg := ai.LoadConfig(p.db)
			if aiCfg.Enabled && aiCfg.AutoReplyEnabled && aiCfg.AutoEnableNewLeads {
				contact.AITakeover = true
				_ = p.db.Model(contact).Update("ai_takeover", true).Error
			}
		}
	}

	sentAt := in.SentAt
	if sentAt.IsZero() {
		sentAt = time.Now()
	}

	conv, err := p.getOrCreateConversationAt(&ch, contact, &sentAt)
	if err != nil {
		return nil, contact, false, err
	}

	msgType := in.MsgType
	if msgType == "" {
		msgType = "text"
	}
	ack := "sent"
	if in.Direction == "in" {
		ack = "read"
	}

	// Fast synchronous translation when using zero-config built-in fallback; async when external API key is set
	initialTranslated := ""
	needAsyncLLM := false
	if !in.IsHistorySync && in.Direction == "in" && msgType == "text" {
		aiCfg := ai.LoadConfig(p.db)
		if aiCfg.Enabled {
			if strings.TrimSpace(aiCfg.APIKey) == "" {
				initialTranslated = ai.TranslateInboundToChinese(context.Background(), p.db, in.Content)
			} else {
				needAsyncLLM = true
			}
		}
	}

	// Update conversation preview (strictly forward-only) & unread counter (every new real-time inbound).
	preview := strings.TrimSpace(in.Content)
	if contact.IsGroup && in.Direction == "in" {
		speaker := strings.TrimSpace(in.ParticipantName)
		if speaker == "" {
			speaker = strings.TrimSpace(in.SenderPhone)
		}
		if speaker != "" {
			preview = speaker + ": " + preview
		}
	}
	if len([]rune(preview)) > 80 {
		preview = string([]rune(preview)[:80]) + "..."
	}
	incUnread := !in.IsHistorySync && in.Direction == "in"

	msgSenderUID := in.SenderUserID
	if msgSenderUID == nil && in.Direction == "out" && in.Source == "mobile_app" {
		msgSenderUID = ch.OwnerUserID
	}

	msg := model.Message{
		ConversationID:  conv.ID,
		ContactID:       contact.ID,
		ChannelID:       ch.ID,
		WAMsgID:         in.WAMsgID,
		Direction:       in.Direction,
		Source:          in.Source,
		SenderUserID:    msgSenderUID,
		ParticipantName: strings.TrimSpace(in.ParticipantName),
		SenderPhone:     strings.TrimSpace(in.SenderPhone),
		SenderJID:       strings.TrimSpace(in.SenderJID),
		MsgType:         msgType,
		Content:         in.Content,
		MediaURL:        in.MediaURL,
		TranslatedText:  initialTranslated,
		AckStatus:       ack,
		UnreadCounted:   incUnread,
		SentAt:          sentAt,
	}

	var outcome int
	var resultMsg model.Message
	var upgradeSenderUID *uint
	var unreadDecremented bool
	var latestPreview string
	var latestAt time.Time
	var releaseWSPublish func()
	defer func() {
		if releaseWSPublish != nil {
			releaseWSPublish()
		}
	}()

	// Atomic per-contact lookup + upgrade/dedup/create inside one transaction so concurrent dual-channel arrivals
	// for the same non-empty WAMsgID in a shared group always converge to a single persistent message ID.
	p.convSummaryMu.Lock()
	txErr := p.db.Transaction(func(tx *gorm.DB) error {
		if err := lockContactIngestionTx(tx, contact.ID); err != nil {
			return err
		}

		if hasWAMsgID {
			var existing model.Message
			if contact.IsGroup {
				if err := tx.Where("contact_id = ? AND wa_msg_id = ?", contact.ID, in.WAMsgID).Order("id asc").Limit(1).Find(&existing).Error; err != nil {
					return err
				}
			} else {
				if err := tx.Joins("LEFT JOIN contacts c ON c.id = messages.contact_id").
					Where("messages.channel_id = ? AND messages.wa_msg_id = ? AND (c.id IS NULL OR c.is_group = ?)", ch.ID, in.WAMsgID, false).
					Order("messages.id asc").
					Limit(1).
					Find(&existing).Error; err != nil {
					return err
				}
			}

			if existing.ID != 0 {
				if contact.IsGroup && existing.Direction == "in" && in.Direction == "out" && in.Source == "mobile_app" {
					oldConvID := existing.ConversationID
					senderUID := ch.OwnerUserID
					if senderUID == nil {
						senderUID = in.SenderUserID
					}
					upgradeSenderUID = senderUID
					updateCols := map[string]any{
						"direction":       "out",
						"source":          "mobile_app",
						"channel_id":      ch.ID,
						"conversation_id": conv.ID,
						"sender_user_id":  senderUID,
						"ack_status":      "sent",
						"unread_counted":  false,
					}
					pn := strings.TrimSpace(in.ParticipantName)
					if pn != "" {
						updateCols["participant_name"] = pn
					}
					sp := strings.TrimSpace(in.SenderPhone)
					if sp != "" {
						updateCols["sender_phone"] = sp
					}
					sj := strings.TrimSpace(in.SenderJID)
					if sj != "" {
						updateCols["sender_jid"] = sj
					}

					outPreview := strings.TrimSpace(existing.Content)
					if len([]rune(outPreview)) > 80 {
						outPreview = string([]rune(outPreview)[:80]) + "..."
					}

					var upgraded bool
					var consumedUnread bool
					// Write-first conditional claim: consume attributed unread at most once across concurrent workers/retries.
					res := tx.Model(&model.Message{}).
						Where("id = ? AND direction = ? AND unread_counted = ?", existing.ID, "in", true).
						Updates(updateCols)
					if res.Error != nil {
						return res.Error
					}
					if res.RowsAffected > 0 {
						upgraded = true
						consumedUnread = true
					} else {
						res2 := tx.Model(&model.Message{}).
							Where("id = ? AND direction = ? AND unread_counted = ?", existing.ID, "in", false).
							Updates(updateCols)
						if res2.Error != nil {
							return res2.Error
						}
						if res2.RowsAffected > 0 {
							upgraded = true
						}
					}
					if !upgraded {
						_ = tx.First(&existing, existing.ID).Error
						resultMsg = existing
						outcome = ingestOutcomeDeduplicated
						return nil
					}

					if consumedUnread && oldConvID != 0 {
						decRes := tx.Model(&model.Conversation{}).
							Where("id = ? AND unread_count > 0", oldConvID).
							Update("unread_count", gorm.Expr("unread_count - 1"))
						if decRes.Error != nil {
							return decRes.Error
						}
						unreadDecremented = decRes.RowsAffected > 0
					}

					var sumErr error
					latestPreview, latestAt, _, sumErr = updateConversationSummaryTx(tx, conv.ID, existing.SentAt, outPreview, false, in.IsHistorySync)
					if sumErr != nil {
						return sumErr
					}

					existing.Direction = "out"
					existing.Source = "mobile_app"
					existing.ChannelID = ch.ID
					existing.ConversationID = conv.ID
					existing.SenderUserID = senderUID
					existing.AckStatus = "sent"
					existing.UnreadCounted = false
					if pn != "" {
						existing.ParticipantName = pn
					}
					if sp != "" {
						existing.SenderPhone = sp
					}
					if sj != "" {
						existing.SenderJID = sj
					}
					resultMsg = existing
					outcome = ingestOutcomeUpgraded
					return nil
				}

				resultMsg = existing
				outcome = ingestOutcomeDeduplicated
				return nil
			}
		}

		if err := tx.Create(&msg).Error; err != nil {
			return err
		}
		if !in.IsHistorySync && contact.IsGroup && in.Direction == "in" && p.hub != nil {
			releaseWSPublish = registerLiveMsgPublish(p.hub, msg.ID)
		}
		var sumErr error
		latestPreview, latestAt, _, sumErr = updateConversationSummaryTx(tx, conv.ID, sentAt, preview, incUnread, in.IsHistorySync)
		if sumErr != nil {
			return sumErr
		}
		resultMsg = msg
		outcome = ingestOutcomeCreated
		return nil
	})
	if txErr != nil && releaseWSPublish != nil {
		releaseWSPublish()
		releaseWSPublish = nil
	}
	p.convSummaryMu.Unlock()
	if txErr != nil {
		return nil, contact, false, txErr
	}

	if outcome == ingestOutcomeDeduplicated {
		return &resultMsg, contact, false, nil
	}

	if outcome == ingestOutcomeUpgraded {
		if !in.IsHistorySync {
			if decision := shield.Inspect(p.db, resultMsg.Content); decision != nil && decision.Blocked {
				_ = p.db.Model(&resultMsg).Update("risk_flag", decision.Category).Error
				resultMsg.RiskFlag = decision.Category
				p.RecordRiskAlert(model.RiskAlert{
					Severity:    "critical",
					EventType:   "mobile_rogue_payment",
					ChannelID:   &ch.ID,
					ActorUserID: upgradeSenderUID,
					ContactID:   &contact.ID,
					MessageID:   &resultMsg.ID,
					Summary:     fmt.Sprintf("🚨 手机App群内违规收款告警（群：%s）：%s（命中：%s）", contact.DisplayName, decision.Reason, decision.MatchedToken),
				})
			}

			senderName := ""
			if upgradeSenderUID != nil && *upgradeSenderUID != 0 {
				var su model.User
				if p.db.Select("display_name").First(&su, *upgradeSenderUID).Error == nil {
					senderName = su.DisplayName
				}
			}
			p.cancelAutoReplyTimersForContact(contact.ID)
			if contact.AITakeover && ai.LoadConfig(p.db).AutoPauseOnHuman {
				p.PauseAITakeoverOnHuman(contact.ID, upgradeSenderUID, senderName, "员工在绑定手机端群内回复消息，已自动暂停 AI 自动托管并切回人工接待")
				contact.AITakeover = false
			}
			outPreview := strings.TrimSpace(resultMsg.Content)
			if len([]rune(outPreview)) > 80 {
				outPreview = string([]rune(outPreview)[:80]) + "..."
			}
			if latestPreview == "" {
				latestPreview = outPreview
			}
			adminEv, agentEv := BuildMessageNewPayloads(p.db, ch, *contact, resultMsg, latestPreview, senderName)
			applySummaryTimeToPayloads(adminEv, agentEv, latestAt)
			unreadDelta := 0
			if unreadDecremented {
				unreadDelta = -1
			}
			if adminEv != nil {
				adminEv["reclassified_from_inbound"] = true
				adminEv["unread_delta"] = unreadDelta
			}
			if agentEv != nil {
				agentEv["reclassified_from_inbound"] = true
				agentEv["unread_delta"] = unreadDelta
			}
			targets := p.collectContactTargets(*contact, conv.AssignedUserID, upgradeSenderUID)
			waitLiveMsgPublish(p.hub, resultMsg.ID)
			p.dispatchContactEvent(ch, contact, targets, "message.new", adminEv, agentEv)
		}
		return &resultMsg, contact, false, nil
	}

	if in.IsHistorySync && !sentAt.IsZero() {
		if priorMsgCount == 0 {
			_ = p.db.Model(&model.Contact{}).Where("id = ?", contact.ID).UpdateColumns(map[string]any{
				"created_at": sentAt,
				"updated_at": sentAt,
			}).Error
			contact.CreatedAt = sentAt
			contact.UpdatedAt = sentAt
		} else {
			tsCols := map[string]any{}
			if contact.CreatedAt.IsZero() || sentAt.Before(contact.CreatedAt) {
				tsCols["created_at"] = sentAt
				contact.CreatedAt = sentAt
			}
			if contact.UpdatedAt.IsZero() || sentAt.After(contact.UpdatedAt) {
				tsCols["updated_at"] = sentAt
				contact.UpdatedAt = sentAt
			}
			if len(tsCols) > 0 {
				_ = p.db.Model(&model.Contact{}).Where("id = ?", contact.ID).UpdateColumns(tsCols).Error
			}
		}
	}

	if needAsyncLLM && p.tryStartTask() {
		go func(channel model.WAChannel, msgID uint, cid uint, ownerID *uint, assignedUID *uint, rawText string) {
			defer p.wg.Done()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			go func() {
				select {
				case <-p.stopCh:
					cancel()
				case <-ctx.Done():
				}
			}()
			zh := ai.TranslateInboundToChinese(ctx, p.db, rawText)
			if zh == "" || p.isClosed() {
				return
			}
			_ = p.db.Model(&model.Message{}).Where("id = ?", msgID).Update("translated_text", zh).Error

			var fresh model.Message
			_ = p.db.Select("id, contact_id, ack_status, is_revoked, sender_user_id").First(&fresh, msgID).Error
			var freshContact model.Contact
			if err := p.db.Select("id, is_group, owner_user_id").First(&freshContact, cid).Error; err != nil {
				freshContact.ID = cid
				freshContact.OwnerUserID = ownerID
			}
			targets := p.collectContactTargets(freshContact, ownerID, assignedUID, fresh.SenderUserID)

			adminPayload := map[string]any{
				"message_id":      msgID,
				"contact_id":      cid,
				"translated_text": zh,
			}
			var agentPayload any
			if !fresh.IsRevoked && fresh.AckStatus != "blocked" {
				maskEnabled := masker.IsMaskingEnabled(p.db, model.RoleAgent)
				agentPayload = map[string]any{
					"message_id":      msgID,
					"contact_id":      cid,
					"translated_text": masker.MaskTextWithEnabled(maskEnabled, zh),
				}
			}
			p.dispatchContactEvent(channel, &freshContact, targets, "message.translated", adminPayload, agentPayload)
		}(ch, msg.ID, contact.ID, contact.OwnerUserID, conv.AssignedUserID, in.Content)
	}

	// Auto-activate nurture leads back to regular follow-up when customer sends a new inbound message
	if !in.IsHistorySync && in.Direction == "in" && !contact.IsGroup && model.NormalizeQualStatus(contact.QualStatus) == model.QualNurture {
		_ = p.db.Model(contact).Updates(map[string]any{
			"qual_status": model.QualUnprocessed,
			"updated_at":  sentAt,
		}).Error
		contact.QualStatus = model.QualUnprocessed

		fu := model.ContactFollowUp{
			ContactID:  contact.ID,
			AuthorName: "系统自动流转",
			EntryType:  "system",
			Content:    "客户主动发来新消息，已自动从「待培育池」激活回常规跟进",
			CreatedAt:  sentAt,
		}
		_ = p.db.Create(&fu).Error

		if p.hub != nil {
			p.hub.BroadcastAll("contact.pool", map[string]any{
				"contact_id":  contact.ID,
				"action":      "auto_activate",
				"target_pool": "",
			})
			fuTargets := CollectTargetUsers(contact.OwnerUserID, conv.AssignedUserID)
			if len(fuTargets) > 0 {
				p.hub.SendToUsers(fuTargets, true, "contact.followup", map[string]any{
					"contact_id":    contact.ID,
					"contact_name":  contact.DisplayName,
					"owner_user_id": contact.OwnerUserID,
					"follow_up":     fu,
				})
			}
		}
	}

	// Run 1-second post-sync audit if sent from employee's native Mobile App!
	if !in.IsHistorySync && in.Direction == "out" && in.Source == "mobile_app" {
		p.cancelAutoReplyTimersForContact(contact.ID)
		if decision := shield.Inspect(p.db, in.Content); decision != nil && decision.Blocked {
			_ = p.db.Model(&msg).Update("risk_flag", decision.Category).Error
			msg.RiskFlag = decision.Category
			actorUID := ch.OwnerUserID
			if actorUID == nil {
				actorUID = in.SenderUserID
			}
			summary := fmt.Sprintf("🚨 手机App私发违规收款告警：%s（命中：%s）", decision.Reason, decision.MatchedToken)
			if contact.IsGroup {
				summary = fmt.Sprintf("🚨 手机App群内违规收款告警（群：%s）：%s（命中：%s）", contact.DisplayName, decision.Reason, decision.MatchedToken)
			}
			p.RecordRiskAlert(model.RiskAlert{
				Severity:    "critical",
				EventType:   "mobile_rogue_payment",
				ChannelID:   &ch.ID,
				ActorUserID: actorUID,
				ContactID:   &contact.ID,
				MessageID:   &msg.ID,
				Summary:     summary,
			})
		}
		if contact.AITakeover && ai.LoadConfig(p.db).AutoPauseOnHuman {
			actorUID := ch.OwnerUserID
			if actorUID == nil {
				actorUID = in.SenderUserID
			}
			p.PauseAITakeoverOnHuman(contact.ID, actorUID, "", "员工在绑定手机端回复客户，已自动暂停 AI 自动托管并切回人工接待")
			contact.AITakeover = false
		}
	}

	if !in.IsHistorySync {
		senderName := ""
		if msgSenderUID != nil && *msgSenderUID != 0 {
			var su model.User
			if p.db.Select("display_name").First(&su, *msgSenderUID).Error == nil {
				senderName = su.DisplayName
			}
		}
		if latestPreview == "" {
			latestPreview = preview
		}
		adminEv, agentEv := BuildMessageNewPayloads(p.db, ch, *contact, msg, latestPreview, senderName)
		applySummaryTimeToPayloads(adminEv, agentEv, latestAt)
		targets := p.collectContactTargets(*contact, conv.AssignedUserID, msgSenderUID)
		p.dispatchContactEvent(ch, contact, targets, "message.new", adminEv, agentEv)
		if releaseWSPublish != nil {
			releaseWSPublish()
			releaseWSPublish = nil
		}

		// Debounced real AI auto-reply across personal_qr, waba_api, and simulated channels
		if in.Direction == "in" && !contact.IsGroup && msgType == "text" && contact.AITakeover {
			p.scheduleCustomerAutoReply(ch, *contact)
		}
	} else if releaseWSPublish != nil {
		releaseWSPublish()
		releaseWSPublish = nil
	}

	return &msg, contact, true, nil
}

func (p *Pipeline) scheduleCustomerAutoReply(ch model.WAChannel, contact model.Contact) {
	if p == nil || p.db == nil || contact.ID == 0 || ch.ID == 0 {
		return
	}
	if model.IsSandboxSimChannel(ch) && !p.isSandboxSimEnabled() {
		return
	}
	aiCfg := ai.LoadConfig(p.db)
	if !aiCfg.Enabled || !aiCfg.AutoReplyEnabled {
		return
	}

	delay := time.Duration(aiCfg.DebounceSeconds) * time.Second
	if delay <= 0 {
		delay = 60 * time.Millisecond
	}
	key := fmt.Sprintf("%d:%d", contact.ID, ch.ID)

	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return
	}
	if prev, ok := p.timers[key]; ok && prev != nil {
		prev.Stop()
	}
	var timerRef *time.Timer
	timerRef = time.AfterFunc(delay, func() {
		p.mu.Lock()
		if p.closed {
			p.mu.Unlock()
			return
		}
		if cur, ok := p.timers[key]; ok && cur == timerRef {
			delete(p.timers, key)
		}
		p.wg.Add(1)
		p.mu.Unlock()
		defer p.wg.Done()

		p.runCustomerAutoReply(ch.ID, contact.ID)
	})
	p.timers[key] = timerRef
	p.mu.Unlock()
}

func (p *Pipeline) runCustomerAutoReply(channelID, contactID uint) {
	if p.isClosed() {
		return
	}
	var ch model.WAChannel
	if err := p.db.First(&ch, channelID).Error; err != nil {
		return
	}
	if model.IsSandboxSimChannel(ch) && !p.isSandboxSimEnabled() {
		return
	}
	var contact model.Contact
	if err := p.db.First(&contact, contactID).Error; err != nil || !contact.AITakeover || contact.IsGroup {
		return
	}
	aiCfg := ai.LoadConfig(p.db)
	if !aiCfg.Enabled || !aiCfg.AutoReplyEnabled {
		return
	}
	if ch.ChannelType == model.ChannelTypeWABAAPI {
		if winOpen, _, _ := CheckWABA24hWindow(p.db, contact.ID, ch); !winOpen {
			return
		}
	}

	var recent []model.Message
	p.db.Where("contact_id = ? AND ack_status != ?", contact.ID, "blocked").
		Order("sent_at desc, id desc").
		Limit(15).
		Find(&recent)
	if len(recent) == 0 || recent[0].Direction != "in" {
		return
	}
	for i, j := 0, len(recent)-1; i < j; i, j = i+1, j-1 {
		recent[i], recent[j] = recent[j], recent[i]
	}

	var latestBatch []string
	for i := len(recent) - 1; i >= 0; i-- {
		if recent[i].Direction != "in" {
			break
		}
		if recent[i].MsgType == "text" && strings.TrimSpace(recent[i].Content) != "" {
			latestBatch = append([]string{strings.TrimSpace(recent[i].Content)}, latestBatch...)
		}
	}
	if len(latestBatch) == 0 {
		return
	}
	latestInboundText := strings.Join(latestBatch, "\n")
	lastInboundID := recent[len(recent)-1].ID

	companyName := "Sealo"
	var st model.SystemSetting
	if err := p.db.Where("key = ?", model.SettingCompanyName).Limit(1).Find(&st).Error; err == nil && strings.TrimSpace(st.ValueJSON) != "" {
		companyName = strings.TrimSpace(st.ValueJSON)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		select {
		case <-p.stopCh:
			cancel()
		case <-ctx.Done():
		}
	}()

	targetLang := ai.ResolveContactOutboundLang(p.db, contact)
	dec, err := ai.GenerateCustomerAutoReply(ctx, p.db, ai.AutoReplyInput{
		SessionKey:         fmt.Sprintf("autoreply:contact:%d", contact.ID),
		Contact:            contact,
		TargetLang:         targetLang,
		CompanyName:        companyName,
		RecentMessages:     recent,
		LatestInboundBatch: latestInboundText,
	})
	if err != nil {
		log.Printf("[AI AutoReply] generate failed contact=%d channel=%d: %v", contact.ID, ch.ID, err)
		return
	}
	if dec == nil || p.isClosed() {
		return
	}

	// Re-verify AI takeover was not disabled and no human replied while LLM was running
	var freshContact model.Contact
	if err := p.db.First(&freshContact, contact.ID).Error; err != nil || !freshContact.AITakeover {
		return
	}
	var latestMsg model.Message
	if err := p.db.Where("contact_id = ? AND ack_status != ?", contact.ID, "blocked").
		Order("sent_at desc, id desc").Limit(1).Find(&latestMsg).Error; err == nil && latestMsg.ID != 0 {
		if latestMsg.Direction != "in" || latestMsg.ID != lastInboundID {
			return
		}
	}

	if dec.NeedHuman {
		_ = p.db.Model(&model.Contact{}).Where("id = ?", freshContact.ID).Updates(map[string]any{
			"ai_takeover": false,
			"updated_at":  time.Now(),
		}).Error
		freshContact.AITakeover = false

		reason := strings.TrimSpace(dec.HandoffReason)
		if reason == "" {
			reason = "客户咨询超出 AI 自主答复边界，需要人工介入"
		}
		p.recordSystemFollowUp(freshContact, nil, "AI 智能托管", nil,
			fmt.Sprintf("🤖 AI 自动托管请求人工介入（已暂停自动回复）：%s", reason))
		p.RecordRiskAlert(model.RiskAlert{
			Severity:    "high",
			EventType:   "ai_handoff_requested",
			ChannelID:   &ch.ID,
			ActorUserID: freshContact.OwnerUserID,
			ContactID:   &freshContact.ID,
			Summary:     fmt.Sprintf("🤖 AI 托管请求人工介入（客户：%s）：%s", freshContact.DisplayName, reason),
		})
		if p.hub != nil {
			p.hub.BroadcastAll("contact.updated", map[string]any{
				"contact_id":  freshContact.ID,
				"ai_takeover": false,
			})
		}
		return
	}

	bubbles := dec.EffectiveBubbles()
	if len(bubbles) == 0 {
		return
	}

	// Pre-inspect every bubble through Sealo Shield before sending bubble #0 so a multi-bubble
	// reply never leaks partial messages when a later bubble contains rogue payment details.
	if len(bubbles) > 1 {
		for idx, seg := range bubbles {
			if decision := shield.Inspect(p.db, seg); decision != nil && decision.Blocked {
				origNote := ""
				if targetLang != model.OutboundLangRaw {
					if zhNote := dec.EffectiveZhNoteForBubble(idx, len(bubbles)); zhNote != "" {
						origNote = "中文原稿：" + zhNote
					}
				}
				_, _, sendErr := p.SendOutboundText(ctx, SendTextRequest{
					ContactID:     freshContact.ID,
					ChannelID:     ch.ID,
					ActorUser:     nil,
					Source:        "ai",
					Content:       seg,
					OriginalNote:  origNote,
					TargetLang:    targetLang,
					SkipAccessChk: true,
				})
				p.recordAutoReplyBlockedIfNeeded(freshContact.ID, aiCfg.Model, latestInboundText, sendErr)
				return
			}
		}
	}

	expectedLatestMsgID := lastInboundID
	for idx, seg := range bubbles {
		if idx > 0 {
			delay := computeAutoReplyInterBubbleDelay(ch, aiCfg.InterBubbleDelayMs, seg)
			if !waitAutoReplyDelay(ctx, p.stopCh, delay) || p.isClosed() {
				return
			}
			var recheckContact model.Contact
			if err := p.db.First(&recheckContact, freshContact.ID).Error; err != nil || !recheckContact.AITakeover {
				return
			}
			var recheckLatest model.Message
			if err := p.db.Where("contact_id = ? AND ack_status != ?", freshContact.ID, "blocked").
				Order("sent_at desc, id desc").Limit(1).Find(&recheckLatest).Error; err == nil && recheckLatest.ID != 0 {
				if recheckLatest.ID != expectedLatestMsgID {
					return
				}
			}
		}

		origNote := ""
		if targetLang != model.OutboundLangRaw {
			if zhNote := dec.EffectiveZhNoteForBubble(idx, len(bubbles)); zhNote != "" {
				origNote = "中文原稿：" + zhNote
			}
		}
		sentMsg, _, sendErr := p.SendOutboundText(ctx, SendTextRequest{
			ContactID:     freshContact.ID,
			ChannelID:     ch.ID,
			ActorUser:     nil,
			Source:        "ai",
			Content:       seg,
			OriginalNote:  origNote,
			TargetLang:    targetLang,
			SkipAccessChk: true,
		})
		if sendErr != nil {
			log.Printf("[AI AutoReply] outbound send failed contact=%d channel=%d bubble=%d/%d: %v",
				freshContact.ID, ch.ID, idx+1, len(bubbles), sendErr)
			p.recordAutoReplyBlockedIfNeeded(freshContact.ID, aiCfg.Model, latestInboundText, sendErr)
			return
		}
		if sentMsg != nil && sentMsg.ID != 0 {
			expectedLatestMsgID = sentMsg.ID
		}
	}
}

func (p *Pipeline) recordAutoReplyBlockedIfNeeded(contactID uint, modelName, inputSummary string, sendErr error) {
	if sendErr == nil {
		return
	}
	var outErr *OutboundError
	if errors.As(sendErr, &outErr) && outErr.Code == "SHIELD_BLOCKED" {
		ai.RecordRunLog(p.db, model.AIRunLog{
			SessionKey:    fmt.Sprintf("autoreply:contact:%d", contactID),
			Profile:       model.AIProfileCustomerAutoReply,
			EntryChannel:  model.AIEntryWhatsApp,
			ContactID:     &contactID,
			ModelName:     modelName,
			InputSummary:  inputSummary,
			OutputSummary: outErr.Message,
			Status:        "blocked",
		})
	}
}

func computeAutoReplyInterBubbleDelay(ch model.WAChannel, baseDelayMs int, nextText string) time.Duration {
	if baseDelayMs <= 0 {
		return 0
	}
	base := time.Duration(baseDelayMs) * time.Millisecond
	if ch.ChannelType == model.ChannelTypePersonalQR &&
		ch.DeviceNote != "SIMULATED" &&
		ch.DeviceNote != model.DeviceNoteSandboxLab {
		floor := 500 * time.Millisecond
		if base < floor {
			floor = base
		}
		half := base / 2
		if half < floor {
			return floor
		}
		return half
	}
	extra := time.Duration(len([]rune(strings.TrimSpace(nextText)))) * 20 * time.Millisecond
	if extra > 1000*time.Millisecond {
		extra = 1000 * time.Millisecond
	}
	if base < 300*time.Millisecond {
		// Allow compact explicit test delays without adding 1s overhead
		if extra > base/2 {
			extra = base / 2
		}
	}
	return base + extra
}

func waitAutoReplyDelay(ctx context.Context, stopCh <-chan struct{}, delay time.Duration) bool {
	if delay <= 0 {
		return ctx.Err() == nil
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-timer.C:
		return true
	case <-ctx.Done():
		return false
	case <-stopCh:
		return false
	}
}

func (p *Pipeline) getOrCreateConversation(ch *model.WAChannel, contact *model.Contact) (*model.Conversation, error) {
	now := time.Now()
	return p.getOrCreateConversationAt(ch, contact, &now)
}

func (p *Pipeline) getOrCreateConversationAt(ch *model.WAChannel, contact *model.Contact, initialLastMsgAt *time.Time) (*model.Conversation, error) {
	var conv model.Conversation
	if err := p.db.Where("contact_id = ? AND channel_id = ?", contact.ID, ch.ID).Limit(1).Find(&conv).Error; err == nil && conv.ID != 0 {
		return &conv, nil
	}

	isInvalidLead := model.NormalizeQualStatus(contact.QualStatus) == model.QualInvalid
	var assignedID *uint
	if ch.ShareMode == model.ShareModePrivate && ch.OwnerUserID != nil {
		uid := *ch.OwnerUserID
		assignedID = &uid
	} else if contact.OwnerUserID != nil {
		uid := *contact.OwnerUserID
		assignedID = &uid
	} else if !contact.IsGroup && !isInvalidLead {
		// Group chats from shared_main stay in the unassigned pool until claimed or explicitly assigned.
		assignedID = p.pickRoundRobinAssignee(ch.ID)
	}

	var lastMsgAt *time.Time
	if initialLastMsgAt != nil && !initialLastMsgAt.IsZero() {
		t := *initialLastMsgAt
		lastMsgAt = &t
	}
	conv = model.Conversation{
		ContactID:      contact.ID,
		ChannelID:      ch.ID,
		AssignedUserID: assignedID,
		LastMsgAt:      lastMsgAt,
		Status:         "open",
	}
	if err := p.db.Create(&conv).Error; err != nil {
		var existing model.Conversation
		if err2 := p.db.Where("contact_id = ? AND channel_id = ?", contact.ID, ch.ID).Limit(1).Find(&existing).Error; err2 == nil && existing.ID != 0 {
			return &existing, nil
		}
		return nil, err
	}

	if contact.OwnerUserID == nil && assignedID != nil && !isInvalidLead {
		_ = p.db.Model(contact).Update("owner_user_id", *assignedID).Error
		contact.OwnerUserID = assignedID
	}
	return &conv, nil
}

// SyncJoinedGroup registers a joined WhatsApp group and ensures channel reachability without inserting fake messages.
func (p *Pipeline) SyncJoinedGroup(in SyncGroupInput) (*model.Contact, bool, error) {
	if p == nil || p.db == nil {
		return nil, false, errors.New("pipeline not initialized")
	}
	var ch model.WAChannel
	if err := p.db.First(&ch, in.ChannelID).Error; err != nil {
		return nil, false, fmt.Errorf("channel %d not found: %w", in.ChannelID, err)
	}
	groupJID := identity.NormalizeJID(in.GroupJID)
	if !strings.HasSuffix(groupJID, "@g.us") {
		return nil, false, fmt.Errorf("invalid group JID: %s", in.GroupJID)
	}

	var existingID uint
	var ident model.ContactIdentity
	if err := p.db.Select("contact_id").Where("id_value = ?", groupJID).Limit(1).Find(&ident).Error; err == nil && ident.ContactID != 0 {
		existingID = ident.ContactID
	}
	if existingID == 0 {
		var existing model.Contact
		if err := p.db.Select("id").Where("is_group = ? AND group_jid = ?", true, groupJID).Limit(1).Find(&existing).Error; err == nil && existing.ID != 0 {
			existingID = existing.ID
		}
	}
	isNew := existingID == 0

	contact, err := identity.ResolveOrMerge(p.db, identity.ResolveInput{
		GroupJID:    groupJID,
		GroupName:   in.GroupName,
		GroupTopic:  in.GroupTopic,
		MemberCount: in.MemberCount,
		ChannelID:   ch.ID,
		OwnerID:     ch.OwnerUserID,
	})
	if err != nil {
		return nil, false, err
	}

	if _, err := p.getOrCreateConversationAt(&ch, contact, nil); err != nil {
		return contact, isNew, err
	}

	if isNew && !in.CreatedAt.IsZero() {
		_ = p.db.Model(&model.Contact{}).Where("id = ?", contact.ID).UpdateColumns(map[string]any{
			"created_at": in.CreatedAt,
			"updated_at": in.CreatedAt,
		}).Error
		contact.CreatedAt = in.CreatedAt
		contact.UpdatedAt = in.CreatedAt
	}

	return contact, isNew, nil
}

// NotifyHistorySynced broadcasts a single coalesced WebSocket notification after a HistorySync chunk finishes.
func (p *Pipeline) NotifyHistorySynced(channelID uint, contactIDs []uint, syncType string, insertedCount int) {
	if p == nil || p.hub == nil {
		return
	}
	seen := make(map[uint]struct{}, len(contactIDs))
	uniqIDs := make([]uint, 0, len(contactIDs))
	for _, cid := range contactIDs {
		if cid == 0 {
			continue
		}
		if _, ok := seen[cid]; !ok {
			seen[cid] = struct{}{}
			uniqIDs = append(uniqIDs, cid)
		}
	}
	p.hub.BroadcastAll("history.synced", map[string]any{
		"channel_id":     channelID,
		"contact_ids":    uniqIDs,
		"sync_type":      syncType,
		"inserted_count": insertedCount,
	})
}

func (p *Pipeline) pickRoundRobinAssignee(channelID uint) *uint {
	var rule model.RoutingRule
	if err := p.db.Where("channel_id = ? AND enabled = ?", channelID, true).Limit(1).Find(&rule).Error; err == nil && rule.ID != 0 {
		var ids []uint
		if json.Unmarshal([]byte(rule.MemberUserIDsJSON), &ids) == nil && len(ids) > 0 {
			idx := rule.CursorIndex % len(ids)
			picked := ids[idx]
			_ = p.db.Model(&rule).Update("cursor_index", (idx+1)%len(ids)).Error
			return &picked
		}
	}

	// Default fallback: round-robin across all active agents (or admin if no agent yet)
	var agents []model.User
	p.db.Where("is_active = ? AND role = ?", true, model.RoleAgent).Order("id asc").Find(&agents)
	if len(agents) == 0 {
		p.db.Where("is_active = ?", true).Order("id asc").Limit(1).Find(&agents)
	}
	if len(agents) == 0 {
		return nil
	}
	var convCount int64
	p.db.Model(&model.Conversation{}).Where("channel_id = ?", channelID).Count(&convCount)
	picked := agents[int(convCount)%len(agents)].ID
	return &picked
}

// ChatScope identifies the target WhatsApp chat (group JID, peer JID, or local Contact ID)
// used to scope receipts, revokes, and inbound reactions when multiple chats share a wa_msg_id.
type ChatScope struct {
	ContactID uint
	GroupJID  string
	ChatJID   string
	AltJID    string
}

var (
	errTargetNotFound  = errors.New("target message not found")
	errAmbiguousTarget = errors.New("ambiguous target message across chats")
)

func (p *Pipeline) resolveChatScope(scope ChatScope) (contactID uint, hasScope bool, isGroupScope bool) {
	if p == nil || p.db == nil {
		return 0, false, false
	}
	if scope.ContactID != 0 {
		var ct model.Contact
		if err := p.db.Select("id, is_group").First(&ct, scope.ContactID).Error; err == nil && ct.ID != 0 {
			return ct.ID, true, ct.IsGroup
		}
		return 0, true, false
	}

	groupJID := identity.NormalizeJID(scope.GroupJID)
	chatJID := identity.NormalizeJID(scope.ChatJID)
	altJID := identity.NormalizeJID(scope.AltJID)
	if groupJID == "" {
		if strings.HasSuffix(chatJID, "@g.us") {
			groupJID = chatJID
		} else if strings.HasSuffix(altJID, "@g.us") {
			groupJID = altJID
		}
	}

	if strings.HasSuffix(groupJID, "@g.us") {
		var ident model.ContactIdentity
		if err := p.db.Select("contact_id").Where("id_value = ?", groupJID).Limit(1).Find(&ident).Error; err == nil && ident.ContactID != 0 {
			return ident.ContactID, true, true
		}
		var ct model.Contact
		if err := p.db.Select("id").Where("is_group = ? AND group_jid = ?", true, groupJID).Limit(1).Find(&ct).Error; err == nil && ct.ID != 0 {
			return ct.ID, true, true
		}
		return 0, true, true
	}

	var jids []string
	for _, j := range []string{chatJID, altJID} {
		if j == "" || strings.HasSuffix(j, "@g.us") {
			continue
		}
		dup := false
		for _, existing := range jids {
			if existing == j {
				dup = true
				break
			}
		}
		if !dup {
			jids = append(jids, j)
		}
	}
	if len(jids) == 0 {
		return 0, false, false
	}

	var ident model.ContactIdentity
	if err := p.db.Select("contact_id").Where("id_value IN ?", jids).Limit(1).Find(&ident).Error; err == nil && ident.ContactID != 0 {
		var ct model.Contact
		if err := p.db.Select("id, is_group").First(&ct, ident.ContactID).Error; err == nil && ct.ID != 0 {
			return ct.ID, true, ct.IsGroup
		}
		return ident.ContactID, true, false
	}

	for _, j := range jids {
		if !strings.HasSuffix(j, "@s.whatsapp.net") {
			continue
		}
		digits := identity.ExtractDigits(j)
		if digits == "" {
			continue
		}
		rawPhone := "+" + digits
		var phoneIdent model.ContactIdentity
		if err := p.db.Select("contact_id").Where("raw_phone = ?", rawPhone).Limit(1).Find(&phoneIdent).Error; err == nil && phoneIdent.ContactID != 0 {
			var ct model.Contact
			if err := p.db.Select("id, is_group").First(&ct, phoneIdent.ContactID).Error; err == nil && ct.ID != 0 {
				return ct.ID, true, ct.IsGroup
			}
			return phoneIdent.ContactID, true, false
		}
		var ct model.Contact
		if err := p.db.Select("id, is_group").Where("is_group = ? AND primary_phone = ?", false, rawPhone).Limit(1).Find(&ct).Error; err == nil && ct.ID != 0 {
			return ct.ID, true, false
		}
	}
	return 0, true, false
}

func distinctMessageContactIDs(msgs []model.Message) []uint {
	seen := make(map[uint]struct{}, len(msgs))
	out := make([]uint, 0, len(msgs))
	for _, m := range msgs {
		if _, ok := seen[m.ContactID]; !ok {
			seen[m.ContactID] = struct{}{}
			out = append(out, m.ContactID)
		}
	}
	return out
}

func (p *Pipeline) findScopedTargetMessage(channelID uint, targetWAMsgID string, scope ChatScope) (*model.Message, error) {
	targetID := strings.TrimSpace(targetWAMsgID)
	if targetID == "" {
		return nil, errTargetNotFound
	}

	scopedContactID, hasScope, isGroupScope := p.resolveChatScope(scope)
	var msg model.Message
	if hasScope {
		if scopedContactID == 0 {
			return nil, errTargetNotFound
		}
		if err := p.db.Where("channel_id = ? AND contact_id = ? AND wa_msg_id = ?", channelID, scopedContactID, targetID).
			Order("id desc").Limit(1).Find(&msg).Error; err == nil && msg.ID != 0 {
			return &msg, nil
		}
		if isGroupScope {
			if err := p.db.Where("contact_id = ? AND wa_msg_id = ?", scopedContactID, targetID).
				Order("id desc").Limit(1).Find(&msg).Error; err == nil && msg.ID != 0 {
				return &msg, nil
			}
		}
		return nil, errTargetNotFound
	}

	var chMatches []model.Message
	if err := p.db.Where("channel_id = ? AND wa_msg_id = ?", channelID, targetID).
		Order("id desc").Find(&chMatches).Error; err != nil {
		return nil, err
	}
	chContacts := distinctMessageContactIDs(chMatches)
	if len(chContacts) > 1 {
		return nil, errAmbiguousTarget
	}
	if len(chContacts) == 1 {
		var otherGroupCount int64
		_ = p.db.Model(&model.Message{}).
			Joins("JOIN contacts c ON c.id = messages.contact_id").
			Joins("JOIN conversations cv ON cv.contact_id = messages.contact_id AND cv.channel_id = ?", channelID).
			Where("c.is_group = ? AND messages.wa_msg_id = ? AND messages.contact_id != ?", true, targetID, chContacts[0]).
			Count(&otherGroupCount).Error
		if otherGroupCount > 0 {
			return nil, errAmbiguousTarget
		}
		return &chMatches[0], nil
	}

	var groupMatches []model.Message
	if err := p.db.Joins("JOIN contacts c ON c.id = messages.contact_id").
		Where("c.is_group = ? AND messages.wa_msg_id = ?", true, targetID).
		Order("messages.id desc").
		Find(&groupMatches).Error; err != nil {
		return nil, err
	}
	if len(groupMatches) == 0 {
		return nil, errTargetNotFound
	}
	groupContacts := distinctMessageContactIDs(groupMatches)
	if len(groupContacts) == 1 {
		return &groupMatches[0], nil
	}

	var convContactIDs []uint
	if err := p.db.Model(&model.Conversation{}).
		Where("channel_id = ? AND contact_id IN ?", channelID, groupContacts).
		Distinct("contact_id").
		Pluck("contact_id", &convContactIDs).Error; err == nil && len(convContactIDs) == 1 {
		targetCID := convContactIDs[0]
		for i := range groupMatches {
			if groupMatches[i].ContactID == targetCID {
				return &groupMatches[i], nil
			}
		}
	}
	return nil, errAmbiguousTarget
}

// HandleRevoke preserves the original message in the database blackbox, marks it revoked, and alerts Admins.
func (p *Pipeline) HandleRevoke(channelID uint, targetWAMsgID string) (*model.Message, error) {
	return p.HandleRevokeWithScope(channelID, targetWAMsgID, ChatScope{})
}

// HandleRevokeWithScope revokes a target message scoped to a known WhatsApp chat, refusing ambiguous matches.
func (p *Pipeline) HandleRevokeWithScope(channelID uint, targetWAMsgID string, scope ChatScope) (*model.Message, error) {
	if p == nil || p.db == nil {
		return nil, errors.New("pipeline not initialized")
	}
	targetID := strings.TrimSpace(targetWAMsgID)
	if targetID == "" {
		return nil, fmt.Errorf("target message not found for revoke: %s", targetWAMsgID)
	}
	found, err := p.findScopedTargetMessage(channelID, targetID, scope)
	if err != nil {
		if errors.Is(err, errAmbiguousTarget) {
			return nil, fmt.Errorf("ambiguous target message for revoke: %s", targetID)
		}
		if errors.Is(err, errTargetNotFound) {
			return nil, fmt.Errorf("target message not found for revoke: %s", targetID)
		}
		return nil, err
	}

	var (
		freshMsg   model.Message
		revokedNow bool
		alert      model.RiskAlert
		revokedAt  time.Time
		alertChID  uint
	)
	now := time.Now()
	if err := p.db.Transaction(func(tx *gorm.DB) error {
		// Write-first conditional claim: only updates revoke columns so concurrent ACK/upgrade/unread
		// writes are never clobbered, and ensures concurrent/replayed revokes succeed at most once.
		res := tx.Model(&model.Message{}).
			Where("id = ? AND is_revoked = ?", found.ID, false).
			UpdateColumns(map[string]any{
				"is_revoked": true,
				"revoked_at": now,
			})
		if res.Error != nil {
			return res.Error
		}
		if err := tx.First(&freshMsg, found.ID).Error; err != nil {
			return err
		}
		if res.RowsAffected == 0 {
			if !freshMsg.IsRevoked {
				return errors.New("failed to mark message revoked")
			}
			return nil
		}

		revokedNow = true
		if freshMsg.RevokedAt != nil {
			revokedAt = *freshMsg.RevokedAt
		} else {
			revokedAt = now
		}

		alertChID = channelID
		if freshMsg.ChannelID != 0 {
			alertChID = freshMsg.ChannelID
		}

		severity := "warn"
		actorLabel := "海外客户"
		if freshMsg.Direction == "out" {
			severity = "high"
			actorLabel = "内部员工手机端"
		}
		snippet := freshMsg.Content
		if len([]rune(snippet)) > 60 {
			snippet = string([]rune(snippet)[:60]) + "..."
		}

		alert = model.RiskAlert{
			Severity:    severity,
			EventType:   "msg_revoked",
			ChannelID:   &alertChID,
			ActorUserID: freshMsg.SenderUserID,
			ContactID:   &freshMsg.ContactID,
			MessageID:   &freshMsg.ID,
			Summary:     fmt.Sprintf("🕵️ 防撤回黑匣子捕获：%s撤回了消息「%s」，原话已固证保留", actorLabel, snippet),
		}
		if err := tx.Create(&alert).Error; err != nil {
			return err
		}
		return nil
	}); err != nil {
		return nil, err
	}

	if revokedNow {
		p.dispatchRiskAlertSideEffects(alert)
		if p.hub != nil {
			p.hub.BroadcastAdmins("message.revoked", map[string]any{
				"message_id": freshMsg.ID,
				"contact_id": freshMsg.ContactID,
				"channel_id": alertChID,
				"wa_msg_id":  targetID,
				"revoked_at": revokedAt,
			})
		}
	}
	return &freshMsg, nil
}

// HandleDeviceKicked fires an instant critical alert when an employee logs out Sealo from their phone.
func (p *Pipeline) HandleDeviceKicked(channelID uint, detail string) {
	var ch model.WAChannel
	if err := p.db.First(&ch, channelID).Error; err != nil {
		return
	}
	_ = p.db.Model(&ch).Updates(map[string]any{
		"status": model.ChannelStatusKicked,
	}).Error

	p.RecordRiskAlert(model.RiskAlert{
		Severity:    "critical",
		EventType:   "device_kicked",
		ChannelID:   &channelID,
		ActorUserID: ch.OwnerUserID,
		Summary:     fmt.Sprintf("🚨 最高危告警：通道「%s」被手机端主动退出关联设备（%s），疑似脱离监管！", ch.Name, detail),
	})

	ch.Status = model.ChannelStatusKicked
	p.hub.BroadcastAdmins("channel.updated", ch)
}

// HandleCircuitTripped locks the channel in tripped state and alerts Admins when its bound proxy fails.
func (p *Pipeline) HandleCircuitTripped(channelID uint, reason string) {
	var ch model.WAChannel
	if err := p.db.First(&ch, channelID).Error; err != nil {
		return
	}
	_ = p.db.Model(&ch).Updates(map[string]any{
		"circuit_state":  model.CircuitTripped,
		"circuit_reason": reason,
		"status":         model.ChannelStatusOffline,
	}).Error

	p.RecordRiskAlert(model.RiskAlert{
		Severity:  "high",
		EventType: "proxy_tripped",
		ChannelID: &channelID,
		Summary:   fmt.Sprintf("🛡️ 代理断线硬熔断触发：通道「%s」已挂起断连，严禁回退原生 IP（原因：%s）", ch.Name, reason),
	})

	ch.CircuitState = model.CircuitTripped
	ch.CircuitReason = reason
	ch.Status = model.ChannelStatusOffline
	p.hub.BroadcastAdmins("channel.updated", ch)
}

func mergeUniqueUserIDs(a []uint, b []uint) []uint {
	seen := make(map[uint]struct{}, len(a)+len(b))
	out := make([]uint, 0, len(a)+len(b))
	for _, uid := range a {
		if uid == 0 {
			continue
		}
		if _, ok := seen[uid]; !ok {
			seen[uid] = struct{}{}
			out = append(out, uid)
		}
	}
	for _, uid := range b {
		if uid == 0 {
			continue
		}
		if _, ok := seen[uid]; !ok {
			seen[uid] = struct{}{}
			out = append(out, uid)
		}
	}
	return out
}

func (p *Pipeline) collectContactTargets(contact model.Contact, extraIDs ...*uint) []uint {
	ptrs := make([]*uint, 0, len(extraIDs)+1)
	ptrs = append(ptrs, contact.OwnerUserID)
	ptrs = append(ptrs, extraIDs...)
	targets := CollectTargetUsers(ptrs...)
	if !contact.IsGroup || contact.ID == 0 || p.db == nil {
		return targets
	}
	accessMap := LoadGroupAccessMap(p.db, []uint{contact.ID}, nil)
	meta, ok := accessMap[contact.ID]
	if !ok {
		return targets
	}
	return mergeUniqueUserIDs(targets, meta.ParticipantUserIDs(contact.OwnerUserID))
}

func (p *Pipeline) dispatchContactEvent(ch model.WAChannel, contact *model.Contact, targets []uint, eventType string, adminPayload any, agentPayload any) {
	if p.hub == nil {
		return
	}
	isUnassignedPublic := contact != nil && contact.OwnerUserID == nil && ch.ShareMode == model.ShareModeMain
	if (len(targets) == 0 && ch.ShareMode == model.ShareModeMain) || isUnassignedPublic {
		p.hub.BroadcastRoleAware(eventType, adminPayload, agentPayload)
		return
	}
	p.hub.SendRoleAware(targets, true, eventType, adminPayload, agentPayload)
}

// ClearContactUnread clears unread counters across all conversations for a contact,
// atomically clears unread_counted attribution on cleared conversations' messages,
// and broadcasts a real-time contact.read event when any unread rows were cleared.
func ClearContactUnread(db *gorm.DB, hub *ws.Hub, contact model.Contact, excludedSimChIDs map[uint]bool) bool {
	if db == nil || contact.ID == 0 {
		return false
	}
	var cleared bool
	if err := db.Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&model.Conversation{}).
			Where("contact_id = ? AND unread_count > 0", contact.ID).
			Update("unread_count", 0)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return nil
		}
		if err := tx.Model(&model.Message{}).
			Where("contact_id = ? AND unread_counted = ? AND conversation_id IN (SELECT id FROM conversations WHERE contact_id = ? AND unread_count = 0)",
				contact.ID, true, contact.ID).
			Update("unread_counted", false).Error; err != nil {
			return err
		}
		cleared = true
		return nil
	}); err != nil || !cleared {
		return false
	}
	if hub != nil {
		payload := map[string]any{
			"contact_id": contact.ID,
		}
		if contact.OwnerUserID == nil {
			hub.BroadcastAll("contact.read", payload)
		} else {
			targets := CollectTargetUsers(contact.OwnerUserID)
			if contact.IsGroup {
				accessMap := LoadGroupAccessMap(db, []uint{contact.ID}, excludedSimChIDs)
				if meta, ok := accessMap[contact.ID]; ok {
					targets = mergeUniqueUserIDs(targets, meta.ParticipantUserIDs(contact.OwnerUserID))
				}
			}
			hub.SendToUsers(targets, true, "contact.read", payload)
		}
	}
	return true
}

// AttachInboundMedia persists asynchronously downloaded inbound media URL and pushes it to active viewers.
func (p *Pipeline) AttachInboundMedia(msgID uint, mediaURL string) {
	cleanURL := strings.TrimSpace(mediaURL)
	if msgID == 0 || cleanURL == "" {
		return
	}
	if err := p.db.Model(&model.Message{}).Where("id = ?", msgID).Update("media_url", cleanURL).Error; err != nil {
		return
	}

	var msg model.Message
	if err := p.db.Select("id, conversation_id, contact_id, channel_id, sender_user_id, ack_status, is_revoked").First(&msg, msgID).Error; err != nil {
		return
	}
	var contact model.Contact
	_ = p.db.Select("id, is_group, owner_user_id").First(&contact, msg.ContactID).Error
	var conv model.Conversation
	_ = p.db.Select("id, assigned_user_id").First(&conv, msg.ConversationID).Error
	var ch model.WAChannel
	_ = p.db.Select("id, share_mode").First(&ch, msg.ChannelID).Error

	payload := map[string]any{
		"message_id": msg.ID,
		"contact_id": msg.ContactID,
		"channel_id": msg.ChannelID,
		"media_url":  cleanURL,
	}
	var agentPayload any = payload
	if msg.IsRevoked || msg.AckStatus == "blocked" {
		agentPayload = nil
	}
	targets := p.collectContactTargets(contact, conv.AssignedUserID, msg.SenderUserID)
	p.dispatchContactEvent(ch, &contact, targets, "message.media_ready", payload, agentPayload)
}

// UpdateConversationSummary monotonically advances last_msg_at/last_msg_preview forward-only
// and atomically increments unread_count independently when incUnread is true.
func (p *Pipeline) UpdateConversationSummary(convID uint, sentAt time.Time, preview string, incUnread bool, isHistorySync bool) (latestPreview string, latestAt time.Time, advanced bool) {
	if p == nil || p.db == nil || convID == 0 {
		return preview, sentAt, false
	}
	p.convSummaryMu.Lock()
	defer p.convSummaryMu.Unlock()

	latestPreview, latestAt, advanced, _ = updateConversationSummaryTx(p.db, convID, sentAt, preview, incUnread, isHistorySync)
	return latestPreview, latestAt, advanced
}

func updateConversationSummaryTx(tx *gorm.DB, convID uint, sentAt time.Time, preview string, incUnread bool, isHistorySync bool) (latestPreview string, latestAt time.Time, advanced bool, err error) {
	if tx == nil || convID == 0 {
		return preview, sentAt, false, nil
	}
	latestPreview = preview
	latestAt = sentAt

	var fresh model.Conversation
	if err = tx.First(&fresh, convID).Error; err != nil {
		return latestPreview, latestAt, false, err
	}

	shouldAdvance := fresh.LastMsgAt == nil ||
		sentAt.After(*fresh.LastMsgAt) ||
		(!sentAt.Before(*fresh.LastMsgAt) && (!isHistorySync || strings.TrimSpace(fresh.LastMsgPreview) == ""))

	updates := map[string]any{}
	if shouldAdvance {
		updates["last_msg_preview"] = preview
		updates["last_msg_at"] = sentAt
		advanced = true
		latestPreview = preview
		latestAt = sentAt
	} else {
		latestPreview = fresh.LastMsgPreview
		if fresh.LastMsgAt != nil {
			latestAt = *fresh.LastMsgAt
		}
	}

	if incUnread {
		updates["unread_count"] = gorm.Expr("unread_count + 1")
	}
	if len(updates) == 0 {
		return latestPreview, latestAt, advanced, nil
	}
	if err = tx.Model(&model.Conversation{}).Where("id = ?", convID).Updates(updates).Error; err != nil {
		return latestPreview, latestAt, false, err
	}
	return latestPreview, latestAt, advanced, nil
}

func applySummaryTimeToPayloads(adminEv, agentEv map[string]any, summaryAt time.Time) {
	if summaryAt.IsZero() {
		return
	}
	formatted := FormatShortTimestamp(summaryAt)
	isoSentAt := summaryAt.Format(time.RFC3339Nano)
	if adminEv != nil {
		if formatted != "" {
			adminEv["last_msg_at"] = formatted
		}
		adminEv["last_msg_sent_at"] = isoSentAt
	}
	if agentEv != nil {
		if formatted != "" {
			agentEv["last_msg_at"] = formatted
		}
		agentEv["last_msg_sent_at"] = isoSentAt
	}
}

// HandleReceipt updates outbound message delivery ticks (sent -> delivered -> read) without regression.
// Only rows that atomically satisfy ack_status IN allowedPrev are updated and broadcast.
func (p *Pipeline) HandleReceipt(channelID uint, waMsgIDs []string, status string) {
	p.HandleReceiptWithScope(channelID, waMsgIDs, status, ChatScope{})
}

// HandleReceiptWithScope updates outbound message delivery ticks scoped to a known WhatsApp chat.
// When scope is empty, ambiguous wa_msg_id values spanning multiple contacts on the same channel are skipped.
func (p *Pipeline) HandleReceiptWithScope(channelID uint, waMsgIDs []string, status string, scope ChatScope) {
	if p == nil || p.db == nil || len(waMsgIDs) == 0 {
		return
	}
	var allowedPrev []string
	switch status {
	case "sent":
		allowedPrev = []string{""}
	case "delivered":
		allowedPrev = []string{"sent", ""}
	case "read":
		allowedPrev = []string{"sent", "delivered", ""}
	default:
		return
	}

	uniqueIDs := make([]string, 0, len(waMsgIDs))
	seen := make(map[string]struct{}, len(waMsgIDs))
	for _, id := range waMsgIDs {
		clean := strings.TrimSpace(id)
		if clean == "" {
			continue
		}
		if _, ok := seen[clean]; !ok {
			seen[clean] = struct{}{}
			uniqueIDs = append(uniqueIDs, clean)
		}
	}
	if len(uniqueIDs) == 0 {
		return
	}

	scopedContactID, hasScope, _ := p.resolveChatScope(scope)
	var candidates []model.Message
	if hasScope {
		if scopedContactID == 0 {
			return
		}
		if err := p.db.Select("id, contact_id, conversation_id, sender_user_id, wa_msg_id").
			Where("channel_id = ? AND contact_id = ? AND wa_msg_id IN ? AND ack_status IN ?", channelID, scopedContactID, uniqueIDs, allowedPrev).
			Find(&candidates).Error; err != nil || len(candidates) == 0 {
			return
		}
	} else {
		var allMatched []model.Message
		if err := p.db.Select("id, contact_id, conversation_id, sender_user_id, wa_msg_id, ack_status").
			Where("channel_id = ? AND wa_msg_id IN ?", channelID, uniqueIDs).
			Find(&allMatched).Error; err != nil || len(allMatched) == 0 {
			return
		}
		contactsByWA := make(map[string]map[uint]struct{}, len(uniqueIDs))
		for _, m := range allMatched {
			set := contactsByWA[m.WAMsgID]
			if set == nil {
				set = make(map[uint]struct{}, 2)
				contactsByWA[m.WAMsgID] = set
			}
			set[m.ContactID] = struct{}{}
		}
		allowedSet := make(map[string]struct{}, len(allowedPrev))
		for _, prev := range allowedPrev {
			allowedSet[prev] = struct{}{}
		}
		candidates = make([]model.Message, 0, len(allMatched))
		for _, m := range allMatched {
			if len(contactsByWA[m.WAMsgID]) > 1 {
				continue
			}
			if _, ok := allowedSet[m.AckStatus]; ok {
				candidates = append(candidates, m)
			}
		}
		if len(candidates) == 0 {
			return
		}
	}

	updated := make([]model.Message, 0, len(candidates))
	for _, m := range candidates {
		res := p.db.Model(&model.Message{}).
			Where("id = ? AND ack_status IN ?", m.ID, allowedPrev).
			Update("ack_status", status)
		if res.Error != nil || res.RowsAffected == 0 {
			continue
		}
		updated = append(updated, m)
	}
	if len(updated) == 0 || p.hub == nil {
		return
	}

	msgIDs := make([]uint, 0, len(updated))
	updatedWAIDs := make([]string, 0, len(updated))
	contactIDSet := make(map[uint]struct{}, len(updated))
	convIDSet := make(map[uint]struct{}, len(updated))
	targetPtrs := make([]*uint, 0, len(updated)*3)

	for i := range updated {
		m := updated[i]
		msgIDs = append(msgIDs, m.ID)
		updatedWAIDs = append(updatedWAIDs, m.WAMsgID)
		if m.ContactID != 0 {
			contactIDSet[m.ContactID] = struct{}{}
		}
		if m.ConversationID != 0 {
			convIDSet[m.ConversationID] = struct{}{}
		}
		if m.SenderUserID != nil {
			targetPtrs = append(targetPtrs, m.SenderUserID)
		}
	}

	contactIDs := make([]uint, 0, len(contactIDSet))
	for cid := range contactIDSet {
		contactIDs = append(contactIDs, cid)
	}
	var groupParticipants []uint
	if len(contactIDs) > 0 {
		var contacts []model.Contact
		p.db.Select("id, is_group, owner_user_id").Where("id IN ?", contactIDs).Find(&contacts)
		var groupIDs []uint
		for i := range contacts {
			targetPtrs = append(targetPtrs, contacts[i].OwnerUserID)
			if contacts[i].IsGroup {
				groupIDs = append(groupIDs, contacts[i].ID)
			}
		}
		if len(groupIDs) > 0 {
			accessMap := LoadGroupAccessMap(p.db, groupIDs, nil)
			for _, ct := range contacts {
				if ct.IsGroup {
					if meta, ok := accessMap[ct.ID]; ok {
						groupParticipants = append(groupParticipants, meta.ParticipantUserIDs(ct.OwnerUserID)...)
					}
				}
			}
		}
	}
	convIDs := make([]uint, 0, len(convIDSet))
	for cvID := range convIDSet {
		convIDs = append(convIDs, cvID)
	}
	if len(convIDs) > 0 {
		var convs []model.Conversation
		p.db.Select("id, assigned_user_id").Where("id IN ?", convIDs).Find(&convs)
		for i := range convs {
			targetPtrs = append(targetPtrs, convs[i].AssignedUserID)
		}
	}

	targets := mergeUniqueUserIDs(CollectTargetUsers(targetPtrs...), groupParticipants)
	p.hub.SendToUsers(targets, true, "message.ack", map[string]any{
		"channel_id":  channelID,
		"wa_msg_ids":  updatedWAIDs,
		"message_ids": msgIDs,
		"contact_ids": contactIDs,
		"ack_status":  status,
	})
}

func (p *Pipeline) RecordRiskAlert(alert model.RiskAlert) {
	if p == nil || p.db == nil {
		return
	}
	if err := p.db.Create(&alert).Error; err != nil {
		return
	}
	p.dispatchRiskAlertSideEffects(alert)
}

func (p *Pipeline) dispatchRiskAlertSideEffects(alert model.RiskAlert) {
	if p == nil {
		return
	}
	if p.hub != nil {
		p.hub.BroadcastAdmins("alert.new", alert)
	}
	if p.db == nil {
		return
	}

	var notifiers []model.AlertNotifier
	if err := p.db.Where("enabled = ?", true).Find(&notifiers).Error; err != nil || len(notifiers) == 0 {
		return
	}

	matched := make([]model.AlertNotifier, 0, len(notifiers))
	for _, n := range notifiers {
		if notify.SeverityMatches(n.MinSeverity, alert.Severity) {
			matched = append(matched, n)
		}
	}
	if len(matched) == 0 {
		return
	}

	env := notify.BuildAlertEnvelope(p.db, alert, false)
	go p.dispatchExternalNotifiers(matched, env)
}

func (p *Pipeline) dispatchExternalNotifiers(targets []model.AlertNotifier, env notify.AlertEnvelope) {
	for _, n := range targets {
		go func(target model.AlertNotifier) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()

			err := notify.SendOne(ctx, target, env)
			now := time.Now()
			updates := map[string]any{
				"last_sent_at": &now,
				"last_status":  "ok",
				"last_error":   "",
			}
			if err != nil {
				updates["last_status"] = "error"
				updates["last_error"] = truncateAlertErr(err.Error(), 240)
			}
			if p.db != nil {
				_ = p.db.Model(&model.AlertNotifier{}).Where("id = ?", target.ID).Updates(updates).Error
			}
			if p.hub != nil {
				p.hub.BroadcastAdmins("notifier.updated", map[string]any{"id": target.ID})
			}
		}(n)
	}
}

func truncateAlertErr(s string, maxRunes int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxRunes {
		return string(r)
	}
	return string(r[:maxRunes]) + "..."
}
