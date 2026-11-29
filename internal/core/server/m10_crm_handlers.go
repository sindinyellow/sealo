package server

import (
	"encoding/csv"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/sindinyellow/sealo/internal/core/auth"
	"github.com/sindinyellow/sealo/internal/core/identity"
	"github.com/sindinyellow/sealo/internal/core/masker"
	"github.com/sindinyellow/sealo/internal/model"
)

type contactCRMArchiveReq struct {
	Archived    bool      `json:"archived"`
	DisplayName *string   `json:"display_name"`
	Stage       *string   `json:"stage"`
	QualStatus  *string   `json:"qual_status"`
	Tags        *[]string `json:"tags"`
}

// handleContactCRMArchive explicitly enrolls an inbox visitor into formal CRM profiles
// or removes an archived contact back to inbox-only visitor status (without deleting chat history).
func (s *Server) handleContactCRMArchive(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的客户 ID"})
		return
	}
	user := auth.CurrentUser(c)

	var contact model.Contact
	if err := s.db.First(&contact, id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "会话或客户不存在"})
		return
	}

	var req contactCRMArchiveReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请求参数错误"})
		return
	}

	if !req.Archived {
		if user.Role != model.RoleAdmin {
			c.JSON(http.StatusForbidden, gin.H{"error": "仅管理员可将客户移出正式档案库"})
			return
		}
	} else {
		if contact.IsGroup {
			c.JSON(http.StatusBadRequest, gin.H{"error": "WhatsApp 群组会话仅在收件箱协同与风控审计，不支持录入单客 CRM 档案库"})
			return
		}
		if user.Role != model.RoleAdmin && contact.OwnerUserID != nil && *contact.OwnerUserID != user.ID {
			c.JSON(http.StatusForbidden, gin.H{"error": "无权操作他人名下的客户会话"})
			return
		}
	}

	wasArchived := contact.IsCRMArchived
	now := time.Now()
	stageLabel := ""

	if req.Archived {
		if req.DisplayName != nil {
			cleanName := truncateRunes(strings.TrimSpace(*req.DisplayName), 128)
			if cleanName != "" {
				contact.DisplayName = cleanName
			}
		}

		validStages := model.LoadStageDictionary(s.db)
		stageLabelMap := make(map[string]string, len(validStages))
		for _, item := range validStages {
			stageLabelMap[item.Key] = item.Label
		}
		if req.Stage != nil && strings.TrimSpace(*req.Stage) != "" {
			stageKey := strings.TrimSpace(*req.Stage)
			lbl, ok := stageLabelMap[stageKey]
			if !ok {
				c.JSON(http.StatusBadRequest, gin.H{"error": "所选跟进阶段不存在，请刷新后重试"})
				return
			}
			contact.Stage = stageKey
			stageLabel = lbl
		} else {
			lbl, ok := stageLabelMap[strings.TrimSpace(contact.Stage)]
			if !ok {
				defKey := model.DefaultStageKey(s.db)
				contact.Stage = defKey
				lbl = stageLabelMap[defKey]
			}
			stageLabel = lbl
		}

		if req.QualStatus != nil && strings.TrimSpace(*req.QualStatus) != "" {
			rawQ := strings.ToLower(strings.TrimSpace(*req.QualStatus))
			switch rawQ {
			case model.QualUnprocessed, model.QualKey, model.QualValid, model.QualNurture, model.QualInvalid, model.QualPending:
				contact.QualStatus = model.NormalizeQualStatus(rawQ)
			default:
				c.JSON(http.StatusBadRequest, gin.H{"error": "无效的线索定性状态"})
				return
			}
		} else {
			contact.QualStatus = model.NormalizeQualStatus(contact.QualStatus)
		}

		if req.Tags != nil {
			normTags := model.NormalizeTags(*req.Tags)
			validTags := model.LoadTagDictionary(s.db)
			allowed := make(map[string]struct{}, len(validTags))
			for _, item := range validTags {
				allowed[item.Label] = struct{}{}
			}
			for _, tg := range normTags {
				if _, ok := allowed[tg]; !ok {
					c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("标签「%s」未在企业标签字典中定义", tg)})
					return
				}
			}
			contact.Tags = normTags
		}

		contact.IsCRMArchived = true
		if !wasArchived || contact.CRMArchivedAt == nil {
			contact.CRMArchivedAt = &now
			uid := user.ID
			contact.CRMArchivedBy = &uid
		}
		contact.UpdatedAt = now
		if err := s.db.Save(&contact).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "建档保存失败：" + err.Error()})
			return
		}
		if !wasArchived {
			if stageLabel == "" {
				stageLabel = contact.Stage
			}
			s.recordContactFollowUp(contact.ID, &user.ID, user.DisplayName, "system",
				fmt.Sprintf("「%s」在收件箱将该会话正式建档入驻客户资产 CRM（初始阶段：%s）", user.DisplayName, stageLabel))
		}
	} else {
		contact.IsCRMArchived = false
		contact.CRMArchivedAt = nil
		contact.CRMArchivedBy = nil
		contact.UpdatedAt = now
		if err := s.db.Save(&contact).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "移出档案库失败：" + err.Error()})
			return
		}
		if wasArchived {
			s.recordContactFollowUp(contact.ID, &user.ID, user.DisplayName, "system",
				fmt.Sprintf("管理员「%s」将该记录移出正式 CRM 客户档案库（收件箱聊天记录完整保留）", user.DisplayName))
		}
	}

	s.hub.BroadcastAll("contact.updated", map[string]any{"contact_id": contact.ID})

	respContact := contact
	respContact.PrimaryPhone = masker.MaskPhone(s.db, user.Role, contact.PrimaryPhone)
	respContact.Email = masker.MaskEmail(s.db, user.Role, contact.Email)
	if contact.GroupJID != "" {
		respContact.GroupJID = masker.MaskIdentityValueWithEnabled(masker.IsMaskingEnabled(s.db, user.Role), "wa_group", contact.GroupJID)
	}
	c.JSON(http.StatusOK, gin.H{"contact": respContact})
}

