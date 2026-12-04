package copilot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"

	"github.com/sindinyellow/sealo/internal/core/ai"
	"github.com/sindinyellow/sealo/internal/core/inbox"
	"github.com/sindinyellow/sealo/internal/core/ws"
	"github.com/sindinyellow/sealo/internal/model"
)

type inFlightDraft struct {
	draftID    uint
	userID     uint
	sessionKey string
}

// Service powers the internal Copilot (workbench drawer now, WeCom & MCP later)
// with RBAC-scoped CRM lookup tools and safe draft-confirm outbound execution.
type Service struct {
	db           *gorm.DB
	pipeline     *inbox.Pipeline
	hub          *ws.Hub
	sandboxCheck func() bool

	mu              sync.Mutex
	sessionLocks    map[string]*sync.Mutex
	inFlight        map[uint]inFlightDraft
	pendingEvidence map[uint]uint
}

func NewService(db *gorm.DB, pipeline *inbox.Pipeline, hub *ws.Hub, sandboxCheck func() bool) *Service {
	svc := &Service{
		db:              db,
		pipeline:        pipeline,
		hub:             hub,
		sandboxCheck:    sandboxCheck,
		sessionLocks:    make(map[string]*sync.Mutex),
		inFlight:        make(map[uint]inFlightDraft),
		pendingEvidence: make(map[uint]uint),
	}
	if db != nil {
		_ = svc.RecoverOrphanedSendingDrafts()
	}
	return svc
}

func (s *Service) lockForSession(userID uint, sessionKey string) *sync.Mutex {
	k := fmt.Sprintf("%d:%s", userID, sessionKey)
	s.mu.Lock()
	defer s.mu.Unlock()
	lk, ok := s.sessionLocks[k]
	if !ok {
		lk = &sync.Mutex{}
		s.sessionLocks[k] = lk
	}
	return lk
}

func (s *Service) markInFlight(draftID, userID uint, sessionKey string) {
	s.mu.Lock()
	s.inFlight[draftID] = inFlightDraft{draftID: draftID, userID: userID, sessionKey: sessionKey}
	s.mu.Unlock()
}

func (s *Service) clearInFlight(draftID uint) {
	s.mu.Lock()
	delete(s.inFlight, draftID)
	s.mu.Unlock()
}

func (s *Service) isInFlight(draftID uint) bool {
	s.mu.Lock()
	_, ok := s.inFlight[draftID]
	s.mu.Unlock()
	return ok
}

func (s *Service) hasInFlightForSession(userID uint, sessionKey string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, info := range s.inFlight {
		if info.userID == userID && info.sessionKey == sessionKey {
			return true
		}
	}
	return false
}

func (s *Service) recordEvidence(draftID, msgID uint) {
	if draftID == 0 || msgID == 0 {
		return
	}
	s.mu.Lock()
	s.pendingEvidence[draftID] = msgID
	s.mu.Unlock()
}

func (s *Service) getEvidence(draftID uint) (uint, bool) {
	s.mu.Lock()
	msgID, ok := s.pendingEvidence[draftID]
	s.mu.Unlock()
	return msgID, ok
}

func (s *Service) clearEvidence(draftID uint) {
	s.mu.Lock()
	delete(s.pendingEvidence, draftID)
	s.mu.Unlock()
}

func truncateDeliveryErr(msg string, maxRunes int) string {
	clean := strings.TrimSpace(msg)
	if maxRunes <= 0 {
		return clean
	}
	runes := []rune(clean)
	if len(runes) <= maxRunes {
		return clean
	}
	return string(runes[:maxRunes])
}

// DefaultWorkbenchSessionKey returns the persistent Copilot session key for a workbench seat.
func DefaultWorkbenchSessionKey(userID uint) string {
	return fmt.Sprintf("copilot:web:%d", userID)
}

// ChatInput represents a natural-language query or outbound command from an internal team member.
type ChatInput struct {
	SessionKey      string
	EntryChannel    string // "workbench" | "wecom"
	User            *model.User
	Message         string
	ActiveContactID *uint
}

// ChatOutput returns the persisted user & assistant turns along with any pending draft or executed send.
type ChatOutput struct {
	UserMessage      model.AICopilotMessage `json:"user_message"`
	AssistantMessage model.AICopilotMessage `json:"assistant_message"`
	PendingDraft     *model.AIPendingDraft  `json:"pending_draft,omitempty"`
	ExecutedSend     *model.Message         `json:"executed_send,omitempty"`
	ToolTraces       []ai.ToolTrace         `json:"tool_traces,omitempty"`
}

func (s *Service) isSandboxSimEnabled() bool {
	if s.sandboxCheck != nil {
		return s.sandboxCheck()
	}
	var st model.SystemSetting
	if err := s.db.Where("key = ?", model.SettingEnableSandboxSim).Limit(1).Find(&st).Error; err == nil && st.Key != "" {
		return strings.EqualFold(strings.TrimSpace(st.ValueJSON), "true")
	}
	return false
}

func (s *Service) excludedSimChannelIDs() map[uint]bool {
	if s.isSandboxSimEnabled() {
		return nil
	}
	var channels []model.WAChannel
	s.db.Select("id, name, jid, phone, device_note").Find(&channels)
	out := make(map[uint]bool)
	for _, ch := range channels {
		if model.IsSandboxSimChannel(ch) {
			out[ch.ID] = true
		}
	}
	return out
}

func (s *Service) hiddenSimContacts(excluded map[uint]bool) map[uint]bool {
	if len(excluded) == 0 {
		return map[uint]bool{}
	}
	simIDs := make([]uint, 0, len(excluded))
	for id, ok := range excluded {
		if ok {
			simIDs = append(simIDs, id)
		}
	}
	if len(simIDs) == 0 {
		return map[uint]bool{}
	}
	var simConvs []struct {
		ContactID uint
	}
	s.db.Model(&model.Conversation{}).Select("DISTINCT contact_id").Where("channel_id IN ?", simIDs).Find(&simConvs)
	var simFirst []uint
	s.db.Model(&model.Contact{}).Where("first_source_channel_id IN ?", simIDs).Pluck("id", &simFirst)

	candSet := make(map[uint]bool, len(simConvs)+len(simFirst))
	cands := make([]uint, 0, len(simConvs)+len(simFirst))
	for _, sc := range simConvs {
		if sc.ContactID > 0 && !candSet[sc.ContactID] {
			candSet[sc.ContactID] = true
			cands = append(cands, sc.ContactID)
		}
	}
	for _, cid := range simFirst {
		if cid > 0 && !candSet[cid] {
			candSet[cid] = true
			cands = append(cands, cid)
		}
	}
	if len(cands) == 0 {
		return map[uint]bool{}
	}

	var nonSimRows []struct {
		ContactID uint
	}
	s.db.Model(&model.Conversation{}).
		Select("DISTINCT contact_id").
		Where("contact_id IN ? AND channel_id NOT IN ?", cands, simIDs).
		Find(&nonSimRows)
	hasReal := make(map[uint]bool, len(nonSimRows))
	for _, r := range nonSimRows {
		hasReal[r.ContactID] = true
	}

	hidden := make(map[uint]bool)
	for _, cid := range cands {
		if !hasReal[cid] {
			hidden[cid] = true
		}
	}
	return hidden
}

