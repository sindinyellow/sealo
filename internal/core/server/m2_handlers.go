package server

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/sindinyellow/sealo/internal/core/ai"
	"github.com/sindinyellow/sealo/internal/core/auth"
	"github.com/sindinyellow/sealo/internal/core/inbox"
	"github.com/sindinyellow/sealo/internal/core/masker"
	"github.com/sindinyellow/sealo/internal/core/wa"
	"github.com/sindinyellow/sealo/internal/model"
)

// canChannelReachContact reports whether a WhatsApp channel can message a customer under platform rules
// (expects unmasked raw contact & identities).
func (s *Server) canChannelReachContact(
	contact model.Contact,
	idents []model.ContactIdentity,
	convMap map[uint]model.Conversation,
	msgCountByCh map[uint]int,
	ch model.WAChannel,
) (bool, string) {
	return inbox.CanChannelReachContact(contact, idents, convMap, msgCountByCh, ch)
}

func (s *Server) handleConnectChannel(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的通道 ID"})
		return
	}

	var ch model.WAChannel
	if err := s.db.First(&ch, id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "通道不存在"})
		return
	}

	if ch.ChannelType == model.ChannelTypeWABAAPI {
		if err := s.verifyAndActivateWABAChannel(c.Request.Context(), &ch); err != nil {
			ch.PopulateAdminWABAView()
			c.JSON(http.StatusBadGateway, gin.H{
				"error":   err.Error(),
				"channel": ch,
			})
			return
		}
		ch.PopulateAdminWABAView()
		c.JSON(http.StatusOK, gin.H{
			"status":  ch.Status,
			"qr_data": "",
			"channel": ch,
		})
		return
	}

	if s.waMgr == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "WhatsApp 引擎未初始化"})
		return
	}

	qrData, status, err := s.waMgr.StartOrPairChannel(uint(id))
	if err != nil {
		_ = s.db.First(&ch, id)
		ch.PopulateAdminWABAView()
		c.JSON(http.StatusBadGateway, gin.H{
			"error":   err.Error(),
			"channel": ch,
		})
		return
	}

	_ = s.db.First(&ch, id)
	ch.PopulateAdminWABAView()
	c.JSON(http.StatusOK, gin.H{
		"status":  status,
		"qr_data": qrData,
		"channel": ch,
	})
}

func (s *Server) handleGetChannelQR(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的通道 ID"})
		return
	}
	var ch model.WAChannel
	_ = s.db.First(&ch, id)
	qr := ""
	if s.waMgr != nil {
		qr = s.waMgr.GetLatestQR(uint(id))
	}
	ch.PopulateAdminWABAView()
	c.JSON(http.StatusOK, gin.H{
		"qr_data": qr,
		"channel": ch,
	})
}

type updateChannelReq struct {
	Name              *string `json:"name"`
	ChannelType       *string `json:"channel_type"`
	ShareMode         *string `json:"share_mode"`
	Phone             *string `json:"phone"`
	ProxyURL          *string `json:"proxy_url"`
	OwnerUserID       *uint   `json:"owner_user_id"`
	WABAPhoneNumberID *string `json:"waba_phone_number_id"`
	WABABusinessID    *string `json:"waba_business_id"`
	WABAAccessToken   *string `json:"waba_access_token"`
	WABAVerifyToken   *string `json:"waba_verify_token"`
	WABAAppSecret     *string `json:"waba_app_secret"`
	WABABaseURL       *string `json:"waba_base_url"`
}