type adminCreateContactReq struct {
	DisplayName   string                  `json:"display_name"`
	PrimaryPhone  string                  `json:"primary_phone" binding:"required"`
	Email         string                  `json:"email"`
	CountryCode   string                  `json:"country_code"`
	Timezone      string                  `json:"timezone"`
	OwnerUserID   *uint                   `json:"owner_user_id"`
	Stage         string                  `json:"stage"`
	QualStatus    string                  `json:"qual_status"`
	PreferredLang string   `json:"preferred_lang"`
	Tags          []string `json:"tags"`
	Notes         string   `json:"notes"`
}

var errCRMConflictContact = errors.New("contact already exists")

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}

// handleAdminCreateContact allows admins to pre-register overseas leads (e.g. trade fair cards / B2B platform inquiries)
// with a canonical PN JID identity so subsequent inbound WhatsApp messages merge seamlessly without poaching collisions.
func (s *Server) handleAdminCreateContact(c *gin.Context) {
	var req adminCreateContactReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请填写客户 WhatsApp 手机号"})
		return
	}

	digits := identity.ExtractDigits(req.PrimaryPhone)
	if len(digits) < 6 || len(digits) > 20 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请填写包含国际区号的有效 WhatsApp 手机号（例如 +5511987651042）"})
		return
	}
	formattedPhone := "+" + digits
	pnJID := digits + "@s.whatsapp.net"

	displayName := strings.TrimSpace(req.DisplayName)
	if displayName == "" {
		displayName = formattedPhone
	}
	displayName = truncateRunes(displayName, 128)
	email := truncateRunes(strings.TrimSpace(req.Email), 128)

	iso := strings.ToUpper(strings.TrimSpace(req.CountryCode))
	tz := strings.TrimSpace(req.Timezone)
	if iso == "" || tz == "" {
		infISO, infTZ := identity.InferCountry(digits)
		if iso == "" {
			iso = infISO
		}
		if tz == "" {
			tz = infTZ
		}
	}
	iso = truncateRunes(iso, 12)
	tz = truncateRunes(tz, 64)

	var ownerID *uint
	ownerLabel := "公海待分配池"
	if req.OwnerUserID != nil && *req.OwnerUserID > 0 {
		var owner model.User
		if err := s.db.First(&owner, *req.OwnerUserID).Error; err != nil || !owner.IsActive {
			c.JSON(http.StatusBadRequest, gin.H{"error": "所选预指派坐席不存在或已停用"})
			return
		}
		uid := owner.ID
		ownerID = &uid
		ownerLabel = fmt.Sprintf("坐席「%s」", owner.DisplayName)
	}

	stageKey := strings.TrimSpace(req.Stage)
	validStages := model.LoadStageDictionary(s.db)
	if stageKey == "" {
		stageKey = model.DefaultStageKey(s.db)
	} else {
		found := false
		for _, st := range validStages {
			if st.Key == stageKey {
				found = true
				break
			}
		}
		if !found {
			c.JSON(http.StatusBadRequest, gin.H{"error": "所选跟进阶段不存在，请刷新后重试"})
			return
		}
	}

	qualStatus := strings.ToLower(strings.TrimSpace(req.QualStatus))
	if qualStatus == "" {
		qualStatus = model.QualValid
	}
	switch qualStatus {
	case model.QualUnprocessed, model.QualKey, model.QualValid, model.QualNurture, model.QualInvalid, model.QualPending:
		qualStatus = model.NormalizeQualStatus(qualStatus)
	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的线索定性状态"})
		return
	}

	prefLang := truncateRunes(strings.TrimSpace(req.PreferredLang), 64)
	normTags := model.NormalizeTags(req.Tags)
	if len(normTags) > 0 {
		validTags := model.LoadTagDictionary(s.db)
		allowed := make(map[string]struct{}, len(validTags))
		for _, item := range validTags {
			allowed[item.Label] = struct{}{}
		}
		for _, tg := range normTags {
			if _, ok := allowed[tg]; !ok {
				c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("标签「%s」未在企业标签字典中定义", tg)})
				return
			}
		}
	}

	adminUser := auth.CurrentUser(c)
	var existingContact model.Contact
	var created model.Contact
	upgradedFromInbox := false

	err := s.db.Transaction(func(tx *gorm.DB) error {
		var hasPNIdent bool
		var ident model.ContactIdentity
		if err := tx.Where("id_value = ?", pnJID).Limit(1).Find(&ident).Error; err == nil && ident.ID != 0 {
			hasPNIdent = true
			if err := tx.First(&existingContact, ident.ContactID).Error; err == nil && existingContact.ID != 0 {
				if existingContact.IsCRMArchived {
					return errCRMConflictContact
				}
			}
		}
		if existingContact.ID == 0 {
			var byPhone model.Contact
			if err := tx.Where("primary_phone = ?", formattedPhone).Limit(1).Find(&byPhone).Error; err == nil && byPhone.ID != 0 {
				existingContact = byPhone
				if existingContact.IsCRMArchived {
					return errCRMConflictContact
				}
			}
		}

		now := time.Now()
		if existingContact.ID != 0 {
			// Upgrade an existing unarchived inbox visitor in-place without losing chat history
			upgradedFromInbox = true
			if strings.TrimSpace(req.DisplayName) != "" || strings.HasPrefix(existingContact.DisplayName, "+") || strings.HasPrefix(existingContact.DisplayName, "WA-") {
				existingContact.DisplayName = displayName
			}
			if email != "" {
				existingContact.Email = email
			}
			if iso != "" && existingContact.CountryCode == "" {
				existingContact.CountryCode = iso
			}
			if tz != "" && existingContact.Timezone == "" {
				existingContact.Timezone = tz
			}
			if ownerID != nil {
				existingContact.OwnerUserID = ownerID
			}
			existingContact.Stage = stageKey
			existingContact.QualStatus = qualStatus
			if prefLang != "" {
				existingContact.PreferredLang = prefLang
			}
			if len(normTags) > 0 {
				existingContact.Tags = model.NormalizeTags(append(append([]string{}, existingContact.Tags...), normTags...))
			}
			if cleanNotes := strings.TrimSpace(req.Notes); cleanNotes != "" {
				if strings.TrimSpace(existingContact.Notes) == "" {
					existingContact.Notes = cleanNotes
				} else if !strings.Contains(existingContact.Notes, cleanNotes) {
					existingContact.Notes = existingContact.Notes + "\n" + cleanNotes
				}
			}
			uid := adminUser.ID
			existingContact.IsCRMArchived = true
			existingContact.CRMArchivedAt = &now
			existingContact.CRMArchivedBy = &uid
			existingContact.UpdatedAt = now
			if err := tx.Save(&existingContact).Error; err != nil {
				return err
			}
			if !hasPNIdent {
				_ = tx.Create(&model.ContactIdentity{
					ContactID: existingContact.ID,
					IDType:    identity.TypePNJID,
					IDValue:   pnJID,
					RawPhone:  formattedPhone,
					CreatedAt: now,
				}).Error
			}
			if ownerID != nil {
				var sharedOrOwnIDs []uint
				tx.Model(&model.WAChannel{}).
					Where("share_mode = ? OR owner_user_id = ?", model.ShareModeMain, *ownerID).
					Pluck("id", &sharedOrOwnIDs)
				if len(sharedOrOwnIDs) > 0 {
					_ = tx.Model(&model.Conversation{}).
						Where("contact_id = ? AND channel_id IN ?", existingContact.ID, sharedOrOwnIDs).
						Update("assigned_user_id", *ownerID).Error
				}
			}
			created = existingContact
			fu := model.ContactFollowUp{
				ContactID:    created.ID,
				AuthorUserID: &adminUser.ID,
				AuthorName:   adminUser.DisplayName,
				EntryType:    "system",
				Content:      fmt.Sprintf("管理员「%s」在 CRM 录入号码 (%s)，已自动关联收件箱既有会话并升级为正式客户档案（归属：%s）", adminUser.DisplayName, formattedPhone, ownerLabel),
				CreatedAt:    now,
			}
			return tx.Create(&fu).Error
		}

		uid := adminUser.ID
		created = model.Contact{
			DisplayName:   displayName,
			PrimaryPhone:  formattedPhone,
			Email:         email,
			CountryCode:   iso,
			Timezone:      tz,
			OwnerUserID:   ownerID,
			Stage:         stageKey,
			QualStatus:    qualStatus,
			PreferredLang: prefLang,
			IsCRMArchived: true,
			CRMArchivedAt: &now,
			CRMArchivedBy: &uid,
			Tags:          normTags,
			Notes:         strings.TrimSpace(req.Notes),
			CreatedAt:     now,
			UpdatedAt:     now,
		}
		if err := tx.Create(&created).Error; err != nil {
			return err
		}

		newIdent := model.ContactIdentity{
			ContactID: created.ID,
			IDType:    identity.TypePNJID,
			IDValue:   pnJID,
			RawPhone:  formattedPhone,
			CreatedAt: now,
		}
		if err := tx.Create(&newIdent).Error; err != nil {
			return err
		}

		fu := model.ContactFollowUp{
			ContactID:    created.ID,
			AuthorUserID: &adminUser.ID,
			AuthorName:   adminUser.DisplayName,
			EntryType:    "system",
			Content:      fmt.Sprintf("管理员「%s」在 CRM 手动预建档（%s），初始归属：%s", adminUser.DisplayName, formattedPhone, ownerLabel),
			CreatedAt:    now,
		}
		return tx.Create(&fu).Error
	})
	if errors.Is(err, errCRMConflictContact) {
		c.JSON(http.StatusConflict, gin.H{
			"error":               fmt.Sprintf("该 WhatsApp 号码 (%s) 已存在于客户档案「%s」中，无需重复建档", formattedPhone, existingContact.DisplayName),
			"existing_contact_id": existingContact.ID,
		})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "创建客户档案失败：" + err.Error()})
		return
	}

	s.hub.BroadcastAll("contact.created", map[string]any{
		"contact_id": created.ID,
	})
	c.JSON(http.StatusCreated, gin.H{
		"contact":             created,
		"upgraded_from_inbox": upgradedFromInbox,
	})
}

