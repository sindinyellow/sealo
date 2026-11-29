package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/sindinyellow/sealo/internal/core/ai"
	"github.com/sindinyellow/sealo/internal/core/auth"
	"github.com/sindinyellow/sealo/internal/core/inbox"
	"github.com/sindinyellow/sealo/internal/core/shield"
	"github.com/sindinyellow/sealo/internal/core/wa"
	"github.com/sindinyellow/sealo/internal/model"
)

const maxMediaUploadBytes = 100 << 20 // 100 MB
const maxMultipartMemBytes = 32 << 20 // 32 MB memory threshold before spilling to temp disk

func isSafeASCIIExt(ext string) bool {
	if !strings.HasPrefix(ext, ".") {
		return false
	}
	body := ext[1:]
	if len(body) < 1 || len(body) > 12 {
		return false
	}
	for i := 0; i < len(body); i++ {
		ch := body[i]
		if !((ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9')) {
			return false
		}
	}
	return true
}

func classifyAvatarImageExt(origName string) (cleanExt string, ok bool) {
	ext := strings.ToLower(strings.TrimSpace(filepath.Ext(origName)))
	switch ext {
	case ".png":
		return ".png", true
	case ".jpg", ".jpeg":
		return ".jpg", true
	case ".webp":
		return ".webp", true
	case ".gif":
		return ".gif", true
	default:
		return "", false
	}
}

func resolveDocumentMime(cleanExt, headerMime string) string {
	switch cleanExt {
	case ".pdf":
		return "application/pdf"
	case ".doc":
		return "application/msword"
	case ".docx":
		return "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	case ".xls":
		return "application/vnd.ms-excel"
	case ".xlsx":
		return "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	case ".ppt":
		return "application/vnd.ms-powerpoint"
	case ".pptx":
		return "application/vnd.openxmlformats-officedocument.presentationml.presentation"
	case ".csv":
		return "text/csv"
	case ".txt":
		return "text/plain"
	case ".zip":
		return "application/zip"
	case ".rar":
		return "application/vnd.rar"
	case ".7z":
		return "application/x-7z-compressed"
	case ".tar":
		return "application/x-tar"
	case ".gz":
		return "application/gzip"
	case ".json":
		return "application/json"
	case ".xml":
		return "application/xml"
	case ".avi":
		return "video/x-msvideo"
	case ".mkv":
		return "video/x-matroska"
	case ".wmv":
		return "video/x-ms-wmv"
	case ".flv":
		return "video/x-flv"
	}
	if cleanExt != "" && cleanExt != ".bin" {
		if mt := strings.TrimSpace(strings.Split(mime.TypeByExtension(cleanExt), ";")[0]); mt != "" {
			return mt
		}
	}
	if hm := strings.TrimSpace(strings.Split(headerMime, ";")[0]); hm != "" && hm != "application/octet-stream" {
		return hm
	}
	return "application/octet-stream"
}

func classifyChatUpload(origName, headerMime string) (mediaType string, cleanExt string, fallbackMime string) {
	rawExt := strings.ToLower(strings.TrimSpace(filepath.Ext(origName)))
	cleanExt = ".bin"
	if isSafeASCIIExt(rawExt) {
		cleanExt = rawExt
	}

	switch rawExt {
	case ".png":
		return "image", ".png", "image/png"
	case ".jpg", ".jpeg":
		return "image", ".jpg", "image/jpeg"
	case ".webp":
		return "image", ".webp", "image/webp"
	case ".gif":
		return "image", ".gif", "image/gif"
	case ".mp4", ".m4v":
		return "video", cleanExt, "video/mp4"
	case ".mov":
		return "video", ".mov", "video/quicktime"
	case ".webm":
		return "video", ".webm", "video/webm"
	case ".3gp":
		return "video", ".3gp", "video/3gpp"
	case ".mp3":
		return "audio", ".mp3", "audio/mpeg"
	case ".m4a":
		return "audio", ".m4a", "audio/mp4"
	case ".aac":
		return "audio", ".aac", "audio/aac"
	case ".ogg", ".oga", ".opus":
		return "audio", cleanExt, "audio/ogg"
	case ".wav":
		return "audio", ".wav", "audio/wav"
	case ".amr":
		return "audio", ".amr", "audio/amr"
	case ".flac":
		return "audio", ".flac", "audio/flac"
	default:
		return "document", cleanExt, resolveDocumentMime(cleanExt, headerMime)
	}
}

// handleSendContactMedia handles uploading and sending product images or quotation PDFs/documents.
func (s *Server) handleSendContactMedia(c *gin.Context) {
	contactID, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的客户 ID"})
		return
	}
	user := auth.CurrentUser(c)

	var contact model.Contact
	if err := s.db.First(&contact, contactID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "客户不存在"})
		return
	}
	canView, _, _ := inbox.CheckContactAccess(s.db, user, contact, s.excludedSimChannelIDs())
	if !canView {
		c.JSON(http.StatusForbidden, gin.H{"error": "无权向未分配给您的客户发送附件"})
		return
	}

	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxMediaUploadBytes+(2<<20))
	if err := c.Request.ParseMultipartForm(maxMultipartMemBytes); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "文件体积超出限制（单文件最大 100MB）或请求格式错误"})
		return
	}

	channelIDRaw, err := strconv.ParseUint(strings.TrimSpace(c.PostForm("channel_id")), 10, 64)
	if err != nil || channelIDRaw == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请选择可用的发送通道"})
		return
	}

	var ch model.WAChannel
	if err := s.db.First(&ch, channelIDRaw).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "所选发送通道不存在"})
		return
	}
	if model.IsSandboxSimChannel(ch) && !s.isSandboxSimEnabled() {
		c.JSON(http.StatusForbidden, gin.H{
			"error": "模拟通道未启用，请切换至真实 WhatsApp 通道发送",
			"code":  "SANDBOX_SIM_DISABLED",
		})
		return
	}
	if ch.ShareMode == model.ShareModePrivate && ch.OwnerUserID != nil && *ch.OwnerUserID != user.ID && user.Role != model.RoleAdmin {
		c.JSON(http.StatusForbidden, gin.H{
			"error": "越权拦截：您无权操作他人的专属绑定私号发送附件，请切换至【团队公共主号】或【您本人的绑定私号】。",
			"code":  "PRIVATE_CHANNEL_FORBIDDEN",
		})
		return
	}

	if !contact.IsGroup {
		if winOpen, _, _ := s.checkWABA24hWindow(contact.ID, ch); !winOpen {
			c.JSON(http.StatusForbidden, gin.H{
				"error": "官方 WhatsApp Cloud API 通道已超出 24 小时免费会话窗口（或客户尚未首响），Meta 禁止直接下发自由消息。请切换至【手机扫码主号】或【员工个人私号】跟进。",
				"code":  "WABA_24H_WINDOW_CLOSED",
			})
			return
		}
	}

	fileHeader, err := c.FormFile("file")
	if err != nil || fileHeader == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请选择要上传发送的附件"})
		return
	}
	if fileHeader.Size <= 0 || fileHeader.Size > maxMediaUploadBytes {
		c.JSON(http.StatusBadRequest, gin.H{"error": "文件大小需在 1B ~ 100MB 之间"})
		return
	}

	origName := filepath.Base(strings.TrimSpace(fileHeader.Filename))
	if origName == "" || origName == "." || origName == ".." {
		origName = "attachment"
	}
	mediaType, cleanExt, fallbackMime := classifyChatUpload(origName, fileHeader.Header.Get("Content-Type"))

	srcFile, err := fileHeader.Open()
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "读取上传文件失败"})
		return
	}
	defer srcFile.Close()

	fileBytes, err := io.ReadAll(io.LimitReader(srcFile, maxMediaUploadBytes+1))
	if err != nil || int64(len(fileBytes)) > maxMediaUploadBytes || len(fileBytes) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "读取文件内容失败或超出 100MB 限制"})
		return
	}

	rawCaption := strings.TrimSpace(c.PostForm("caption"))
	originalNote := strings.TrimSpace(c.PostForm("original_note"))
	autoTrans := strings.EqualFold(strings.TrimSpace(c.PostForm("auto_translate")), "true")
	targetLang := strings.TrimSpace(c.PostForm("target_lang"))
	isRawSend := targetLang == model.OutboundLangRaw
	if targetLang == "" {
		resolved := ai.ResolveContactOutboundLang(s.db, contact)
		if resolved == model.OutboundLangRaw {
			if autoTrans {
				targetLang = ai.InferTargetLanguage(contact.CountryCode)
			} else {
				isRawSend = true
				targetLang = model.OutboundLangRaw
			}
		} else {
			targetLang = resolved
		}
	}

	finalCaption := rawCaption
	if !isRawSend && finalCaption != "" && autoTrans && ai.ContainsCJK(finalCaption) {
		translated, _, tErr := ai.TranslateOutbound(c.Request.Context(), s.db, finalCaption, targetLang)
		if tErr != nil {
			c.JSON(http.StatusBadGateway, gin.H{"error": tErr.Error()})
			return
		}
		originalNote = "中文原稿：" + finalCaption
		finalCaption = translated
	} else if !isRawSend && originalNote != "" && !strings.HasPrefix(originalNote, "中文原稿：") {
		originalNote = "中文原稿：" + originalNote
	}

	var conv model.Conversation
	_ = s.db.Where("contact_id = ? AND channel_id = ?", contact.ID, ch.ID).Limit(1).Find(&conv).Error

	var idents []model.ContactIdentity
	s.db.Where("contact_id = ?", contact.ID).Find(&idents)
	var msgCnt int64
	s.db.Model(&model.Message{}).
		Where("contact_id = ? AND channel_id = ? AND ack_status != ?", contact.ID, ch.ID, "blocked").
		Count(&msgCnt)
	convMap := map[uint]model.Conversation{}
	if conv.ID > 0 {
		convMap[ch.ID] = conv
	}
	if canReach, reason := s.canChannelReachContact(contact, idents, convMap, map[uint]int{ch.ID: int(msgCnt)}, ch); !canReach {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": reason,
			"code":  "CHANNEL_UNREACHABLE",
		})
		return
	}

	if conv.ID == 0 {
		now := time.Now()
		conv = model.Conversation{
			ContactID:      contact.ID,
			ChannelID:      ch.ID,
			AssignedUserID: &user.ID,
			LastMsgAt:      &now,
			Status:         "open",
		}
		_ = s.db.Create(&conv).Error
	}

	// Pre-send Sealo Shield inspection on caption + filename
	inspectSurface := strings.TrimSpace(finalCaption + " " + origName)
	if inspectSurface != "" {
		decision := shield.Inspect(s.db, inspectSurface)
		if decision != nil && decision.Blocked {
			now := time.Now()
			blockedMsg := model.Message{
				ConversationID: conv.ID,
				ContactID:      contact.ID,
				ChannelID:      ch.ID,
				Direction:      "out",
				Source:         "workbench",
				SenderUserID:   &user.ID,
				MsgType:        mediaType,
				Content:        strings.TrimSpace(fmt.Sprintf("[%s] %s", origName, finalCaption)),
				TranslatedText: originalNote,
				TargetLang:     targetLang,
				AckStatus:      "blocked",
				RiskFlag:       decision.Category,
				SentAt:         now,
			}
			_ = s.db.Create(&blockedMsg).Error

			alertSummary := fmt.Sprintf("🛑 工作台附件事前拦截：坐席「%s」在附件说明/文件名中携带非白名单收款信息（%s），已当场阻断发出！", user.DisplayName, decision.MatchedToken)
			if contact.IsGroup {
				alertSummary = fmt.Sprintf("🛑 工作台群聊附件事前拦截（群：%s）：坐席「%s」在附件说明/文件名中携带非白名单收款信息（%s），已当场阻断发出！", contact.DisplayName, user.DisplayName, decision.MatchedToken)
			}
			s.pipeline.RecordRiskAlert(model.RiskAlert{
				Severity:    "critical",
				EventType:   "rogue_payment_blocked",
				ChannelID:   &ch.ID,
				ActorUserID: &user.ID,
				ContactID:   &contact.ID,
				MessageID:   &blockedMsg.ID,
				Summary:     alertSummary,
			})

			c.JSON(http.StatusForbidden, gin.H{
				"error":         fmt.Sprintf("Sealo Shield 风控拦截：%s（命中违规项：%s）", decision.Reason, decision.MatchedToken),
				"code":          "SHIELD_BLOCKED",
				"matched_token": decision.MatchedToken,
			})
			return
		}
	}

	targetJID := s.resolveRecipientJID(contact)
	if targetJID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "该客户尚无有效 WhatsApp JID 标识"})
		return
	}

	mimeType := fallbackMime
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}

	storeMime := mimeType
	if isActiveWebScriptExt(cleanExt) {
		storeMime = "application/octet-stream"
	}

	rnd := make([]byte, 12)
	_, _ = rand.Read(rnd)
	storedName := fmt.Sprintf("out_%s_%s%s", time.Now().Format("20060102"), hex.EncodeToString(rnd), cleanExt)
	mediaURL, saveErr := s.mediaStore.Save(c.Request.Context(), storedName, fileBytes, storeMime)
	if saveErr != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "保存附件存档失败"})
		return
	}

	var waMsgID string
	var actualMediaType string
	var sendErr error
	if ch.ChannelType == model.ChannelTypeWABAAPI {
		waMsgID, actualMediaType, sendErr = wa.SendWABAMedia(c.Request.Context(), ch, targetJID, mediaType, mimeType, origName, fileBytes, finalCaption)
	} else {
		waMsgID, actualMediaType, sendErr = s.waMgr.EnqueueSendMedia(ch.ID, user.ID, targetJID, mediaType, mimeType, origName, fileBytes, finalCaption)
	}
	if sendErr != nil {
		s.mediaStore.Delete(c.Request.Context(), mediaURL)
		c.JSON(http.StatusBadGateway, gin.H{"error": sendErr.Error()})
		return
	}
	if actualMediaType != "" {
		mediaType = actualMediaType
	}

	contentDisplay := finalCaption
	preview := ""
	switch mediaType {
	case "image":
		if contentDisplay == "" {
			contentDisplay = "[图片]"
		}
		if finalCaption != "" {
			preview = "[图片] " + finalCaption
		} else {
			preview = "[图片] " + origName
		}
	case "video":
		if finalCaption != "" {
			contentDisplay = origName + "\n" + finalCaption
			preview = "[视频] " + origName + " · " + finalCaption
		} else {
			contentDisplay = origName
			preview = "[视频] " + origName
		}
	case "audio":
		if finalCaption != "" {
			contentDisplay = origName + "\n" + finalCaption
			preview = "[音频] " + origName + " · " + finalCaption
		} else {
			contentDisplay = origName
			preview = "[音频] " + origName
		}
	default:
		if finalCaption != "" {
			contentDisplay = origName + "\n" + finalCaption
			preview = "[文件] " + origName + " · " + finalCaption
		} else {
			contentDisplay = origName
			preview = "[文件] " + origName
		}
	}
	if len([]rune(preview)) > 80 {
		preview = string([]rune(preview)[:80]) + "..."
	}

	now := time.Now()
	quotePreview := strings.TrimSpace(c.PostForm("quote_preview"))
	if qRunes := []rune(quotePreview); len(qRunes) > 280 {
		quotePreview = string(qRunes[:280])
	}
	msg := model.Message{
		ConversationID: conv.ID,
		ContactID:      contact.ID,
		ChannelID:      ch.ID,
		WAMsgID:        waMsgID,
		Direction:      "out",
		Source:         "workbench",
		SenderUserID:   &user.ID,
		MsgType:        mediaType,
		Content:        contentDisplay,
		QuotePreview:   quotePreview,
		MediaURL:       mediaURL,
		TranslatedText: originalNote,
		TargetLang:     targetLang,
		AckStatus:      "sent",
		SentAt:         now,
	}
	_ = s.db.Create(&msg).Error

	_ = s.db.Model(&conv).Updates(map[string]any{
		"last_msg_preview": preview,
		"last_msg_at":      now,
	}).Error
	if contact.OwnerUserID == nil {
		uid := user.ID
		contact.OwnerUserID = &uid
		_ = s.db.Model(&contact).Updates(map[string]any{
			"owner_user_id": user.ID,
			"updated_at":    now,
		}).Error
		_ = s.db.Model(&conv).Update("assigned_user_id", user.ID).Error
		s.recordContactFollowUp(contact.ID, &user.ID, user.DisplayName, "system", fmt.Sprintf("「%s」在发送附件时从公海自动认领了该客户", user.DisplayName))
		s.hub.BroadcastAll("contact.pool", map[string]any{
			"contact_id":  contact.ID,
			"action":      "claim",
			"target_pool": "",
		})
	} else {
		_ = s.db.Model(&contact).Update("updated_at", now).Error
	}

	inbox.ClearContactUnread(s.db, s.hub, contact, s.excludedSimChannelIDs())

	if contact.AITakeover && ai.LoadConfig(s.db).AutoPauseOnHuman {
		s.pipeline.PauseAITakeoverOnHuman(contact.ID, &user.ID, user.DisplayName,
			fmt.Sprintf("「%s」人工发送附件给客户，已自动暂停 AI 自动托管并切回人工接待", user.DisplayName))
		contact.AITakeover = false
	}

	adminEv, agentEv := inbox.BuildMessageNewPayloads(s.db, ch, contact, msg, preview, user.DisplayName)
	targets := s.collectContactNotifyTargets(contact, &user.ID, conv.AssignedUserID)
	s.hub.SendRoleAware(targets, true, "message.new", adminEv, agentEv)

	if ch.DeviceNote == "SIMULATED" && waMsgID != "" {
		s.pipeline.ScheduleSimulatedReceipt(ch.ID, waMsgID)
	}

	c.JSON(http.StatusCreated, gin.H{"message": msg})
}

