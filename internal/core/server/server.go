package server

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/sindinyellow/sealo"
	"github.com/sindinyellow/sealo/internal/config"
	"github.com/sindinyellow/sealo/internal/core/ai"
	"github.com/sindinyellow/sealo/internal/core/auth"
	"github.com/sindinyellow/sealo/internal/core/copilot"
	"github.com/sindinyellow/sealo/internal/core/identity"
	"github.com/sindinyellow/sealo/internal/core/inbox"
	"github.com/sindinyellow/sealo/internal/core/knowledge"
	"github.com/sindinyellow/sealo/internal/core/storage"
	"github.com/sindinyellow/sealo/internal/core/wa"
	"github.com/sindinyellow/sealo/internal/core/ws"
	"github.com/sindinyellow/sealo/internal/model"
)

// Server wires HTTP API, WebSocket Hub, DB, and WhatsApp Manager.
type Server struct {
	cfg          *config.Config
	db           *gorm.DB
	hub          *ws.Hub
	pipeline     *inbox.Pipeline
	copilot      *copilot.Service
	kbIndexer    *knowledge.IndexCoordinator
	waMgr        *wa.Manager
	mediaStore   *storage.MediaStore
	loginLimiter *loginRateLimiter
}

type waTextTransport struct {
	waMgr *wa.Manager
}

func (t *waTextTransport) SendChannelText(ctx context.Context, ch model.WAChannel, senderUserID uint, targetJID string, text string) (string, error) {
	if ch.ChannelType == model.ChannelTypeWABAAPI {
		return wa.SendWABAText(ctx, ch, targetJID, text)
	}
	if t != nil && t.waMgr != nil {
		return t.waMgr.EnqueueSend(ch.ID, senderUserID, targetJID, text)
	}
	if ch.DeviceNote == "SIMULATED" {
		return fmt.Sprintf("SIM-OUT-%d", time.Now().UnixNano()), nil
	}
	return "", errors.New("WhatsApp 引擎未初始化")
}

func (t *waTextTransport) SendChannelReaction(ctx context.Context, ch model.WAChannel, targetChatJID string, targetSenderJID string, targetMsgFromMe bool, targetWAMsgID string, emoji string) (string, error) {
	if ch.ChannelType == model.ChannelTypeWABAAPI {
		return wa.SendWABAReaction(ctx, ch, targetChatJID, targetWAMsgID, emoji)
	}
	if t != nil && t.waMgr != nil {
		return t.waMgr.SendReaction(ctx, ch.ID, targetChatJID, targetSenderJID, targetMsgFromMe, targetWAMsgID, emoji)
	}
	if ch.DeviceNote == "SIMULATED" {
		return fmt.Sprintf("SIM-REACT-%d", time.Now().UnixNano()), nil
	}
	return "", errors.New("WhatsApp 引擎未初始化")
}

func New(cfg *config.Config, db *gorm.DB) *Server {
	// Ensure all contacts on company business numbers remain 100% synced (clear any legacy ignored flags)
	_ = db.Model(&model.Contact{}).Where("is_personal_ignored = ?", true).Update("is_personal_ignored", false).Error
	_ = db.Model(&model.Contact{}).Where("qual_status = ? OR qual_status IS NULL", "").Update("qual_status", model.QualUnprocessed).Error
	migrateLegacyLeadPools(db)
	purgeLegacyTelegramData(cfg.DataDir, db)
	identity.BackfillMissingTimezones(db)
	knowledge.EnsureDefaultCategories(db)
	knowledge.MigrateLegacyKnowledgeText(db, ai.LoadConfig(db).KnowledgeBase)

	hub := ws.NewHub()
	var allowedOrigins []string
	if cfg != nil {
		allowedOrigins = cfg.AllowedOrigins
	}
	hub.SetOriginChecker(func(r *http.Request) bool {
		return config.IsOriginAllowed(r.Header.Get("Origin"), requestEffectiveHost(r), allowedOrigins)
	})
	pipe := inbox.NewPipeline(db, hub)
	mediaStore := storage.NewMediaStore(filepath.Join(cfg.DataDir, "media"), db)
	waMgr, _ := wa.NewManager(db, cfg.WAStoreDSN, pipe, hub)
	if waMgr != nil {
		waMgr.SetMediaStore(mediaStore)
		waMgr.SeedChannelAvatarsFromContacts()
	}
	pipe.SetTextTransport(&waTextTransport{waMgr: waMgr})
	srv := &Server{
		cfg:          cfg,
		db:           db,
		hub:          hub,
		pipeline:     pipe,
		kbIndexer:    knowledge.NewIndexCoordinator(db),
		waMgr:        waMgr,
		mediaStore:   mediaStore,
		loginLimiter: newLoginRateLimiter(),
	}
	pipe.SetSandboxChecker(srv.isSandboxSimEnabled)
	srv.copilot = copilot.NewService(db, pipe, hub, srv.isSandboxSimEnabled)
	return srv
}

