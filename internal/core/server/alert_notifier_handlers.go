package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/sindinyellow/sealo/internal/core/auth"
	"github.com/sindinyellow/sealo/internal/core/notify"
	"github.com/sindinyellow/sealo/internal/model"
)

func applySecretPatch(current string, incoming *string) string {
	if incoming == nil {
		return current
	}
	trimmed := strings.TrimSpace(*incoming)
	if trimmed == "" {
		return current
	}
	if trimmed == "__CLEAR__" {
		return ""
	}
	return trimmed
}

func validateAlertNotifierFields(n *model.AlertNotifier) error {
	if n == nil {
		return errors.New("推送通道不能为空")
	}
	if strings.TrimSpace(n.Name) == "" {
		return errors.New("请填写告警推送通道名称")
	}
	provider, ok := notify.NormalizeProvider(n.Provider)
	if !ok {
		return errors.New("不支持的告警推送渠道类型")
	}
	n.Provider = provider
	n.MinSeverity = notify.NormalizeMinSeverity(n.MinSeverity)

	if strings.TrimSpace(n.ProxyURL) != "" {
		if _, err := notify.ValidateProxyURL(n.ProxyURL); err != nil {
			return err
		}
	}

	if _, err := notify.ValidateWebhookURL(n.WebhookURL); err != nil {
		return err
	}
	return nil
}

func (s *Server) handleListAlertNotifiers(c *gin.Context) {
	var items []model.AlertNotifier
	s.db.Order("id desc").Find(&items)
	for i := range items {
		items[i].PopulateAdminView()
	}
	c.JSON(http.StatusOK, gin.H{"notifiers": items})
}

type createAlertNotifierReq struct {
	Name        string `json:"name" binding:"required"`
	Provider    string `json:"provider" binding:"required"`
	WebhookURL  string `json:"webhook_url"`
	Secret      string `json:"secret"`
	ProxyURL    string `json:"proxy_url"`
	MinSeverity string `json:"min_severity"`
	Enabled     *bool  `json:"enabled"`
}

func (s *Server) handleCreateAlertNotifier(c *gin.Context) {
	var req createAlertNotifierReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请填写推送通道名称与渠道类型"})
		return
	}

	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}

	item := model.AlertNotifier{
		Name:        truncateRunes(strings.TrimSpace(req.Name), 100),
		Provider:    req.Provider,
		WebhookURL:  strings.TrimSpace(req.WebhookURL),
		Secret:      strings.TrimSpace(req.Secret),
		ProxyURL:    truncateRunes(strings.TrimSpace(req.ProxyURL), 512),
		MinSeverity: req.MinSeverity,
		Enabled:     enabled,
	}
	if err := validateAlertNotifierFields(&item); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if err := s.db.Create(&item).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "保存外部告警推送通道失败"})
		return
	}

	item.PopulateAdminView()
	s.hub.BroadcastAdmins("notifier.updated", map[string]any{"id": item.ID})
	c.JSON(http.StatusCreated, gin.H{"notifier": item})
}

type updateAlertNotifierReq struct {
	Name        *string `json:"name"`
	Provider    *string `json:"provider"`
	WebhookURL  *string `json:"webhook_url"`
	Secret      *string `json:"secret"`
	ProxyURL    *string `json:"proxy_url"`
	MinSeverity *string `json:"min_severity"`
	Enabled     *bool   `json:"enabled"`
}

func (s *Server) handleUpdateAlertNotifier(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的推送通道 ID"})
		return
	}

	var item model.AlertNotifier
	if err := s.db.First(&item, id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "未找到该告警推送通道"})
		return
	}

	var req updateAlertNotifierReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请求参数错误"})
		return
	}

	if req.Name != nil {
		cleanName := truncateRunes(strings.TrimSpace(*req.Name), 100)
		if cleanName == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "推送通道名称不能为空"})
			return
		}
		item.Name = cleanName
	}
	if req.Provider != nil {
		item.Provider = *req.Provider
	}
	if req.MinSeverity != nil {
		item.MinSeverity = *req.MinSeverity
	}
	if req.Enabled != nil {
		item.Enabled = *req.Enabled
	}
	if req.ProxyURL != nil {
		item.ProxyURL = truncateRunes(strings.TrimSpace(*req.ProxyURL), 512)
	}

	item.WebhookURL = applySecretPatch(item.WebhookURL, req.WebhookURL)
	item.Secret = applySecretPatch(item.Secret, req.Secret)

	if err := validateAlertNotifierFields(&item); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if err := s.db.Save(&item).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "更新外部告警推送通道失败"})
		return
	}

	item.PopulateAdminView()
	s.hub.BroadcastAdmins("notifier.updated", map[string]any{"id": item.ID})
	c.JSON(http.StatusOK, gin.H{"notifier": item})
}

func (s *Server) handleDeleteAlertNotifier(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的推送通道 ID"})
		return
	}
	s.db.Delete(&model.AlertNotifier{}, id)
	s.hub.BroadcastAdmins("notifier.updated", map[string]any{"id": id, "deleted": true})
	c.JSON(http.StatusOK, gin.H{"deleted": true})
}

func (s *Server) handleTestAlertNotifier(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的推送通道 ID"})
		return
	}

	var item model.AlertNotifier
	if err := s.db.First(&item, id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "未找到该告警推送通道"})
		return
	}

	user := auth.CurrentUser(c)
	var actorUID *uint
	if user != nil && user.ID > 0 {
		uid := user.ID
		actorUID = &uid
	}

	now := time.Now()
	testAlert := model.RiskAlert{
		Severity:    "critical",
		EventType:   "mobile_rogue_payment",
		ActorUserID: actorUID,
		Summary:     "🚨 [连通性测试] 这是一条来自 Sealo 防飞单风控盾的实时告警测试消息，用于验证外部机器人推送链路与签名配置正常。",
		CreatedAt:   now,
	}

	env := notify.BuildAlertEnvelope(s.db, testAlert, true)
	ctx, cancel := context.WithTimeout(c.Request.Context(), 12*time.Second)
	defer cancel()

	sendErr := notify.SendOne(ctx, item, env)
	sentAt := time.Now()
	item.LastSentAt = &sentAt
	if sendErr != nil {
		item.LastStatus = "error"
		item.LastError = truncateRunes(strings.TrimSpace(sendErr.Error()), 240)
	} else {
		item.LastStatus = "ok"
		item.LastError = ""
	}
	_ = s.db.Model(&item).Updates(map[string]any{
		"last_sent_at": item.LastSentAt,
		"last_status":  item.LastStatus,
		"last_error":   item.LastError,
	}).Error

	item.PopulateAdminView()
	s.hub.BroadcastAdmins("notifier.updated", map[string]any{"id": item.ID})

	if sendErr != nil {
		c.JSON(http.StatusBadGateway, gin.H{
			"error":    sendErr.Error(),
			"notifier": item,
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message":  fmt.Sprintf("测试告警已成功推送至「%s」", item.Name),
		"notifier": item,
	})
}
