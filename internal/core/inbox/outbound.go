package inbox

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/sindinyellow/sealo/internal/core/ai"
	"github.com/sindinyellow/sealo/internal/core/masker"
	"github.com/sindinyellow/sealo/internal/core/shield"
	"github.com/sindinyellow/sealo/internal/model"
)

// TextTransport abstracts outbound WhatsApp channel delivery (whatsmeow QR queue or Official WABA Cloud API)
// so the inbox pipeline can dispatch real messages without importing internal/core/wa.
type TextTransport interface {
	SendChannelText(ctx context.Context, ch model.WAChannel, senderUserID uint, targetJID string, text string) (string, error)
}

// OutboundError carries structured HTTP status and machine-readable error code from unified outbound sending.
type OutboundError struct {
	HTTPStatus         int
	Code               string
	Message            string
	MatchedToken       string
	TransportAttempted bool
}

func (e *OutboundError) Error() string {
	return e.Message
}

// SendTextRequest represents a unified text send request from workbench, autonomous AI auto-reply, or internal Copilot.
type SendTextRequest struct {
	ContactID      uint
	ChannelID      uint
	ActorUser      *model.User // nil for autonomous AI auto-reply; non-nil for human workbench or Copilot instruction send
	Source         string      // "workbench" | "ai"
	Content        string
	QuotePreview   string
	OriginalNote   string
	AutoTranslate  bool
	TargetLang     string
	SkipAccessChk  bool
	CopilotDraftID *uint
}

// CheckWABA24hWindow enforces the 24h Meta Customer Service Window strictly on waba_api channels.
// Personal QR channels (both shared_main and bound_private) have ZERO 24h window restrictions.
func CheckWABA24hWindow(db *gorm.DB, contactID uint, ch model.WAChannel) (open bool, remSec int64, hasInbound bool) {
	if ch.ChannelType != model.ChannelTypeWABAAPI {
		return true, 0, true
	}

	var lastIn model.Message
	err := db.Select("sent_at").
		Where("contact_id = ? AND channel_id = ? AND direction = ?", contactID, ch.ID, "in").
		Order("sent_at desc, id desc").
		Limit(1).
		Find(&lastIn).Error
	if err != nil || lastIn.SentAt.IsZero() {
		return false, 0, false
	}

	rem := int64(24*time.Hour-time.Since(lastIn.SentAt)) / int64(time.Second)
	if rem <= 0 {
		return false, 0, true
	}
	return true, rem, true
}

// CanChannelReachContact reports whether a WhatsApp channel can message a customer under platform rules
// (expects unmasked raw contact & identities).
func CanChannelReachContact(
	contact model.Contact,
	idents []model.ContactIdentity,
	convMap map[uint]model.Conversation,
	msgCountByCh map[uint]int,
	ch model.WAChannel,
) (bool, string) {
	if contact.IsGroup {
		if ch.ChannelType == model.ChannelTypeWABAAPI {
			return false, "官方 Cloud API 通道不支持参与个人 WhatsApp 群聊，请切换至群内的扫码通道回复"
		}
		if conv, ok := convMap[ch.ID]; ok && conv.ID > 0 {
			return true, ""
		}
		if msgCountByCh[ch.ID] > 0 {
			return true, ""
		}
		return false, "该 WhatsApp 通道尚未加入此群聊（仅已入群同步过的扫码号可在群内发言）"
	}

	if strings.TrimSpace(contact.PrimaryPhone) != "" {
		return true, ""
	}
	for _, id := range idents {
		if (id.IDType == "pn_jid" || id.IDType == "lid_jid") && id.IDValue != "" {
			return true, ""
		}
	}
	return false, "该客户暂无有效 WhatsApp 号码或标识记录"
}

// ResolveRecipientJID resolves the recipient JID (group JID for groups; PN JID then LID JID for 1-on-1 contacts).
func ResolveRecipientJID(db *gorm.DB, contact model.Contact) string {
	var idents []model.ContactIdentity
	db.Where("contact_id = ?", contact.ID).Find(&idents)
	if contact.IsGroup {
		for _, id := range idents {
			if id.IDType == "wa_group" && id.IDValue != "" {
				return id.IDValue
			}
		}
		if strings.TrimSpace(contact.GroupJID) != "" {
			return strings.TrimSpace(contact.GroupJID)
		}
		return ""
	}
	for _, id := range idents {
		if id.IDType == "pn_jid" && id.IDValue != "" {
			return id.IDValue
		}
	}
	for _, id := range idents {
		if id.IDType == "lid_jid" && id.IDValue != "" {
			return id.IDValue
		}
	}
	digits := strings.TrimPrefix(strings.TrimSpace(contact.PrimaryPhone), "+")
	if digits != "" {
		return digits + "@s.whatsapp.net"
	}
	return ""
}