func migrateLegacyLeadPools(db *gorm.DB) {
	if db == nil {
		return
	}
	// Smoothly merge legacy "pending" leads into "nurture" (待培育)
	_ = db.Model(&model.Contact{}).
		Where("LOWER(qual_status) = ?", model.QualPending).
		Update("qual_status", model.QualNurture).Error

	var st model.SystemSetting
	if err := db.Where("key = ?", model.SettingMigrationValuePoolsV2).Limit(1).Find(&st).Error; err == nil && strings.TrimSpace(st.ValueJSON) == "true" {
		return
	}

	stages := model.LoadStageDictionary(db)
	lostKeys := make([]string, 0, len(stages))
	for _, item := range stages {
		if item.Category == "lost" && strings.TrimSpace(item.Key) != "" {
			lostKeys = append(lostKeys, item.Key)
		}
	}
	if len(lostKeys) > 0 {
		_ = db.Model(&model.Contact{}).
			Where("is_group = ? AND is_crm_archived = ? AND qual_status = ? AND stage IN ?", false, true, model.QualUnprocessed, lostKeys).
			Update("qual_status", model.QualNurture).Error
	}

	_ = db.Save(&model.SystemSetting{
		Key:       model.SettingMigrationValuePoolsV2,
		ValueJSON: "true",
		UpdatedAt: time.Now(),
	}).Error
}

func purgeLegacyTelegramData(dataDir string, db *gorm.DB) {
	if strings.TrimSpace(dataDir) != "" {
		_ = os.RemoveAll(filepath.Join(dataDir, "tg_sessions"))
	}
	if db == nil {
		return
	}

	var tgChIDs []uint
	db.Model(&model.WAChannel{}).
		Where("channel_type IN ?", []string{"tg_personal", "tg_bot"}).
		Pluck("id", &tgChIDs)
	if len(tgChIDs) > 0 {
		_ = db.Model(&model.Contact{}).Where("first_source_channel_id IN ?", tgChIDs).Update("first_source_channel_id", nil).Error
		_ = db.Where("channel_id IN ?", tgChIDs).Delete(&model.Message{}).Error
		_ = db.Where("channel_id IN ?", tgChIDs).Delete(&model.Conversation{}).Error
		_ = db.Where("channel_id IN ?", tgChIDs).Delete(&model.RiskAlert{}).Error
		_ = db.Where("channel_id IN ?", tgChIDs).Delete(&model.RoutingRule{}).Error
		_ = db.Where("id IN ?", tgChIDs).Delete(&model.WAChannel{}).Error
	}

	_ = db.Where("id_type = ?", "tg_user").Delete(&model.ContactIdentity{}).Error

	var orphanCandidates []uint
	db.Model(&model.Contact{}).
		Where("is_group = ? AND (primary_phone = '' OR primary_phone IS NULL) AND (group_jid = '' OR group_jid IS NULL)", false).
		Pluck("id", &orphanCandidates)
	for _, cid := range orphanCandidates {
		var identCnt, convCnt int64
		db.Model(&model.ContactIdentity{}).Where("contact_id = ?", cid).Count(&identCnt)
		db.Model(&model.Conversation{}).Where("contact_id = ?", cid).Count(&convCnt)
		if identCnt == 0 && convCnt == 0 {
			_ = db.Where("contact_id = ?", cid).Delete(&model.ContactFollowUp{}).Error
			_ = db.Where("contact_id = ?", cid).Delete(&model.ContactCollaborator{}).Error
			_ = db.Where("contact_id = ?", cid).Delete(&model.Message{}).Error
			_ = db.Where("contact_id = ?", cid).Delete(&model.RiskAlert{}).Error
			_ = db.Delete(&model.Contact{}, cid).Error
		}
	}

	_ = db.Where("category = ?", "tg_account").Delete(&model.PaymentWhitelist{}).Error
	_ = db.Where("provider = ?", "telegram").Delete(&model.AlertNotifier{}).Error
	_ = db.Where("key = ?", "tg_api_config").Delete(&model.SystemSetting{}).Error
}

func (s *Server) Close() error {
	if s.pipeline != nil {
		s.pipeline.Close()
	}
	if s.kbIndexer != nil {
		s.kbIndexer.Close()
	}
	if s.waMgr != nil {
		return s.waMgr.Close()
	}
	return nil
}

func (s *Server) AutoRestoreChannels() {
	if s.waMgr != nil {
		s.waMgr.AutoRestorePairedSessions()
	}
}

