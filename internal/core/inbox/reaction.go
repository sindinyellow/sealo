package inbox

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode"

	"github.com/sindinyellow/sealo/internal/core/masker"
	"github.com/sindinyellow/sealo/internal/model"
)

// ReactionTransport abstracts outbound WhatsApp message reaction delivery
// independently from TextTransport so existing text transport mocks remain compatible.
type ReactionTransport interface {
	SendChannelReaction(ctx context.Context, ch model.WAChannel, targetChatJID string, targetSenderJID string, targetMsgFromMe bool, targetWAMsgID string, emoji string) (string, error)
}

// SendReactionRequest represents an outbound message reaction toggle from the workbench.
type SendReactionRequest struct {
	ContactID uint
	MessageID uint
	ActorUser *model.User
	Emoji     string
}

// InboundReactionInput represents a normalized inbound or mobile-echo reaction event.
type InboundReactionInput struct {
	ChannelID     uint
	TargetWAMsgID string
	ActorKey      string
	ActorName     string
	FromMe        bool
	Emoji         string
	Timestamp     time.Time
}

// MaskMessageReactions clones and masks non-internal participant identities in reactions when masking is enabled.
func MaskMessageReactions(maskEnabled bool, items []model.MessageReaction) []model.MessageReaction {
	if len(items) == 0 {
		return nil
	}
	out := make([]model.MessageReaction, len(items))
	copy(out, items)
	if !maskEnabled {
		return out
	}
	for i := range out {
		if out[i].FromMe {
			continue
		}
		if out[i].ActorName != "" {
			out[i].ActorName = masker.MaskParticipantNameWithEnabled(true, out[i].ActorName)
		}
		if strings.HasPrefix(out[i].ActorKey, "peer:") {
			rawPeer := strings.TrimPrefix(out[i].ActorKey, "peer:")
			out[i].ActorKey = "peer:" + masker.MaskIdentityValueWithEnabled(true, "", rawPeer)
		}
	}
	return out
}

func validateReactionEmoji(raw string) (string, error) {
	emoji := strings.TrimSpace(raw)
	if emoji == "" {
		return "", nil
	}
	if len([]rune(emoji)) > 16 {
		return "", &OutboundError{HTTPStatus: http.StatusBadRequest, Message: "回应表情格式过长"}
	}
	for _, r := range emoji {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return "", &OutboundError{HTTPStatus: http.StatusBadRequest, Message: "回应表情不能包含空白或控制字符"}
		}
	}
	return emoji, nil
}

func serializeReactionsJSON(items []model.MessageReaction) string {
	if len(items) == 0 {
		return "[]"
	}
	b, err := json.Marshal(items)
	if err != nil {
		return "[]"
	}
	return string(b)
}

func (p *Pipeline) resolveGroupReactionChannel(
	user *model.User,
	contact model.Contact,
	idents []model.ContactIdentity,
	excludedChIDs map[uint]bool,
) (model.WAChannel, bool) {
	var channels []model.WAChannel
	p.db.Where("channel_type != ?", model.ChannelTypeWABAAPI).Order("id asc").Find(&channels)
	if len(channels) == 0 {
		return model.WAChannel{}, false
	}

	var contactConvs []model.Conversation
	p.db.Where("contact_id = ?", contact.ID).Find(&contactConvs)
	convMap := make(map[uint]model.Conversation, len(contactConvs))
	for _, cv := range contactConvs {
		convMap[cv.ChannelID] = cv
	}

	var msgRows []struct {
		ChannelID uint
		Cnt       int
	}
	p.db.Model(&model.Message{}).
		Select("channel_id, COUNT(*) AS cnt").
		Where("contact_id = ? AND ack_status != ?", contact.ID, "blocked").
		Group("channel_id").
		Find(&msgRows)
	msgCountByCh := make(map[uint]int, len(msgRows))
	for _, row := range msgRows {
		msgCountByCh[row.ChannelID] = row.Cnt
	}

	var best model.WAChannel
	bestScore := -1
	for _, candidate := range channels {
		if excludedChIDs[candidate.ID] {
			continue
		}
		if model.IsSandboxSimChannel(candidate) && !p.isSandboxSimEnabled() {
			continue
		}
		isOwnPrivate := candidate.ShareMode == model.ShareModePrivate &&
			candidate.OwnerUserID != nil && user != nil && *candidate.OwnerUserID == user.ID
		isSharedMain := candidate.ShareMode == model.ShareModeMain
		if !isOwnPrivate && !isSharedMain && (user == nil || user.Role != model.RoleAdmin) {
			continue
		}
		ok, _ := CanChannelReachContact(contact, idents, convMap, msgCountByCh, candidate)
		if !ok {
			continue
		}
		score := 0
		if candidate.Status == model.ChannelStatusOnline {
			score += 10
		}
		if isOwnPrivate {
			score += 4
		} else if isSharedMain {
			score += 2
		}
		if score > bestScore {
			best = candidate
			bestScore = score
		}
	}
	return best, bestScore >= 0
}