// SendOutboundText unifies permission enforcement, translation, Sealo Shield pre-send inspection,
// WhatsApp delivery, DB persistence, auto-pause on human intervention, and WebSocket broadcast.
func (p *Pipeline) SendOutboundText(ctx context.Context, req SendTextRequest) (*model.Message, *model.Contact, error) {
	if p == nil || p.db == nil {
		return nil, nil, &OutboundError{HTTPStatus: http.StatusInternalServerError, Message: "消息管道未初始化"}
	}

	var contact model.Contact
	if err := p.db.First(&contact, req.ContactID).Error; err != nil {
		return nil, nil, &OutboundError{HTTPStatus: http.StatusNotFound, Message: "客户不存在"}
	}

	excludedChIDs := p.excludedSimChannelIDs()
	if req.ActorUser != nil && !req.SkipAccessChk {
		canView, _, _ := CheckContactAccess(p.db, req.ActorUser, contact, excludedChIDs)
		if !canView {
			return nil, nil, &OutboundError{HTTPStatus: http.StatusForbidden, Message: "无权向未分配给您的客户发送消息"}
		}
	}

	var ch model.WAChannel
	if err := p.db.First(&ch, req.ChannelID).Error; err != nil {
		return nil, nil, &OutboundError{HTTPStatus: http.StatusNotFound, Message: "所选发送通道不存在"}
	}
	if model.IsSandboxSimChannel(ch) && !p.isSandboxSimEnabled() {
		return nil, nil, &OutboundError{
			HTTPStatus: http.StatusForbidden,
			Code:       "SANDBOX_SIM_DISABLED",
			Message:    "模拟通道未启用，请切换至真实 WhatsApp 通道发送",
		}
	}

	// Enforce "History Read-Only, No Cross-Private-Account Impersonation" rule
	if req.ActorUser != nil && ch.ShareMode == model.ShareModePrivate && ch.OwnerUserID != nil && *ch.OwnerUserID != req.ActorUser.ID && req.ActorUser.Role != model.RoleAdmin {
		return nil, nil, &OutboundError{
			HTTPStatus: http.StatusForbidden,
			Code:       "PRIVATE_CHANNEL_FORBIDDEN",
			Message:    "越权拦截：您只能只读查看前任跟进人的历史沟通记录，无权操作他人的专属绑定私号，请切换至【团队公共主号】或【您本人的绑定私号】发送。",
		}
	}

	// Enforce 24h Meta Customer Service Window exclusively for Official Cloud API 1-on-1 channels
	if !contact.IsGroup {
		if winOpen, _, _ := CheckWABA24hWindow(p.db, contact.ID, ch); !winOpen {
			return nil, nil, &OutboundError{
				HTTPStatus: http.StatusForbidden,
				Code:       "WABA_24H_WINDOW_CLOSED",
				Message:    "官方 WhatsApp Cloud API 通道已超出 24 小时免费会话窗口（或客户尚未首响），Meta 禁止直接下发自由消息。请切换至【手机扫码主号】或【员工个人私号】跟进。",
			}
		}
	}

	source := strings.TrimSpace(req.Source)
	if source != "ai" {
		source = "workbench"
	}

	finalText := strings.TrimSpace(req.Content)
	if finalText == "" {
		return nil, nil, &OutboundError{HTTPStatus: http.StatusBadRequest, Message: "消息内容不能为空"}
	}
	quotePreview := strings.TrimSpace(req.QuotePreview)
	if qRunes := []rune(quotePreview); len(qRunes) > 280 {
		quotePreview = string(qRunes[:280])
	}
	originalNote := strings.TrimSpace(req.OriginalNote)
	targetLang := strings.TrimSpace(req.TargetLang)
	isRawSend := targetLang == model.OutboundLangRaw
	if targetLang == "" {
		resolved := ai.ResolveContactOutboundLang(p.db, contact)
		if resolved == model.OutboundLangRaw {
			if req.AutoTranslate {
				targetLang = ai.InferTargetLanguage(contact.CountryCode)
			} else {
				isRawSend = true
				targetLang = model.OutboundLangRaw
			}
		} else {
			targetLang = resolved
		}
	}

	if !isRawSend && req.AutoTranslate && ai.ContainsCJK(finalText) {
		translated, _, err := ai.TranslateOutbound(ctx, p.db, finalText, targetLang)
		if err != nil {
			return nil, nil, &OutboundError{HTTPStatus: http.StatusBadGateway, Message: err.Error()}
		}
		originalNote = "中文原稿：" + finalText
		finalText = translated
	} else if !isRawSend && originalNote != "" && !strings.HasPrefix(originalNote, "中文原稿：") {
		originalNote = "中文原稿：" + originalNote
	} else if isRawSend {
		originalNote = ""
	}

	var conv model.Conversation
	_ = p.db.Where("contact_id = ? AND channel_id = ?", contact.ID, ch.ID).Limit(1).Find(&conv).Error

	var idents []model.ContactIdentity
	p.db.Where("contact_id = ?", contact.ID).Find(&idents)
	var msgCnt int64
	p.db.Model(&model.Message{}).
		Where("contact_id = ? AND channel_id = ? AND ack_status != ?", contact.ID, ch.ID, "blocked").
		Count(&msgCnt)
	convMap := map[uint]model.Conversation{}
	if conv.ID > 0 {
		convMap[ch.ID] = conv
	}
	if canReach, reason := CanChannelReachContact(contact, idents, convMap, map[uint]int{ch.ID: int(msgCnt)}, ch); !canReach {
		return nil, nil, &OutboundError{
			HTTPStatus: http.StatusBadRequest,
			Code:       "CHANNEL_UNREACHABLE",
			Message:    reason,
		}
	}

	if conv.ID == 0 {
		now := time.Now()
		var assignedUID *uint
		if req.ActorUser != nil {
			uid := req.ActorUser.ID
			assignedUID = &uid
		} else if contact.OwnerUserID != nil {
			uid := *contact.OwnerUserID
			assignedUID = &uid
		}
		conv = model.Conversation{
			ContactID:      contact.ID,
			ChannelID:      ch.ID,
			AssignedUserID: assignedUID,
			LastMsgAt:      &now,
			Status:         "open",
		}
		_ = p.db.Create(&conv).Error
	}

	var senderUID *uint
	actorName := ""
	if req.ActorUser != nil {
		uid := req.ActorUser.ID
		senderUID = &uid
		actorName = req.ActorUser.DisplayName
	}

	// Pre-send Sealo Shield Outbound Inspection (100% pre-send interception!)
	decision := shield.Inspect(p.db, finalText)
	if decision != nil && decision.Blocked {
		now := time.Now()
		blockedMsg := model.Message{
			ConversationID: conv.ID,
			ContactID:      contact.ID,
			ChannelID:      ch.ID,
			Direction:      "out",
			Source:         source,
			SenderUserID:   senderUID,
			MsgType:        "text",
			Content:        finalText,
			TranslatedText: originalNote,
			TargetLang:     targetLang,
			AckStatus:      "blocked",
			RiskFlag:       decision.Category,
			SentAt:         now,
		}
		_ = p.db.Create(&blockedMsg).Error

		var alertSummary string
		if req.ActorUser != nil {
			alertSummary = fmt.Sprintf("🛑 工作台事前拦截：坐席「%s」试图发送非白名单收款信息（%s），已当场阻断发出！", actorName, decision.MatchedToken)
			if contact.IsGroup {
				alertSummary = fmt.Sprintf("🛑 工作台群聊事前拦截（群：%s）：坐席「%s」试图发送非白名单收款信息（%s），已当场阻断发出！", contact.DisplayName, actorName, decision.MatchedToken)
			}
		} else {
			alertSummary = fmt.Sprintf("🛑 AI 自动回复事前拦截：AI 拟向客户「%s」发送非白名单收款信息（%s），已当场阻断发出！", contact.DisplayName, decision.MatchedToken)
		}

		p.RecordRiskAlert(model.RiskAlert{
			Severity:    "critical",
			EventType:   "rogue_payment_blocked",
			ChannelID:   &ch.ID,
			ActorUserID: senderUID,
			ContactID:   &contact.ID,
			MessageID:   &blockedMsg.ID,
			Summary:     alertSummary,
		})

		return nil, &contact, &OutboundError{
			HTTPStatus:   http.StatusForbidden,
			Code:         "SHIELD_BLOCKED",
			MatchedToken: decision.MatchedToken,
			Message:      fmt.Sprintf("Sealo Shield 风控拦截：%s（命中违规项：%s）", decision.Reason, decision.MatchedToken),
		}
	}

	targetJID := ResolveRecipientJID(p.db, contact)
	if targetJID == "" {
		return nil, nil, &OutboundError{HTTPStatus: http.StatusBadRequest, Message: "该客户尚无有效 WhatsApp JID 标识"}
	}

	var copilotDraftID *uint
	if req.CopilotDraftID != nil && *req.CopilotDraftID > 0 {
		idCopy := *req.CopilotDraftID
		copilotDraftID = &idCopy
		var existing model.Message
		if err := p.db.Select("id").
			Where("copilot_draft_id = ? AND direction = ? AND ack_status IN ?",
				idCopy, "out", []string{"sent", "delivered", "read"}).
			Limit(1).
			Find(&existing).Error; err == nil && existing.ID > 0 {
			return nil, nil, &OutboundError{
				HTTPStatus:         http.StatusConflict,
				Code:               "DRAFT_ALREADY_SENT",
				Message:            "该草稿已有成功发送记录，已阻止重复发送",
				TransportAttempted: false,
			}
		}
	}

	var transportSenderUID uint
	if req.ActorUser != nil {
		transportSenderUID = req.ActorUser.ID
	} else if contact.OwnerUserID != nil {
		transportSenderUID = *contact.OwnerUserID
	}

	var waMsgID string
	var sendErr error
	if p.transport != nil {
		waMsgID, sendErr = p.transport.SendChannelText(ctx, ch, transportSenderUID, targetJID, finalText)
	} else if ch.DeviceNote == "SIMULATED" {
		if source == "ai" {
			waMsgID = fmt.Sprintf("AI-AUTO-%d", time.Now().UnixNano())
		} else {
			waMsgID = fmt.Sprintf("SIM-OUT-%d", time.Now().UnixNano())
		}
	} else {
		return nil, nil, &OutboundError{
			HTTPStatus:         http.StatusBadGateway,
			Message:            "WhatsApp 通道发送传输层未就绪",
			TransportAttempted: false,
		}
	}
	if sendErr != nil {
		return nil, nil, &OutboundError{
			HTTPStatus:         http.StatusBadGateway,
			Message:            sendErr.Error(),
			TransportAttempted: true,
		}
	}

	now := time.Now()
	msg := model.Message{
		ConversationID: conv.ID,
		ContactID:      contact.ID,
		ChannelID:      ch.ID,
		WAMsgID:        waMsgID,
		Direction:      "out",
		Source:         source,
		SenderUserID:   senderUID,
		CopilotDraftID: copilotDraftID,
		MsgType:        "text",
		Content:        finalText,
		QuotePreview:   quotePreview,
		TranslatedText: originalNote,
		TargetLang:     targetLang,
		AckStatus:      "sent",
		SentAt:         now,
	}
	if err := p.db.Create(&msg).Error; err != nil {
		return nil, nil, &OutboundError{
			HTTPStatus:         http.StatusInternalServerError,
			Message:            "保存发出消息失败",
			TransportAttempted: true,
		}
	}

	preview := finalText
	if len([]rune(preview)) > 80 {
		preview = string([]rune(preview)[:80]) + "..."
	}
	_, _, _ = p.UpdateConversationSummary(conv.ID, now, preview, false, false)

	if req.ActorUser != nil && contact.OwnerUserID == nil {
		uid := req.ActorUser.ID
		contact.OwnerUserID = &uid
		_ = p.db.Model(&contact).Updates(map[string]any{
			"owner_user_id": req.ActorUser.ID,
			"updated_at":    now,
		}).Error
		_ = p.db.Model(&conv).Update("assigned_user_id", req.ActorUser.ID).Error
		p.recordSystemFollowUp(contact, &req.ActorUser.ID, req.ActorUser.DisplayName, conv.AssignedUserID,
			fmt.Sprintf("「%s」在回复消息时从公海自动认领了该客户", req.ActorUser.DisplayName))
		if p.hub != nil {
			p.hub.BroadcastAll("contact.pool", map[string]any{
				"contact_id":  contact.ID,
				"action":      "claim",
				"target_pool": "",
			})
		}
	} else {
		_ = p.db.Model(&contact).Update("updated_at", now).Error
	}

	// Human intervention auto-pause rule (Decision A4):
	// When an operator replies from workbench or via Copilot instruction, pause active AI takeover automatically.
	if req.ActorUser != nil {
		p.cancelAutoReplyTimersForContact(contact.ID)
		if contact.AITakeover && ai.LoadConfig(p.db).AutoPauseOnHuman {
			p.PauseAITakeoverOnHuman(contact.ID, &req.ActorUser.ID, req.ActorUser.DisplayName,
				fmt.Sprintf("「%s」人工回复客户，已自动暂停 AI 自动托管并切回人工接待", req.ActorUser.DisplayName))
			contact.AITakeover = false
		}
		ClearContactUnread(p.db, p.hub, contact, p.excludedSimChannelIDs())
	}

	adminEv, agentEv := BuildMessageNewPayloads(p.db, ch, contact, msg, preview, actorName)
	targets := p.collectContactTargets(contact, senderUID, conv.AssignedUserID)
	p.dispatchContactEvent(ch, &contact, targets, "message.new", adminEv, agentEv)

	if ch.DeviceNote == "SIMULATED" && waMsgID != "" {
		p.ScheduleSimulatedReceiptForContact(ch.ID, contact.ID, waMsgID)
	}

	return &msg, &contact, nil
}