func (s *Server) Router() *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.Use(gin.Recovery())

	// CORS policy: allow configured origins, or same-host & loopback dev origins by default.
	r.Use(func(c *gin.Context) {
		origin := strings.TrimSpace(c.GetHeader("Origin"))
		var allowedOrigins []string
		if s.cfg != nil {
			allowedOrigins = s.cfg.AllowedOrigins
		}
		if origin != "" {
			if config.IsOriginAllowed(origin, requestEffectiveHost(c.Request), allowedOrigins) {
				c.Header("Access-Control-Allow-Origin", origin)
				c.Header("Vary", "Origin")
				c.Header("Access-Control-Allow-Credentials", "true")
				c.Header("Access-Control-Allow-Headers", "Authorization, Content-Type")
				c.Header("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			} else if c.Request.Method == http.MethodOptions {
				c.AbortWithStatus(http.StatusForbidden)
				return
			}
		}
		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	})

	r.GET("/healthz", s.handleHealthz)

	api := r.Group("/api/v1")
	{
		api.GET("/health", s.handleHealthz)
		api.GET("/bootstrap/status", s.handleBootstrapStatus)
		api.POST("/bootstrap/init", s.handleBootstrapInit)
		api.POST("/auth/login", s.handleLogin)
		api.GET("/webhooks/whatsapp", s.handleVerifyWABAWebhook)
		api.POST("/webhooks/whatsapp", s.handleReceiveWABAWebhook)

		authed := api.Group("")
		authed.Use(auth.Middleware(s.cfg.JWTSecret, s.db))
		{
			authed.GET("/me", s.handleMe)
			authed.PATCH("/me", s.handleUpdateMe)
			authed.POST("/me/avatar", s.handleUploadMyAvatar)
			authed.DELETE("/me/avatar", s.handleDeleteMyAvatar)
			authed.GET("/ws", s.handleWS)
			authed.GET("/dictionaries", s.handleGetDictionaries)
			authed.GET("/channels", s.handleListChannels)
			authed.GET("/team/colleagues", s.handleListColleagues)
			authed.GET("/inbox/tree", s.handleGetInboxTree)
			authed.GET("/contacts", s.handleListContacts)
			authed.GET("/contacts/:id/timeline", s.handleGetContactTimeline)
			authed.POST("/contacts/:id/history-sync", s.handleSyncContactHistory)
			authed.POST("/contacts/:id/read", s.handleMarkContactRead)
			authed.POST("/contacts/:id/messages", s.handleSendContactMessage)
			authed.POST("/contacts/:id/messages/:msgId/react", s.handleReactContactMessage)
			authed.POST("/contacts/:id/media", s.handleSendContactMedia)
			authed.PATCH("/contacts/:id", s.handleUpdateContact)
			authed.PUT("/contacts/:id/collaborators", s.handleUpdateGroupCollaborators)
			authed.POST("/contacts/:id/crm-archive", s.handleContactCRMArchive)
			authed.POST("/contacts/:id/followups", s.handleCreateContactFollowUp)
			authed.POST("/contacts/:id/pool", s.handleContactPoolAction)
			authed.GET("/media/:filename", s.handleServeMedia)
			authed.POST("/ai/translate", s.handleAITranslate)
			authed.GET("/copilot/messages", s.handleCopilotListMessages)
			authed.POST("/copilot/chat", s.handleCopilotChat)
			authed.POST("/copilot/drafts/:id/confirm", s.handleCopilotConfirmDraft)
			authed.POST("/copilot/drafts/:id/cancel", s.handleCopilotCancelDraft)
			authed.POST("/copilot/drafts/:id/reconcile", s.handleCopilotReconcileDraft)
			authed.DELETE("/copilot/messages", s.handleCopilotClearMessages)

			admin := authed.Group("")
			admin.Use(auth.RequireAdmin())
			{
				admin.GET("/dashboard/overview", s.handleDashboardOverview)
				admin.GET("/users", s.handleListUsers)
				admin.POST("/users", s.handleCreateUser)
				admin.PATCH("/users/:id", s.handleUpdateUser)
				admin.POST("/users/:id/avatar", s.handleAdminUploadUserAvatar)
				admin.DELETE("/users/:id/avatar", s.handleAdminDeleteUserAvatar)

				admin.POST("/contacts/:id/transfer", s.handleTransferContact)
				admin.POST("/crm/contacts", s.handleAdminCreateContact)
				admin.POST("/crm/contacts/batch", s.handleAdminBatchContacts)
				admin.GET("/crm/contacts/export.csv", s.handleAdminExportContactsCSV)

				admin.POST("/channels", s.handleCreateChannel)
				admin.PATCH("/channels/:id", s.handleUpdateChannel)
				admin.POST("/channels/:id/connect", s.handleConnectChannel)
				admin.POST("/channels/:id/sync-groups", s.handleSyncChannelGroups)
				admin.GET("/channels/:id/qr", s.handleGetChannelQR)
				admin.GET("/channels/:id/routing", s.handleGetChannelRouting)
				admin.PUT("/channels/:id/routing", s.handleUpdateChannelRouting)
				admin.DELETE("/channels/:id", s.handleDeleteChannel)

				admin.GET("/alerts", s.handleListAlerts)
				admin.PATCH("/alerts/:id/resolve", s.handleResolveAlert)
				admin.POST("/sim/scenario", s.handleRunSimulation)
				admin.DELETE("/sim/purge", s.handlePurgeSimulationData)

				admin.GET("/whitelists", s.handleListWhitelists)
				admin.POST("/whitelists", s.handleCreateWhitelist)
				admin.PATCH("/whitelists/:id", s.handleUpdateWhitelist)
				admin.DELETE("/whitelists/:id", s.handleDeleteWhitelist)

				admin.GET("/alert-notifiers", s.handleListAlertNotifiers)
				admin.POST("/alert-notifiers", s.handleCreateAlertNotifier)
				admin.PATCH("/alert-notifiers/:id", s.handleUpdateAlertNotifier)
				admin.DELETE("/alert-notifiers/:id", s.handleDeleteAlertNotifier)
				admin.POST("/alert-notifiers/:id/test", s.handleTestAlertNotifier)

				admin.GET("/ai/config", s.handleGetAIConfig)
				admin.PUT("/ai/config", s.handleUpdateAIConfig)
				admin.GET("/ai/runs", s.handleListAIRuns)

				admin.GET("/knowledge/overview", s.handleKnowledgeOverview)
				admin.POST("/knowledge/categories", s.handleCreateKnowledgeCategory)
				admin.PATCH("/knowledge/categories/:id", s.handleUpdateKnowledgeCategory)
				admin.DELETE("/knowledge/categories/:id", s.handleDeleteKnowledgeCategory)
				admin.GET("/knowledge/items", s.handleListKnowledgeItems)
				admin.GET("/knowledge/items/:id", s.handleGetKnowledgeItem)
				admin.POST("/knowledge/items", s.handleCreateKnowledgeItem)
				admin.PUT("/knowledge/items/:id", s.handleUpdateKnowledgeItem)
				admin.PATCH("/knowledge/items/:id/toggle", s.handleToggleKnowledgeItem)
				admin.DELETE("/knowledge/items/:id", s.handleDeleteKnowledgeItem)
				admin.POST("/knowledge/items/batch-delete", s.handleBatchDeleteKnowledgeItems)
				admin.POST("/knowledge/import", s.handleImportKnowledge)
				admin.POST("/knowledge/reindex", s.handleReindexKnowledge)
				admin.POST("/knowledge/embedding/test", s.handleTestEmbedding)
				admin.POST("/knowledge/search-test", s.handleSearchTestKnowledge)
				admin.POST("/knowledge/playground", s.handleKnowledgePlayground)

				admin.GET("/oss/config", s.handleGetOSSConfig)
				admin.PUT("/oss/config", s.handleUpdateOSSConfig)
				admin.POST("/oss/test", s.handleTestOSSConfig)

				admin.GET("/settings", s.handleGetSettings)
				admin.PUT("/settings", s.handleUpdateSettings)
				admin.PUT("/dictionaries/stages", s.handleUpdateStageDictionary)
				admin.PUT("/dictionaries/tags", s.handleUpdateTagDictionary)
				admin.PUT("/dictionaries/languages", s.handleUpdateLangDictionary)
			}
		}
	}

	s.mountEmbeddedSPA(r)
	return r
}