// ListMessages loads recent Copilot messages for a session plus the latest valid pending draft (if any).
func (s *Service) ListMessages(user *model.User, sessionKey string, limit int) ([]model.AICopilotMessage, *model.AIPendingDraft, error) {
	if user == nil {
		return nil, nil, errors.New("未登录")
	}
	if strings.TrimSpace(sessionKey) == "" {
		sessionKey = DefaultWorkbenchSessionKey(user.ID)
	}
	if limit <= 0 {
		limit = 40
	} else if limit > 100 {
		limit = 100
	}

	sessLk := s.lockForSession(user.ID, sessionKey)
	sessLk.Lock()
	var reconcileTargets []model.AIPendingDraft
	if err := s.db.Where("session_key = ? AND user_id = ? AND status IN ?",
		sessionKey, user.ID, []string{model.DraftStatusSending, model.DraftStatusDeliveryUnknown}).
		Find(&reconcileTargets).Error; err == nil {
		for i := range reconcileTargets {
			_, _ = s.reconcileDraftLocked(&reconcileTargets[i])
		}
	}
	sessLk.Unlock()

	var msgs []model.AICopilotMessage
	if err := s.db.Where("session_key = ? AND user_id = ?", sessionKey, user.ID).
		Order("id desc").
		Limit(limit).
		Find(&msgs).Error; err != nil {
		return nil, nil, err
	}
	for i, j := 0, len(msgs)-1; i < j; i, j = i+1, j-1 {
		msgs[i], msgs[j] = msgs[j], msgs[i]
	}

	draftIDs := make([]uint, 0)
	for _, m := range msgs {
		if m.DraftID != nil && *m.DraftID > 0 {
			draftIDs = append(draftIDs, *m.DraftID)
		}
	}
	draftMap := make(map[uint]model.AIPendingDraft)
	if len(draftIDs) > 0 {
		var drafts []model.AIPendingDraft
		s.db.Where("id IN ? AND user_id = ?", draftIDs, user.ID).Find(&drafts)
		for _, d := range drafts {
			draftMap[d.ID] = d
		}
		for i := range msgs {
			if msgs[i].DraftID != nil {
				if d, ok := draftMap[*msgs[i].DraftID]; ok {
					dc := d
					msgs[i].Draft = &dc
				}
			}
		}
	}

	activeDraft := s.findActivePendingDraft(user.ID, sessionKey)
	return msgs, activeDraft, nil
}

// ErrDraftConflict indicates a concurrent state transition or non-pending draft status conflict.
var ErrDraftConflict = errors.New("draft status conflict")

type draftConflictError struct {
	msg string
}

func (e *draftConflictError) Error() string { return e.msg }
func (e *draftConflictError) Unwrap() error { return ErrDraftConflict }

func draftConflictMessage(status string) string {
	switch status {
	case model.DraftStatusSending:
		return "该草稿正在发送中，请勿重复点击或并发操作"
	case model.DraftStatusSent:
		return "该草稿已发出，不可重复发送或取消"
	case model.DraftStatusCancelled:
		return "该草稿已取消，不可再发送"
	case model.DraftStatusFailed:
		return "该草稿上次发送未确认成功，为防止重复发送已锁定，请核对聊天记录后重新拟稿"
	case model.DraftStatusDeliveryUnknown:
		return "该草稿上次发送状态未确认，为防止重复发送已锁定，请核对聊天记录或点击核对状态后再决定是否重新拟稿"
	case model.DraftStatusExpired:
		return "该草稿已失效或超过有效期，请重新生成"
	default:
		return fmt.Sprintf("该草稿当前状态为「%s」，不可执行此操作", status)
	}
}

// RecoverOrphanedSendingDrafts reconciles any drafts left in 'sending' across restarts against persisted outbound messages.
func (s *Service) RecoverOrphanedSendingDrafts() error {
	if s == nil || s.db == nil {
		return nil
	}
	var orphans []model.AIPendingDraft
	if err := s.db.Where("status = ?", model.DraftStatusSending).Find(&orphans).Error; err != nil {
		return err
	}
	for i := range orphans {
		sessLk := s.lockForSession(orphans[i].UserID, orphans[i].SessionKey)
		sessLk.Lock()
		_, _ = s.reconcileDraftLocked(&orphans[i])
		sessLk.Unlock()
	}
	return nil
}

// ReconcileDraft reconciles an orphaned sending or delivery_unknown draft owned by user against persisted outbound messages.
func (s *Service) ReconcileDraft(user *model.User, draftID uint) (*model.AIPendingDraft, bool, error) {
	if user == nil {
		return nil, false, errors.New("未登录")
	}
	var draft model.AIPendingDraft
	if err := s.db.First(&draft, draftID).Error; err != nil {
		return nil, false, errors.New("待确认草稿不存在")
	}
	if draft.UserID != user.ID {
		return nil, false, errors.New("无权操作他人的代发草稿")
	}

	sessLk := s.lockForSession(user.ID, draft.SessionKey)
	sessLk.Lock()
	defer sessLk.Unlock()

	if s.isInFlight(draftID) {
		return &draft, false, &draftConflictError{msg: draftConflictMessage(model.DraftStatusSending)}
	}
	changed, err := s.reconcileDraftLocked(&draft)
	return &draft, changed, err
}

func isConfirmedSentAck(ack string) bool {
	switch strings.ToLower(strings.TrimSpace(ack)) {
	case "sent", "delivered", "read":
		return true
	default:
		return false
	}
}