type adminBatchContactsReq struct {
	ContactIDs   []uint   `json:"contact_ids" binding:"required"`
	Action       string   `json:"action" binding:"required"`
	TargetUserID *uint    `json:"target_user_id"`
	Stage        string   `json:"stage"`
	QualStatus   string   `json:"qual_status"`
	Tags         []string `json:"tags"`
}

// handleAdminBatchContacts performs transactional bulk CRM governance actions with audit follow-up logs.
func (s *Server) handleAdminBatchContacts(c *gin.Context) {
	var req adminBatchContactsReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请勾选需要批量处理的客户与操作类型"})
		return
	}

	seenIDs := make(map[uint]struct{}, len(req.ContactIDs))
	ids := make([]uint, 0, len(req.ContactIDs))
	for _, id := range req.ContactIDs {
		if id == 0 {
			continue
		}
		if _, ok := seenIDs[id]; ok {
			continue
		}
		seenIDs[id] = struct{}{}
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请至少选择 1 位有效客户"})
		return
	}
	if len(ids) > 500 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "单次批量治理最多支持 500 位客户"})
		return
	}

	action := strings.ToLower(strings.TrimSpace(req.Action))
	var targetUser model.User
	var stageLabel string
	var qualLabel string
	var cleanQual string
	var cleanTags []string

	switch action {
	case "assign":
		if req.TargetUserID == nil || *req.TargetUserID == 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "请选择要指派的目标坐席"})
			return
		}
		if err := s.db.First(&targetUser, *req.TargetUserID).Error; err != nil || !targetUser.IsActive {
			c.JSON(http.StatusBadRequest, gin.H{"error": "目标坐席不存在或已停用"})
			return
		}
	case "release_pool":
	case "update_stage":
		stageKey := strings.TrimSpace(req.Stage)
		for _, item := range model.LoadStageDictionary(s.db) {
			if item.Key == stageKey {
				stageLabel = item.Label
				break
			}
		}
		if stageLabel == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "所选目标跟进阶段不存在"})
			return
		}
	case "update_qual":
		cleanQual = strings.ToLower(strings.TrimSpace(req.QualStatus))
		switch cleanQual {
		case model.QualUnprocessed, model.QualKey, model.QualValid, model.QualNurture, model.QualInvalid, model.QualPending:
			cleanQual = model.NormalizeQualStatus(cleanQual)
			qualLabel = model.QualStatusLabel(cleanQual)
		default:
			c.JSON(http.StatusBadRequest, gin.H{"error": "无效的线索定性状态"})
			return
		}
	case "add_tags":
		cleanTags = model.NormalizeTags(req.Tags)
		if len(cleanTags) == 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "请至少选择 1 个要添加的业务标签"})
			return
		}
		validTags := model.LoadTagDictionary(s.db)
		allowed := make(map[string]struct{}, len(validTags))
		for _, item := range validTags {
			allowed[item.Label] = struct{}{}
		}
		for _, tg := range cleanTags {
			if _, ok := allowed[tg]; !ok {
				c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("标签「%s」未在企业标签字典中定义", tg)})
				return
			}
		}
	case "remove_tags":
		cleanTags = model.NormalizeTags(req.Tags)
		if len(cleanTags) == 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "请至少选择 1 个要移除的业务标签"})
			return
		}
	case "remove_crm":
	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": "不支持的批量操作类型：" + req.Action})
		return
	}

	adminUser := auth.CurrentUser(c)
	now := time.Now()
	var updatedCount int

	err := s.db.Transaction(func(tx *gorm.DB) error {
		var contacts []model.Contact
		if err := tx.Where("id IN ?", ids).Find(&contacts).Error; err != nil {
			return err
		}
		if len(contacts) == 0 {
			return gorm.ErrRecordNotFound
		}
		foundIDs := make([]uint, 0, len(contacts))
		for _, ct := range contacts {
			foundIDs = append(foundIDs, ct.ID)
		}
		updatedCount = len(contacts)

		followUps := make([]model.ContactFollowUp, 0, len(contacts))
		addAudit := func(contactID uint, content string) {
			followUps = append(followUps, model.ContactFollowUp{
				ContactID:    contactID,
				AuthorUserID: &adminUser.ID,
				AuthorName:   adminUser.DisplayName,
				EntryType:    "system",
				Content:      content,
				CreatedAt:    now,
			})
		}

		switch action {
		case "assign":
			if err := tx.Model(&model.Contact{}).Where("id IN ?", foundIDs).Updates(map[string]any{
				"owner_user_id": targetUser.ID,
				"updated_at":    now,
			}).Error; err != nil {
				return err
			}
			var sharedOrOwnIDs []uint
			tx.Model(&model.WAChannel{}).
				Where("share_mode = ? OR owner_user_id = ?", model.ShareModeMain, targetUser.ID).
				Pluck("id", &sharedOrOwnIDs)
			if len(sharedOrOwnIDs) > 0 {
				if err := tx.Model(&model.Conversation{}).
					Where("contact_id IN ? AND channel_id IN ?", foundIDs, sharedOrOwnIDs).
					Update("assigned_user_id", targetUser.ID).Error; err != nil {
					return err
				}
			}
			msg := fmt.Sprintf("管理员「%s」批量指派客户负责人为「%s」", adminUser.DisplayName, targetUser.DisplayName)
			for _, id := range foundIDs {
				addAudit(id, msg)
			}

		case "release_pool":
			if err := tx.Model(&model.Contact{}).Where("id IN ?", foundIDs).Updates(map[string]any{
				"owner_user_id": nil,
				"updated_at":    now,
			}).Error; err != nil {
				return err
			}
			var mainIDs []uint
			tx.Model(&model.WAChannel{}).Where("share_mode = ?", model.ShareModeMain).Pluck("id", &mainIDs)
			if len(mainIDs) > 0 {
				if err := tx.Model(&model.Conversation{}).
					Where("contact_id IN ? AND channel_id IN ?", foundIDs, mainIDs).
					Update("assigned_user_id", nil).Error; err != nil {
					return err
				}
			}
			msg := fmt.Sprintf("管理员「%s」将客户批量退回公海待分配池", adminUser.DisplayName)
			for _, id := range foundIDs {
				addAudit(id, msg)
			}

		case "update_stage":
			stageKey := strings.TrimSpace(req.Stage)
			if err := tx.Model(&model.Contact{}).Where("id IN ?", foundIDs).Updates(map[string]any{
				"stage":      stageKey,
				"updated_at": now,
			}).Error; err != nil {
				return err
			}
			msg := fmt.Sprintf("管理员「%s」批量将跟进阶段调整为「%s」", adminUser.DisplayName, stageLabel)
			for _, id := range foundIDs {
				addAudit(id, msg)
			}

		case "update_qual":
			if err := tx.Model(&model.Contact{}).Where("id IN ?", foundIDs).Updates(map[string]any{
				"qual_status": cleanQual,
				"updated_at":  now,
			}).Error; err != nil {
				return err
			}
			msg := fmt.Sprintf("管理员「%s」批量将线索定性标记为「%s」", adminUser.DisplayName, qualLabel)
			for _, id := range foundIDs {
				addAudit(id, msg)
			}

		case "add_tags":
			msg := fmt.Sprintf("管理员「%s」批量添加业务标签：%s", adminUser.DisplayName, strings.Join(cleanTags, "、"))
			for i := range contacts {
				ct := &contacts[i]
				merged := append(append([]string{}, ct.Tags...), cleanTags...)
				ct.Tags = model.NormalizeTags(merged)
				ct.UpdatedAt = now
				if err := tx.Save(ct).Error; err != nil {
					return err
				}
				addAudit(ct.ID, msg)
			}

		case "remove_tags":
			removeSet := make(map[string]struct{}, len(cleanTags))
			for _, t := range cleanTags {
				removeSet[t] = struct{}{}
			}
			msg := fmt.Sprintf("管理员「%s」批量移除业务标签：%s", adminUser.DisplayName, strings.Join(cleanTags, "、"))
			for i := range contacts {
				ct := &contacts[i]
				kept := make([]string, 0, len(ct.Tags))
				for _, t := range ct.Tags {
					if _, rm := removeSet[t]; !rm {
						kept = append(kept, t)
					}
				}
				ct.Tags = kept
				ct.UpdatedAt = now
				if err := tx.Save(ct).Error; err != nil {
					return err
				}
				addAudit(ct.ID, msg)
			}

		case "remove_crm":
			if err := tx.Model(&model.Contact{}).Where("id IN ?", foundIDs).Updates(map[string]any{
				"is_crm_archived": false,
				"crm_archived_at": nil,
				"crm_archived_by": nil,
				"updated_at":      now,
			}).Error; err != nil {
				return err
			}
			msg := fmt.Sprintf("管理员「%s」批量将该记录移出正式 CRM 客户档案库（收件箱聊天记录完整保留）", adminUser.DisplayName)
			for _, id := range foundIDs {
				addAudit(id, msg)
			}
		}

		if len(followUps) > 0 {
			if err := tx.Create(&followUps).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"error": "未找到选中的客户档案"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "批量治理操作失败：" + err.Error()})
		return
	}

	s.hub.BroadcastAll("contact.batch_updated", map[string]any{
		"action": action,
		"count":  updatedCount,
	})

	var summaryMsg string
	switch action {
	case "assign":
		summaryMsg = fmt.Sprintf("已将 %d 位客户批量指派给「%s」", updatedCount, targetUser.DisplayName)
	case "release_pool":
		summaryMsg = fmt.Sprintf("已将 %d 位客户批量退回公海池", updatedCount)
	case "update_stage":
		summaryMsg = fmt.Sprintf("已将 %d 位客户批量更新至「%s」", updatedCount, stageLabel)
	case "update_qual":
		summaryMsg = fmt.Sprintf("已将 %d 位客户批量定性为「%s」", updatedCount, qualLabel)
	case "add_tags":
		summaryMsg = fmt.Sprintf("已为 %d 位客户批量添加标签", updatedCount)
	case "remove_tags":
		summaryMsg = fmt.Sprintf("已为 %d 位客户批量移除标签", updatedCount)
	case "remove_crm":
		summaryMsg = fmt.Sprintf("已将 %d 条记录移出客户档案库（收件箱聊天记录保留）", updatedCount)
	}

	c.JSON(http.StatusOK, gin.H{
		"updated_count": updatedCount,
		"message":       summaryMsg,
	})
}