func requestEffectiveHost(r *http.Request) string {
	if r == nil {
		return ""
	}
	if fwd := strings.TrimSpace(r.Header.Get("X-Forwarded-Host")); fwd != "" {
		if idx := strings.Index(fwd, ","); idx >= 0 {
			fwd = fwd[:idx]
		}
		if h := strings.TrimSpace(fwd); h != "" {
			return h
		}
	}
	return strings.TrimSpace(r.Host)
}

func (s *Server) handleHealthz(c *gin.Context) {
	if s.db != nil {
		if sqlDB, err := s.db.DB(); err != nil || sqlDB.PingContext(c.Request.Context()) != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"status": "degraded", "db": "unavailable"})
			return
		}
	}
	c.JSON(http.StatusOK, gin.H{"status": "ok", "db": "ok"})
}

func (s *Server) isInitialized() bool {
	var count int64
	s.db.Model(&model.User{}).Count(&count)
	return count > 0
}

func (s *Server) getSetting(key, fallback string) string {
	var st model.SystemSetting
	if err := s.db.Where("key = ?", key).Limit(1).Find(&st).Error; err == nil && st.Key != "" && st.ValueJSON != "" {
		return st.ValueJSON
	}
	return fallback
}

func (s *Server) saveSetting(tx *gorm.DB, key, val string) error {
	st := model.SystemSetting{
		Key:       key,
		ValueJSON: val,
		UpdatedAt: time.Now(),
	}
	return tx.Save(&st).Error
}

func (s *Server) handleBootstrapStatus(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"initialized":  s.isInitialized(),
		"company_name": s.getSetting(model.SettingCompanyName, "Sealo Workspace"),
	})
}

type bootstrapInitReq struct {
	CompanyName string `json:"company_name" binding:"required"`
	Username    string `json:"username" binding:"required"`
	DisplayName string `json:"display_name" binding:"required"`
	Password    string `json:"password" binding:"required"`
}

func (s *Server) handleBootstrapInit(c *gin.Context) {
	var req bootstrapInitReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请完整填写公司名称与超管账号信息"})
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	req.CompanyName = strings.TrimSpace(req.CompanyName)
	req.DisplayName = strings.TrimSpace(req.DisplayName)
	if len(req.Password) < 6 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "管理员密码长度至少为 6 位"})
		return
	}

	var adminUser model.User
	err := s.db.Transaction(func(tx *gorm.DB) error {
		var count int64
		if err := tx.Model(&model.User{}).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return errors.New("already_initialized")
		}

		hash, err := auth.HashPassword(req.Password)
		if err != nil {
			return err
		}
		now := time.Now()
		adminUser = model.User{
			Username:     req.Username,
			PasswordHash: hash,
			DisplayName:  req.DisplayName,
			Role:         model.RoleAdmin,
			IsActive:     true,
			LastLoginAt:  &now,
		}
		if err := tx.Create(&adminUser).Error; err != nil {
			return err
		}
		if err := s.saveSetting(tx, model.SettingCompanyName, req.CompanyName); err != nil {
			return err
		}
		if err := s.saveSetting(tx, model.SettingInitialized, "true"); err != nil {
			return err
		}
		if err := s.saveSetting(tx, model.SettingMaskContactAgent, "true"); err != nil {
			return err
		}
		return s.saveSetting(tx, model.SettingOutboundTranslate, "preview")
	})

	if err != nil {
		if err.Error() == "already_initialized" {
			c.JSON(http.StatusConflict, gin.H{"error": "系统已完成初始化，请直接登录"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "初始化失败: " + err.Error()})
		return
	}

	token, err := auth.IssueToken(s.cfg.JWTSecret, &adminUser, 7*24*time.Hour)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "签发令牌失败"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"token":        token,
		"user":         adminUser,
		"company_name": req.CompanyName,
	})
}

