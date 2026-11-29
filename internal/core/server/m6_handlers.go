package server

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/sindinyellow/sealo/internal/core/auth"
	"github.com/sindinyellow/sealo/internal/core/inbox"
	"github.com/sindinyellow/sealo/internal/core/masker"
	"github.com/sindinyellow/sealo/internal/model"
)

func (s *Server) collectContactNotifyTargets(contact model.Contact, extras ...*uint) []uint {
	ptrs := make([]*uint, 0, len(extras)+1)
	ptrs = append(ptrs, contact.OwnerUserID)
	ptrs = append(ptrs, extras...)
	seen := make(map[uint]struct{}, len(ptrs))
	out := make([]uint, 0, len(ptrs))
	for _, uid := range inbox.CollectTargetUsers(ptrs...) {
		seen[uid] = struct{}{}
		out = append(out, uid)
	}
	if contact.IsGroup && contact.ID != 0 {
		accessMap := inbox.LoadGroupAccessMap(s.db, []uint{contact.ID}, s.excludedSimChannelIDs())
		if meta, ok := accessMap[contact.ID]; ok {
			for _, uid := range meta.ParticipantUserIDs(contact.OwnerUserID) {
				if uid == 0 {
					continue
				}
				if _, exists := seen[uid]; !exists {
					seen[uid] = struct{}{}
					out = append(out, uid)
				}
			}
		}
	}
	return out
}

func (s *Server) recordContactFollowUp(contactID uint, authorUID *uint, authorName, entryType, content string) {
	clean := strings.TrimSpace(content)
	if contactID == 0 || clean == "" {
		return
	}
	if entryType != "system" {
		entryType = "manual"
	}
	item := model.ContactFollowUp{
		ContactID:    contactID,
		AuthorUserID: authorUID,
		AuthorName:   strings.TrimSpace(authorName),
		EntryType:    entryType,
		Content:      clean,
		CreatedAt:    time.Now(),
	}
	_ = s.db.Create(&item).Error
}

type inboxSeatNode struct {
	UserID               uint   `json:"user_id"`
	DisplayName          string `json:"display_name"`
	Username             string `json:"username"`
	Role                 string `json:"role"`
	GroupName            string `json:"group_name"`
	AvatarURL            string `json:"avatar_url,omitempty"`
	ContactCount         int64  `json:"contact_count"`
	HasPrivateChannel    bool   `json:"has_private_channel"`
	PrivateChannelOnline bool   `json:"private_channel_online"`
	PrivateChannelName   string `json:"private_channel_name,omitempty"`
}

type inboxAdminNode struct {
	UserID      uint   `json:"user_id"`
	DisplayName string `json:"display_name"`
}