func mediaServeMimeByExt(ext string) string {
	switch ext {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	case ".bmp":
		return "image/bmp"
	case ".ico":
		return "image/x-icon"
	case ".pdf":
		return "application/pdf"
	case ".txt":
		return "text/plain; charset=utf-8"
	case ".mp4", ".m4v":
		return "video/mp4"
	case ".mov":
		return "video/quicktime"
	case ".webm":
		return "video/webm"
	case ".3gp":
		return "video/3gpp"
	case ".mp3":
		return "audio/mpeg"
	case ".m4a":
		return "audio/mp4"
	case ".aac":
		return "audio/aac"
	case ".ogg", ".oga", ".opus":
		return "audio/ogg"
	case ".wav":
		return "audio/wav"
	case ".amr":
		return "audio/amr"
	case ".flac":
		return "audio/flac"
	}
	if ct := mime.TypeByExtension(ext); ct != "" {
		return ct
	}
	return "application/octet-stream"
}

func isSafeInlinePreviewExt(ext string) bool {
	switch ext {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif", ".bmp", ".ico",
		".pdf", ".txt",
		".mp4", ".m4v", ".mov", ".webm", ".3gp",
		".mp3", ".m4a", ".aac", ".ogg", ".oga", ".opus", ".wav", ".amr", ".flac":
		return true
	default:
		return false
	}
}