func (s *Server) handleUpdateChannel(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的通道 ID"})
		return
	}
	var ch model.WAChannel
	if err := s.db.First(&ch, id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "通道不存在"})
		return
	}

	var req updateChannelReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请求格式错误"})
		return
	}

	oldType := ch.ChannelType
	if req.ChannelType != nil {
		nextType := strings.TrimSpace(*req.ChannelType)
		switch nextType {
		case model.ChannelTypePersonalQR, model.ChannelTypeWABAAPI:
			ch.ChannelType = nextType
		}
	}

	oldProxy := strings.TrimSpace(ch.ProxyURL)
	proxyChanged := false
	isOnline := false
	if ch.ChannelType == model.ChannelTypePersonalQR {
		isOnline = s.waMgr != nil && s.waMgr.IsChannelConnected(ch.ID)
	}

	if req.ProxyURL != nil {
		newProxy := strings.TrimSpace(*req.ProxyURL)
		if _, err := wa.ValidateProxyURL(newProxy); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		if newProxy != oldProxy {
			// When channel is currently live-connected (or switching proxy on API), pre-probe new proxy BEFORE modifying DB!
			if (isOnline || ch.ChannelType == model.ChannelTypeWABAAPI) && newProxy != "" {
				if err := wa.ProbeProxy(c.Request.Context(), newProxy, 5*time.Second); err != nil {
					c.JSON(http.StatusBadGateway, gin.H{
						"error": fmt.Sprintf("新代理探测未通过，已保留原连接不断开：%v", err),
					})
					return
				}
			}
			ch.ProxyURL = newProxy
			ch.CircuitState = model.CircuitClosed
			ch.CircuitReason = ""
			proxyChanged = true
		}
	}

	if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
		ch.Name = strings.TrimSpace(*req.Name)
	}
	if req.Phone != nil {
		ch.Phone = strings.TrimSpace(*req.Phone)
	}
	if req.ShareMode != nil && (*req.ShareMode == model.ShareModeMain || *req.ShareMode == model.ShareModePrivate) {
		ch.ShareMode = *req.ShareMode
		if ch.ShareMode == model.ShareModeMain {
			ch.OwnerUserID = nil
		}
	}
	if req.OwnerUserID != nil && ch.ShareMode == model.ShareModePrivate {
		if *req.OwnerUserID == 0 {
			ch.OwnerUserID = nil
		} else {
			ch.OwnerUserID = req.OwnerUserID
		}
	}

	if req.WABAPhoneNumberID != nil {
		ch.WABAPhoneNumberID = strings.TrimSpace(*req.WABAPhoneNumberID)
	}
	if req.WABABusinessID != nil {
		ch.WABABusinessID = strings.TrimSpace(*req.WABABusinessID)
	}
	if req.WABAAccessToken != nil {
		tok := strings.TrimSpace(*req.WABAAccessToken)
		if tok != "" && !strings.Contains(tok, "****") {
			ch.WABAAccessToken = tok
		}
	}
	if req.WABAVerifyToken != nil && strings.TrimSpace(*req.WABAVerifyToken) != "" {
		ch.WABAVerifyToken = strings.TrimSpace(*req.WABAVerifyToken)
	}
	if req.WABAAppSecret != nil {
		sec := strings.TrimSpace(*req.WABAAppSecret)
		if sec == "__CLEAR__" {
			ch.WABAAppSecret = ""
		} else if sec != "" {
			ch.WABAAppSecret = sec
		}
	}
	if req.WABABaseURL != nil {
		if strings.TrimSpace(*req.WABABaseURL) == "" {
			ch.WABABaseURL = wa.DefaultWABABaseURL
		} else {
			ch.WABABaseURL = wa.ResolveWABABaseURL(*req.WABABaseURL)
		}
	}

	switch ch.ChannelType {
	case model.ChannelTypeWABAAPI:
		if strings.TrimSpace(ch.WABAPhoneNumberID) == "" || strings.TrimSpace(ch.WABAAccessToken) == "" {
			if ch.DeviceNote != model.DeviceNoteSandboxLab {
				c.JSON(http.StatusBadRequest, gin.H{"error": "切换为官方 Cloud API 时必须填写 Phone Number ID 与 Access Token"})
				return
			}
		}
		if strings.TrimSpace(ch.WABAVerifyToken) == "" {
			ch.WABAVerifyToken = generateVerifyToken()
		}
		if strings.TrimSpace(ch.WABABaseURL) == "" {
			ch.WABABaseURL = wa.DefaultWABABaseURL
		}
		if ch.CircuitState == model.CircuitClosed {
			ch.Status = model.ChannelStatusOnline
		}
		if oldType != model.ChannelTypeWABAAPI {
			if s.waMgr != nil {
				s.waMgr.StopChannel(ch.ID)
			}
		}
	default: // ChannelTypePersonalQR
		if oldType != model.ChannelTypePersonalQR {
			if ch.JID == "" {
				ch.Status = model.ChannelStatusQRWait
			}
		}
	}

	if err := s.db.Save(&ch).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "保存通道配置失败"})
		return
	}

	reconnected := false
	if ch.ChannelType == model.ChannelTypePersonalQR && proxyChanged && s.waMgr != nil {
		if isOnline {
			// Hot-switch active live channel onto the newly probed proxy tunnel
			if _, _, recErr := s.waMgr.StartOrPairChannel(ch.ID); recErr != nil {
				_ = s.db.First(&ch, id)
				ch.PopulateAdminWABAView()
				c.JSON(http.StatusBadGateway, gin.H{
					"error":   fmt.Sprintf("代理配置已保存，但切换隧道重连失败：%v", recErr),
					"channel": ch,
				})
				return
			}
			reconnected = true
			_ = s.db.First(&ch, id)
		} else if strings.TrimSpace(ch.JID) != "" && ch.DeviceNote != model.DeviceNoteSandboxLab {
			// Offline/tripped paired channel: if the new proxy is reachable right now, auto-recover connection
			if ch.ProxyURL == "" || wa.ProbeProxy(c.Request.Context(), ch.ProxyURL, 3*time.Second) == nil {
				if _, _, recErr := s.waMgr.StartOrPairChannel(ch.ID); recErr == nil {
					reconnected = true
					_ = s.db.First(&ch, id)
				}
			}
		} else {
			s.waMgr.StopChannel(ch.ID)
		}
	}

	ch.PopulateAdminWABAView()
	s.hub.BroadcastAdmins("channel.updated", ch)
	c.JSON(http.StatusOK, gin.H{
		"channel":     ch,
		"reconnected": reconnected,
	})
}

func (s *Server) handleListAlerts(c *gin.Context) {
	var alerts []model.RiskAlert
	s.db.Order("id desc").Limit(100).Find(&alerts)
	c.JSON(http.StatusOK, gin.H{"alerts": alerts})
}

func (s *Server) handleResolveAlert(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的告警 ID"})
		return
	}
	user := auth.CurrentUser(c)
	now := time.Now()
	s.db.Model(&model.RiskAlert{}).Where("id = ?", id).Updates(map[string]any{
		"is_resolved":         true,
		"resolved_by_user_id": user.ID,
		"resolved_at":         &now,
	})
	c.JSON(http.StatusOK, gin.H{"resolved": true})
}