func (s *Server) handleGetInboxTree(c *gin.Context) {
	user := auth.CurrentUser(c)
	excludedSimChIDs := s.excludedSimChannelIDs()

	var contacts []model.Contact
	q := s.db.Select("id", "is_group", "owner_user_id", "first_source_channel_id", "qual_status", "ai_takeover")
	q = inbox.ScopeVisibleContacts(q, user, excludedSimChIDs)
	q.Find(&contacts)

	simEnabled := s.isSandboxSimEnabled()
	hiddenContacts := map[uint]bool{}
	if !simEnabled {
		if simChIDs := s.sandboxSimChannelIDSet(); len(simChIDs) > 0 {
			hiddenContacts = s.pureSandboxSimContactIDSet(simChIDs)
		}
	}

	groupIDs := make([]uint, 0)
	for _, ct := range contacts {
		if !hiddenContacts[ct.ID] && ct.IsGroup {
			groupIDs = append(groupIDs, ct.ID)
		}
	}
	groupAccessMap := inbox.LoadGroupAccessMap(s.db, groupIDs, excludedSimChIDs)

	var allCount, mineCount, groupCount, aiCount, poolUnassigned, poolKey, poolValid, poolNurture, poolInvalid int64
	seatContactCounts := make(map[uint]int64)

	for _, ct := range contacts {
		if hiddenContacts[ct.ID] {
			continue
		}
		allCount++
		if ct.AITakeover {
			aiCount++
		}
		if ct.IsGroup {
			groupCount++
			if ct.OwnerUserID == nil {
				poolUnassigned++
			}
			var participants []uint
			if meta, ok := groupAccessMap[ct.ID]; ok {
				participants = meta.ParticipantUserIDs(ct.OwnerUserID)
			} else if ct.OwnerUserID != nil && *ct.OwnerUserID != 0 {
				participants = []uint{*ct.OwnerUserID}
			}
			for _, uid := range participants {
				seatContactCounts[uid]++
				if uid == user.ID {
					mineCount++
				}
			}
			continue
		}
		qual := model.NormalizeQualStatus(ct.QualStatus)
		isNoisePool := qual == model.QualNurture || qual == model.QualInvalid
		if ct.OwnerUserID != nil {
			seatContactCounts[*ct.OwnerUserID]++
			if *ct.OwnerUserID == user.ID && !isNoisePool {
				mineCount++
			}
		}
		switch qual {
		case model.QualKey:
			poolKey++
		case model.QualValid:
			poolValid++
		case model.QualNurture:
			poolNurture++
		case model.QualInvalid:
			poolInvalid++
		}
		if ct.OwnerUserID == nil && !isNoisePool {
			poolUnassigned++
		}
	}

	var users []model.User
	uq := s.db.Where("is_active = ?", true).Order("id asc")
	if user.Role != model.RoleAdmin {
		uq = uq.Where("id = ?", user.ID)
	}
	uq.Find(&users)

	type privMeta struct {
		has          bool
		online       bool
		name         string
		avatarURL    string
		avatarOnline bool
	}
	privByUser := make(map[uint]privMeta)
	var privChannels []model.WAChannel
	s.db.Where("share_mode = ?", model.ShareModePrivate).Order("id asc").Find(&privChannels)
	privChannels = s.filterVisibleChannels(privChannels)
	for _, ch := range privChannels {
		if ch.OwnerUserID == nil {
			continue
		}
		pm := privByUser[*ch.OwnerUserID]
		pm.has = true
		online := ch.Status == model.ChannelStatusOnline
		if online {
			pm.online = true
		}
		if pm.name == "" {
			pm.name = ch.Name
		}
		if av := strings.TrimSpace(ch.AvatarURL); av != "" {
			if pm.avatarURL == "" || (!pm.avatarOnline && online) {
				pm.avatarURL = av
				pm.avatarOnline = online
			}
		}
		privByUser[*ch.OwnerUserID] = pm
	}

	seats := make([]inboxSeatNode, 0, len(users))
	for _, u := range users {
		grp := strings.TrimSpace(u.GroupName)
		if grp == "" {
			if u.Role == model.RoleAdmin {
				grp = "管理督导组"
			} else {
				grp = "一线销售组"
			}
		}
		pm := privByUser[u.ID]
		effectiveAvatar := strings.TrimSpace(u.AvatarURL)
		if effectiveAvatar == "" {
			effectiveAvatar = pm.avatarURL
		}
		seats = append(seats, inboxSeatNode{
			UserID:               u.ID,
			DisplayName:          u.DisplayName,
			Username:             u.Username,
			Role:                 u.Role,
			GroupName:            grp,
			AvatarURL:            effectiveAvatar,
			ContactCount:         seatContactCounts[u.ID],
			HasPrivateChannel:    pm.has,
			PrivateChannelOnline: pm.online,
			PrivateChannelName:   pm.name,
		})
	}

	var adminUsers []model.User
	s.db.Select("id", "display_name", "username").
		Where("is_active = ? AND role = ?", true, model.RoleAdmin).
		Order("id asc").
		Find(&adminUsers)
	admins := make([]inboxAdminNode, 0, len(adminUsers))
	for _, au := range adminUsers {
		name := strings.TrimSpace(au.DisplayName)
		if name == "" {
			name = strings.TrimSpace(au.Username)
		}
		admins = append(admins, inboxAdminNode{
			UserID:      au.ID,
			DisplayName: name,
		})
	}

	c.JSON(http.StatusOK, gin.H{
		"pool_counts": gin.H{
			"all":             allCount,
			"mine":            mineCount,
			"groups":          groupCount,
			"ai_takeover":     aiCount,
			"pool_unassigned": poolUnassigned,
			"pool_key":        poolKey,
			"pool_valid":      poolValid,
			"pool_nurture":    poolNurture,
			"pool_invalid":    poolInvalid,
		},
		"seats":  seats,
		"admins": admins,
	})
}