func isActiveWebScriptExt(ext string) bool {
	switch ext {
	case ".html", ".htm", ".xhtml", ".svg", ".xml", ".js", ".mjs", ".shtml", ".mhtml":
		return true
	default:
		return false
	}
}

// handleServeMedia serves archived inbound/outbound images, media, and document attachments with JWT + row-level RBAC.
func (s *Server) handleServeMedia(c *gin.Context) {
	rawName := strings.TrimSpace(c.Param("filename"))
	safeName := filepath.Base(rawName)
	if safeName == "" || safeName == "." || safeName == ".." || safeName != rawName || strings.ContainsAny(safeName, `/\`) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的媒体文件名"})
		return
	}

	user := auth.CurrentUser(c)
	mediaRelURL := "/api/v1/media/" + safeName

	if user.Role != model.RoleAdmin {
		if strings.HasPrefix(safeName, "user_avatar_") || strings.HasPrefix(safeName, "ch_avatar_") {
			// 团队成员个人头像与绑定通道头像对所有已登录成员可见
		} else if strings.HasPrefix(safeName, "avatar_") {
			var contact model.Contact
			if err := s.db.Where("avatar_url = ?", mediaRelURL).Limit(1).Find(&contact).Error; err != nil || contact.ID == 0 {
				c.JSON(http.StatusForbidden, gin.H{"error": "无权访问该客户头像"})
				return
			}
			canView, _, _ := inbox.CheckContactAccess(s.db, user, contact, s.excludedSimChannelIDs())
			if !canView {
				c.JSON(http.StatusForbidden, gin.H{"error": "无权访问其他同事名下客户的头像"})
				return
			}
		} else {
			var msg model.Message
			if err := s.db.Where("media_url = ?", mediaRelURL).Limit(1).Find(&msg).Error; err != nil || msg.ID == 0 {
				c.JSON(http.StatusForbidden, gin.H{"error": "无权访问该媒体附件"})
				return
			}
			var contact model.Contact
			if err := s.db.First(&contact, msg.ContactID).Error; err != nil {
				c.JSON(http.StatusForbidden, gin.H{"error": "无权访问其他同事名下客户的附件"})
				return
			}
			canView, _, _ := inbox.CheckContactAccess(s.db, user, contact, s.excludedSimChannelIDs())
			if !canView {
				c.JSON(http.StatusForbidden, gin.H{"error": "无权访问其他同事名下客户的附件"})
				return
			}
		}
	}

	if fullPath, ok := s.mediaStore.LocalFilePath(safeName); ok {
		ext := strings.ToLower(filepath.Ext(safeName))
		ct := mediaServeMimeByExt(ext)
		if isActiveWebScriptExt(ext) {
			ct = "application/octet-stream"
		}
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("Content-Security-Policy", "default-src 'none'; img-src 'self' data:; media-src 'self'; style-src 'unsafe-inline'; sandbox")
		c.Header("Cache-Control", "private, max-age=86400")
		if !isSafeInlinePreviewExt(ext) {
			c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=%q", safeName))
		}
		c.Header("Content-Type", ct)
		c.File(fullPath)
		return
	}

	if signedURL, maxAge, ok := s.mediaStore.PresignIfExists(c.Request.Context(), safeName); ok {
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("Cache-Control", fmt.Sprintf("private, max-age=%d", maxAge))
		c.Redirect(http.StatusFound, signedURL)
		return
	}

	c.JSON(http.StatusNotFound, gin.H{"error": "媒体文件不存在"})
}

const maxAvatarUploadBytes = 5 << 20 // 5 MB

func (s *Server) removeUserAvatarFiles(userID uint, keepName string) {
	if s.mediaStore == nil {
		return
	}
	s.mediaStore.DeleteByPrefix(context.Background(), fmt.Sprintf("user_avatar_%d_", userID), keepName)
}

func (s *Server) uploadUserAvatar(c *gin.Context, targetID uint) {
	var target model.User
	if err := s.db.First(&target, targetID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "成员不存在"})
		return
	}

	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxAvatarUploadBytes+(1<<20))
	if err := c.Request.ParseMultipartForm(maxAvatarUploadBytes); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "头像体积超出限制（最大 5MB）或请求格式错误"})
		return
	}

	fileHeader, err := c.FormFile("file")
	if err != nil || fileHeader == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请选择要上传的头像图片"})
		return
	}
	if fileHeader.Size <= 0 || fileHeader.Size > maxAvatarUploadBytes {
		c.JSON(http.StatusBadRequest, gin.H{"error": "头像图片大小需在 1B ~ 5MB 之间"})
		return
	}

	origName := filepath.Base(strings.TrimSpace(fileHeader.Filename))
	if origName == "" || origName == "." {
		origName = "avatar.png"
	}
	cleanExt, ok := classifyAvatarImageExt(origName)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "仅支持 PNG / JPG / WEBP / GIF 格式的头像图片"})
		return
	}

	srcFile, err := fileHeader.Open()
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "读取头像文件失败"})
		return
	}
	defer srcFile.Close()

	fileBytes, err := io.ReadAll(io.LimitReader(srcFile, maxAvatarUploadBytes+1))
	if err != nil || int64(len(fileBytes)) > maxAvatarUploadBytes || len(fileBytes) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "读取头像文件失败或超出 5MB 限制"})
		return
	}

	rnd := make([]byte, 6)
	_, _ = rand.Read(rnd)
	savedName := fmt.Sprintf("user_avatar_%d_%d_%s%s", target.ID, time.Now().Unix(), hex.EncodeToString(rnd), cleanExt)
	newURL, saveErr := s.mediaStore.Save(c.Request.Context(), savedName, fileBytes, "")
	if saveErr != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "保存头像文件失败"})
		return
	}

	s.removeUserAvatarFiles(target.ID, savedName)
	if err := s.db.Model(&model.User{}).Where("id = ?", target.ID).Update("avatar_url", newURL).Error; err != nil {
		s.mediaStore.Delete(c.Request.Context(), newURL)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "保存成员头像失败"})
		return
	}

	target.AvatarURL = newURL
	s.hub.BroadcastAll("user.updated", gin.H{"user_id": target.ID})
	s.decorateUserAvatar(&target, s.privateChannelAvatarMap())
	c.JSON(http.StatusOK, gin.H{"user": target})
}

func (s *Server) deleteUserAvatar(c *gin.Context, targetID uint) {
	var target model.User
	if err := s.db.First(&target, targetID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "成员不存在"})
		return
	}

	s.removeUserAvatarFiles(target.ID, "")
	if err := s.db.Model(&model.User{}).Where("id = ?", target.ID).Update("avatar_url", "").Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "清除自定义头像失败"})
		return
	}

	target.AvatarURL = ""
	s.hub.BroadcastAll("user.updated", gin.H{"user_id": target.ID})
	s.decorateUserAvatar(&target, s.privateChannelAvatarMap())
	c.JSON(http.StatusOK, gin.H{"user": target})
}

func (s *Server) handleUploadMyAvatar(c *gin.Context) {
	user := auth.CurrentUser(c)
	s.uploadUserAvatar(c, user.ID)
}

func (s *Server) handleDeleteMyAvatar(c *gin.Context) {
	user := auth.CurrentUser(c)
	s.deleteUserAvatar(c, user.ID)
}

func (s *Server) handleAdminUploadUserAvatar(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的成员 ID"})
		return
	}
	s.uploadUserAvatar(c, uint(id))
}

func (s *Server) handleAdminDeleteUserAvatar(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的成员 ID"})
		return
	}
	s.deleteUserAvatar(c, uint(id))
}

// handleDashboardOverview powers the standalone Admin Boss Operations & Anti-Poaching Risk Dashboard.
func (s *Server) handleDashboardOverview(c *gin.Context) {
	now := time.Now()
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	sevenDaysStart := todayStart.AddDate(0, 0, -6)

	var contacts []model.Contact
	s.db.Find(&contacts)

	var channels []model.WAChannel
	s.db.Order("id asc").Find(&channels)
	simEnabled := s.isSandboxSimEnabled()
	simChIDs := map[uint]bool{}
	hiddenContacts := map[uint]bool{}
	if !simEnabled {
		for _, ch := range channels {
			if model.IsSandboxSimChannel(ch) {
				simChIDs[ch.ID] = true
			}
		}
		channels = s.filterVisibleChannels(channels)
		if len(simChIDs) > 0 {
			hiddenContacts = s.pureSandboxSimContactIDSet(simChIDs)
		}
	}

	var users []model.User
	s.db.Where("is_active = ?", true).Order("id asc").Find(&users)

	var convs []model.Conversation
	s.db.Find(&convs)

	stageDict := model.LoadStageDictionary(s.db)
	stageMeta := make(map[string]model.StageDictItem, len(stageDict))
	stageCounts := make(map[string]int64, len(stageDict))
	defaultStageKey := model.DefaultStageKey(s.db)
	for _, st := range stageDict {
		stageMeta[st.Key] = st
	}

	var totalContacts, todayNewContacts, wonContacts, followingContacts, lostContacts int64
	countryCounts := make(map[string]int64)
	ownerContactCount := make(map[uint]int64)
	ownerWonCount := make(map[uint]int64)
	dayNewContactMap := make(map[string]int64)

	for _, ct := range contacts {
		if hiddenContacts[ct.ID] || ct.IsGroup {
			continue
		}
		if !ct.CreatedAt.Before(todayStart) {
			todayNewContacts++
		}
		if !ct.IsCRMArchived {
			continue
		}
		totalContacts++
		archivedAt := ct.CreatedAt
		if ct.CRMArchivedAt != nil && !ct.CRMArchivedAt.IsZero() {
			archivedAt = *ct.CRMArchivedAt
		}
		if !archivedAt.Before(sevenDaysStart) {
			dayKey := archivedAt.In(now.Location()).Format("01-02")
			dayNewContactMap[dayKey]++
		}
		stKey := strings.TrimSpace(ct.Stage)
		meta, exists := stageMeta[stKey]
		if !exists {
			stKey = defaultStageKey
			meta = stageMeta[defaultStageKey]
		}
		stageCounts[stKey]++
		switch meta.Category {
		case "won":
			wonContacts++
		case "lost":
			lostContacts++
		default:
			followingContacts++
		}
		cc := strings.ToUpper(strings.TrimSpace(ct.CountryCode))
		if cc == "" {
			cc = "LID/未知"
		}
		countryCounts[cc]++
		if ct.OwnerUserID != nil {
			ownerContactCount[*ct.OwnerUserID]++
			if meta.Category == "won" {
				ownerWonCount[*ct.OwnerUserID]++
			}
		}
	}

	var unreadMessages int64
	assigneeUnread := make(map[uint]int64)
	for _, cv := range convs {
		if simChIDs[cv.ChannelID] || hiddenContacts[cv.ContactID] {
			continue
		}
		unreadMessages += int64(cv.UnreadCount)
		if cv.AssignedUserID != nil {
			assigneeUnread[*cv.AssignedUserID] += int64(cv.UnreadCount)
		}
	}

	var onlineChannels, trippedChannels int64
	for _, ch := range channels {
		if ch.Status == model.ChannelStatusOnline {
			onlineChannels++
		}
		if ch.CircuitState == model.CircuitTripped {
			trippedChannels++
		}
	}

	var openAlerts int64
	s.db.Model(&model.RiskAlert{}).Where("is_resolved = ?", false).Count(&openAlerts)

	var shieldBlockedTotal, revokedCapturedTotal int64
	s.db.Model(&model.Message{}).Where("ack_status = ? OR risk_flag != ''", "blocked").Count(&shieldBlockedTotal)
	s.db.Model(&model.Message{}).Where("is_revoked = ?", true).Count(&revokedCapturedTotal)

	var recentMsgs []model.Message
	s.db.Where("sent_at >= ?", sevenDaysStart).Find(&recentMsgs)

	var todayInbound, todayOutbound int64
	dayInMap := make(map[string]int64)
	dayOutMap := make(map[string]int64)
	seatOut7d := make(map[uint]int64)

	for _, m := range recentMsgs {
		if simChIDs[m.ChannelID] || hiddenContacts[m.ContactID] {
			continue
		}
		localSent := m.SentAt.In(now.Location())
		dayKey := localSent.Format("01-02")
		if m.Direction == "in" {
			dayInMap[dayKey]++
			if !localSent.Before(todayStart) {
				todayInbound++
			}
		} else if m.AckStatus != "blocked" {
			dayOutMap[dayKey]++
			if !localSent.Before(todayStart) {
				todayOutbound++
			}
			if m.SenderUserID != nil {
				seatOut7d[*m.SenderUserID]++
			}
		}
	}

	var allAlertsRaw []model.RiskAlert
	s.db.Order("id desc").Find(&allAlertsRaw)
	allAlerts := make([]model.RiskAlert, 0, len(allAlertsRaw))
	dayRiskMap := make(map[string]int64)
	seatRiskMap := make(map[uint]int64)
	for _, al := range allAlertsRaw {
		if (al.ChannelID != nil && simChIDs[*al.ChannelID]) || (al.ContactID != nil && hiddenContacts[*al.ContactID]) {
			continue
		}
		allAlerts = append(allAlerts, al)
		localCreated := al.CreatedAt.In(now.Location())
		if !localCreated.Before(sevenDaysStart) {
			dayRiskMap[localCreated.Format("01-02")]++
		}
		if al.ActorUserID != nil {
			seatRiskMap[*al.ActorUserID]++
		}
	}

	type dayTrendItem struct {
		Date         string `json:"date"`
		NewContacts  int64  `json:"new_contacts"`
		InboundMsgs  int64  `json:"inbound_msgs"`
		OutboundMsgs int64  `json:"outbound_msgs"`
		RiskEvents   int64  `json:"risk_events"`
	}
	trend7d := make([]dayTrendItem, 0, 7)
	for i := 0; i < 7; i++ {
		d := sevenDaysStart.AddDate(0, 0, i)
		key := d.Format("01-02")
		trend7d = append(trend7d, dayTrendItem{
			Date:         key,
			NewContacts:  dayNewContactMap[key],
			InboundMsgs:  dayInMap[key],
			OutboundMsgs: dayOutMap[key],
			RiskEvents:   dayRiskMap[key],
		})
	}

	type countryStat struct {
		CountryCode string `json:"country_code"`
		Count       int64  `json:"count"`
	}
	topCountries := make([]countryStat, 0, len(countryCounts))
	for code, cnt := range countryCounts {
		topCountries = append(topCountries, countryStat{CountryCode: code, Count: cnt})
	}
	sort.Slice(topCountries, func(i, j int) bool {
		if topCountries[i].Count == topCountries[j].Count {
			return topCountries[i].CountryCode < topCountries[j].CountryCode
		}
		return topCountries[i].Count > topCountries[j].Count
	})
	if len(topCountries) > 6 {
		topCountries = topCountries[:6]
	}

	type seatPerf struct {
		UserID         uint   `json:"user_id"`
		DisplayName    string `json:"display_name"`
		Username       string `json:"username"`
		Role           string `json:"role"`
		AvatarURL      string `json:"avatar_url,omitempty"`
		OwnedContacts  int64  `json:"owned_contacts"`
		WonContacts    int64  `json:"won_contacts"`
		OutboundMsgs7d int64  `json:"outbound_msgs_7d"`
		UnreadPending  int64  `json:"unread_pending"`
		RiskCount      int64  `json:"risk_count"`
	}
	privAvatarMap := s.privateChannelAvatarMap()
	seatBoard := make([]seatPerf, 0, len(users))
	for _, u := range users {
		uCopy := u
		s.decorateUserAvatar(&uCopy, privAvatarMap)
		seatBoard = append(seatBoard, seatPerf{
			UserID:         u.ID,
			DisplayName:    u.DisplayName,
			Username:       u.Username,
			Role:           u.Role,
			AvatarURL:      uCopy.AvatarURL,
			OwnedContacts:  ownerContactCount[u.ID],
			WonContacts:    ownerWonCount[u.ID],
			OutboundMsgs7d: seatOut7d[u.ID],
			UnreadPending:  assigneeUnread[u.ID],
			RiskCount:      seatRiskMap[u.ID],
		})
	}
	sort.Slice(seatBoard, func(i, j int) bool {
		if seatBoard[i].WonContacts != seatBoard[j].WonContacts {
			return seatBoard[i].WonContacts > seatBoard[j].WonContacts
		}
		return seatBoard[i].OwnedContacts > seatBoard[j].OwnedContacts
	})

	recentAlerts := allAlerts
	if len(recentAlerts) > 6 {
		recentAlerts = recentAlerts[:6]
	}

	stageBreakdown := make([]gin.H, 0, len(stageDict))
	for _, st := range stageDict {
		stageBreakdown = append(stageBreakdown, gin.H{
			"stage":    st.Key,
			"label":    st.Label,
			"color":    st.Color,
			"category": st.Category,
			"count":    stageCounts[st.Key],
		})
	}

	c.JSON(http.StatusOK, gin.H{
		"kpis": gin.H{
			"total_contacts":         totalContacts,
			"today_new_contacts":     todayNewContacts,
			"won_contacts":           wonContacts,
			"following_contacts":     followingContacts,
			"lost_contacts":          lostContacts,
			"unread_messages":        unreadMessages,
			"today_inbound_msgs":     todayInbound,
			"today_outbound_msgs":    todayOutbound,
			"online_channels":        onlineChannels,
			"total_channels":         int64(len(channels)),
			"tripped_channels":       trippedChannels,
			"open_alerts":            openAlerts,
			"shield_blocked_total":   shieldBlockedTotal,
			"revoked_captured_total": revokedCapturedTotal,
		},
		"trend_7d":         trend7d,
		"stage_breakdown":  stageBreakdown,
		"top_countries":    topCountries,
		"seat_leaderboard": seatBoard,
		"channels":         channels,
		"recent_alerts":    recentAlerts,
	})
}

func sanitizeStageKey(raw string) string {
	raw = strings.ToLower(strings.TrimSpace(raw))
	var b strings.Builder
	for _, r := range raw {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			b.WriteRune(r)
		}
	}
	out := strings.Trim(b.String(), "_-")
	if len(out) > 36 {
		out = out[:36]
	}
	return out
}

func generateStageKey() string {
	rnd := make([]byte, 4)
	_, _ = rand.Read(rnd)
	return "stage_" + hex.EncodeToString(rnd)
}

// handleGetDictionaries returns customizable follow-up stages, quick customer tags, and outbound languages for all seats.
func (s *Server) handleGetDictionaries(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"stages":    model.LoadStageDictionary(s.db),
		"tags":      model.LoadTagDictionary(s.db),
		"languages": model.LoadLangDictionary(s.db),
	})
}

type updateStageDictReq struct {
	Stages []model.StageDictItem `json:"stages"`
}

// handleUpdateStageDictionary persists custom follow-up stages, migrates orphaned contact stages to default,
// and broadcasts realtime dictionary updates to all connected seats.
func (s *Server) handleUpdateStageDictionary(c *gin.Context) {
	var req updateStageDictReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "阶段字典参数格式错误"})
		return
	}
	if len(req.Stages) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请至少保留 1 个跟进阶段"})
		return
	}
	if len(req.Stages) > 16 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "跟进阶段最多支持配置 16 个节点"})
		return
	}

	seenKeys := make(map[string]struct{}, len(req.Stages))
	seenLabels := make(map[string]struct{}, len(req.Stages))
	cleaned := make([]model.StageDictItem, 0, len(req.Stages))
	defaultIdx := -1

	for _, item := range req.Stages {
		label := strings.TrimSpace(item.Label)
		if label == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "阶段名称不能为空"})
			return
		}
		if runes := []rune(label); len(runes) > 24 {
			label = string(runes[:24])
		}
		if _, dup := seenLabels[label]; dup {
			c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("阶段名称「%s」重复，请保持唯一", label)})
			return
		}
		seenLabels[label] = struct{}{}

		key := sanitizeStageKey(item.Key)
		if key == "" {
			key = generateStageKey()
		}
		for {
			if _, exists := seenKeys[key]; !exists {
				break
			}
			key = generateStageKey()
		}
		seenKeys[key] = struct{}{}

		isDef := item.IsDefault && defaultIdx == -1
		if isDef {
			defaultIdx = len(cleaned)
		}

		cleaned = append(cleaned, model.StageDictItem{
			Key:       key,
			Label:     label,
			Color:     model.NormalizeDictColor(item.Color),
			Category:  model.NormalizeStageCategory(item.Category),
			SortOrder: len(cleaned) + 1,
			IsDefault: isDef,
		})
	}

	if defaultIdx == -1 {
		defaultIdx = 0
		for i, st := range cleaned {
			if st.Category == "active" {
				defaultIdx = i
				break
			}
		}
		cleaned[defaultIdx].IsDefault = true
	}

	defaultKey := cleaned[defaultIdx].Key
	validKeys := make([]string, 0, len(cleaned))
	for _, st := range cleaned {
		validKeys = append(validKeys, st.Key)
	}

	rawJSON, err := json.Marshal(cleaned)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "序列化阶段字典失败"})
		return
	}
	if err := s.saveSetting(s.db, model.SettingStageDictionary, string(rawJSON)); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "保存阶段字典失败"})
		return
	}

	// Automatically migrate any orphaned contact stage rows to the default stage key
	var migratedCount int64
	res := s.db.Model(&model.Contact{}).Where("stage NOT IN ?", validKeys).Update("stage", defaultKey)
	if res.Error == nil {
		migratedCount = res.RowsAffected
	}

	s.hub.BroadcastAll("dictionary.updated", gin.H{
		"kind":   "stages",
		"stages": cleaned,
	})

	c.JSON(http.StatusOK, gin.H{
		"stages":         cleaned,
		"default_key":    defaultKey,
		"migrated_count": migratedCount,
	})
}

type updateTagDictReq struct {
	Tags []model.TagDictItem `json:"tags"`
}

// handleUpdateTagDictionary persists customizable quick customer business tags and broadcasts to all seats.
func (s *Server) handleUpdateTagDictionary(c *gin.Context) {
	var req updateTagDictReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "快捷标签字典参数格式错误"})
		return
	}
	if len(req.Tags) > 24 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "快捷标签最多支持配置 24 个"})
		return
	}

	seen := make(map[string]struct{}, len(req.Tags))
	cleaned := make([]model.TagDictItem, 0, len(req.Tags))
	for _, item := range req.Tags {
		label := strings.TrimSpace(item.Label)
		if label == "" {
			continue
		}
		if runes := []rune(label); len(runes) > 28 {
			label = string(runes[:28])
		}
		if _, dup := seen[label]; dup {
			continue
		}
		seen[label] = struct{}{}
		cleaned = append(cleaned, model.TagDictItem{
			Label:     label,
			Color:     model.NormalizeDictColor(item.Color),
			SortOrder: len(cleaned) + 1,
		})
	}

	rawJSON, err := json.Marshal(cleaned)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "序列化快捷标签字典失败"})
		return
	}
	if err := s.saveSetting(s.db, model.SettingTagDictionary, string(rawJSON)); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "保存快捷标签字典失败"})
		return
	}

	// Prune any deleted tags from existing contacts to keep customer tags 100% aligned with dictionary
	var allContacts []model.Contact
	if err := s.db.Find(&allContacts).Error; err == nil {
		for i := range allContacts {
			ct := &allContacts[i]
			if len(ct.Tags) == 0 {
				continue
			}
			kept := make([]string, 0, len(ct.Tags))
			changed := false
			for _, t := range ct.Tags {
				if _, ok := seen[t]; ok {
					kept = append(kept, t)
				} else {
					changed = true
				}
			}
			if changed {
				ct.Tags = kept
				_ = s.db.Save(ct).Error
			}
		}
	}

	s.hub.BroadcastAll("dictionary.updated", gin.H{
		"kind": "tags",
		"tags": cleaned,
	})

	c.JSON(http.StatusOK, gin.H{
		"tags": cleaned,
	})
}

type updateLangDictReq struct {
	Languages []model.LangDictItem `json:"languages"`
}

// handleUpdateLangDictionary persists customizable outbound translation languages and broadcasts to all seats.
func (s *Server) handleUpdateLangDictionary(c *gin.Context) {
	var req updateLangDictReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "常用翻译语言字典参数格式错误"})
		return
	}
	if len(req.Languages) > 32 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "常用翻译语言最多支持配置 32 种"})
		return
	}

	seen := make(map[string]struct{}, len(req.Languages))
	cleaned := make([]model.LangDictItem, 0, len(req.Languages))
	hasDefault := false
	for _, item := range req.Languages {
		code := strings.TrimSpace(item.Code)
		label := strings.TrimSpace(item.Label)
		if code == "" && label == "" {
			continue
		}
		if code == "" {
			code = label
		}
		if label == "" {
			label = code
		}
		if runes := []rune(code); len(runes) > 32 {
			code = string(runes[:32])
		}
		if runes := []rune(label); len(runes) > 24 {
			label = string(runes[:24])
		}
		if code == model.OutboundLangRaw {
			continue
		}
		normKey := strings.ToLower(code)
		if _, dup := seen[normKey]; dup {
			continue
		}
		seen[normKey] = struct{}{}
		isDef := item.IsDefault && !hasDefault
		if isDef {
			hasDefault = true
		}
		cleaned = append(cleaned, model.LangDictItem{
			Code:      code,
			Label:     label,
			IsDefault: isDef,
			SortOrder: len(cleaned) + 1,
		})
	}

	if len(cleaned) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请至少保留一种常用翻译语言"})
		return
	}
	if !hasDefault {
		cleaned[0].IsDefault = true
	}

	rawJSON, err := json.Marshal(cleaned)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "序列化翻译语言字典失败"})
		return
	}
	if err := s.saveSetting(s.db, model.SettingLangDictionary, string(rawJSON)); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "保存翻译语言字典失败"})
		return
	}

	s.hub.BroadcastAll("dictionary.updated", gin.H{
		"kind":      "languages",
		"languages": cleaned,
	})

	c.JSON(http.StatusOK, gin.H{
		"languages": cleaned,
	})
}
