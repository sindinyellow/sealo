package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/sindinyellow/sealo/internal/core/ai"
	"github.com/sindinyellow/sealo/internal/core/auth"
	"github.com/sindinyellow/sealo/internal/core/inbox"
	"github.com/sindinyellow/sealo/internal/core/knowledge"
	"github.com/sindinyellow/sealo/internal/core/masker"
	"github.com/sindinyellow/sealo/internal/model"
)

type translateReq struct {
	Text       string `json:"text" binding:"required"`
	TargetLang string `json:"target_lang"`
	ContactID  *uint  `json:"contact_id"`
}

func (s *Server) handleAITranslate(c *gin.Context) {
	var req translateReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请输入待翻译文本"})
		return
	}

	targetLang := strings.TrimSpace(req.TargetLang)
	if targetLang == "" && req.ContactID != nil {
		var ct model.Contact
		if s.db.First(&ct, *req.ContactID).Error == nil {
			targetLang = ai.InferTargetLanguage(ct.CountryCode)
		}
	}
	if targetLang == "" {
		targetLang = "English"
	}

	translated, isDemo, err := ai.TranslateOutbound(c.Request.Context(), s.db, req.Text, targetLang)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"translated_text":  translated,
		"target_lang":      targetLang,
		"is_demo_fallback": isDemo,
	})
}

func (s *Server) handleGetAIConfig(c *gin.Context) {
	cfg := ai.LoadConfig(s.db)
	c.JSON(http.StatusOK, gin.H{
		"ai_config":                       cfg,
		"default_auto_reply_system_prompt": ai.DefaultAutoReplySystemPrompt(),
	})
}

func (s *Server) handleUpdateAIConfig(c *gin.Context) {
	cfg := ai.LoadConfig(s.db)
	if err := c.ShouldBindJSON(&cfg); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "AI 配置格式错误"})
		return
	}
	if cfg.DebounceSeconds < 0 {
		cfg.DebounceSeconds = 0
	} else if cfg.DebounceSeconds > 30 {
		cfg.DebounceSeconds = 30
	}
	if cfg.MaxReplyBubbles <= 0 {
		cfg.MaxReplyBubbles = 3
	} else if cfg.MaxReplyBubbles > 4 {
		cfg.MaxReplyBubbles = 4
	}
	if cfg.InterBubbleDelayMs < 0 {
		cfg.InterBubbleDelayMs = 0
	} else if cfg.InterBubbleDelayMs > 8000 {
		cfg.InterBubbleDelayMs = 8000
	}
	raw, _ := json.Marshal(cfg)
	if err := s.saveSetting(s.db, model.SettingAIConfig, string(raw)); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "保存 AI 配置失败"})
		return
	}
	saved := ai.LoadConfig(s.db)
	knowledge.InvalidateCache(s.db)
	if embedCfg := saved.ToEmbedConfig(); embedCfg.IsActive() && s.kbIndexer != nil {
		_, _, _ = s.kbIndexer.TriggerReindex(embedCfg, false)
	}
	c.JSON(http.StatusOK, gin.H{
		"ai_config":                        saved,
		"default_auto_reply_system_prompt": ai.DefaultAutoReplySystemPrompt(),
		"message":                          "AI 翻译与智能托管配置已更新",
	})
}

type sendMessageReq struct {
	ChannelID     uint   `json:"channel_id" binding:"required"`
	Content       string `json:"content" binding:"required"`
	QuotePreview  string `json:"quote_preview"`
	OriginalNote  string `json:"original_note"`
	AutoTranslate bool   `json:"auto_translate"`
	TargetLang    string `json:"target_lang"`
}