func (s *Service) findEvidencedSentMessageID(draft model.AIPendingDraft) uint {
	if draft.SentMessageID != nil && *draft.SentMessageID > 0 {
		var existing model.Message
		if err := s.db.Select("id, direction, ack_status, copilot_draft_id").
			First(&existing, *draft.SentMessageID).Error; err == nil &&
			existing.ID > 0 &&
			existing.Direction == "out" &&
			isConfirmedSentAck(existing.AckStatus) &&
			(existing.CopilotDraftID == nil || *existing.CopilotDraftID == draft.ID) {
			return existing.ID
		}
		return 0
	}
	if evID, ok := s.getEvidence(draft.ID); ok && evID > 0 {
		var evMsg model.Message
		if err := s.db.Select("id, direction, ack_status, copilot_draft_id").
			First(&evMsg, evID).Error; err == nil &&
			evMsg.ID > 0 &&
			evMsg.Direction == "out" &&
			isConfirmedSentAck(evMsg.AckStatus) &&
			(evMsg.CopilotDraftID == nil || *evMsg.CopilotDraftID == draft.ID) {
			return evMsg.ID
		}
	}

	var matched model.Message
	if err := s.db.Select("id").
		Where(
			"copilot_draft_id = ? AND direction = ? AND ack_status IN ?",
			draft.ID, "out", []string{"sent", "delivered", "read"},
		).
		Order("id asc").
		Limit(1).
		Find(&matched).Error; err == nil && matched.ID > 0 {
		return matched.ID
	}
	return 0
}

func (s *Service) reconcileDraftLocked(draft *model.AIPendingDraft) (bool, error) {
	if draft == nil || draft.ID == 0 {
		return false, nil
	}
	if s.isInFlight(draft.ID) {
		return false, nil
	}
	var fresh model.AIPendingDraft
	if err := s.db.First(&fresh, draft.ID).Error; err != nil {
		return false, err
	}
	*draft = fresh
	if fresh.Status != model.DraftStatusSending && fresh.Status != model.DraftStatusDeliveryUnknown {
		return false, nil
	}

	if msgID := s.findEvidencedSentMessageID(fresh); msgID > 0 {
		doneAt := time.Now()
		res := s.db.Model(&model.AIPendingDraft{}).
			Where("id = ? AND status IN ?", fresh.ID, []string{model.DraftStatusSending, model.DraftStatusDeliveryUnknown}).
			Updates(map[string]any{
				"status":          model.DraftStatusSent,
				"sent_message_id": msgID,
				"delivery_error":  "",
				"updated_at":      doneAt,
			})
		if res.Error != nil {
			if fresh.Status == model.DraftStatusSending {
				_ = s.db.Model(&model.AIPendingDraft{}).
					Where("id = ? AND status = ?", fresh.ID, model.DraftStatusSending).
					Updates(map[string]any{
						"status":          model.DraftStatusDeliveryUnknown,
						"sent_message_id": msgID,
						"delivery_error":  truncateDeliveryErr("消息已通过通道发出，但保存已发状态失败，请核对聊天记录且切勿重复发送: "+res.Error.Error(), 240),
						"updated_at":      doneAt,
					}).Error
				_ = s.db.First(draft, fresh.ID).Error
			}
			return false, res.Error
		}
		s.clearEvidence(fresh.ID)
		if err := s.db.First(draft, fresh.ID).Error; err != nil {
			draft.Status = model.DraftStatusSent
			draft.SentMessageID = &msgID
			draft.DeliveryError = ""
			draft.UpdatedAt = doneAt
		}
		return res.RowsAffected > 0, nil
	}

	if fresh.Status == model.DraftStatusSending {
		now := time.Now()
		reason := "上次发送中断或结果未确认，为防止重复发送已锁定，请核对聊天记录后再决定是否重新拟稿"
		res := s.db.Model(&model.AIPendingDraft{}).
			Where("id = ? AND status = ?", fresh.ID, model.DraftStatusSending).
			Updates(map[string]any{
				"status":         model.DraftStatusDeliveryUnknown,
				"delivery_error": reason,
				"updated_at":     now,
			})
		if res.Error != nil {
			return false, res.Error
		}
		if err := s.db.First(draft, fresh.ID).Error; err != nil {
			draft.Status = model.DraftStatusDeliveryUnknown
			draft.DeliveryError = reason
			draft.UpdatedAt = now
		}
		return res.RowsAffected > 0, nil
	}
	return false, nil
}

// ClearSession deletes conversation turns in the session and cancels any pending draft.
func (s *Service) ClearSession(user *model.User, sessionKey string) error {
	if user == nil {
		return errors.New("未登录")
	}
	if strings.TrimSpace(sessionKey) == "" {
		sessionKey = DefaultWorkbenchSessionKey(user.ID)
	}
	sessLk := s.lockForSession(user.ID, sessionKey)
	sessLk.Lock()
	defer sessLk.Unlock()

	if s.hasInFlightForSession(user.ID, sessionKey) {
		return &draftConflictError{msg: "当前有草稿正在发送中，请等待发送完成后再清空会话"}
	}

	var sendingDrafts []model.AIPendingDraft
	if err := s.db.Where("session_key = ? AND user_id = ? AND status = ?",
		sessionKey, user.ID, model.DraftStatusSending).Find(&sendingDrafts).Error; err != nil {
		return err
	}
	for i := range sendingDrafts {
		if _, err := s.reconcileDraftLocked(&sendingDrafts[i]); err != nil {
			return err
		}
	}

	return s.db.Transaction(func(tx *gorm.DB) error {
		var sendingCnt int64
		if err := tx.Model(&model.AIPendingDraft{}).
			Where("session_key = ? AND user_id = ? AND status = ?", sessionKey, user.ID, model.DraftStatusSending).
			Count(&sendingCnt).Error; err != nil {
			return err
		}
		if sendingCnt > 0 {
			return &draftConflictError{msg: "当前有草稿正在发送中，请等待发送完成后再清空会话"}
		}
		if err := tx.Model(&model.AIPendingDraft{}).
			Where("session_key = ? AND user_id = ? AND status = ?", sessionKey, user.ID, model.DraftStatusPending).
			Updates(map[string]any{
				"status":     model.DraftStatusCancelled,
				"updated_at": time.Now(),
			}).Error; err != nil {
			return err
		}
		return tx.Where("session_key = ? AND user_id = ?", sessionKey, user.ID).
			Delete(&model.AICopilotMessage{}).Error
	})
}

func (s *Service) findActivePendingDraft(userID uint, sessionKey string) *model.AIPendingDraft {
	var draft model.AIPendingDraft
	if err := s.db.Where("session_key = ? AND user_id = ? AND status = ? AND expires_at > ?",
		sessionKey, userID, model.DraftStatusPending, time.Now()).
		Order("id desc").
		Limit(1).
		Find(&draft).Error; err == nil && draft.ID != 0 {
		return &draft
	}
	return nil
}