// sanitizeCSVCell guards against spreadsheet formula injection while allowing canonical +E164 phone strings.
func sanitizeCSVCell(val string, allowLeadingPlusPhone bool) string {
	trimmed := strings.TrimSpace(val)
	if trimmed == "" {
		return ""
	}
	if allowLeadingPlusPhone && strings.HasPrefix(trimmed, "+") && len(trimmed) > 1 {
		allDigits := true
		for _, r := range trimmed[1:] {
			if !unicode.IsDigit(r) {
				allDigits = false
				break
			}
		}
		if allDigits {
			return trimmed
		}
	}
	switch trimmed[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + trimmed
	default:
		return trimmed
	}
}

// handleAdminExportContactsCSV exports filtered or selected CRM contacts as UTF-8 BOM CSV for Excel compatibility.
func (s *Server) handleAdminExportContactsCSV(c *gin.Context) {
	idsParam := strings.TrimSpace(c.Query("ids"))
	selectedIDSet := map[uint]bool{}
	if idsParam != "" {
		for _, part := range strings.Split(idsParam, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			if parsed, err := strconv.ParseUint(part, 10, 64); err == nil && parsed > 0 {
				selectedIDSet[uint(parsed)] = true
			}
		}
	}

	kw := strings.ToLower(strings.TrimSpace(c.Query("q")))
	ownerFilter := strings.TrimSpace(c.Query("owner"))
	stageFilter := strings.TrimSpace(c.Query("stage"))
	qualFilter := strings.TrimSpace(c.Query("qual"))
	tagFilter := strings.TrimSpace(c.Query("tag"))
	channelFilter := strings.TrimSpace(c.Query("channel"))
	kpiFilter := strings.TrimSpace(c.Query("kpi"))

	var contacts []model.Contact
	s.db.Where("is_crm_archived = ? AND is_group = ?", true, false).Order("is_pinned desc, updated_at desc").Find(&contacts)

	var channels []model.WAChannel
	s.db.Find(&channels)
	simEnabled := s.isSandboxSimEnabled()
	simChIDs := map[uint]bool{}
	hiddenContacts := map[uint]bool{}
	mainChMap := map[uint]bool{}
	privChMap := map[uint]bool{}
	wabaChMap := map[uint]bool{}
	for _, ch := range channels {
		if !simEnabled && model.IsSandboxSimChannel(ch) {
			simChIDs[ch.ID] = true
			continue
		}
		if ch.ChannelType == model.ChannelTypeWABAAPI {
			wabaChMap[ch.ID] = true
		}
		if ch.ShareMode == model.ShareModeMain {
			mainChMap[ch.ID] = true
		} else if ch.ShareMode == model.ShareModePrivate {
			privChMap[ch.ID] = true
		}
	}
	if !simEnabled && len(simChIDs) > 0 {
		hiddenContacts = s.pureSandboxSimContactIDSet(simChIDs)
	}

	var users []model.User
	s.db.Find(&users)
	uMap := map[uint]string{}
	for _, u := range users {
		uMap[u.ID] = u.DisplayName
	}

	stageDict := model.LoadStageDictionary(s.db)
	stageLabelMap := map[string]string{}
	stageCategoryMap := map[string]string{}
	for _, st := range stageDict {
		stageLabelMap[st.Key] = st.Label
		stageCategoryMap[st.Key] = st.Category
	}

	now := time.Now()
	nowY, nowM, nowD := now.In(now.Location()).Date()

	rows := make([][]string, 0, len(contacts))
	for _, ct := range contacts {
		if hiddenContacts[ct.ID] {
			continue
		}
		if len(selectedIDSet) > 0 && !selectedIDSet[ct.ID] {
			continue
		}

		qual := model.NormalizeQualStatus(ct.QualStatus)

		var convs []model.Conversation
		s.db.Where("contact_id = ?", ct.ID).Order("last_msg_at desc").Find(&convs)
		hasMain := ct.FirstSourceChannelID != nil && mainChMap[*ct.FirstSourceChannelID]
		hasPriv := ct.FirstSourceChannelID != nil && privChMap[*ct.FirstSourceChannelID]
		hasWABA := ct.FirstSourceChannelID != nil && wabaChMap[*ct.FirstSourceChannelID]
		lastAt := ""
		for i, cv := range convs {
			if mainChMap[cv.ChannelID] {
				hasMain = true
			}
			if privChMap[cv.ChannelID] {
				hasPriv = true
			}
			if wabaChMap[cv.ChannelID] {
				hasWABA = true
			}
			if i == 0 && cv.LastMsgAt != nil {
				localT := cv.LastMsgAt.In(now.Location())
				y, m, d := localT.Date()
				if y == nowY && m == nowM && d == nowD {
					lastAt = localT.Format("15:04")
				} else {
					lastAt = localT.Format("2006-01-02 15:04")
				}
			}
		}

		lastDir := ""
		var unrepliedMins int64
		if len(convs) > 0 {
			var latestMsg model.Message
			if s.db.Select("direction", "sent_at").Where("contact_id = ? AND ack_status != ?", ct.ID, "blocked").Order("sent_at desc, id desc").Limit(1).Find(&latestMsg).Error == nil && latestMsg.Direction != "" {
				lastDir = latestMsg.Direction
				if latestMsg.Direction == "in" && !latestMsg.SentAt.IsZero() {
					if mins := int64(now.Sub(latestMsg.SentAt).Minutes()); mins > 0 {
						unrepliedMins = mins
					}
				}
			}
		}

		// When specific IDs are not pinned, apply current CRM query filters
		if len(selectedIDSet) == 0 {
			switch kpiFilter {
			case "valid":
				if !((qual == model.QualKey || qual == model.QualValid) && stageCategoryMap[ct.Stage] != "lost") {
					continue
				}
			case "pool":
				if ct.OwnerUserID != nil {
					continue
				}
			case "no_private":
				if !(hasMain && !hasPriv && qual != model.QualInvalid) {
					continue
				}
			case "sla":
				if !(lastDir == "in" && unrepliedMins >= 15) {
					continue
				}
			}

			if ownerFilter == "pool" {
				if ct.OwnerUserID != nil {
					continue
				}
			} else if ownerFilter != "" && ownerFilter != "all" {
				if ct.OwnerUserID == nil || strconv.FormatUint(uint64(*ct.OwnerUserID), 10) != ownerFilter {
					continue
				}
			}

			if stageFilter != "" && stageFilter != "all" && ct.Stage != stageFilter {
				continue
			}
			if qualFilter != "" && qualFilter != "all" && qual != qualFilter {
				continue
			}
			if tagFilter != "" && tagFilter != "all" {
				matchedTag := false
				for _, t := range ct.Tags {
					if t == tagFilter {
						matchedTag = true
						break
					}
				}
				if !matchedTag {
					continue
				}
			}

			switch channelFilter {
			case "main_no_priv":
				if !(hasMain && !hasPriv && qual != model.QualInvalid) {
					continue
				}
			case "dual_track":
				if !(hasMain && hasPriv) {
					continue
				}
			case "has_waba":
				if !hasWABA {
					continue
				}
			}

			if kw != "" {
				haystack := strings.ToLower(strings.Join([]string{
					ct.DisplayName,
					ct.PrimaryPhone,
					ct.Email,
					ct.CountryCode,
					ct.Notes,
					strings.Join(ct.Tags, " "),
				}, " "))
				if !strings.Contains(haystack, kw) {
					continue
				}
			}
		}

		ownerName := "公海待分配"
		if ct.OwnerUserID != nil {
			if name := uMap[*ct.OwnerUserID]; name != "" {
				ownerName = name
			} else {
				ownerName = fmt.Sprintf("坐席#%d", *ct.OwnerUserID)
			}
		}
		stageLabel := stageLabelMap[ct.Stage]
		if stageLabel == "" {
			stageLabel = ct.Stage
		}
		qualLabel := model.QualStatusLabel(qual)

		var chParts []string
		if hasMain {
			chParts = append(chParts, "主号")
		}
		if hasPriv {
			chParts = append(chParts, "私号")
		}
		if hasWABA {
			chParts = append(chParts, "CloudAPI")
		}
		channelLabel := strings.Join(chParts, "/")
		if channelLabel == "" {
			channelLabel = "手动建档"
		}

		slaLabel := "正常"
		if lastDir == "in" && unrepliedMins >= 15 {
			slaLabel = fmt.Sprintf("超时 %d 分钟未回", unrepliedMins)
		}

		rows = append(rows, []string{
			strconv.FormatUint(uint64(ct.ID), 10),
			sanitizeCSVCell(ct.DisplayName, false),
			sanitizeCSVCell(ct.PrimaryPhone, true),
			sanitizeCSVCell(ct.Email, false),
			sanitizeCSVCell(ct.CountryCode, false),
			sanitizeCSVCell(ownerName, false),
			sanitizeCSVCell(stageLabel, false),
			sanitizeCSVCell(qualLabel, false),
			sanitizeCSVCell(channelLabel, false),
			sanitizeCSVCell(slaLabel, false),
			sanitizeCSVCell(strings.Join(ct.Tags, " | "), false),
			sanitizeCSVCell(ct.Notes, false),
			sanitizeCSVCell(lastAt, false),
			ct.CreatedAt.In(now.Location()).Format("2006-01-02 15:04"),
		})
	}

	filename := fmt.Sprintf("sealo_crm_contacts_%s.csv", now.Format("20060102"))
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	c.Header("Cache-Control", "no-store")
	c.Status(http.StatusOK)

	// Write UTF-8 BOM for Microsoft Excel compatibility
	_, _ = c.Writer.Write([]byte{0xEF, 0xBB, 0xBF})
	w := csv.NewWriter(c.Writer)
	_ = w.Write([]string{
		"客户ID",
		"客户名称",
		"WhatsApp手机号",
		"电子邮箱",
		"国家代码",
		"归属负责人",
		"漏斗阶段",
		"线索定性",
		"双轨通道状态",
		"SLA响应状态",
		"业务标签",
		"固定备注",
		"最近联系时间",
		"建档时间",
	})
	for _, r := range rows {
		_ = w.Write(r)
	}
	w.Flush()
}