type createFollowUpReq struct {
	Content   string `json:"content" binding:"required"`
	EntryType string `json:"entry_type"`
}

func (s *Server) handleCreateContactFollowUp(c *gin.Context) {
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
		c.JSON(http.StatusForbidden, gin.H{"error": "无权为他人名下客户记录跟进"})
		return
	}

	var req createFollowUpReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请填写跟进内容"})
		return
	}
	clean := strings.TrimSpace(req.Content)
	if clean == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "跟进内容不能为空"})
		return
	}
	if len([]rune(clean)) > 1000 {
		clean = string([]rune(clean)[:1000])
	}

	now := time.Now()
	entryType := "manual"
	if strings.ToLower(strings.TrimSpace(req.EntryType)) == "whisper" {
		entryType = "whisper"
	}
	item := model.ContactFollowUp{
		ContactID:    contact.ID,
		AuthorUserID: &user.ID,
		AuthorName:   user.DisplayName,
		EntryType:    entryType,
		Content:      clean,
		CreatedAt:    now,
	}
	if err := s.db.Create(&item).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "保存跟进记录失败"})
		return
	}
	_ = s.db.Model(&contact).Update("updated_at", now).Error

	payload := map[string]any{
		"contact_id":    contact.ID,
		"contact_name":  contact.DisplayName,
		"owner_user_id": contact.OwnerUserID,
		"author_role":   user.Role,
		"follow_up":     item,
	}
	targets := s.collectContactNotifyTargets(contact, &user.ID)
	s.hub.SendToUsers(targets, true, "contact.followup", payload)

	c.JSON(http.StatusCreated, gin.H{"follow_up": item})
}

type poolActionReq struct {
	Action       string `json:"action" binding:"required"` // release | claim | move
	TargetPool   string `json:"target_pool"`               // pool_unassigned | pool_key | pool_valid | pool_nurture | pool_invalid
	ReleaseOwner *bool  `json:"release_owner"`
}

const (
	poolTargetUnassigned = "pool_unassigned"
	poolTargetKey        = "pool_key"
	poolTargetValid      = "pool_valid"
	poolTargetNurture    = "pool_nurture"
	poolTargetInvalid    = "pool_invalid"
)

func (s *Server) clearMainChannelConversationOwners(contactID uint) {
	var mainIDs []uint
	s.db.Model(&model.WAChannel{}).Where("share_mode = ?", model.ShareModeMain).Pluck("id", &mainIDs)
	if len(mainIDs) > 0 {
		_ = s.db.Model(&model.Conversation{}).
			Where("contact_id = ? AND channel_id IN ?", contactID, mainIDs).
			Update("assigned_user_id", nil).Error
	}
}