func (s *Server) handleListContacts(c *gin.Context) {
	user := auth.CurrentUser(c)
	scope := strings.ToLower(strings.TrimSpace(c.Query("scope")))
	excludedSimChIDs := s.excludedSimChannelIDs()
	var contacts []model.Contact
	q := s.db.Order("is_pinned desc, updated_at desc")
	if scope == "crm" {
		q = q.Where("is_crm_archived = ? AND is_group = ?", true, false)
	}
	chatType := strings.ToLower(strings.TrimSpace(c.Query("chat_type")))
	if chatType == "group" {
		q = q.Where("is_group = ?", true)
	} else if chatType == "direct" {
		q = q.Where("is_group = ?", false)
	}
	q = inbox.ScopeVisibleContacts(q, user, excludedSimChIDs)
	q.Find(&contacts)

	var channels []model.WAChannel
	s.db.Find(&channels)
	simEnabled := s.isSandboxSimEnabled()
	simChIDs := map[uint]bool{}
	hiddenContacts := map[uint]bool{}
	mainChMap := map[uint]bool{}
	privChMap := map[uint]bool{}
	wabaChMap := map[uint]bool{}
	chTypeMap := map[uint]string{}
	for _, ch := range channels {
		if !simEnabled && model.IsSandboxSimChannel(ch) {
			simChIDs[ch.ID] = true
			continue
		}
		chTypeMap[ch.ID] = ch.ChannelType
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

	type contactItem struct {
		model.Contact
		ChannelCount         int64                         `json:"channel_count"`
		UnreadCount          int64                         `json:"unread_count"`
		LastMsgPreview       string                        `json:"last_msg_preview"`
		LastMsgDirection     string                        `json:"last_msg_direction,omitempty"`
		LastMsgAt            string                        `json:"last_msg_at,omitempty"`
		LastMsgSentAt        string                        `json:"last_msg_sent_at,omitempty"`
		UnrepliedMinutes     int64                         `json:"unreplied_minutes"`
		LastChannelMode      string                        `json:"last_channel_mode,omitempty"`
		LastChannelType      string                        `json:"last_channel_type,omitempty"`
		HasSharedMain        bool                          `json:"has_shared_main"`
		HasPrivateChannel    bool                          `json:"has_private_channel"`
		HasWABAAPI           bool                          `json:"has_waba_api"`
		OwnerName            string                        `json:"owner_name,omitempty"`
		Collaborators        []inbox.GroupCollaboratorView `json:"collaborators,omitempty"`
		CollaboratorUserIDs  []uint                        `json:"collaborator_user_ids,omitempty"`
		PrivateJoinedUserIDs []uint                        `json:"private_joined_user_ids,omitempty"`
		ParticipantUserIDs   []uint                        `json:"participant_user_ids,omitempty"`
		LastWhisperID        uint                          `json:"last_whisper_id,omitempty"`
		LastWhisperAuthorID  *uint                         `json:"last_whisper_author_id,omitempty"`
		LastWhisperAuthor    string                        `json:"last_whisper_author,omitempty"`
		LastWhisperPreview   string                        `json:"last_whisper_preview,omitempty"`
		LastWhisperAt        string                        `json:"last_whisper_at,omitempty"`
	}

	cids := make([]uint, 0, len(contacts))
	groupIDs := make([]uint, 0)
	for _, ct := range contacts {
		if !hiddenContacts[ct.ID] {
			cids = append(cids, ct.ID)
			if ct.IsGroup {
				groupIDs = append(groupIDs, ct.ID)
			}
		}
	}
	groupAccessMap := inbox.LoadGroupAccessMap(s.db, groupIDs, excludedSimChIDs)
	whisperMap := make(map[uint]model.ContactFollowUp, len(cids))
	if len(cids) > 0 {
		var whispers []model.ContactFollowUp
		s.db.Where("contact_id IN ? AND entry_type = ?", cids, "whisper").
			Order("id desc").
			Find(&whispers)
		for _, w := range whispers {
			if _, exists := whisperMap[w.ContactID]; !exists {
				whisperMap[w.ContactID] = w
			}
		}
	}

	convByContact := make(map[uint][]model.Conversation, len(cids))
	latestMsgByContact := make(map[uint]model.Message, len(cids))
	if len(cids) > 0 {
		var allConvs []model.Conversation
		s.db.Where("contact_id IN ?", cids).Order("last_msg_at desc").Find(&allConvs)
		for _, cv := range allConvs {
			convByContact[cv.ContactID] = append(convByContact[cv.ContactID], cv)
		}

		subQuery := s.db.Model(&model.Message{}).
			Select("contact_id, MAX(sent_at) AS max_sent").
			Where("contact_id IN ? AND ack_status != ?", cids, "blocked").
			Group("contact_id")
		var latestMsgs []model.Message
		s.db.Table("messages AS m").
			Select("m.contact_id, m.direction, m.sent_at, m.channel_id").
			Joins("INNER JOIN (?) AS sub ON m.contact_id = sub.contact_id AND m.sent_at = sub.max_sent", subQuery).
			Where("m.ack_status != ?", "blocked").
			Order("m.id desc").
			Find(&latestMsgs)
		for _, lm := range latestMsgs {
			if _, exists := latestMsgByContact[lm.ContactID]; !exists {
				latestMsgByContact[lm.ContactID] = lm
			}
		}
	}

	maskEnabled := masker.IsMaskingEnabled(s.db, user.Role)
	now := time.Now()
	nowY, nowM, nowD := now.In(now.Location()).Date()

	out := make([]contactItem, 0, len(contacts))
	for _, ct := range contacts {
		if hiddenContacts[ct.ID] {
			continue
		}
		masked := ct
		masked.QualStatus = model.NormalizeQualStatus(masked.QualStatus)
		masked.PrimaryPhone = masker.MaskPhoneWithEnabled(maskEnabled, ct.PrimaryPhone)
		masked.Email = masker.MaskEmailWithEnabled(maskEnabled, ct.Email)
		if ct.GroupJID != "" {
			masked.GroupJID = masker.MaskIdentityValueWithEnabled(maskEnabled, "wa_group", ct.GroupJID)
		}

		convs := convByContact[ct.ID]
		var unread int64
		preview := ""
		lastAt := ""
		var lastSentAtTime time.Time
		hasMain := ct.FirstSourceChannelID != nil && mainChMap[*ct.FirstSourceChannelID]
		hasPriv := ct.FirstSourceChannelID != nil && privChMap[*ct.FirstSourceChannelID]
		hasWABA := ct.FirstSourceChannelID != nil && wabaChMap[*ct.FirstSourceChannelID]
		for i, cv := range convs {
			unread += int64(cv.UnreadCount)
			if mainChMap[cv.ChannelID] {
				hasMain = true
			}
			if privChMap[cv.ChannelID] {
				hasPriv = true
			}
			if wabaChMap[cv.ChannelID] {
				hasWABA = true
			}
			if i == 0 {
				preview = masker.MaskTextWithEnabled(maskEnabled, cv.LastMsgPreview)
				if cv.LastMsgAt != nil {
					lastSentAtTime = *cv.LastMsgAt
					localT := cv.LastMsgAt.In(now.Location())
					y, m, d := localT.Date()
					if y == nowY && m == nowM && d == nowD {
						lastAt = localT.Format("15:04")
					} else {
						lastAt = localT.Format("01/02 15:04")
					}
				}
			}
		}

		lastDir := ""
		var unrepliedMins int64
		lastChannelMode := ""
		lastChannelType := ""
		if len(convs) > 0 {
			if latestMsg, ok := latestMsgByContact[ct.ID]; ok && latestMsg.Direction != "" {
				lastDir = latestMsg.Direction
				if !latestMsg.SentAt.IsZero() && (lastSentAtTime.IsZero() || latestMsg.SentAt.After(lastSentAtTime)) {
					lastSentAtTime = latestMsg.SentAt
				}
				if latestMsg.Direction == "in" && !latestMsg.SentAt.IsZero() {
					if mins := int64(now.Sub(latestMsg.SentAt).Minutes()); mins > 0 {
						unrepliedMins = mins
					}
				}
				if privChMap[latestMsg.ChannelID] {
					lastChannelMode = model.ShareModePrivate
				} else if mainChMap[latestMsg.ChannelID] {
					lastChannelMode = model.ShareModeMain
				}
				lastChannelType = chTypeMap[latestMsg.ChannelID]
			}
		}
		lastMsgSentAt := ""
		if !lastSentAtTime.IsZero() {
			lastMsgSentAt = lastSentAtTime.Format(time.RFC3339Nano)
		}
		if lastChannelMode == "" && ct.FirstSourceChannelID != nil {
			if privChMap[*ct.FirstSourceChannelID] {
				lastChannelMode = model.ShareModePrivate
			} else if mainChMap[*ct.FirstSourceChannelID] {
				lastChannelMode = model.ShareModeMain
			}
		}
		if lastChannelType == "" && ct.FirstSourceChannelID != nil {
			lastChannelType = chTypeMap[*ct.FirstSourceChannelID]
		}

		ownerName := ""
		if ct.OwnerUserID != nil {
			ownerName = uMap[*ct.OwnerUserID]
		}

		var lastWhisperID uint
		var lastWhisperAuthorID *uint
		lastWhisperAuthor := ""
		lastWhisperPreview := ""
		lastWhisperAt := ""
		if w, ok := whisperMap[ct.ID]; ok {
			lastWhisperID = w.ID
			lastWhisperAuthorID = w.AuthorUserID
			lastWhisperAuthor = strings.TrimSpace(w.AuthorName)
			if lastWhisperAuthor == "" && w.AuthorUserID != nil {
				lastWhisperAuthor = uMap[*w.AuthorUserID]
			}
			wPreview := strings.TrimSpace(masker.MaskTextWithEnabled(maskEnabled, w.Content))
			if wRunes := []rune(wPreview); len(wRunes) > 60 {
				wPreview = string(wRunes[:60]) + "..."
			}
			lastWhisperPreview = wPreview
			if !w.CreatedAt.IsZero() {
				localT := w.CreatedAt.In(now.Location())
				y, m, d := localT.Date()
				if y == nowY && m == nowM && d == nowD {
					lastWhisperAt = localT.Format("15:04")
				} else {
					lastWhisperAt = localT.Format("01/02 15:04")
				}
			}
		}

		var collabs []inbox.GroupCollaboratorView
		var collabIDs, privJoinedIDs, participantIDs []uint
		if ct.IsGroup {
			if meta, ok := groupAccessMap[ct.ID]; ok {
				collabs = meta.Collaborators
				collabIDs = meta.ManualUserIDs
				privJoinedIDs = meta.PrivateJoinedUserIDs
				participantIDs = meta.ParticipantUserIDs(ct.OwnerUserID)
			} else if ct.OwnerUserID != nil && *ct.OwnerUserID != 0 {
				participantIDs = []uint{*ct.OwnerUserID}
			}
		} else if ct.OwnerUserID != nil && *ct.OwnerUserID != 0 {
			participantIDs = []uint{*ct.OwnerUserID}
		}

		out = append(out, contactItem{
			Contact:              masked,
			ChannelCount:         int64(len(convs)),
			UnreadCount:          unread,
			LastMsgPreview:       preview,
			LastMsgDirection:     lastDir,
			LastMsgAt:            lastAt,
			LastMsgSentAt:        lastMsgSentAt,
			UnrepliedMinutes:     unrepliedMins,
			LastChannelMode:      lastChannelMode,
			LastChannelType:      lastChannelType,
			HasSharedMain:        hasMain,
			HasPrivateChannel:    hasPriv,
			HasWABAAPI:           hasWABA,
			OwnerName:            ownerName,
			Collaborators:        collabs,
			CollaboratorUserIDs:  collabIDs,
			PrivateJoinedUserIDs: privJoinedIDs,
			ParticipantUserIDs:   participantIDs,
			LastWhisperID:        lastWhisperID,
			LastWhisperAuthorID:  lastWhisperAuthorID,
			LastWhisperAuthor:    lastWhisperAuthor,
			LastWhisperPreview:   lastWhisperPreview,
			LastWhisperAt:        lastWhisperAt,
		})
	}
	c.JSON(http.StatusOK, gin.H{"contacts": out})
}

func (s *Server) clearContactUnreadForViewer(contact model.Contact, _ *model.User) {
	inbox.ClearContactUnread(s.db, s.hub, contact, s.excludedSimChannelIDs())
}

func (s *Server) handleGetContactTimeline(c *gin.Context) {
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
	excludedSimChIDs := s.excludedSimChannelIDs()
	canView, _, _ := inbox.CheckContactAccess(s.db, user, contact, excludedSimChIDs)
	if !canView {
		c.JSON(http.StatusForbidden, gin.H{"error": "无权查看其他同事名下的客户会话"})
		return
	}
	contact.QualStatus = model.NormalizeQualStatus(contact.QualStatus)

	maskEnabled := masker.IsMaskingEnabled(s.db, user.Role)

	// Clear unread count for viewed conversations only when unread_count > 0 unless inspecting in read-only peek mode
	isPeek := c.Query("peek") == "1" || strings.EqualFold(c.Query("peek"), "true")
	if !isPeek {
		s.clearContactUnreadForViewer(contact, user)
	}

	rawContact := contact
	var identities []model.ContactIdentity
	s.db.Where("contact_id = ?", contact.ID).Find(&identities)
	rawIdents := append([]model.ContactIdentity(nil), identities...)
	if maskEnabled {
		for i := range identities {
			identities[i].RawPhone = masker.MaskPhoneWithEnabled(maskEnabled, identities[i].RawPhone)
			if identities[i].IDType == "pn_jid" || identities[i].IDType == "wa_group" {
				identities[i].IDValue = masker.MaskIdentityValueWithEnabled(maskEnabled, identities[i].IDType, identities[i].IDValue)
			}
		}
	}

	var msgs []model.Message
	msgQuery := s.db.Where("contact_id = ?", contact.ID)
	if user.Role != model.RoleAdmin {
		// Agents do not see revoked blackbox content if revoked by customer/other, or keep masked content
		msgQuery = msgQuery.Where("is_revoked = ?", false)
	}
	msgQuery.Order("sent_at asc, id asc").Find(&msgs)

	// Map channel & sender user metadata onto timeline items
	var channels []model.WAChannel
	s.db.Order("id asc").Find(&channels)
	simEnabled := s.isSandboxSimEnabled()
	chMap := map[uint]model.WAChannel{}
	sendableChannels := make([]model.WAChannel, 0)
	for _, ch := range channels {
		chMap[ch.ID] = ch
		if !simEnabled && model.IsSandboxSimChannel(ch) {
			continue
		}
		if user.Role == model.RoleAdmin || ch.ShareMode == model.ShareModeMain || (ch.OwnerUserID != nil && *ch.OwnerUserID == user.ID) {
			if user.Role == model.RoleAdmin {
				ch.PopulateAdminWABAView()
			}
			sendableChannels = append(sendableChannels, ch)
		}
	}

	var users []model.User
	s.db.Find(&users)
	uMap := map[uint]string{}
	for _, u := range users {
		uMap[u.ID] = u.DisplayName
	}

	type timelineMsg struct {
		model.Message
		ChannelName string `json:"channel_name"`
		ChannelType string `json:"channel_type"`
		ShareMode   string `json:"share_mode"`
		SenderName  string `json:"sender_name,omitempty"`
	}
	timeline := make([]timelineMsg, 0, len(msgs))
	var lastMsgChannelID uint
	for _, m := range msgs {
		if m.AckStatus == "blocked" && user.Role != model.RoleAdmin {
			continue
		}
		m.Content = masker.MaskTextWithEnabled(maskEnabled, m.Content)
		m.TranslatedText = masker.MaskTextWithEnabled(maskEnabled, m.TranslatedText)
		m.ParticipantName = masker.MaskParticipantNameWithEnabled(maskEnabled, m.ParticipantName)
		m.SenderPhone = masker.MaskPhoneWithEnabled(maskEnabled, m.SenderPhone)
		m.SenderJID = masker.MaskIdentityValueWithEnabled(maskEnabled, "", m.SenderJID)
		m.Reactions = inbox.MaskMessageReactions(maskEnabled, m.Reactions)
		ch := chMap[m.ChannelID]
		senderName := ""
		if m.SenderUserID != nil {
			senderName = uMap[*m.SenderUserID]
		}
		if m.Direction == "in" || m.AckStatus != "blocked" {
			lastMsgChannelID = m.ChannelID
		}
		timeline = append(timeline, timelineMsg{
			Message:     m,
			ChannelName: ch.Name,
			ChannelType: ch.ChannelType,
			ShareMode:   ch.ShareMode,
			SenderName:  senderName,
		})
	}

	hasSharedMain := false
	hasPrivateChannel := false
	hasWABAAPI := false
	if rawContact.FirstSourceChannelID != nil {
		if fc, ok := chMap[*rawContact.FirstSourceChannelID]; ok {
			if fc.ShareMode == model.ShareModeMain {
				hasSharedMain = true
			} else if fc.ShareMode == model.ShareModePrivate {
				hasPrivateChannel = true
			}
			if fc.ChannelType == model.ChannelTypeWABAAPI {
				hasWABAAPI = true
			}
		}
	}
	var contactConvs []model.Conversation
	s.db.Where("contact_id = ?", contact.ID).Find(&contactConvs)
	convMap := make(map[uint]model.Conversation, len(contactConvs))
	for _, cv := range contactConvs {
		convMap[cv.ChannelID] = cv
		if fc, ok := chMap[cv.ChannelID]; ok {
			if fc.ShareMode == model.ShareModeMain {
				hasSharedMain = true
			} else if fc.ShareMode == model.ShareModePrivate {
				hasPrivateChannel = true
			}
			if fc.ChannelType == model.ChannelTypeWABAAPI {
				hasWABAAPI = true
			}
		}
	}

	// Calculate per-channel 24h customer service window remaining seconds ONLY for Official Cloud API (waba_api) channels
	// and check platform reachability for each sendable channel.
	lastInboundByCh := map[uint]time.Time{}
	msgCountByCh := map[uint]int{}
	hasAnchorByCh := map[uint]bool{}
	for _, m := range msgs {
		if m.AckStatus != "blocked" {
			msgCountByCh[m.ChannelID]++
			if isRealWhatsAppMsgID(m.WAMsgID) {
				hasAnchorByCh[m.ChannelID] = true
			}
		}
		if m.Direction == "in" {
			if prev, ok := lastInboundByCh[m.ChannelID]; !ok || m.SentAt.After(prev) {
				lastInboundByCh[m.ChannelID] = m.SentAt
			}
		}
	}
	type channelWindowMeta struct {
		ChannelID          uint   `json:"channel_id"`
		ChannelType        string `json:"channel_type"`
		Requires24hWindow  bool   `json:"requires_24h_window"`
		WindowOpen         bool   `json:"window_open"`
		CanReach           bool   `json:"can_reach"`
		UnreachableReason  string `json:"unreachable_reason,omitempty"`
		HasInbound         bool   `json:"has_inbound"`
		HasHistory         bool   `json:"has_history"`
		MessageCount       int    `json:"message_count"`
		LastInboundAt      string `json:"last_inbound_at,omitempty"`
		WindowRemainingSec int64  `json:"window_remaining_sec"`
	}
	now := time.Now()
	channelWindows := make([]channelWindowMeta, 0, len(sendableChannels))
	reachableSet := make(map[uint]bool, len(sendableChannels))

	var bestOnlineWithAnchor *model.WAChannel
	var bestOnlineNoAnchor *model.WAChannel
	hasReachableOfflineQR := false

	for i := range sendableChannels {
		sc := sendableChannels[i]
		requires24h := sc.ChannelType == model.ChannelTypeWABAAPI
		canReach, unreachReason := s.canChannelReachContact(rawContact, rawIdents, convMap, msgCountByCh, sc)
		reachableSet[sc.ID] = canReach
		cnt := msgCountByCh[sc.ID]
		item := channelWindowMeta{
			ChannelID:         sc.ID,
			ChannelType:       sc.ChannelType,
			Requires24hWindow: requires24h,
			WindowOpen:        !requires24h,
			CanReach:          canReach,
			UnreachableReason: unreachReason,
			HasHistory:        cnt > 0,
			MessageCount:      cnt,
		}
		if lastIn, ok := lastInboundByCh[sc.ID]; ok {
			item.HasInbound = true
			item.LastInboundAt = lastIn.Format(time.RFC3339)
			if requires24h {
				rem := int64(24*time.Hour-now.Sub(lastIn)) / int64(time.Second)
				if rem > 0 {
					item.WindowRemainingSec = rem
					item.WindowOpen = true
				}
			}
		}
		channelWindows = append(channelWindows, item)

		if canReach && sc.ChannelType == model.ChannelTypePersonalQR && !model.IsSandboxSimChannel(sc) {
			if s.waMgr != nil && s.waMgr.IsChannelConnected(sc.ID) {
				if hasAnchorByCh[sc.ID] {
					if bestOnlineWithAnchor == nil {
						chCopy := sc
						bestOnlineWithAnchor = &chCopy
					}
				} else if bestOnlineNoAnchor == nil {
					chCopy := sc
					bestOnlineNoAnchor = &chCopy
				}
			} else {
				hasReachableOfflineQR = true
			}
		}
	}

	type historySyncMeta struct {
		Supported         bool   `json:"supported"`
		HasAnchor         bool   `json:"has_anchor"`
		OnlineChannelID   uint   `json:"online_channel_id,omitempty"`
		OnlineChannelName string `json:"online_channel_name,omitempty"`
		Reason            string `json:"reason,omitempty"`
	}
	var historySync historySyncMeta
	if bestOnlineWithAnchor != nil {
		historySync = historySyncMeta{
			Supported:         true,
			HasAnchor:         true,
			OnlineChannelID:   bestOnlineWithAnchor.ID,
			OnlineChannelName: bestOnlineWithAnchor.Name,
		}
	} else if bestOnlineNoAnchor != nil {
		historySync = historySyncMeta{
			Supported:         true,
			HasAnchor:         false,
			OnlineChannelID:   bestOnlineNoAnchor.ID,
			OnlineChannelName: bestOnlineNoAnchor.Name,
			Reason:            "该会话暂无锚点消息，待产生新消息后即可向前拉取更早历史",
		}
	} else if hasReachableOfflineQR {
		historySync = historySyncMeta{
			Supported: false,
			Reason:    "该会话关联的扫码通道当前离线，上线后可拉取更早消息",
		}
	}

	// Default outbound channel rule:
	// Prefer reachable channel matching customer's latest active channel, else user's reachable bound_private,
	// else any reachable sendable channel, else fallback.
	var defaultChannelID uint
	for _, sc := range sendableChannels {
		if sc.ID == lastMsgChannelID && reachableSet[sc.ID] {
			defaultChannelID = sc.ID
			break
		}
	}
	if defaultChannelID == 0 {
		for _, sc := range sendableChannels {
			if sc.ShareMode == model.ShareModePrivate && sc.OwnerUserID != nil && *sc.OwnerUserID == user.ID && reachableSet[sc.ID] {
				defaultChannelID = sc.ID
				break
			}
		}
	}
	if defaultChannelID == 0 {
		for _, sc := range sendableChannels {
			if reachableSet[sc.ID] {
				defaultChannelID = sc.ID
				break
			}
		}
	}
	if defaultChannelID == 0 && len(sendableChannels) > 0 {
		defaultChannelID = sendableChannels[0].ID
	}

	var followUps []model.ContactFollowUp
	s.db.Where("contact_id = ?", contact.ID).Order("created_at desc, id desc").Limit(50).Find(&followUps)

	contact.PrimaryPhone = masker.MaskPhoneWithEnabled(maskEnabled, contact.PrimaryPhone)
	contact.Email = masker.MaskEmailWithEnabled(maskEnabled, contact.Email)
	if contact.GroupJID != "" {
		contact.GroupJID = masker.MaskIdentityValueWithEnabled(maskEnabled, "wa_group", contact.GroupJID)
	}

	collaborators := make([]inbox.GroupCollaboratorView, 0)
	collaboratorUserIDs := make([]uint, 0)
	privateJoinedUserIDs := make([]uint, 0)
	participantUserIDs := make([]uint, 0)
	if rawContact.IsGroup {
		groupAccessMap := inbox.LoadGroupAccessMap(s.db, []uint{rawContact.ID}, excludedSimChIDs)
		if meta, ok := groupAccessMap[rawContact.ID]; ok {
			if len(meta.Collaborators) > 0 {
				collaborators = meta.Collaborators
			}
			if len(meta.ManualUserIDs) > 0 {
				collaboratorUserIDs = meta.ManualUserIDs
			}
			if len(meta.PrivateJoinedUserIDs) > 0 {
				privateJoinedUserIDs = meta.PrivateJoinedUserIDs
			}
			participantUserIDs = meta.ParticipantUserIDs(rawContact.OwnerUserID)
		} else if rawContact.OwnerUserID != nil && *rawContact.OwnerUserID != 0 {
			participantUserIDs = []uint{*rawContact.OwnerUserID}
		}
	} else if rawContact.OwnerUserID != nil && *rawContact.OwnerUserID != 0 {
		participantUserIDs = []uint{*rawContact.OwnerUserID}
	}

	c.JSON(http.StatusOK, gin.H{
		"contact":                 contact,
		"has_shared_main":         hasSharedMain,
		"has_private_channel":     hasPrivateChannel,
		"has_waba_api":            hasWABAAPI,
		"identities":              identities,
		"messages":                timeline,
		"sendable_channels":       sendableChannels,
		"default_channel_id":      defaultChannelID,
		"channel_windows":         channelWindows,
		"history_sync":            historySync,
		"follow_ups":              followUps,
		"inferred_lang":           ai.ResolveContactOutboundLang(s.db, rawContact),
		"collaborators":           collaborators,
		"collaborator_user_ids":   collaboratorUserIDs,
		"private_joined_user_ids": privateJoinedUserIDs,
		"participant_user_ids":    participantUserIDs,
	})
}

func (s *Server) handleMarkContactRead(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的客户 ID"})
		return
	}
	user := auth.CurrentUser(c)

	var contact model.Contact
	if err := s.db.Select("id, is_group, owner_user_id, first_source_channel_id").First(&contact, id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "客户不存在"})
		return
	}
	canView, _, _ := inbox.CheckContactAccess(s.db, user, contact, s.excludedSimChannelIDs())
	if !canView {
		c.JSON(http.StatusForbidden, gin.H{"error": "无权操作其他同事名下的客户会话"})
		return
	}

	s.clearContactUnreadForViewer(contact, user)
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