// ScheduleSimulatedReceipt progresses a simulated outbound message through delivered -> read receipts
// and stops cleanly if Pipeline.Close() is called first.
func (p *Pipeline) ScheduleSimulatedReceipt(channelID uint, waMsgID string) {
	p.ScheduleSimulatedReceiptForContact(channelID, 0, waMsgID)
}

// ScheduleSimulatedReceiptForContact progresses a simulated outbound message scoped to contactID when known.
func (p *Pipeline) ScheduleSimulatedReceiptForContact(channelID, contactID uint, waMsgID string) {
	if p == nil || channelID == 0 || waMsgID == "" || !p.tryStartTask() {
		return
	}
	go func(cid, ctid uint, wid string) {
		defer p.wg.Done()
		scope := ChatScope{ContactID: ctid}
		select {
		case <-time.After(700 * time.Millisecond):
		case <-p.stopCh:
			return
		}
		p.HandleReceiptWithScope(cid, []string{wid}, "delivered", scope)
		select {
		case <-time.After(1100 * time.Millisecond):
		case <-p.stopCh:
			return
		}
		p.HandleReceiptWithScope(cid, []string{wid}, "read", scope)
	}(channelID, contactID, waMsgID)
}

// PauseAITakeoverOnHuman turns off ai_takeover when a human replies via workbench, mobile app, or Copilot,
// logs a system follow-up entry, and notifies connected clients via WebSocket.
func (p *Pipeline) PauseAITakeoverOnHuman(contactID uint, actorUID *uint, actorName string, note string) {
	if p == nil || p.db == nil || contactID == 0 {
		return
	}
	var contact model.Contact
	if err := p.db.First(&contact, contactID).Error; err != nil || !contact.AITakeover {
		return
	}
	now := time.Now()
	if err := p.db.Model(&model.Contact{}).Where("id = ?", contactID).Updates(map[string]any{
		"ai_takeover": false,
		"updated_at":  now,
	}).Error; err != nil {
		return
	}
	contact.AITakeover = false

	cleanAuthor := strings.TrimSpace(actorName)
	if cleanAuthor == "" && actorUID != nil && *actorUID != 0 {
		var u model.User
		if p.db.Select("display_name").First(&u, *actorUID).Error == nil {
			cleanAuthor = u.DisplayName
		}
	}
	if cleanAuthor == "" {
		cleanAuthor = "系统自动流转"
	}

	p.recordSystemFollowUp(contact, actorUID, cleanAuthor, nil, note)
	if p.hub != nil {
		p.hub.BroadcastAll("contact.updated", map[string]any{
			"contact_id":  contact.ID,
			"ai_takeover": false,
		})
	}
}