// SendOutboundReaction sends or removes a message reaction on WhatsApp, persists it on the message,
// and broadcasts the updated reactions slice via WebSocket.
func (p *Pipeline) SendOutboundReaction(ctx context.Context, req SendReactionRequest) (*model.Message, []model.MessageReaction, error) {
	if p == nil || p.db == nil {
		return nil, nil, &OutboundError{HTTPStatus: http.StatusInternalServerError, Message: "消息管道未初始化"}
	}

	emoji, valErr := validateReactionEmoji(req.Emoji)
	if valErr != nil {
		return nil, nil, valErr
	}

	var contact model.Contact
	if err := p.db.First(&contact, req.ContactID).Error; err != nil {
		return nil, nil, &OutboundError{HTTPStatus: http.StatusNotFound, Message: "客户不存在"}
	}

	excludedChIDs := p.excludedSimChannelIDs()
	if req.ActorUser != nil {
		canView, _, _ := CheckContactAccess(p.db, req.ActorUser, contact, excludedChIDs)
		if !canView {
			return nil, nil, &OutboundError{HTTPStatus: http.StatusForbidden, Message: "无权对未分配给您的客户消息回应表情"}
		}
	}

	var msg model.Message
	if err := p.db.Where("id = ? AND contact_id = ?", req.MessageID, contact.ID).Limit(1).Find(&msg).Error; err != nil || msg.ID == 0 {
		return nil, nil, &OutboundError{HTTPStatus: http.StatusNotFound, Message: "目标消息不存在"}
	}
	if msg.IsRevoked {
		return nil, nil, &OutboundError{HTTPStatus: http.StatusBadRequest, Message: "已撤回的消息不支持表情回应"}
	}
	if msg.AckStatus == "blocked" {
		return nil, nil, &OutboundError{HTTPStatus: http.StatusBadRequest, Message: "风控拦截的消息不支持表情回应"}
	}
	if strings.TrimSpace(msg.WAMsgID) == "" {
		return nil, nil, &OutboundError{HTTPStatus: http.StatusBadRequest, Message: "该消息缺少 WhatsApp 消息 ID，暂不支持同步回应"}
	}

	var ch model.WAChannel
	if err := p.db.First(&ch, msg.ChannelID).Error; err != nil {
		return nil, nil, &OutboundError{HTTPStatus: http.StatusNotFound, Message: "消息所属发送通道不存在"}
	}

	var idents []model.ContactIdentity
	p.db.Where("contact_id = ?", contact.ID).Find(&idents)

	if req.ActorUser != nil && ch.ShareMode == model.ShareModePrivate && ch.OwnerUserID != nil && *ch.OwnerUserID != req.ActorUser.ID && req.ActorUser.Role != model.RoleAdmin {
		if contact.IsGroup {
			if fallbackCh, ok := p.resolveGroupReactionChannel(req.ActorUser, contact, idents, excludedChIDs); ok {
				ch = fallbackCh
			} else {
				return nil, nil, &OutboundError{
					HTTPStatus: http.StatusForbidden,
					Code:       "PRIVATE_CHANNEL_FORBIDDEN",
					Message:    "越权拦截：您无权操作他人的专属绑定私号，且当前群聊内暂无您可用的公共主号或本人私号。",
				}
			}
		} else {
			return nil, nil, &OutboundError{
				HTTPStatus: http.StatusForbidden,
				Code:       "PRIVATE_CHANNEL_FORBIDDEN",
				Message:    "越权拦截：您无权操作他人的专属绑定私号发送表情回应。",
			}
		}
	}

	if model.IsSandboxSimChannel(ch) && !p.isSandboxSimEnabled() {
		return nil, nil, &OutboundError{
			HTTPStatus: http.StatusForbidden,
			Code:       "SANDBOX_SIM_DISABLED",
			Message:    "模拟通道未启用，无法发送表情回应",
		}
	}

	if !contact.IsGroup {
		if winOpen, _, _ := CheckWABA24hWindow(p.db, contact.ID, ch); !winOpen {
			return nil, nil, &OutboundError{
				HTTPStatus: http.StatusForbidden,
				Code:       "WABA_24H_WINDOW_CLOSED",
				Message:    "官方 WhatsApp Cloud API 通道已超出 24 小时免费会话窗口，Meta 禁止下发表情回应。",
			}
		}
	}

	var conv model.Conversation
	_ = p.db.Where("contact_id = ? AND channel_id = ?", contact.ID, ch.ID).Limit(1).Find(&conv).Error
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

	targetChatJID := ResolveRecipientJID(p.db, contact)
	if targetChatJID == "" {
		return nil, nil, &OutboundError{HTTPStatus: http.StatusBadRequest, Message: "该客户尚无有效 WhatsApp JID 标识"}
	}

	targetMsgFromMe := msg.Direction == "out" && msg.ChannelID == ch.ID
	if rt, ok := p.transport.(ReactionTransport); ok && rt != nil {
		if _, err := rt.SendChannelReaction(ctx, ch, targetChatJID, msg.SenderJID, targetMsgFromMe, msg.WAMsgID, emoji); err != nil {
			return nil, nil, &OutboundError{HTTPStatus: http.StatusBadGateway, Message: err.Error()}
		}
	} else if ch.DeviceNote != model.DeviceNoteSandboxLab {
		return nil, nil, &OutboundError{HTTPStatus: http.StatusServiceUnavailable, Message: errors.New("WhatsApp 通道反应传输层未就绪").Error()}
	}

	var actorUID *uint
	actorName := "工作台坐席"
	if req.ActorUser != nil {
		uid := req.ActorUser.ID
		actorUID = &uid
		if strings.TrimSpace(req.ActorUser.DisplayName) != "" {
			actorName = strings.TrimSpace(req.ActorUser.DisplayName)
		} else if strings.TrimSpace(req.ActorUser.Username) != "" {
			actorName = strings.TrimSpace(req.ActorUser.Username)
		}
	}

	updated := model.UpsertMessageReaction(msg.Reactions, model.MessageReaction{
		ActorKey:  "self",
		ActorName: actorName,
		FromMe:    true,
		UserID:    actorUID,
		Emoji:     emoji,
		UpdatedAt: time.Now().Unix(),
	})
	rawJSON := serializeReactionsJSON(updated)
	if err := p.db.Model(&model.Message{}).Where("id = ?", msg.ID).Update("reactions_json", rawJSON).Error; err != nil {
		return nil, nil, &OutboundError{HTTPStatus: http.StatusInternalServerError, Message: "保存表情回应失败"}
	}
	msg.Reactions = updated
	msg.ReactionsJSON = rawJSON

	p.broadcastMessageReactions(ch, &contact, conv.AssignedUserID, msg, actorUID)

	viewerMask := false
	if req.ActorUser != nil {
		viewerMask = masker.IsMaskingEnabled(p.db, req.ActorUser.Role)
	}
	return &msg, MaskMessageReactions(viewerMask, updated), nil
}