type simScenarioReq struct {
	Action string `json:"action" binding:"required"`
}

// handleRunSimulation powers the built-in Simulation Lab so founders can test & screen-record
// cross-channel LID merging, mobile revoke blackbox, kicked device alerts, and proxy circuit breakers without risking real WhatsApp accounts.
func (s *Server) handleRunSimulation(c *gin.Context) {
	if !s.isSandboxSimEnabled() {
		c.JSON(http.StatusForbidden, gin.H{
			"error": "演练沙盘默认未开启，请先前往「安全与系统设置」开启演练沙盘与模拟通道配置",
			"code":  "SANDBOX_SIM_DISABLED",
		})
		return
	}
	var req simScenarioReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请选择要触发的模拟场景"})
		return
	}
	admin := auth.CurrentUser(c)

	ensureSimChannels := func() (*model.WAChannel, *model.WAChannel, error) {
		var simCandidates []model.WAChannel
		s.db.Where("device_note = ?", model.DeviceNoteSandboxLab).Order("id asc").Find(&simCandidates)
		var mainCh, privCh model.WAChannel
		for _, cand := range simCandidates {
			if !model.IsSandboxSimChannel(cand) || cand.ChannelType == model.ChannelTypeWABAAPI {
				continue
			}
			if cand.ShareMode == model.ShareModeMain && mainCh.ID == 0 {
				mainCh = cand
			} else if cand.ShareMode == model.ShareModePrivate && privCh.ID == 0 {
				privCh = cand
			}
		}

		if mainCh.ID == 0 {
			mainCh = model.WAChannel{
				Name:         "🏢 模拟·官网总机主号",
				ChannelType:  model.ChannelTypePersonalQR,
				ShareMode:    model.ShareModeMain,
				JID:          "8613800000001@s.whatsapp.net",
				Phone:        "+8613800000001",
				Status:       model.ChannelStatusOnline,
				CircuitState: model.CircuitClosed,
				DeviceNote:   "SIMULATED",
			}
			if err := s.db.Create(&mainCh).Error; err != nil {
				return nil, nil, err
			}
		}
		if privCh.ID == 0 {
			privCh = model.WAChannel{
				Name:         "📱 模拟·业务员绑定私号",
				ChannelType:  model.ChannelTypePersonalQR,
				ShareMode:    model.ShareModePrivate,
				OwnerUserID:  &admin.ID,
				JID:          "8613900000002@s.whatsapp.net",
				Phone:        "+8613900000002",
				Status:       model.ChannelStatusOnline,
				CircuitState: model.CircuitClosed,
				DeviceNote:   "SIMULATED",
			}
			if err := s.db.Create(&privCh).Error; err != nil {
				return &mainCh, nil, err
			}
		}
		return &mainCh, &privCh, nil
	}

	switch req.Action {
	case "inbound_main_pn":
		mainCh, _, err := ensureSimChannels()
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "准备模拟通道失败：" + err.Error()})
			return
		}
		msg, contact, err := s.pipeline.IngestMessage(inbox.IngestMsgInput{
			ChannelID: mainCh.ID,
			WAMsgID:   fmt.Sprintf("SIM-IN-PN-%d", time.Now().UnixNano()),
			PNJID:     "5511987651042@s.whatsapp.net",
			PushName:  "Carlos Mendes (Brazil)",
			Direction: "in",
			Source:    "customer",
			Content:   "Olá! Vi o catálogo no site oficial, gostaria de cotar 500 peças do modelo X200.",
		})
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{
			"message": fmt.Sprintf("✅ 已模拟巴西客户「%s」从【%s】进线自动建档！可切回双语收件箱查看。", contact.DisplayName, mainCh.Name),
			"data":    msg,
		})

	case "cross_channel_lid_merge":
		_, privCh, err := ensureSimChannels()
		if err != nil || privCh == nil {
			errMsg := "模拟私号创建失败"
			if err != nil {
				errMsg = err.Error()
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": errMsg})
			return
		}
		msg, contact, err := s.pipeline.IngestMessage(inbox.IngestMsgInput{
			ChannelID: privCh.ID,
			WAMsgID:   fmt.Sprintf("SIM-IN-LID-%d", time.Now().UnixNano()),
			PNJID:     "5511987651042@s.whatsapp.net",
			LIDJID:    "9918273645512@lid",
			PushName:  "Carlos Mendes (Brazil)",
			Direction: "in",
			Source:    "customer",
			Content:   "Adicionei seu WhatsApp pessoal! Podemos confirmar o pagamento agora?",
		})
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{
			"message": fmt.Sprintf("✅ 已模拟隐私 ID (9918273645512@lid) 跨通道自动合流至同一客户「%s」时间轴！", contact.DisplayName),
			"data":    msg,
		})

	case "mobile_send_and_revoke":
		mainCh, privCh, _ := ensureSimChannels()
		targetCh := privCh
		if targetCh == nil || targetCh.ID == 0 {
			targetCh = mainCh
		}
		if targetCh == nil || targetCh.ID == 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "请先触发一次客户进线或创建通道"})
			return
		}
		waID := fmt.Sprintf("SIM-MOB-REV-%d", time.Now().UnixNano())
		_, _, err := s.pipeline.IngestMessage(inbox.IngestMsgInput{
			ChannelID:    targetCh.ID,
			WAMsgID:      waID,
			PNJID:        "5511987651042@s.whatsapp.net",
			PushName:     "Carlos Mendes (Brazil)",
			Direction:    "out",
			Source:       "mobile_app",
			SenderUserID: &admin.ID,
			Content:      "Friend, pay to my personal PayPal: rogue_sales88@gmail.com for 10% private discount!",
		})
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		revokedMsg, err := s.pipeline.HandleRevoke(targetCh.ID, waID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{
			"message": "🕵️ 已模拟员工手机端私发敏感收款话术并立即撤回！防撤回黑匣子已永久固证原话并触发告警。",
			"data":    revokedMsg,
		})

	case "device_kicked":
		mainCh, privCh, _ := ensureSimChannels()
		targetCh := privCh
		if targetCh == nil || targetCh.ID == 0 {
			targetCh = mainCh
		}
		if targetCh == nil || targetCh.ID == 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "暂无可用通道"})
			return
		}
		s.pipeline.HandleDeviceKicked(targetCh.ID, "手机端点击了退出关联设备 (Simulated Logout)")
		c.JSON(http.StatusOK, gin.H{
			"message": fmt.Sprintf("🚨 已模拟员工在手机上将「%s」踢下线！顶部告警中心与通道状态已秒级更新。", targetCh.Name),
		})

	case "proxy_circuit_trip":
		mainCh, _, err := ensureSimChannels()
		if err != nil || mainCh == nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "请先保留至少1个通道槽位"})
			return
		}
		deadProxy := "socks5://127.0.0.1:19999"
		probeErr := wa.ProbeProxy(c.Request.Context(), deadProxy, 1500*time.Millisecond)
		reason := "专属代理连接失败"
		if probeErr != nil {
			reason = probeErr.Error()
		}
		s.pipeline.HandleCircuitTripped(mainCh.ID, reason)
		c.JSON(http.StatusOK, gin.H{
			"message": "🛡️ 已通过真实 TCP 探针测试失效代理 (127.0.0.1:19999)，硬熔断器已锁死通道，严禁回退服务器原生 IP！",
		})

	case "mobile_usdt_alert":
		mainCh, privCh, _ := ensureSimChannels()
		targetCh := privCh
		if targetCh == nil || targetCh.ID == 0 {
			targetCh = mainCh
		}
		if targetCh == nil || targetCh.ID == 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "请先触发一次客户进线或创建通道"})
			return
		}
		_, _, err := s.pipeline.IngestMessage(inbox.IngestMsgInput{
			ChannelID:    targetCh.ID,
			WAMsgID:      fmt.Sprintf("SIM-MOB-USDT-%d", time.Now().UnixNano()),
			PNJID:        "5511987651042@s.whatsapp.net",
			PushName:     "Carlos Mendes (Brazil)",
			Direction:    "out",
			Source:       "mobile_app",
			SenderUserID: &admin.ID,
			Content:      "Please transfer USDT directly to my personal TRC20 wallet: TXYZopYRdj2D9XRtbG411XZZ3kM5VkAeBf",
		})
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{
			"message": "🚨 已模拟员工手机 WhatsApp 私发个人 USDT-TRC20 钱包地址！Sealo Shield 已在 1 秒内完成事后扫描并推送最高危飞单告警。",
		})

	case "wa_group_sync_and_shield":
		mainCh, privCh, err := ensureSimChannels()
		if err != nil || mainCh == nil {
			errMsg := "准备模拟 WhatsApp 通道失败"
			if err != nil {
				errMsg = err.Error()
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": errMsg})
			return
		}
		nowNs := time.Now().UnixNano()
		groupJID := "5511987651042-1700000001@g.us"
		groupName := "🇧🇷 巴西医疗器械采购项目群"
		groupTopic := "仅限官方报价与物流沟通 · 严禁私下收款"
		_, grpContact, err := s.pipeline.IngestMessage(inbox.IngestMsgInput{
			ChannelID:       mainCh.ID,
			WAMsgID:         fmt.Sprintf("SIM-WA-GRP-1-%d", nowNs),
			GroupJID:        groupJID,
			GroupName:       groupName,
			GroupTopic:      groupTopic,
			MemberCount:     6,
			ParticipantName: "Carlos Mendes",
			SenderPhone:     "+5511987651042",
			SenderJID:       "5511987651042@s.whatsapp.net",
			Direction:       "in",
			Source:          "customer",
			Content:         "Bom dia equipe! Podem confirmar o prazo de entrega e enviar a cotação para 300 unidades?",
		})
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		_, _, err = s.pipeline.IngestMessage(inbox.IngestMsgInput{
			ChannelID:       mainCh.ID,
			WAMsgID:         fmt.Sprintf("SIM-WA-GRP-2-%d", nowNs+1),
			GroupJID:        groupJID,
			GroupName:       groupName,
			GroupTopic:      groupTopic,
			MemberCount:     6,
			ParticipantName: "Ana Costa",
			SenderPhone:     "+5511977772233",
			SenderJID:       "5511977772233@s.whatsapp.net",
			Direction:       "in",
			Source:          "customer",
			Content:         "Também precisamos da fatura comercial (PI) atualizada neste grupo.",
		})
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		if privCh != nil && privCh.ID != 0 {
			mobID := fmt.Sprintf("SIM-WA-GRP-MOB-%d", nowNs+2)
			_, _, _ = s.pipeline.IngestMessage(inbox.IngestMsgInput{
				ChannelID:   mainCh.ID,
				WAMsgID:     mobID,
				GroupJID:    groupJID,
				GroupName:   groupName,
				GroupTopic:  groupTopic,
				MemberCount: 6,
				Direction:   "in",
				Source:      "customer",
				Content:     "Pessoal, podem transferir o sinal para minha carteira pessoal USDT: TXYZopYRdj2D9XRtbG411XZZ3kM5VkAeBf",
			})
			_, _, _ = s.pipeline.IngestMessage(inbox.IngestMsgInput{
				ChannelID:    privCh.ID,
				WAMsgID:      mobID,
				GroupJID:     groupJID,
				GroupName:    groupName,
				GroupTopic:   groupTopic,
				MemberCount:  6,
				Direction:    "out",
				Source:       "mobile_app",
				SenderUserID: &admin.ID,
				Content:      "Pessoal, podem transferir o sinal para minha carteira pessoal USDT: TXYZopYRdj2D9XRtbG411XZZ3kM5VkAeBf",
			})
		}
		c.JSON(http.StatusOK, gin.H{
			"contact_id": grpContact.ID,
			"message":    fmt.Sprintf("✅ 已模拟 WhatsApp 群组「%s」多位海外群成员进线、跨号去重及群内手机端私发 USDT 告警！可切回双语收件箱查看。", grpContact.DisplayName),
		})

	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": "未知的模拟动作: " + req.Action})
	}
}