// ConfirmDraft executes outbound delivery for a pending bilingual draft owned by user.
// It atomically claims pending -> sending before touching the external transport and never auto-resends on uncertain or post-send persistence errors.
func (s *Service) ConfirmDraft(ctx context.Context, user *model.User, draftID uint) (*model.AIPendingDraft, *model.Message, *model.AICopilotMessage, error) {
	if user == nil {
		return nil, nil, nil, errors.New("未登录")
	}
	var draft model.AIPendingDraft
	if err := s.db.First(&draft, draftID).Error; err != nil {
		return nil, nil, nil, errors.New("待确认草稿不存在")
	}
	if draft.UserID != user.ID {
		return nil, nil, nil, errors.New("无权操作他人的代发草稿")
	}

	sessLk := s.lockForSession(user.ID, draft.SessionKey)
	sessLk.Lock()
	var latest model.AIPendingDraft
	if err := s.db.First(&latest, draftID).Error; err != nil {
		sessLk.Unlock()
		return nil, nil, nil, errors.New("待确认草稿不存在")
	}
	if latest.Status == model.DraftStatusSending && !s.isInFlight(draftID) {
		_, _ = s.reconcileDraftLocked(&latest)
	}

	now := time.Now()
	claimRes := s.db.Model(&model.AIPendingDraft{}).
		Where("id = ? AND user_id = ? AND status = ? AND expires_at > ?", draftID, user.ID, model.DraftStatusPending, now).
		Updates(map[string]any{
			"status":             model.DraftStatusSending,
			"sending_started_at": &now,
			"delivery_error":     "",
			"updated_at":         now,
		})
	if claimRes.Error != nil {
		sessLk.Unlock()
		return nil, nil, nil, claimRes.Error
	}
	if claimRes.RowsAffected == 0 {
		_ = s.db.First(&latest, draftID).Error
		if latest.Status == model.DraftStatusPending && !now.Before(latest.ExpiresAt) {
			_ = s.db.Model(&model.AIPendingDraft{}).
				Where("id = ? AND status = ?", draftID, model.DraftStatusPending).
				Updates(map[string]any{
					"status":     model.DraftStatusExpired,
					"updated_at": now,
				}).Error
			sessLk.Unlock()
			return nil, nil, nil, errors.New("该草稿已超过 30 分钟有效期，请重新生成")
		}
		sessLk.Unlock()
		return nil, nil, nil, &draftConflictError{msg: draftConflictMessage(latest.Status)}
	}
	draft = latest
	draft.Status = model.DraftStatusSending
	draft.SendingStartedAt = &now
	s.markInFlight(draftID, user.ID, draft.SessionKey)
	sessLk.Unlock()

	origNote := ""
	if draft.TargetLang != model.OutboundLangRaw && strings.TrimSpace(draft.ChineseDraft) != "" {
		origNote = "中文原稿：" + strings.TrimSpace(draft.ChineseDraft)
	}
	draftIDCopy := draft.ID
	sentMsg, _, sendErr := s.pipeline.SendOutboundText(ctx, inbox.SendTextRequest{
		ContactID:      draft.ContactID,
		ChannelID:      draft.ChannelID,
		ActorUser:      user,
		Source:         "ai",
		Content:        draft.FinalText,
		OriginalNote:   origNote,
		TargetLang:     draft.TargetLang,
		AutoTranslate:  false,
		CopilotDraftID: &draftIDCopy,
	})

	sessLk.Lock()
	defer func() {
		s.clearInFlight(draftID)
		sessLk.Unlock()
	}()

	if sendErr != nil {
		var outErr *inbox.OutboundError
		definiteNotSent := errors.As(sendErr, &outErr) && !outErr.TransportAttempted && outErr.Code != "DRAFT_ALREADY_SENT"
		errText := truncateDeliveryErr(sendErr.Error(), 240)
		doneAt := time.Now()

		if definiteNotSent {
			nextStatus := model.DraftStatusPending
			if !doneAt.Before(draft.ExpiresAt) {
				nextStatus = model.DraftStatusExpired
			}
			_ = s.db.Model(&model.AIPendingDraft{}).
				Where("id = ? AND status = ?", draftID, model.DraftStatusSending).
				Updates(map[string]any{
					"status":         nextStatus,
					"delivery_error": errText,
					"updated_at":     doneAt,
				}).Error
		} else {
			// Never revert sending -> pending when transport was attempted or delivery is uncertain.
			_ = s.db.Model(&model.AIPendingDraft{}).
				Where("id = ? AND status = ?", draftID, model.DraftStatusSending).
				Updates(map[string]any{
					"status":         model.DraftStatusDeliveryUnknown,
					"delivery_error": errText,
					"updated_at":     doneAt,
				}).Error
		}
		return nil, nil, nil, sendErr
	}

	s.recordEvidence(draftID, sentMsg.ID)
	doneAt := time.Now()
	saveRes := s.db.Model(&model.AIPendingDraft{}).
		Where("id = ? AND status = ?", draftID, model.DraftStatusSending).
		Updates(map[string]any{
			"status":          model.DraftStatusSent,
			"sent_message_id": sentMsg.ID,
			"delivery_error":  "",
			"updated_at":      doneAt,
		})
	if saveRes.Error != nil || saveRes.RowsAffected == 0 {
		persistDetail := "草稿状态更新未生效"
		if saveRes.Error != nil {
			persistDetail = saveRes.Error.Error()
		}
		_ = s.db.Model(&model.AIPendingDraft{}).
			Where("id = ? AND status = ?", draftID, model.DraftStatusSending).
			Updates(map[string]any{
				"status":          model.DraftStatusDeliveryUnknown,
				"sent_message_id": sentMsg.ID,
				"delivery_error":  truncateDeliveryErr(fmt.Sprintf("消息已发出（#%d），但保存草稿已发状态失败: %s", sentMsg.ID, persistDetail), 240),
				"updated_at":      doneAt,
			}).Error
		return nil, sentMsg, nil, fmt.Errorf("消息已通过通道发出（消息ID #%d），但保存草稿已发状态失败，请核对聊天记录且切勿重复发送: %s", sentMsg.ID, persistDetail)
	}
	s.clearEvidence(draftID)

	draft.Status = model.DraftStatusSent
	draft.SentMessageID = &sentMsg.ID
	draft.DeliveryError = ""
	draft.UpdatedAt = doneAt

	assistantMsg := model.AICopilotMessage{
		SessionKey: draft.SessionKey,
		UserID:     user.ID,
		Role:       "assistant",
		Content:    fmt.Sprintf("✅ 已确认发送！消息已通过「%s」发给「%s」。\n\n发送内容：\n%s", draft.ChannelName, draft.ContactName, draft.FinalText),
		DraftID:    &draft.ID,
		Draft:      &draft,
		CreatedAt:  doneAt,
	}
	_ = s.db.Create(&assistantMsg).Error

	ai.RecordRunLog(s.db, model.AIRunLog{
		SessionKey:    draft.SessionKey,
		Profile:       model.AIProfileInternalCopilot,
		EntryChannel:  model.AIEntryWorkbench,
		ActorUserID:   &user.ID,
		ContactID:     &draft.ContactID,
		ModelName:     "draft-confirm",
		InputSummary:  fmt.Sprintf("确认草稿 #%d", draft.ID),
		OutputSummary: fmt.Sprintf("已发送给 %s: %s", draft.ContactName, draft.FinalText),
		Status:        "ok",
	})

	return &draft, sentMsg, &assistantMsg, nil
}