func (s *Server) handleSendContactMessage(c *gin.Context) {
	contactID, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的客户 ID"})
		return
	}
	user := auth.CurrentUser(c)

	var req sendMessageReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请选择发送通道并填写消息内容"})
		return
	}

	msg, _, sendErr := s.pipeline.SendOutboundText(c.Request.Context(), inbox.SendTextRequest{
		ContactID:     uint(contactID),
		ChannelID:     req.ChannelID,
		ActorUser:     user,
		Source:        "workbench",
		Content:       req.Content,
		QuotePreview:  req.QuotePreview,
		OriginalNote:  req.OriginalNote,
		AutoTranslate: req.AutoTranslate,
		TargetLang:    req.TargetLang,
	})
	if sendErr != nil {
		var outErr *inbox.OutboundError
		if errors.As(sendErr, &outErr) {
			resp := gin.H{"error": outErr.Message}
			if outErr.Code != "" {
				resp["code"] = outErr.Code
			}
			if outErr.MatchedToken != "" {
				resp["matched_token"] = outErr.MatchedToken
			}
			c.JSON(outErr.HTTPStatus, resp)
			return
		}
		c.JSON(http.StatusBadGateway, gin.H{"error": sendErr.Error()})
		return
	}

	c.JSON(http.StatusCreated, gin.H{"message": msg})
}

type reactMessageReq struct {
	Emoji string `json:"emoji"`
}

func (s *Server) handleReactContactMessage(c *gin.Context) {
	contactID, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的客户 ID"})
		return
	}
	msgID, err := strconv.ParseUint(c.Param("msgId"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的消息 ID"})
		return
	}
	user := auth.CurrentUser(c)

	var req reactMessageReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "表情回应参数格式错误"})
		return
	}

	msg, reactions, sendErr := s.pipeline.SendOutboundReaction(c.Request.Context(), inbox.SendReactionRequest{
		ContactID: uint(contactID),
		MessageID: uint(msgID),
		ActorUser: user,
		Emoji:     req.Emoji,
	})
	if sendErr != nil {
		var outErr *inbox.OutboundError
		if errors.As(sendErr, &outErr) {
			resp := gin.H{"error": outErr.Message}
			if outErr.Code != "" {
				resp["code"] = outErr.Code
			}
			c.JSON(outErr.HTTPStatus, resp)
			return
		}
		c.JSON(http.StatusBadGateway, gin.H{"error": sendErr.Error()})
		return
	}

	if reactions == nil {
		reactions = []model.MessageReaction{}
	}
	c.JSON(http.StatusOK, gin.H{
		"message_id": msg.ID,
		"reactions":  reactions,
	})
}

func (s *Server) resolveRecipientJID(contact model.Contact) string {
	return inbox.ResolveRecipientJID(s.db, contact)
}

type updateContactReq struct {
	DisplayName   *string                  `json:"display_name"`
	Email         *string                  `json:"email"`
	Stage         *string                  `json:"stage"`
	QualStatus    *string                  `json:"qual_status"`
	PreferredLang *string                  `json:"preferred_lang"`
	AITakeover    *bool                    `json:"ai_takeover"`
	IsPinned      *bool     `json:"is_pinned"`
	Notes         *string   `json:"notes"`
	Tags          *[]string `json:"tags"`
}