func (p *Pipeline) recordSystemFollowUp(contact model.Contact, authorUID *uint, authorName string, extraTarget *uint, content string) {
	clean := strings.TrimSpace(content)
	if p == nil || p.db == nil || contact.ID == 0 || clean == "" {
		return
	}
	fu := model.ContactFollowUp{
		ContactID:    contact.ID,
		AuthorUserID: authorUID,
		AuthorName:   strings.TrimSpace(authorName),
		EntryType:    "system",
		Content:      clean,
		CreatedAt:    time.Now(),
	}
	if err := p.db.Create(&fu).Error; err != nil {
		return
	}
	if p.hub != nil {
		targets := p.collectContactTargets(contact, authorUID, extraTarget)
		if len(targets) > 0 {
			maskedFu := fu
			maskEnabled := masker.IsMaskingEnabled(p.db, model.RoleAgent)
			maskedFu.Content = masker.MaskTextWithEnabled(maskEnabled, fu.Content)
			p.hub.SendRoleAware(targets, true, "contact.followup",
				map[string]any{
					"contact_id":    contact.ID,
					"contact_name":  contact.DisplayName,
					"owner_user_id": contact.OwnerUserID,
					"follow_up":     fu,
				},
				map[string]any{
					"contact_id":    contact.ID,
					"contact_name":  contact.DisplayName,
					"owner_user_id": contact.OwnerUserID,
					"follow_up":     maskedFu,
				},
			)
		}
	}
}