type loginReq struct {
	Username string `json:"username" binding:"required"`
	Password string `json:"password" binding:"required"`
}

func (s *Server) handleLogin(c *gin.Context) {
	var req loginReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请输入账号与密码"})
		return
	}

	username := strings.TrimSpace(req.Username)
	clientIP := c.ClientIP()
	if allowed, retryAfter := s.loginLimiter.Allow(clientIP, username); !allowed {
		secs := int(math.Ceil(retryAfter.Seconds()))
		if secs < 1 {
			secs = 1
		}
		c.Header("Retry-After", strconv.Itoa(secs))
		c.JSON(http.StatusTooManyRequests, gin.H{"error": fmt.Sprintf("登录失败次数过多，请 %d 秒后再试", secs)})
		return
	}

	var user model.User
	if err := s.db.Where("username = ?", username).First(&user).Error; err != nil {
		s.loginLimiter.RecordFailure(clientIP, username)
		c.JSON(http.StatusUnauthorized, gin.H{"error": "账号或密码错误"})
		return
	}
	if !user.IsActive {
		c.JSON(http.StatusForbidden, gin.H{"error": "该坐席账号已被停用，请联系管理员"})
		return
	}
	if !auth.CheckPassword(user.PasswordHash, req.Password) {
		s.loginLimiter.RecordFailure(clientIP, username)
		c.JSON(http.StatusUnauthorized, gin.H{"error": "账号或密码错误"})
		return
	}

	s.loginLimiter.Reset(clientIP, username)
	now := time.Now()
	s.db.Model(&user).Update("last_login_at", &now)

	token, err := auth.IssueToken(s.cfg.JWTSecret, &user, 7*24*time.Hour)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "生成登录凭证失败"})
		return
	}

	s.decorateUserAvatar(&user, s.privateChannelAvatarMap())
	c.JSON(http.StatusOK, gin.H{
		"token":        token,
		"user":         user,
		"company_name": s.getSetting(model.SettingCompanyName, "Sealo Workspace"),
	})
}

func (s *Server) privateChannelAvatarMap() map[uint]string {
	var privChannels []model.WAChannel
	s.db.Where("share_mode = ? AND owner_user_id IS NOT NULL AND avatar_url != ''", model.ShareModePrivate).
		Order("id asc").
		Find(&privChannels)
	privChannels = s.filterVisibleChannels(privChannels)

	type candidate struct {
		url    string
		online bool
	}
	best := make(map[uint]candidate)
	for _, ch := range privChannels {
		if ch.OwnerUserID == nil {
			continue
		}
		av := strings.TrimSpace(ch.AvatarURL)
		if av == "" {
			continue
		}
		online := ch.Status == model.ChannelStatusOnline
		prev, exists := best[*ch.OwnerUserID]
		if !exists || (!prev.online && online) {
			best[*ch.OwnerUserID] = candidate{url: av, online: online}
		}
	}
	out := make(map[uint]string, len(best))
	for uid, c := range best {
		out[uid] = c.url
	}
	return out
}

func (s *Server) decorateUserAvatar(u *model.User, privMap map[uint]string) {
	if u == nil {
		return
	}
	custom := strings.TrimSpace(u.AvatarURL)
	u.HasCustomAvatar = custom != ""
	if custom != "" {
		u.AvatarURL = custom
		return
	}
	if privMap != nil {
		if fallback := strings.TrimSpace(privMap[u.ID]); fallback != "" {
			u.AvatarURL = fallback
		}
	}
}

func (s *Server) handleMe(c *gin.Context) {
	user := auth.CurrentUser(c)
	userCopy := *user
	s.decorateUserAvatar(&userCopy, s.privateChannelAvatarMap())
	var activeSeats, openAlerts int64
	s.db.Model(&model.User{}).Where("is_active = ?", true).Count(&activeSeats)
	var allChannels []model.WAChannel
	s.db.Find(&allChannels)
	visibleChannels := s.filterVisibleChannels(allChannels)
	totalChannels := int64(len(visibleChannels))
	s.db.Model(&model.RiskAlert{}).Where("is_resolved = ?", false).Count(&openAlerts)

	c.JSON(http.StatusOK, gin.H{
		"user":               userCopy,
		"company_name":       s.getSetting(model.SettingCompanyName, "Sealo Workspace"),
		"enable_sandbox_sim": s.isSandboxSimEnabled(),
		"stats": gin.H{
			"active_seats":   activeSeats,
			"total_channels": totalChannels,
			"open_alerts":    openAlerts,
		},
	})
}

func (s *Server) handleWS(c *gin.Context) {
	user := auth.CurrentUser(c)
	s.hub.ServeWS(c.Writer, c.Request, user)
}