func (s *Server) handleContactPoolAction(c *gin.Context) {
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

	var req poolActionReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请指定流转池操作类型"})
		return
	}

	now := time.Now()
	action := strings.ToLower(strings.TrimSpace(req.Action))
	targetPool := strings.ToLower(strings.TrimSpace(req.TargetPool))
	if targetPool == "pool_pending" {
		targetPool = poolTargetNurture
	}
	isLegacyRelease := action == "release"
	if isLegacyRelease {
		action = "move"
		targetPool = poolTargetUnassigned
	}

	var logContent string
	var respMsg string
	var broadcastAction string
	var broadcastTarget string

	switch action {
	case "move":
		if contact.IsGroup {
			if user.Role != model.RoleAdmin && (contact.OwnerUserID == nil || *contact.OwnerUserID != user.ID) {
				c.JSON(http.StatusForbidden, gin.H{"error": "仅管理员或群主负责人可将群聊移入公海"})
				return
			}
		} else if isLegacyRelease {
			if user.Role != model.RoleAdmin && (contact.OwnerUserID == nil || *contact.OwnerUserID != user.ID) {
				c.JSON(http.StatusForbidden, gin.H{"error": "无权将他人名下客户退回公海"})
				return
			}
		} else if user.Role != model.RoleAdmin && contact.OwnerUserID != nil && *contact.OwnerUserID != user.ID {
			c.JSON(http.StatusForbidden, gin.H{"error": "无权将他人名下客户移入流转池"})
			return
		}
		if contact.IsGroup && targetPool != poolTargetUnassigned {
			c.JSON(http.StatusBadRequest, gin.H{"error": "WhatsApp 群组会话不参与单客线索池分类，仅支持认领、指派或退回待分配公海"})
			return
		}

		qual := model.NormalizeQualStatus(contact.QualStatus)
		hadOwner := contact.OwnerUserID != nil
		updates := map[string]any{
			"updated_at": now,
		}
		releaseOwner := false

		switch targetPool {
		case poolTargetUnassigned:
			releaseOwner = true
			updates["owner_user_id"] = nil
			contact.OwnerUserID = nil
			if qual == model.QualInvalid || qual == model.QualNurture {
				contact.QualStatus = model.QualUnprocessed
				updates["qual_status"] = model.QualUnprocessed
			} else {
				contact.QualStatus = qual
			}
			if isLegacyRelease {
				logContent = fmt.Sprintf("「%s」将客户退回待分配公海池", user.DisplayName)
				respMsg = "客户已释放至待分配公海池"
				broadcastAction = "release"
			} else {
				if hadOwner {
					logContent = fmt.Sprintf("「%s」将客户移入待分配公海（已释放坐席归属）", user.DisplayName)
				} else {
					logContent = fmt.Sprintf("「%s」将客户移入待分配公海", user.DisplayName)
				}
				respMsg = "客户已移入待分配公海"
				broadcastAction = "move"
			}
			broadcastTarget = poolTargetUnassigned

		case poolTargetKey:
			releaseOwner = req.ReleaseOwner != nil && *req.ReleaseOwner
			contact.QualStatus = model.QualKey
			updates["qual_status"] = model.QualKey
			if releaseOwner {
				updates["owner_user_id"] = nil
				contact.OwnerUserID = nil
			}
			if hadOwner && releaseOwner {
				logContent = fmt.Sprintf("「%s」将客户归入重点客户池（已同时释放归属）", user.DisplayName)
				respMsg = "客户已移入重点客户池并释放归属"
			} else if hadOwner {
				logContent = fmt.Sprintf("「%s」将客户归入重点客户池（保留当前归属）", user.DisplayName)
				respMsg = "客户已移入重点客户池"
			} else {
				logContent = fmt.Sprintf("「%s」将客户归入重点客户池", user.DisplayName)
				respMsg = "客户已移入重点客户池"
			}
			broadcastAction = "move"
			broadcastTarget = poolTargetKey

		case poolTargetValid:
			releaseOwner = req.ReleaseOwner != nil && *req.ReleaseOwner
			contact.QualStatus = model.QualValid
			updates["qual_status"] = model.QualValid
			if releaseOwner {
				updates["owner_user_id"] = nil
				contact.OwnerUserID = nil
			}
			if hadOwner && releaseOwner {
				logContent = fmt.Sprintf("「%s」将客户归入有效跟进池（已同时释放归属）", user.DisplayName)
				respMsg = "客户已移入有效跟进池并释放归属"
			} else if hadOwner {
				logContent = fmt.Sprintf("「%s」将客户归入有效跟进池（保留当前归属）", user.DisplayName)
				respMsg = "客户已移入有效跟进池"
			} else {
				logContent = fmt.Sprintf("「%s」将客户归入有效跟进池", user.DisplayName)
				respMsg = "客户已移入有效跟进池"
			}
			broadcastAction = "move"
			broadcastTarget = poolTargetValid

		case poolTargetNurture:
			releaseOwner = req.ReleaseOwner != nil && *req.ReleaseOwner
			contact.QualStatus = model.QualNurture
			updates["qual_status"] = model.QualNurture
			if releaseOwner {
				updates["owner_user_id"] = nil
				contact.OwnerUserID = nil
			}
			if hadOwner && releaseOwner {
				logContent = fmt.Sprintf("「%s」将客户移入待培育池（已从主列表降噪并释放归属）", user.DisplayName)
				respMsg = "客户已移入待培育池并释放归属"
			} else if hadOwner {
				logContent = fmt.Sprintf("「%s」将客户移入待培育池（已从主列表降噪，保留归属）", user.DisplayName)
				respMsg = "客户已移入待培育池（已从我的会话降噪）"
			} else {
				logContent = fmt.Sprintf("「%s」将客户移入待培育池", user.DisplayName)
				respMsg = "客户已移入待培育池"
			}
			broadcastAction = "move"
			broadcastTarget = poolTargetNurture

		case poolTargetInvalid:
			releaseOwner = true
			if req.ReleaseOwner != nil {
				releaseOwner = *req.ReleaseOwner
			}
			contact.QualStatus = model.QualInvalid
			updates["qual_status"] = model.QualInvalid
			if releaseOwner {
				updates["owner_user_id"] = nil
				contact.OwnerUserID = nil
			}
			if hadOwner && releaseOwner {
				logContent = fmt.Sprintf("「%s」将客户移入无效线索池（已释放坐席归属）", user.DisplayName)
				respMsg = "客户已移入无效线索池并释放归属"
			} else if hadOwner {
				logContent = fmt.Sprintf("「%s」将客户移入无效线索池（保留当前归属）", user.DisplayName)
				respMsg = "客户已移入无效线索池"
			} else {
				logContent = fmt.Sprintf("「%s」将客户移入无效线索池", user.DisplayName)
				respMsg = "客户已移入无效线索池"
			}
			broadcastAction = "move"
			broadcastTarget = poolTargetInvalid

		default:
			c.JSON(http.StatusBadRequest, gin.H{"error": "无效的目标流转池: " + req.TargetPool})
			return
		}

		if err := s.db.Model(&contact).Updates(updates).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "流转池状态更新失败"})
			return
		}
		if releaseOwner {
			if hadOwner {
				s.clearMainChannelConversationOwners(contact.ID)
			}
			if contact.IsGroup {
				_ = s.db.Where("contact_id = ?", contact.ID).Delete(&model.ContactCollaborator{}).Error
			}
		}

	case "claim":
		if contact.OwnerUserID != nil && *contact.OwnerUserID != user.ID && user.Role != model.RoleAdmin {
			c.JSON(http.StatusConflict, gin.H{"error": "该客户已被其他坐席认领"})
			return
		}
		prevQual := model.NormalizeQualStatus(contact.QualStatus)

		uid := user.ID
		updates := map[string]any{
			"owner_user_id": uid,
			"updated_at":    now,
		}
		if prevQual == model.QualInvalid || prevQual == model.QualNurture {
			contact.QualStatus = model.QualUnprocessed
			updates["qual_status"] = model.QualUnprocessed
		}

		if err := s.db.Model(&contact).Updates(updates).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "认领客户失败"})
			return
		}
		contact.OwnerUserID = &uid
		if contact.IsGroup {
			_ = s.db.Where("contact_id = ? AND user_id = ?", contact.ID, uid).Delete(&model.ContactCollaborator{}).Error
		}

		var sharedOrOwnIDs []uint
		s.db.Model(&model.WAChannel{}).
			Where("share_mode = ? OR owner_user_id = ?", model.ShareModeMain, user.ID).
			Pluck("id", &sharedOrOwnIDs)
		if len(sharedOrOwnIDs) > 0 {
			_ = s.db.Model(&model.Conversation{}).
				Where("contact_id = ? AND channel_id IN ?", contact.ID, sharedOrOwnIDs).
				Update("assigned_user_id", user.ID).Error
		}

		if prevQual == model.QualInvalid {
			logContent = fmt.Sprintf("「%s」从无效线索池捞回并认领了该客户", user.DisplayName)
			respMsg = fmt.Sprintf("已从无效线索池捞回并认领至「%s」名下", user.DisplayName)
		} else if prevQual == model.QualNurture {
			logContent = fmt.Sprintf("「%s」从待培育池认领激活了该客户", user.DisplayName)
			respMsg = fmt.Sprintf("已从待培育池认领激活至「%s」名下", user.DisplayName)
		} else {
			logContent = fmt.Sprintf("「%s」从公海认领了该客户", user.DisplayName)
			respMsg = fmt.Sprintf("已认领客户至「%s」名下", user.DisplayName)
		}
		broadcastAction = "claim"

	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": "不支持的流转池操作: " + req.Action})
		return
	}

	s.recordContactFollowUp(contact.ID, &user.ID, user.DisplayName, "system", logContent)

	s.hub.BroadcastAll("contact.pool", map[string]any{
		"contact_id":  contact.ID,
		"action":      broadcastAction,
		"target_pool": broadcastTarget,
	})

	respContact := contact
	respContact.PrimaryPhone = masker.MaskPhone(s.db, user.Role, contact.PrimaryPhone)
	respContact.Email = masker.MaskEmail(s.db, user.Role, contact.Email)
	if contact.GroupJID != "" {
		respContact.GroupJID = masker.MaskIdentityValueWithEnabled(masker.IsMaskingEnabled(s.db, user.Role), "wa_group", contact.GroupJID)
	}
	c.JSON(http.StatusOK, gin.H{
		"contact": respContact,
		"message": respMsg,
	})
}