// CancelDraft atomically cancels a pending draft owned by user and logs an assistant confirmation turn.
func (s *Service) CancelDraft(user *model.User, draftID uint) (*model.AIPendingDraft, *model.AICopilotMessage, error) {
	if user == nil {
		return nil, nil, errors.New("未登录")
	}
	var draft model.AIPendingDraft
	if err := s.db.First(&draft, draftID).Error; err != nil {
		return nil, nil, errors.New("待确认草稿不存在")
	}
	if draft.UserID != user.ID {
		return nil, nil, errors.New("无权操作他人的代发草稿")
	}

	sessLk := s.lockForSession(user.ID, draft.SessionKey)
	sessLk.Lock()
	defer sessLk.Unlock()

	if s.isInFlight(draftID) {
		return &draft, nil, &draftConflictError{msg: draftConflictMessage(model.DraftStatusSending)}
	}
	if draft.Status == model.DraftStatusSending {
		_, _ = s.reconcileDraftLocked(&draft)
	}

	now := time.Now()
	res := s.db.Model(&model.AIPendingDraft{}).
		Where("id = ? AND user_id = ? AND status = ?", draftID, user.ID, model.DraftStatusPending).
		Updates(map[string]any{
			"status":     model.DraftStatusCancelled,
			"updated_at": now,
		})
	if res.Error != nil {
		return nil, nil, res.Error
	}
	if res.RowsAffected == 0 {
		var latest model.AIPendingDraft
		if err := s.db.First(&latest, draftID).Error; err != nil {
			return nil, nil, errors.New("待确认草稿不存在")
		}
		if latest.Status == model.DraftStatusCancelled {
			return &latest, nil, nil
		}
		return &latest, nil, &draftConflictError{msg: draftConflictMessage(latest.Status)}
	}

	draft.Status = model.DraftStatusCancelled
	draft.UpdatedAt = now

	assistantMsg := model.AICopilotMessage{
		SessionKey: draft.SessionKey,
		UserID:     user.ID,
		Role:       "assistant",
		Content:    fmt.Sprintf("已取消向「%s」发送该条草稿消息。", draft.ContactName),
		DraftID:    &draft.ID,
		Draft:      &draft,
		CreatedAt:  now,
	}
	_ = s.db.Create(&assistantMsg).Error
	return &draft, &assistantMsg, nil
}