func (s *Server) handleListUsers(c *gin.Context) {
	var users []model.User
	s.db.Order("id asc").Find(&users)
	privMap := s.privateChannelAvatarMap()
	for i := range users {
		s.decorateUserAvatar(&users[i], privMap)
	}
	c.JSON(http.StatusOK, gin.H{"users": users})
}

func (s *Server) handleListColleagues(c *gin.Context) {
	var users []model.User
	s.db.Select("id", "username", "display_name", "role", "group_name", "avatar_url", "is_active", "created_at").
		Where("is_active = ?", true).
		Order("id asc").
		Find(&users)
	privMap := s.privateChannelAvatarMap()
	for i := range users {
		s.decorateUserAvatar(&users[i], privMap)
	}
	c.JSON(http.StatusOK, gin.H{"users": users})
}

type createUserReq struct {
	Username    string `json:"username" binding:"required"`
	DisplayName string `json:"display_name" binding:"required"`
	Password    string `json:"password" binding:"required"`
	Role        string `json:"role"`
	GroupName   string `json:"group_name"`
	WeComUserID string `json:"wecom_userid"`
}

func (s *Server) handleCreateUser(c *gin.Context) {
	var req createUserReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请完整填写坐席账号、姓名与密码"})
		return
	}
	username := strings.TrimSpace(req.Username)
	displayName := strings.TrimSpace(req.DisplayName)
	if username == "" || displayName == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请完整填写坐席账号、姓名与密码"})
		return
	}
	if strings.ContainsAny(username, " \t\r\n") {
		c.JSON(http.StatusBadRequest, gin.H{"error": "登录用户名不能包含空格"})
		return
	}
	if len([]rune(username)) > 64 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "登录用户名长度不能超过 64 个字符"})
		return
	}
	if len([]rune(displayName)) > 100 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "成员姓名长度不能超过 100 个字符"})
		return
	}
	if len(req.Password) < 6 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "密码至少需要 6 位字符"})
		return
	}

	role := strings.TrimSpace(req.Role)
	if role != model.RoleAdmin && role != model.RoleAgent {
		role = model.RoleAgent
	}

	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "密码加密失败"})
		return
	}

	wecomUID := strings.TrimSpace(req.WeComUserID)
	if len([]rune(wecomUID)) > 128 {
		wecomUID = string([]rune(wecomUID)[:128])
	}

	u := model.User{
		Username:     username,
		PasswordHash: hash,
		DisplayName:  displayName,
		Role:         role,
		GroupName:    strings.TrimSpace(req.GroupName),
		WeComUserID:  wecomUID,
		IsActive:     true,
	}
	if err := s.db.Create(&u).Error; err != nil {
		c.JSON(http.StatusConflict, gin.H{"error": "用户名已存在，请更换其他登录名"})
		return
	}
	s.hub.BroadcastAll("user.updated", gin.H{"user_id": u.ID})
	c.JSON(http.StatusCreated, gin.H{"user": u})
}

type updateUserReq struct {
	Username    *string `json:"username"`
	DisplayName *string `json:"display_name"`
	Role        *string `json:"role"`
	GroupName   *string `json:"group_name"`
	WeComUserID *string `json:"wecom_userid"`
	IsActive    *bool   `json:"is_active"`
	Password    *string `json:"password"`
}

func (s *Server) handleUpdateUser(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的用户 ID"})
		return
	}
	current := auth.CurrentUser(c)

	var target model.User
	if err := s.db.First(&target, id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "未找到该坐席"})
		return
	}

	var req updateUserReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请求参数错误"})
		return
	}

	if req.Username != nil {
		newUsername := strings.TrimSpace(*req.Username)
		if newUsername == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "登录用户名不能为空"})
			return
		}
		if strings.ContainsAny(newUsername, " \t\r\n") {
			c.JSON(http.StatusBadRequest, gin.H{"error": "登录用户名不能包含空格"})
			return
		}
		if len([]rune(newUsername)) > 64 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "登录用户名长度不能超过 64 个字符"})
			return
		}
		if newUsername != target.Username {
			var dupCount int64
			s.db.Model(&model.User{}).Where("username = ? AND id != ?", newUsername, target.ID).Count(&dupCount)
			if dupCount > 0 {
				c.JSON(http.StatusConflict, gin.H{"error": "用户名已存在，请更换其他登录名"})
				return
			}
			target.Username = newUsername
		}
	}
	if req.IsActive != nil {
		if target.ID == current.ID && !*req.IsActive {
			c.JSON(http.StatusBadRequest, gin.H{"error": "不能停用当前登录的超管账号"})
			return
		}
		target.IsActive = *req.IsActive
	}
	if req.DisplayName != nil {
		newName := strings.TrimSpace(*req.DisplayName)
		if newName == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "成员真实姓名不能为空"})
			return
		}
		if len([]rune(newName)) > 100 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "成员姓名长度不能超过 100 个字符"})
			return
		}
		target.DisplayName = newName
	}
	if req.Role != nil {
		newRole := strings.TrimSpace(*req.Role)
		if newRole != model.RoleAdmin && newRole != model.RoleAgent {
			c.JSON(http.StatusBadRequest, gin.H{"error": "无效的角色类型"})
			return
		}
		if target.ID == current.ID && newRole != model.RoleAdmin {
			c.JSON(http.StatusBadRequest, gin.H{"error": "不能降级当前登录超管的角色"})
			return
		}
		target.Role = newRole
	}
	if req.GroupName != nil {
		target.GroupName = strings.TrimSpace(*req.GroupName)
	}
	if req.WeComUserID != nil {
		wecomUID := strings.TrimSpace(*req.WeComUserID)
		if len([]rune(wecomUID)) > 128 {
			wecomUID = string([]rune(wecomUID)[:128])
		}
		target.WeComUserID = wecomUID
	}
	if req.Password != nil && *req.Password != "" {
		if len(*req.Password) < 6 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "新密码长度至少 6 位"})
			return
		}
		hash, err := auth.HashPassword(*req.Password)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "密码更新失败"})
			return
		}
		target.PasswordHash = hash
	}

	if err := s.db.Save(&target).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "更新失败"})
		return
	}
	s.hub.BroadcastAll("user.updated", gin.H{"user_id": target.ID})
	s.decorateUserAvatar(&target, s.privateChannelAvatarMap())
	c.JSON(http.StatusOK, gin.H{"user": target})
}