type updateGroupCollaboratorsReq struct {
	CollaboratorUserIDs []uint `json:"collaborator_user_ids"`
}

func (s *Server) handleUpdateGroupCollaborators(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的群会话 ID"})
		return
	}
	user := auth.CurrentUser(c)

	var contact model.Contact
	if err := s.db.First(&contact, id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "群会话不存在"})
		return
	}
	if !contact.IsGroup {
		c.JSON(http.StatusBadRequest, gin.H{"error": "仅 WhatsApp 群聊支持配置协作成员"})
		return
	}

	if user.Role != model.RoleAdmin {
		if contact.OwnerUserID == nil {
			c.JSON(http.StatusForbidden, gin.H{"error": "请先点击「接入会话」认领成为群主负责人后，再添加协作成员"})
			return
		}
		if *contact.OwnerUserID != user.ID {
			c.JSON(http.StatusForbidden, gin.H{"error": "仅管理员或当前群主负责人可管理群协作成员"})
			return
		}
	}

	var req updateGroupCollaboratorsReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "协作成员参数格式错误"})
		return
	}

	seenInput := make(map[uint]struct{}, len(req.CollaboratorUserIDs))
	uniqInputIDs := make([]uint, 0, len(req.CollaboratorUserIDs))
	for _, uid := range req.CollaboratorUserIDs {
		if uid == 0 {
			continue
		}
		if _, ok := seenInput[uid]; !ok {
			seenInput[uid] = struct{}{}
			uniqInputIDs = append(uniqInputIDs, uid)
		}
	}

	validUsersByID := make(map[uint]model.User)
	if len(uniqInputIDs) > 0 {
		var rows []model.User
		s.db.Where("id IN ? AND is_active = ? AND role != ?", uniqInputIDs, true, model.RoleAdmin).Find(&rows)
		for _, r := range rows {
			validUsersByID[r.ID] = r
		}
	}

	validUsers := make([]model.User, 0, len(uniqInputIDs))
	for _, uid := range uniqInputIDs {
		if u, ok := validUsersByID[uid]; ok {
			validUsers = append(validUsers, u)
		}
	}

	now := time.Now()
	var autoAssignedOwner *model.User
	collabUsers := validUsers
	if contact.OwnerUserID == nil && len(validUsers) > 0 {
		ownerCopy := validUsers[0]
		autoAssignedOwner = &ownerCopy
		uid := ownerCopy.ID
		contact.OwnerUserID = &uid
		collabUsers = validUsers[1:]
	} else if contact.OwnerUserID != nil {
		filtered := make([]model.User, 0, len(validUsers))
		for _, u := range validUsers {
			if u.ID != *contact.OwnerUserID {
				filtered = append(filtered, u)
			}
		}
		collabUsers = filtered
	}

	if err := s.db.Transaction(func(tx *gorm.DB) error {
		if autoAssignedOwner != nil {
			if err := tx.Model(&contact).Updates(map[string]any{
				"owner_user_id": autoAssignedOwner.ID,
				"updated_at":    now,
			}).Error; err != nil {
				return err
			}
			var sharedOrOwnIDs []uint
			tx.Model(&model.WAChannel{}).
				Where("share_mode = ? OR owner_user_id = ?", model.ShareModeMain, autoAssignedOwner.ID).
				Pluck("id", &sharedOrOwnIDs)
			if len(sharedOrOwnIDs) > 0 {
				if err := tx.Model(&model.Conversation{}).
					Where("contact_id = ? AND channel_id IN ?", contact.ID, sharedOrOwnIDs).
					Update("assigned_user_id", autoAssignedOwner.ID).Error; err != nil {
					return err
				}
			}
		} else {
			if err := tx.Model(&contact).Update("updated_at", now).Error; err != nil {
				return err
			}
		}

		if err := tx.Where("contact_id = ?", contact.ID).Delete(&model.ContactCollaborator{}).Error; err != nil {
			return err
		}
		for _, cu := range collabUsers {
			row := model.ContactCollaborator{
				ContactID:     contact.ID,
				UserID:        cu.ID,
				AddedByUserID: &user.ID,
				CreatedAt:     now,
			}
			if err := tx.Create(&row).Error; err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "更新群协作成员失败：" + err.Error()})
		return
	}

	collabNames := make([]string, 0, len(collabUsers))
	for _, cu := range collabUsers {
		name := strings.TrimSpace(cu.DisplayName)
		if name == "" {
			name = cu.Username
		}
		collabNames = append(collabNames, name)
	}
	var logContent string
	if autoAssignedOwner != nil {
		ownerName := strings.TrimSpace(autoAssignedOwner.DisplayName)
		if ownerName == "" {
			ownerName = autoAssignedOwner.Username
		}
		if len(collabNames) > 0 {
			logContent = fmt.Sprintf("「%s」将群主负责人设为「%s」，并设置协作成员：%s", user.DisplayName, ownerName, strings.Join(collabNames, "、"))
		} else {
			logContent = fmt.Sprintf("「%s」将群主负责人设为「%s」", user.DisplayName, ownerName)
		}
	} else if len(collabNames) > 0 {
		logContent = fmt.Sprintf("「%s」更新了群协作成员：%s", user.DisplayName, strings.Join(collabNames, "、"))
	} else {
		logContent = fmt.Sprintf("「%s」清空了额外群协作成员", user.DisplayName)
	}
	s.recordContactFollowUp(contact.ID, &user.ID, user.DisplayName, "system", logContent)

	if autoAssignedOwner != nil {
		s.hub.BroadcastAll("contact.pool", map[string]any{
			"contact_id": contact.ID,
			"action":     "claim",
		})
	}
	s.hub.BroadcastAll("contact.collaborators", map[string]any{
		"contact_id":    contact.ID,
		"owner_user_id": contact.OwnerUserID,
	})

	accessMap := inbox.LoadGroupAccessMap(s.db, []uint{contact.ID}, s.excludedSimChannelIDs())
	meta := accessMap[contact.ID]
	collaborators := meta.Collaborators
	if collaborators == nil {
		collaborators = []inbox.GroupCollaboratorView{}
	}
	collaboratorUserIDs := meta.ManualUserIDs
	if collaboratorUserIDs == nil {
		collaboratorUserIDs = []uint{}
	}
	privateJoinedUserIDs := meta.PrivateJoinedUserIDs
	if privateJoinedUserIDs == nil {
		privateJoinedUserIDs = []uint{}
	}
	participantUserIDs := meta.ParticipantUserIDs(contact.OwnerUserID)
	if participantUserIDs == nil {
		participantUserIDs = []uint{}
	}

	c.JSON(http.StatusOK, gin.H{
		"contact_id":              contact.ID,
		"owner_user_id":           contact.OwnerUserID,
		"collaborators":           collaborators,
		"collaborator_user_ids":   collaboratorUserIDs,
		"private_joined_user_ids": privateJoinedUserIDs,
		"participant_user_ids":    participantUserIDs,
		"message":                 "群协作成员已更新",
	})
}