// HandleInboundReaction updates the target message's reactions from an inbound WhatsApp reaction or phone echo
// without creating a duplicate message row, and pushes a realtime message.reaction event.
func (p *Pipeline) HandleInboundReaction(in InboundReactionInput) (*model.Message, error) {
	if p == nil || p.db == nil {
		return nil, errors.New("pipeline not initialized")
	}
	targetID := strings.TrimSpace(in.TargetWAMsgID)
	if targetID == "" {
		return nil, errors.New("missing target wa_msg_id")
	}

	var msg model.Message
	if err := p.db.Where("channel_id = ? AND wa_msg_id = ?", in.ChannelID, targetID).Limit(1).Find(&msg).Error; err != nil || msg.ID == 0 {
		if err2 := p.db.Joins("JOIN contacts c ON c.id = messages.contact_id").
			Where("c.is_group = ? AND messages.wa_msg_id = ?", true, targetID).
			Order("messages.id desc").
			Limit(1).
			Find(&msg).Error; err2 != nil || msg.ID == 0 {
			return nil, nil
		}
	}

	ts := in.Timestamp.Unix()
	if in.Timestamp.IsZero() {
		ts = time.Now().Unix()
	}

	actorKey := strings.TrimSpace(in.ActorKey)
	if actorKey == "" {
		if in.FromMe {
			actorKey = "self"
		} else {
			actorKey = "customer"
		}
	}

	updated := model.UpsertMessageReaction(msg.Reactions, model.MessageReaction{
		ActorKey:  actorKey,
		ActorName: strings.TrimSpace(in.ActorName),
		FromMe:    in.FromMe,
		Emoji:     strings.TrimSpace(in.Emoji),
		UpdatedAt: ts,
	})
	rawJSON := serializeReactionsJSON(updated)
	if err := p.db.Model(&model.Message{}).Where("id = ?", msg.ID).Update("reactions_json", rawJSON).Error; err != nil {
		return nil, err
	}
	msg.Reactions = updated
	msg.ReactionsJSON = rawJSON

	var contact model.Contact
	_ = p.db.First(&contact, msg.ContactID).Error
	var conv model.Conversation
	_ = p.db.Select("id, assigned_user_id").First(&conv, msg.ConversationID).Error
	var ch model.WAChannel
	chID := msg.ChannelID
	if chID == 0 {
		chID = in.ChannelID
	}
	_ = p.db.Select("id, share_mode").First(&ch, chID).Error

	p.broadcastMessageReactions(ch, &contact, conv.AssignedUserID, msg, nil)
	return &msg, nil
}