type updateMeReq struct {
	DisplayName     *string `json:"display_name"`
	CurrentPassword string  `json:"current_password"`
	NewPassword     string  `json:"new_password"`
}

func (s *Server) handleUpdateMe(c *gin.Context) {
	current := auth.CurrentUser(c)
	var target model.User
	if err := s.db.First(&target, current.ID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "账号不存在"})
		return
	}

	var req updateMeReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请求参数错误"})
		return
	}

	if req.DisplayName != nil {
		name := strings.TrimSpace(*req.DisplayName)
		if name == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "个人姓名不能为空"})
			return
		}
		if len([]rune(name)) > 100 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "个人姓名长度不能超过 100 个字符"})
			return
		}
		target.DisplayName = name
	}

	if req.NewPassword != "" {
		if req.CurrentPassword == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "修改密码时请输入当前原密码"})
			return
		}
		if !auth.CheckPassword(target.PasswordHash, req.CurrentPassword) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "原密码不正确，请重新输入"})
			return
		}
		if len(req.NewPassword) < 6 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "新密码长度至少 6 位"})
			return
		}
		hash, err := auth.HashPassword(req.NewPassword)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "密码更新失败"})
			return
		}
		target.PasswordHash = hash
	}

	if err := s.db.Save(&target).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "个人资料保存失败"})
		return
	}

	s.hub.BroadcastAll("user.updated", gin.H{"user_id": target.ID})
	s.decorateUserAvatar(&target, s.privateChannelAvatarMap())
	c.JSON(http.StatusOK, gin.H{"user": target})
}

func (s *Server) handleListChannels(c *gin.Context) {
	user := auth.CurrentUser(c)
	var channels []model.WAChannel
	q := s.db.Order("id asc")
	if user.Role != model.RoleAdmin {
		q = q.Where("share_mode = ? OR owner_user_id = ?", model.ShareModeMain, user.ID)
	}
	q.Find(&channels)
	channels = s.filterVisibleChannels(channels)
	if user.Role == model.RoleAdmin {
		for i := range channels {
			channels[i].PopulateAdminWABAView()
		}
	}
	c.JSON(http.StatusOK, gin.H{"channels": channels})
}

type createChannelReq struct {
	Name              string `json:"name" binding:"required"`
	ChannelType       string `json:"channel_type"`
	ShareMode         string `json:"share_mode"`
	OwnerUserID       *uint  `json:"owner_user_id"`
	Phone             string `json:"phone"`
	ProxyURL          string `json:"proxy_url"`
	DeviceNote        string `json:"device_note"`
	WABAPhoneNumberID string `json:"waba_phone_number_id"`
	WABABusinessID    string `json:"waba_business_id"`
	WABAAccessToken   string `json:"waba_access_token"`
	WABAVerifyToken   string `json:"waba_verify_token"`
	WABAAppSecret     string `json:"waba_app_secret"`
	WABABaseURL       string `json:"waba_base_url"`
}

