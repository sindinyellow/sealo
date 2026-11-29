package server

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/sindinyellow/sealo/internal/core/auth"
	"github.com/sindinyellow/sealo/internal/core/inbox"
	"github.com/sindinyellow/sealo/internal/model"
)

func isRealWhatsAppMsgID(id string) bool {
	trimmed := strings.TrimSpace(id)
	if trimmed == "" {
		return false
	}
	return !strings.HasPrefix(trimmed, "SIM-") && !strings.HasPrefix(trimmed, "WABA-")
}

type syncContactHistoryReq struct {
	ChannelID uint `json:"channel_id"`
	Count     int  `json:"count"`
}

func (s *Server) handleSyncContactHistory(c *gin.Context) {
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
		c.JSON(http.StatusForbidden, gin.H{"error": "无权操作其他同事名下的客户会话"})
		return
	}

	var req syncContactHistoryReq
	_ = c.ShouldBindJSON(&req)

	var idents []model.ContactIdentity
	s.db.Where("contact_id = ?", contact.ID).Find(&idents)

	var convs []model.Conversation
	s.db.Where("contact_id = ?", contact.ID).Find(&convs)
	convMap := make(map[uint]model.Conversation, len(convs))
	for _, cv := range convs {
		convMap[cv.ChannelID] = cv
	}

	var msgs []model.Message
	s.db.Select("channel_id, ack_status").Where("contact_id = ?", contact.ID).Find(&msgs)
	msgCountByCh := make(map[uint]int)
	for _, m := range msgs {
		if m.AckStatus != "blocked" {
			msgCountByCh[m.ChannelID]++
		}
	}

	var channels []model.WAChannel
	s.db.Order("id asc").Find(&channels)

	eligible := make([]model.WAChannel, 0, len(channels))
	for _, ch := range channels {
		if ch.ChannelType != model.ChannelTypePersonalQR || model.IsSandboxSimChannel(ch) {
			continue
		}
		if user.Role != model.RoleAdmin && ch.ShareMode != model.ShareModeMain && (ch.OwnerUserID == nil || *ch.OwnerUserID != user.ID) {
			continue
		}
		if req.ChannelID > 0 && ch.ID != req.ChannelID {
			continue
		}
		canReach, _ := inbox.CanChannelReachContact(contact, idents, convMap, msgCountByCh, ch)
		if canReach {
			eligible = append(eligible, ch)
		}
	}

	if len(eligible) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "当前没有可用于拉取该会话历史的 WhatsApp 扫码通道"})
		return
	}

	if s.waMgr == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "WhatsApp 引擎未初始化"})
		return
	}

	var onlineChannels []model.WAChannel
	for _, ch := range eligible {
		if s.waMgr.IsChannelConnected(ch.ID) {
			onlineChannels = append(onlineChannels, ch)
		}
	}
	if len(onlineChannels) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "当前没有在线的 WhatsApp 扫码通道可拉取该会话历史，请先确认通道在线"})
		return
	}

	var targetCh *model.WAChannel
	var anchorMsg model.Message
	for i := range onlineChannels {
		ch := onlineChannels[i]
		var candidate model.Message
		err := s.db.Where(
			"contact_id = ? AND channel_id = ? AND ack_status != ? AND wa_msg_id != '' AND wa_msg_id NOT LIKE 'SIM-%' AND wa_msg_id NOT LIKE 'WABA-%'",
			contact.ID, ch.ID, "blocked",
		).Order("sent_at asc, id asc").Limit(1).Find(&candidate).Error
		if err == nil && candidate.ID != 0 && isRealWhatsAppMsgID(candidate.WAMsgID) {
			chCopy := ch
			targetCh = &chCopy
			anchorMsg = candidate
			break
		}
	}

	if targetCh == nil {
		c.JSON(http.StatusOK, gin.H{
			"ok":           false,
			"code":         "NO_ANCHOR_MESSAGE",
			"synced_count": 0,
			"message":      "该会话暂无锚点消息，请等待群内或对方产生一条新消息（或在手机端发一条消息）后再向前拉取更早历史；或重新扫码配对自动同步近期历史",
		})
		return
	}

	chatJID := inbox.ResolveRecipientJID(s.db, contact)
	if strings.TrimSpace(chatJID) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无法解析该会话的 WhatsApp 标识"})
		return
	}

	outcome, syncErr := s.waMgr.RequestOlderHistory(c.Request.Context(), targetCh.ID, chatJID, anchorMsg, req.Count)
	if syncErr != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": syncErr.Error()})
		return
	}

	msgText := ""
	if outcome.SyncedCount > 0 {
		msgText = fmt.Sprintf("已从主手机同步 %d 条更早的历史消息", outcome.SyncedCount)
	} else if outcome.Pending {
		msgText = "已向主手机发送拉取请求，手机在线响应后将自动同步并刷新"
	} else {
		msgText = "已加载主手机可同步的全部更早历史消息"
	}

	c.JSON(http.StatusOK, gin.H{
		"ok":             true,
		"synced_count":   outcome.SyncedCount,
		"total_received": outcome.TotalReceived,
		"end_of_history": outcome.EndOfHistory,
		"pending":        outcome.Pending,
		"channel_id":     targetCh.ID,
		"channel_name":   targetCh.Name,
		"message":        msgText,
	})
}

func (s *Server) handleSyncChannelGroups(c *gin.Context) {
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
	if ch.ChannelType != model.ChannelTypePersonalQR {
		c.JSON(http.StatusBadRequest, gin.H{"error": "仅个人扫码通道支持同步群聊列表"})
		return
	}
	if s.waMgr == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "WhatsApp 引擎未初始化"})
		return
	}

	count, syncErr := s.waMgr.SyncChannelGroups(c.Request.Context(), ch.ID)
	if syncErr != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": syncErr.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"ok":            true,
		"synced_groups": count,
	})
}