// Chat processes an internal operator's natural-language question or outbound reply instruction.
func (s *Service) Chat(ctx context.Context, in ChatInput) (*ChatOutput, error) {
	if in.User == nil {
		return nil, errors.New("未登录")
	}
	cleanMsg := strings.TrimSpace(in.Message)
	if cleanMsg == "" {
		return nil, errors.New("请输入问题或指令")
	}
	sessionKey := strings.TrimSpace(in.SessionKey)
	if sessionKey == "" {
		sessionKey = DefaultWorkbenchSessionKey(in.User.ID)
	}
	entryCh := strings.TrimSpace(in.EntryChannel)
	if entryCh == "" {
		entryCh = model.AIEntryWorkbench
	}

	// Check draft shortcut commands BEFORE calling LLM (works identically in workbench & WeCom text chats)
	if activeDraft := s.findActivePendingDraft(in.User.ID, sessionKey); activeDraft != nil {
		norm := normalizeShortcutCommand(cleanMsg)
		if isConfirmShortcut(norm) {
			userTurn := model.AICopilotMessage{
				SessionKey: sessionKey,
				UserID:     in.User.ID,
				Role:       "user",
				Content:    cleanMsg,
				CreatedAt:  time.Now(),
			}
			_ = s.db.Create(&userTurn).Error

			_, sentMsg, assistantTurn, err := s.ConfirmDraft(ctx, in.User, activeDraft.ID)
			if err != nil {
				errTurn := model.AICopilotMessage{
					SessionKey: sessionKey,
					UserID:     in.User.ID,
					Role:       "assistant",
					Content:    fmt.Sprintf("❌ 发送草稿失败：%s", err.Error()),
					CreatedAt:  time.Now(),
				}
				_ = s.db.Create(&errTurn).Error
				return &ChatOutput{UserMessage: userTurn, AssistantMessage: errTurn}, nil
			}
			return &ChatOutput{
				UserMessage:      userTurn,
				AssistantMessage: *assistantTurn,
				ExecutedSend:     sentMsg,
			}, nil
		}
		if isCancelShortcut(norm) {
			userTurn := model.AICopilotMessage{
				SessionKey: sessionKey,
				UserID:     in.User.ID,
				Role:       "user",
				Content:    cleanMsg,
				CreatedAt:  time.Now(),
			}
			_ = s.db.Create(&userTurn).Error

			_, assistantTurn, err := s.CancelDraft(in.User, activeDraft.ID)
			if err != nil {
				errTurn := model.AICopilotMessage{
					SessionKey: sessionKey,
					UserID:     in.User.ID,
					Role:       "assistant",
					Content:    fmt.Sprintf("❌ 取消草稿失败：%s", err.Error()),
					CreatedAt:  time.Now(),
				}
				_ = s.db.Create(&errTurn).Error
				return &ChatOutput{UserMessage: userTurn, AssistantMessage: errTurn}, nil
			}
			if assistantTurn == nil {
				assistantTurn = &model.AICopilotMessage{
					SessionKey: sessionKey,
					UserID:     in.User.ID,
					Role:       "assistant",
					Content:    "已取消待发送草稿。",
					CreatedAt:  time.Now(),
				}
				_ = s.db.Create(assistantTurn).Error
			}
			return &ChatOutput{
				UserMessage:      userTurn,
				AssistantMessage: *assistantTurn,
			}, nil
		}
	}

	// Load prior turns before saving current user turn
	var prior []model.AICopilotMessage
	s.db.Where("session_key = ? AND user_id = ?", sessionKey, in.User.ID).
		Order("id desc").
		Limit(10).
		Find(&prior)
	for i, j := 0, len(prior)-1; i < j; i, j = i+1, j-1 {
		prior[i], prior[j] = prior[j], prior[i]
	}

	userTurn := model.AICopilotMessage{
		SessionKey: sessionKey,
		UserID:     in.User.ID,
		Role:       "user",
		Content:    cleanMsg,
		CreatedAt:  time.Now(),
	}
	_ = s.db.Create(&userTurn).Error

	var pendingDraft *model.AIPendingDraft
	var executedSend *model.Message
	rt := &toolRuntime{
		svc:          s,
		user:         in.User,
		sessionKey:   sessionKey,
		entryChannel: entryCh,
		pendingDraft: &pendingDraft,
		executedSend: &executedSend,
	}
	tools := buildCopilotTools(rt)

	cfg := ai.LoadConfig(s.db)
	var replyContent string
	var traces []ai.ToolTrace

	if strings.TrimSpace(cfg.APIKey) == "" {
		replyContent, traces = s.runDemoCopilotFallback(ctx, rt, cleanMsg, in.ActiveContactID)
	} else {
		sysPrompt := s.buildCopilotSystemPrompt(in.User, in.ActiveContactID)
		history := make([]ai.ChatMessage, 0, len(prior))
		for _, m := range prior {
			role := m.Role
			if role != "user" && role != "assistant" {
				continue
			}
			history = append(history, ai.ChatMessage{Role: role, Content: m.Content})
		}

		res, err := ai.RunAgentLoop(ctx, s.db, cfg, ai.RunRequest{
			SessionKey:   sessionKey,
			Profile:      model.AIProfileInternalCopilot,
			EntryChannel: entryCh,
			ActorUserID:  &in.User.ID,
			ContactID:    in.ActiveContactID,
			SystemPrompt: sysPrompt,
			History:      history,
			UserInput:    cleanMsg,
			Tools:        tools,
			MaxSteps:     5,
			Temperature:  0.2,
		})
		if err != nil {
			replyContent = fmt.Sprintf("抱歉，AI 助理调用失败：%s", err.Error())
		} else {
			replyContent = strings.TrimSpace(res.Content)
			traces = res.ToolTraces
		}
	}

	if replyContent == "" {
		if pendingDraft != nil {
			replyContent = fmt.Sprintf("已为您拟好发给「%s」的 %s 草稿（通道：%s）：\n\n外语正文：\n%s\n\n中文原意：%s\n\n请点击下方「确认立即发送」，或直接回复“确认”发出。",
				pendingDraft.ContactName, pendingDraft.TargetLang, pendingDraft.ChannelName, pendingDraft.FinalText, pendingDraft.ChineseDraft)
		} else if executedSend != nil {
			replyContent = fmt.Sprintf("已为您发送消息：%s", executedSend.Content)
		} else {
			replyContent = "已完成查询，暂未生成进一步文本说明。"
		}
	}

	var draftIDPtr *uint
	if pendingDraft != nil {
		idCopy := pendingDraft.ID
		draftIDPtr = &idCopy
	}
	tracesJSON := ""
	if len(traces) > 0 {
		if b, err := json.Marshal(traces); err == nil {
			tracesJSON = string(b)
		}
	}

	assistantTurn := model.AICopilotMessage{
		SessionKey:    sessionKey,
		UserID:        in.User.ID,
		Role:          "assistant",
		Content:       replyContent,
		ToolCallsJSON: tracesJSON,
		DraftID:       draftIDPtr,
		Draft:         pendingDraft,
		CreatedAt:     time.Now(),
	}
	_ = s.db.Create(&assistantTurn).Error

	return &ChatOutput{
		UserMessage:      userTurn,
		AssistantMessage: assistantTurn,
		PendingDraft:     pendingDraft,
		ExecutedSend:     executedSend,
		ToolTraces:       traces,
	}, nil
}

func (s *Service) buildCopilotSystemPrompt(user *model.User, activeContactID *uint) string {
	roleLabel := "一线业务坐席（仅可查看本人名下、协作群聊与公海客户，所有联系方式按脱敏策略展示）"
	if user.Role == model.RoleAdmin {
		roleLabel = "超级管理员（具备全公司数据与风控审计视野）"
	}

	activeHint := "当前未在工作台指定打开特定客户。"
	if activeContactID != nil && *activeContactID > 0 {
		var ct model.Contact
		if s.db.First(&ct, *activeContactID).Error == nil {
			if ok, _, _ := inbox.CheckContactAccess(s.db, user, ct, s.excludedSimChannelIDs()); ok {
				activeHint = fmt.Sprintf("操作员在工作台当前正在查看的客户：contact_id=%d，姓名「%s」（国家：%s，阶段：%s，AI托管：%v）。若提问中出现“他/她/当前客户/这个客户”，请优先指代此客户。",
					ct.ID, ct.DisplayName, ct.CountryCode, ct.Stage, ct.AITakeover)
			}
		}
	}

	return fmt.Sprintf(`你是 Sealo 外贸 AI 业务助理（internal_copilot），服务于团队内部员工「%s」（当前权限角色：%s）。
%s

核心能力与行为准则：
1. 找数据必须先调用工具（search_contacts / get_contact_timeline / get_workspace_summary / list_risk_alerts），严禁编造客户姓名、手机号、数量或聊天记录。
2. 当员工询问产品参数、MOQ 起订量、报价口径、交期物流、售后质保等企业规范，或需要基于企业标准口径拟写客户回复时，优先调用 search_knowledge 检索企业知识库核实标准答案，严禁凭空编造价格与承诺。
3. 当员工要你向客户回复或发消息时，必须调用 prepare_or_send_reply：
   - 默认必须设置 send_immediately=false，先生成双语待确认草稿并展示“客户名称、发送通道、目标语种、外语正文、中文原意”，提示员工回复“确认”或点击按钮发送。
   - 若发现客户最近一条来信使用的是外语（如英语、葡语、西语等），即使客户号码归属地显示中国或默认设为原文直发，也应在调用 prepare_or_send_reply 时主动传入对应的外语 target_lang（如 "English"、"Portuguese"），确保生成地道外语草稿。
   - 仅当员工在最新指令中明确说出“直接发”、“立即发送”、“不用确认直接发”时，才允许传 send_immediately=true。
   - 若客户匹配到多个候选人，先列出候选列表让员工指明，不要瞎猜。
   - 若被 Sealo Shield 风控拦截，如实向员工说明拦截原因。
4. 回答保持精炼直白、中文输出、重点数据条目清晰（直接给出关键参数、价格阶梯与核心口径，避免冗长铺垫），适合网页侧边栏快速扫读；普通查资料问答结束时直接收尾，不要在末尾反问“需要我整理成回复草稿吗？”。`, user.DisplayName, roleLabel, activeHint)
}