func (s *Server) handleCreateChannel(c *gin.Context) {
	var req createChannelReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请填写通道名称"})
		return
	}

	channelType := strings.TrimSpace(req.ChannelType)
	switch channelType {
	case model.ChannelTypePersonalQR, model.ChannelTypeWABAAPI:
	default:
		channelType = model.ChannelTypePersonalQR
	}

	shareMode := req.ShareMode
	if shareMode != model.ShareModeMain && shareMode != model.ShareModePrivate {
		shareMode = model.ShareModeMain
	}
	var ownerID *uint
	if shareMode == model.ShareModePrivate {
		ownerID = req.OwnerUserID
	}

	if strings.TrimSpace(req.ProxyURL) != "" {
		if _, err := wa.ValidateProxyURL(req.ProxyURL); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
	}

	initialStatus := model.ChannelStatusQRWait
	wabaPhoneID := strings.TrimSpace(req.WABAPhoneNumberID)
	wabaBusinessID := strings.TrimSpace(req.WABABusinessID)
	wabaToken := strings.TrimSpace(req.WABAAccessToken)
	wabaVerify := strings.TrimSpace(req.WABAVerifyToken)
	wabaSecret := strings.TrimSpace(req.WABAAppSecret)
	wabaBaseURL := ""
	phone := strings.TrimSpace(req.Phone)

	if channelType == model.ChannelTypeWABAAPI {
		if strings.TrimSpace(req.DeviceNote) != model.DeviceNoteSandboxLab && (wabaPhoneID == "" || wabaToken == "") {
			c.JSON(http.StatusBadRequest, gin.H{"error": "选择官方 Cloud API 时必须填写 Phone Number ID 与 Permanent Access Token"})
			return
		}
		if wabaVerify == "" {
			wabaVerify = generateVerifyToken()
		}
		wabaBaseURL = wa.ResolveWABABaseURL(req.WABABaseURL)
		initialStatus = model.ChannelStatusOnline
	}

	ch := model.WAChannel{
		Name:              strings.TrimSpace(req.Name),
		ChannelType:       channelType,
		ShareMode:         shareMode,
		OwnerUserID:       ownerID,
		Phone:             phone,
		ProxyURL:          strings.TrimSpace(req.ProxyURL),
		CircuitState:      model.CircuitClosed,
		Status:            initialStatus,
		DeviceNote:        strings.TrimSpace(req.DeviceNote),
		WABAPhoneNumberID: wabaPhoneID,
		WABABusinessID:    wabaBusinessID,
		WABAAccessToken:   wabaToken,
		WABAVerifyToken:   wabaVerify,
		WABAAppSecret:     wabaSecret,
		WABABaseURL:       wabaBaseURL,
	}
	if err := s.db.Create(&ch).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "创建消息通道失败"})
		return
	}
	ch.PopulateAdminWABAView()
	c.JSON(http.StatusCreated, gin.H{"channel": ch})
}

func (s *Server) handleDeleteChannel(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的通道 ID"})
		return
	}
	if s.waMgr != nil {
		s.waMgr.StopChannel(uint(id))
	}
	s.db.Delete(&model.WAChannel{}, id)
	c.JSON(http.StatusOK, gin.H{"deleted": true})
}

func (s *Server) handleGetSettings(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"company_name":            s.getSetting(model.SettingCompanyName, "Sealo Workspace"),
		"mask_contact_for_agent":  s.getSetting(model.SettingMaskContactAgent, "true") == "true",
		"outbound_translate_mode": s.getSetting(model.SettingOutboundTranslate, "preview"),
		"enable_sandbox_sim":      s.isSandboxSimEnabled(),
		"sim_channel_count":       len(s.sandboxSimChannelIDSet()),
	})
}

type updateSettingsReq struct {
	CompanyName           *string `json:"company_name"`
	MaskContactForAgent   *bool   `json:"mask_contact_for_agent"`
	OutboundTranslateMode *string `json:"outbound_translate_mode"`
	EnableSandboxSim      *bool   `json:"enable_sandbox_sim"`
}

func (s *Server) handleUpdateSettings(c *gin.Context) {
	var req updateSettingsReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "参数格式错误"})
		return
	}
	if req.CompanyName != nil && strings.TrimSpace(*req.CompanyName) != "" {
		_ = s.saveSetting(s.db, model.SettingCompanyName, strings.TrimSpace(*req.CompanyName))
	}
	if req.MaskContactForAgent != nil {
		val := "false"
		if *req.MaskContactForAgent {
			val = "true"
		}
		_ = s.saveSetting(s.db, model.SettingMaskContactAgent, val)
	}
	if req.OutboundTranslateMode != nil && (*req.OutboundTranslateMode == "preview" || *req.OutboundTranslateMode == "direct") {
		_ = s.saveSetting(s.db, model.SettingOutboundTranslate, *req.OutboundTranslateMode)
	}
	if req.EnableSandboxSim != nil {
		val := "false"
		if *req.EnableSandboxSim {
			val = "true"
		}
		_ = s.saveSetting(s.db, model.SettingEnableSandboxSim, val)
		s.hub.BroadcastAll("settings.updated", map[string]any{
			"enable_sandbox_sim": *req.EnableSandboxSim,
		})
	}
	s.handleGetSettings(c)
}

func (s *Server) mountEmbeddedSPA(r *gin.Engine) {
	distFS, err := fs.Sub(sealo.WebDistFS, "web/dist")
	if err != nil {
		return
	}
	fileServer := http.FileServer(http.FS(distFS))

	r.NoRoute(func(c *gin.Context) {
		if strings.HasPrefix(c.Request.URL.Path, "/api/") {
			c.JSON(http.StatusNotFound, gin.H{"error": "API route not found"})
			return
		}

		cleanPath := strings.TrimPrefix(c.Request.URL.Path, "/")
		if cleanPath != "" {
			if f, err := distFS.Open(cleanPath); err == nil {
				_ = f.Close()
				fileServer.ServeHTTP(c.Writer, c.Request)
				return
			}
		}

		indexBytes, err := fs.ReadFile(distFS, "index.html")
		if err != nil {
			c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(`<!doctype html><html><body style="font-family:sans-serif;padding:2rem"><h2>Sealo API Server is Running</h2><p>Frontend bundle not embedded yet. Run <code>pnpm --dir web dev</code> or build frontend into <code>web/dist</code>.</p></body></html>`))
			return
		}
		c.Header("Cache-Control", "no-cache, no-store, must-revalidate")
		c.Data(http.StatusOK, "text/html; charset=utf-8", indexBytes)
	})
}