func (p *Pipeline) broadcastMessageReactions(ch model.WAChannel, contact *model.Contact, assignedUID *uint, msg model.Message, extraActorUID *uint) {
	if p == nil || p.hub == nil || contact == nil || contact.ID == 0 {
		return
	}
	adminReactions := MaskMessageReactions(false, msg.Reactions)
	if adminReactions == nil {
		adminReactions = []model.MessageReaction{}
	}
	adminPayload := map[string]any{
		"message_id": msg.ID,
		"contact_id": msg.ContactID,
		"channel_id": msg.ChannelID,
		"reactions":  adminReactions,
	}

	var agentPayload any
	if !msg.IsRevoked && msg.AckStatus != "blocked" {
		maskEnabled := masker.IsMaskingEnabled(p.db, model.RoleAgent)
		agentReactions := MaskMessageReactions(maskEnabled, msg.Reactions)
		if agentReactions == nil {
			agentReactions = []model.MessageReaction{}
		}
		agentPayload = map[string]any{
			"message_id": msg.ID,
			"contact_id": msg.ContactID,
			"channel_id": msg.ChannelID,
			"reactions":  agentReactions,
		}
	}

	targets := p.collectContactTargets(*contact, assignedUID, msg.SenderUserID, extraActorUID)
	p.dispatchContactEvent(ch, contact, targets, "message.reaction", adminPayload, agentPayload)
}