var (
	replyCmdColonRegex = regexp.MustCompile(`^(?:请|帮我)?(?:回复|发消息给|告诉|跟|对)\s*([^:：]+?)\s*[:：]\s*(.+)$`)
	replyCmdSpaceRegex = regexp.MustCompile(`^(?:请|帮我)?(?:回复|发消息给|告诉|跟|对)\s*([^\s,，]+)\s+(.+)$`)
)

func (s *Service) runDemoCopilotFallback(ctx context.Context, rt *toolRuntime, msg string, activeContactID *uint) (string, []ai.ToolTrace) {
	started := time.Now()
	traces := make([]ai.ToolTrace, 0, 2)
	lower := strings.ToLower(msg)

	runTool := func(name string, fn func(context.Context, json.RawMessage) (string, error), argObj any) string {
		tStart := time.Now()
		b, _ := json.Marshal(argObj)
		out, err := fn(ctx, b)
		errStr := ""
		if err != nil {
			errStr = err.Error()
		}
		traces = append(traces, ai.ToolTrace{
			Tool:          name,
			Args:          string(b),
			ResultSummary: out,
			Error:         errStr,
			DurationMs:    time.Since(tStart).Milliseconds(),
		})
		return out
	}

	var reply string

	switch {
	case strings.Contains(msg, "概览") || strings.Contains(msg, "统计") || strings.Contains(msg, "看板") || strings.Contains(msg, "汇总") || strings.Contains(lower, "summary"):
		raw := runTool("get_workspace_summary", rt.handleGetWorkspaceSummary, map[string]any{})
		var res map[string]any
		_ = json.Unmarshal([]byte(raw), &res)
		reply = fmt.Sprintf("📊 **工作台业务概览**\n- 可见客户总数：%.0f（今日新增 %.0f）\n- AI 托管中客户：%.0f\n- 未分配公海：%.0f\n- 未读消息数：%.0f",
			asFloat(res["total_contacts"]), asFloat(res["today_new_contacts"]),
			asFloat(res["ai_takeover_contacts"]), asFloat(res["unassigned_pool_count"]), asFloat(res["unread_messages"]))
		if rt.user.Role == model.RoleAdmin {
			reply += fmt.Sprintf("\n- 未处理风控告警：%.0f | 在线通道：%.0f/%.0f",
				asFloat(res["open_risk_alerts"]), asFloat(res["online_channels"]), asFloat(res["total_channels"]))
		}

	case strings.Contains(msg, "告警") || strings.Contains(msg, "风控") || strings.Contains(msg, "拦截") || strings.Contains(lower, "alert"):
		raw := runTool("list_risk_alerts", rt.handleListRiskAlerts, map[string]any{"limit": 5})
		var res struct {
			Error  string `json:"error"`
			Alerts []struct {
				Severity   string `json:"severity"`
				Summary    string `json:"summary"`
				IsResolved bool   `json:"is_resolved"`
				CreatedAt  string `json:"created_at"`
			} `json:"alerts"`
		}
		_ = json.Unmarshal([]byte(raw), &res)
		if res.Error != "" {
			reply = res.Error
		} else if len(res.Alerts) == 0 {
			reply = "🛡️ 近期暂无风控告警记录。"
		} else {
			var b strings.Builder
			b.WriteString(fmt.Sprintf("🛡️ **最近 %d 条风控告警**：\n", len(res.Alerts)))
			for _, a := range res.Alerts {
				state := "未处理"
				if a.IsResolved {
					state = "已处理"
				}
				b.WriteString(fmt.Sprintf("- [%s · %s] %s (%s)\n", a.Severity, state, a.Summary, a.CreatedAt))
			}
			reply = b.String()
		}

	case (strings.Contains(msg, "总结") || strings.Contains(msg, "聊天") || strings.Contains(msg, "记录")) && activeContactID != nil && *activeContactID > 0:
		raw := runTool("get_contact_timeline", rt.handleGetContactTimeline, map[string]any{"contact_id": *activeContactID, "message_limit": 10})
		var res struct {
			Error   string `json:"error"`
			Contact struct {
				DisplayName string `json:"display_name"`
				CountryCode string `json:"country_code"`
				Stage       string `json:"stage"`
			} `json:"contact"`
			Messages []struct {
				Direction string `json:"direction"`
				Content   string `json:"content"`
				SentAt    string `json:"sent_at"`
			} `json:"messages"`
		}
		_ = json.Unmarshal([]byte(raw), &res)
		if res.Error != "" {
			reply = res.Error
		} else {
			var b strings.Builder
			b.WriteString(fmt.Sprintf("💬 **客户「%s」(%s · %s) 最近沟通摘要**：\n", res.Contact.DisplayName, res.Contact.CountryCode, res.Contact.Stage))
			for _, m := range res.Messages {
				who := "客户"
				if m.Direction == "out" {
					who = "我方"
				}
				b.WriteString(fmt.Sprintf("- [%s] %s：%s\n", m.SentAt, who, m.Content))
			}
			reply = b.String()
		}

	case strings.HasPrefix(msg, "回复") || strings.HasPrefix(msg, "帮我回") || strings.HasPrefix(msg, "发消息给") || strings.HasPrefix(msg, "告诉"):
		sendNow := strings.Contains(msg, "直接发") || strings.Contains(msg, "立即发") || strings.Contains(msg, "不用确认")
		cleanedCmd := msg
		for _, kw := range []string{"不用确认直接发", "直接发", "立即发送", "立即发", "不用确认"} {
			cleanedCmd = strings.ReplaceAll(cleanedCmd, kw, "")
		}
		cleanedCmd = strings.TrimSpace(cleanedCmd)
		args := map[string]any{"send_immediately": sendNow}
		matches := replyCmdColonRegex.FindStringSubmatch(cleanedCmd)
		if len(matches) != 3 {
			matches = replyCmdSpaceRegex.FindStringSubmatch(cleanedCmd)
		}
		if len(matches) == 3 {
			target := strings.TrimSpace(matches[1])
			body := strings.TrimSpace(matches[2])
			if (target == "他" || target == "她" || target == "当前客户" || target == "这个客户") && activeContactID != nil && *activeContactID > 0 {
				args["contact_id"] = *activeContactID
			} else {
				args["customer_name"] = target
			}
			args["chinese_message"] = body
		} else if activeContactID != nil && *activeContactID > 0 {
			args["contact_id"] = *activeContactID
			args["chinese_message"] = cleanedCmd
		}
		raw := runTool("prepare_or_send_reply", rt.handlePrepareOrSendReply, args)
		var res map[string]any
		_ = json.Unmarshal([]byte(raw), &res)
		switch res["status"] {
		case "sent":
			reply = fmt.Sprintf("✅ 已直接发送给「%s」（通道：%s）：\n%s", res["contact_name"], res["channel_name"], res["final_text"])
		case "draft_pending":
			reply = fmt.Sprintf("✍️ 已为您生成发往「%s」的 %s 草稿（通道：%s）：\n\n外语正文：\n%s\n\n中文原意：%s\n\n请确认无误后点击「确认立即发送」或回复“确认”。",
				res["contact_name"], res["target_lang"], res["channel_name"], res["final_text"], res["chinese_draft"])
		default:
			if errMsg, _ := res["error"].(string); errMsg != "" {
				reply = errMsg
			} else {
				reply = raw
			}
		}

	case strings.Contains(msg, "知识库") || strings.Contains(msg, "查产品") || strings.Contains(msg, "查政策") || strings.Contains(msg, "查规则"):
		kbQuery := msg
		for _, prefix := range []string{"检索知识库", "搜索知识库", "查知识库", "知识库", "查产品", "查政策", "查规则"} {
			kbQuery = strings.ReplaceAll(kbQuery, prefix, "")
		}
		kbQuery = strings.TrimSpace(strings.Trim(kbQuery, ":： "))
		if kbQuery == "" {
			kbQuery = msg
		}
		raw := runTool("search_knowledge", rt.handleSearchKnowledge, map[string]any{"query": kbQuery, "limit": 5})
		var res struct {
			Error               string `json:"error"`
			RetrievalMode       string `json:"retrieval_mode"`
			LegacyKnowledgeNote string `json:"legacy_knowledge_note"`
			Items               []struct {
				ItemID      uint    `json:"item_id"`
				Category    string  `json:"category"`
				Title       string  `json:"title"`
				FullContent string  `json:"full_content"`
				Score       float64 `json:"score"`
			} `json:"items"`
		}
		_ = json.Unmarshal([]byte(raw), &res)
		if res.Error != "" {
			reply = res.Error
		} else if len(res.Items) == 0 {
			if res.LegacyKnowledgeNote != "" {
				reply = fmt.Sprintf("📚 **企业基础说明**：\n%s", res.LegacyKnowledgeNote)
			} else {
				reply = fmt.Sprintf("📚 暂未在企业知识库中检索到与「%s」相关的条目，请管理员在「AI 智能客服」中心补充知识内容。", kbQuery)
			}
		} else {
			var b strings.Builder
			b.WriteString(fmt.Sprintf("📚 **企业知识库检索结果（%s · 命中 %d 条）**：\n", res.RetrievalMode, len(res.Items)))
			for _, it := range res.Items {
				b.WriteString(fmt.Sprintf("- **#%d [%s] %s**（匹配度 %.0f%%）\n  %s\n", it.ItemID, it.Category, it.Title, it.Score*100, it.FullContent))
			}
			reply = b.String()
		}

	default:
		kw := ""
		for _, prefix := range []string{"查找客户", "查客户", "找客户", "搜索客户", "查找", "搜索", "查", "找"} {
			if strings.HasPrefix(msg, prefix) {
				kw = strings.TrimSpace(strings.TrimPrefix(msg, prefix))
				break
			}
		}
		if kw != "" || strings.Contains(msg, "客户") {
			raw := runTool("search_contacts", rt.handleSearchContacts, map[string]any{"query": kw, "limit": 6})
			var res struct {
				Contacts []struct {
					ID           uint   `json:"id"`
					DisplayName  string `json:"display_name"`
					PrimaryPhone string `json:"primary_phone"`
					CountryCode  string `json:"country_code"`
					Stage        string `json:"stage"`
					AITakeover   bool   `json:"ai_takeover"`
				} `json:"contacts"`
			}
			_ = json.Unmarshal([]byte(raw), &res)
			if len(res.Contacts) == 0 {
				reply = "未在您的可见权限范围内找到匹配客户。"
			} else {
				var b strings.Builder
				b.WriteString(fmt.Sprintf("🔍 找到 %d 位可见客户：\n", len(res.Contacts)))
				for _, ct := range res.Contacts {
					aiLabel := ""
					if ct.AITakeover {
						aiLabel = " · AI托管中"
					}
					b.WriteString(fmt.Sprintf("- #%d **%s** (%s · %s · 阶段:%s%s)\n", ct.ID, ct.DisplayName, ct.PrimaryPhone, ct.CountryCode, ct.Stage, aiLabel))
				}
				reply = b.String()
			}
		} else {
			reply = "我是 Sealo AI 业务助理（当前处于免 Key 演示模式；在「安全与系统设置」配置 OpenAI / DeepSeek API Key 后可解锁全能自然语言理解）。\n\n您现在可以直接尝试：\n- `今日数据概览`\n- `查找客户 Carlos`\n- `知识库 X200`\n- `总结当前客户聊天记录`\n- `回复 Carlos：我们支持 500 件起订，交期 15 天`"
		}
	}

	status := "demo_fallback"
	if rt.pendingDraft != nil && *rt.pendingDraft != nil {
		status = "draft_pending"
	}
	ai.RecordRunLog(s.db, model.AIRunLog{
		SessionKey:    rt.sessionKey,
		Profile:       model.AIProfileInternalCopilot,
		EntryChannel:  rt.entryChannel,
		ActorUserID:   &rt.user.ID,
		ContactID:     activeContactID,
		ModelName:     "builtin-demo",
		InputSummary:  msg,
		ToolCallsJSON: mustMarshalTraces(traces),
		OutputSummary: reply,
		Status:        status,
		DurationMs:    time.Since(started).Milliseconds(),
	})

	return reply, traces
}

func mustMarshalTraces(traces []ai.ToolTrace) string {
	if len(traces) == 0 {
		return ""
	}
	b, err := json.Marshal(traces)
	if err != nil {
		return ""
	}
	return string(b)
}

func asFloat(v any) float64 {
	if f, ok := v.(float64); ok {
		return f
	}
	return 0
}

func normalizeShortcutCommand(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.Trim(s, "。.!！?？~～,， ")
	return s
}

func isConfirmShortcut(norm string) bool {
	switch norm {
	case "确认", "确认发送", "发送", "1", "发", "立即发送", "ok", "yes", "confirm":
		return true
	default:
		return false
	}
}

func isCancelShortcut(norm string) bool {
	switch norm {
	case "取消", "取消发送", "取消草稿", "不发了", "算了", "0", "cancel":
		return true
	default:
		return false
	}
}