func (s *Server) handleUpdateContact(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的客户 ID"})
		return
	}
	user := auth.CurrentUser(c)

	var contact model.Contact
	if err := s.db.First(&contact, id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "客户不存在"})
		return
	}
	canView, _, _ := inbox.CheckContactAccess(s.db, user, contact, s.excludedSimChannelIDs())
	if !canView {
		c.JSON(http.StatusForbidden, gin.H{"error": "无权修改他人名下客户"})
		return
	}

	var req updateContactReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请求参数错误"})
		return
	}

	prevStage := contact.Stage
	prevQual := model.NormalizeQualStatus(contact.QualStatus)
	prevAI := contact.AITakeover
	var stageLabelForLog string

	if req.DisplayName != nil && strings.TrimSpace(*req.DisplayName) != "" {
		contact.DisplayName = strings.TrimSpace(*req.DisplayName)
	}
	if req.Email != nil {
		cleanEmail := strings.TrimSpace(*req.Email)
		if !strings.Contains(cleanEmail, "*") {
			if eRunes := []rune(cleanEmail); len(eRunes) > 128 {
				cleanEmail = string(eRunes[:128])
			}
			contact.Email = cleanEmail
		}
	}
	if req.Stage != nil {
		stageKey := strings.TrimSpace(*req.Stage)
		validStages := model.LoadStageDictionary(s.db)
		allowed := false
		for _, item := range validStages {
			if item.Key == stageKey {
				allowed = true
				stageLabelForLog = item.Label
				break
			}
		}
		if !allowed {
			c.JSON(http.StatusBadRequest, gin.H{"error": "所选跟进阶段不存在，请刷新页面重试"})
			return
		}
		contact.Stage = stageKey
	}
	if req.QualStatus != nil {
		rawQ := strings.ToLower(strings.TrimSpace(*req.QualStatus))
		switch rawQ {
		case model.QualUnprocessed, model.QualKey, model.QualValid, model.QualNurture, model.QualInvalid, model.QualPending:
			contact.QualStatus = model.NormalizeQualStatus(rawQ)
		default:
			c.JSON(http.StatusBadRequest, gin.H{"error": "无效的线索定性状态"})
			return
		}
	} else {
		contact.QualStatus = prevQual
	}
	if req.PreferredLang != nil {
		pref := strings.TrimSpace(*req.PreferredLang)
		if runes := []rune(pref); len(runes) > 64 {
			pref = string(runes[:64])
		}
		contact.PreferredLang = pref
	}
	if req.AITakeover != nil {
		contact.AITakeover = *req.AITakeover
	}
	if req.IsPinned != nil {
		contact.IsPinned = *req.IsPinned
	}
	if req.Notes != nil {
		contact.Notes = *req.Notes
	}
	if req.Tags != nil {
		normTags := model.NormalizeTags(*req.Tags)
		validTags := model.LoadTagDictionary(s.db)
		allowedTagSet := make(map[string]struct{}, len(validTags))
		for _, item := range validTags {
			allowedTagSet[item.Label] = struct{}{}
		}
		for _, t := range normTags {
			if _, ok := allowedTagSet[t]; !ok {
				c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("标签「%s」未在企业标签字典中定义，请先由管理员添加至字典", t)})
				return
			}
		}
		contact.Tags = normTags
	}
	contact.IsPersonalIgnored = false
	_ = s.db.Save(&contact).Error

	if req.QualStatus != nil && contact.QualStatus != prevQual {
		s.recordContactFollowUp(contact.ID, &user.ID, user.DisplayName, "system",
			fmt.Sprintf("「%s」将线索定性标记为「%s」", user.DisplayName, model.QualStatusLabel(contact.QualStatus)))
	}
	if req.Stage != nil && contact.Stage != prevStage && stageLabelForLog != "" {
		s.recordContactFollowUp(contact.ID, &user.ID, user.DisplayName, "system",
			fmt.Sprintf("「%s」将跟进阶段更新为「%s」", user.DisplayName, stageLabelForLog))
	}
	if req.AITakeover != nil && contact.AITakeover != prevAI {
		actionText := "关闭 AI 自动托管"
		if contact.AITakeover {
			actionText = "开启 AI 自动托管应答"
		}
		s.recordContactFollowUp(contact.ID, &user.ID, user.DisplayName, "system",
			fmt.Sprintf("「%s」%s", user.DisplayName, actionText))
		s.hub.BroadcastAll("contact.updated", map[string]any{
			"contact_id":  contact.ID,
			"ai_takeover": contact.AITakeover,
		})
	}

	respContact := contact
	respContact.PrimaryPhone = masker.MaskPhone(s.db, user.Role, contact.PrimaryPhone)
	respContact.Email = masker.MaskEmail(s.db, user.Role, contact.Email)
	if contact.GroupJID != "" {
		respContact.GroupJID = masker.MaskIdentityValueWithEnabled(masker.IsMaskingEnabled(s.db, user.Role), "wa_group", contact.GroupJID)
	}
	c.JSON(http.StatusOK, gin.H{"contact": respContact})
}

type transferContactReq struct {
	TargetUserID uint `json:"target_user_id" binding:"required"`
}

// handleTransferContact transfers customer ownership to another seat while enforcing
// "History Read-Only, No Cross-Private-Account Control".
func (s *Server) handleTransferContact(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的客户 ID"})
		return
	}
	var req transferContactReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请选择接收客户的目标坐席"})
		return
	}

	var targetUser model.User
	if err := s.db.First(&targetUser, req.TargetUserID).Error; err != nil || !targetUser.IsActive {
		c.JSON(http.StatusBadRequest, gin.H{"error": "目标坐席不存在或已停用"})
		return
	}

	var contact model.Contact
	if err := s.db.First(&contact, id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "客户不存在"})
		return
	}

	contact.OwnerUserID = &targetUser.ID
	_ = s.db.Save(&contact).Error
	if contact.IsGroup {
		_ = s.db.Where("contact_id = ? AND user_id = ?", contact.ID, targetUser.ID).
			Delete(&model.ContactCollaborator{}).Error
	}

	// Only reassign conversations on shared_main channels or targetUser's own private channels!
	var sharedOrOwnIDs []uint
	s.db.Model(&model.WAChannel{}).
		Where("share_mode = ? OR owner_user_id = ?", model.ShareModeMain, targetUser.ID).
		Pluck("id", &sharedOrOwnIDs)
	if len(sharedOrOwnIDs) > 0 {
		s.db.Model(&model.Conversation{}).
			Where("contact_id = ? AND channel_id IN ?", contact.ID, sharedOrOwnIDs).
			Update("assigned_user_id", targetUser.ID)
	}

	adminUser := auth.CurrentUser(c)
	s.recordContactFollowUp(contact.ID, &adminUser.ID, adminUser.DisplayName, "system",
		fmt.Sprintf("管理员「%s」将客户转交至「%s」", adminUser.DisplayName, targetUser.DisplayName))

	s.hub.BroadcastAll("contact.transferred", map[string]any{
		"contact_id":     contact.ID,
		"target_user_id": targetUser.ID,
	})

	c.JSON(http.StatusOK, gin.H{
		"contact": contact,
		"message": fmt.Sprintf("客户已转交至「%s」（包含前任历史沟通只读视野，且已自动隔离前任私号写权限）", targetUser.DisplayName),
	})
}

type routingRulePayload struct {
	Enabled       bool   `json:"enabled"`
	MemberUserIDs []uint `json:"member_user_ids"`
}

func (s *Server) handleGetChannelRouting(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的通道 ID"})
		return
	}
	var rule model.RoutingRule
	if s.db.Where("channel_id = ?", id).Limit(1).Find(&rule).Error == nil && rule.ID != 0 {
		var ids []uint
		_ = json.Unmarshal([]byte(rule.MemberUserIDsJSON), &ids)
		c.JSON(http.StatusOK, gin.H{"enabled": rule.Enabled, "member_user_ids": ids})
		return
	}
	c.JSON(http.StatusOK, gin.H{"enabled": true, "member_user_ids": []uint{}})
}

func (s *Server) handleUpdateChannelRouting(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的通道 ID"})
		return
	}
	var req routingRulePayload
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "参数格式错误"})
		return
	}
	rawIDs, _ := json.Marshal(req.MemberUserIDs)

	var rule model.RoutingRule
	s.db.Where("channel_id = ?", id).Limit(1).Find(&rule)
	rule.ChannelID = uint(id)
	rule.Strategy = "round_robin"
	rule.MemberUserIDsJSON = string(rawIDs)
	rule.Enabled = req.Enabled
	rule.UpdatedAt = time.Now()
	_ = s.db.Save(&rule).Error

	c.JSON(http.StatusOK, gin.H{"enabled": rule.Enabled, "member_user_ids": req.MemberUserIDs})
}
