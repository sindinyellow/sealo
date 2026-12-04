package wa

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"math/big"
	"mime"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"

	_ "github.com/glebarez/go-sqlite"
	qrcode "github.com/skip2/go-qrcode"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waCommon"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/store/sqlstore"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	waLog "go.mau.fi/whatsmeow/util/log"
	"google.golang.org/protobuf/proto"
	"gorm.io/gorm"

	"github.com/sindinyellow/sealo/internal/core/inbox"
	"github.com/sindinyellow/sealo/internal/core/storage"
	"github.com/sindinyellow/sealo/internal/core/ws"
	"github.com/sindinyellow/sealo/internal/model"
)

// OutboundTask represents a queued outbound message for single-writer paced delivery.
type OutboundTask struct {
	TargetJID    string
	Text         string
	MediaType    string // "" | "image" | "video" | "audio" | "document"
	MimeType     string
	FileName     string
	FileBytes    []byte
	SenderUserID uint
	ResultCh     chan OutboundResult
}

type OutboundResult struct {
	WAMsgID         string
	ActualMediaType string
	SentAt          time.Time
	Err             error
}

type channelInstance struct {
	channelID   uint
	proxyURL    string
	client      *whatsmeow.Client
	mediaClient *http.Client
	ctx         context.Context
	sendQueue   chan OutboundTask
	cancel      context.CancelFunc

	qrMu        sync.RWMutex
	latestQRPNG string

	presenceMu      sync.Mutex
	lastAvailableAt time.Time
	lastActivityAt  time.Time
	idleTimer       *time.Timer

	selfSentMu  sync.Mutex
	selfSentIDs map[string]time.Time

	historyMediaQueue chan historyMediaTask
	historySyncMu     sync.Mutex
	onDemandMu        sync.Mutex
	onDemandWaiters   map[string][]chan onDemandSyncResult
}

func (inst *channelInstance) markSelfSent(id string) {
	if inst == nil || id == "" {
		return
	}
	now := time.Now()
	inst.selfSentMu.Lock()
	if inst.selfSentIDs == nil {
		inst.selfSentIDs = make(map[string]time.Time)
	}
	if len(inst.selfSentIDs) > 256 {
		cutoff := now.Add(-5 * time.Minute)
		for k, ts := range inst.selfSentIDs {
			if ts.Before(cutoff) {
				delete(inst.selfSentIDs, k)
			}
		}
	}
	inst.selfSentIDs[id] = now
	inst.selfSentMu.Unlock()
}

func (inst *channelInstance) isSelfSent(id string) bool {
	if inst == nil || id == "" {
		return false
	}
	now := time.Now()
	inst.selfSentMu.Lock()
	ts, ok := inst.selfSentIDs[id]
	if ok && now.Sub(ts) > 5*time.Minute {
		delete(inst.selfSentIDs, id)
		ok = false
	}
	inst.selfSentMu.Unlock()
	return ok
}

func (inst *channelInstance) stopIdleTimer() {
	if inst == nil {
		return
	}
	inst.presenceMu.Lock()
	if inst.idleTimer != nil {
		inst.idleTimer.Stop()
		inst.idleTimer = nil
	}
	inst.lastAvailableAt = time.Time{}
	inst.lastActivityAt = time.Time{}
	inst.presenceMu.Unlock()
}

type cachedGroupMeta struct {
	Name        string
	Topic       string
	MemberCount int
	FetchedAt   time.Time
}

const groupMetaCacheTTL = 30 * time.Minute

// Manager coordinates multiple concurrent whatsmeow clients, proxy circuit breakers, and single-writer queues.
type Manager struct {
	db         *gorm.DB
	waSQLDB    *sql.DB
	container  *sqlstore.Container
	pipeline   *inbox.Pipeline
	hub        *ws.Hub
	mediaDir   string
	mediaStore *storage.MediaStore

	mu        sync.RWMutex
	instances map[uint]*channelInstance

	avatarMu      sync.Mutex
	avatarChecked map[string]time.Time

	groupMu      sync.Mutex
	groupChecked map[string]cachedGroupMeta
}

// SetMediaStore configures the unified MediaStore (Aliyun OSS or local disk) for inbound WhatsApp media & avatars.
func (m *Manager) SetMediaStore(store *storage.MediaStore) {
	m.mediaStore = store
	if store != nil {
		m.mediaDir = store.LocalDir()
	} else {
		m.mediaDir = ""
	}
}

// SetMediaDir configures the local directory where inbound WhatsApp images and documents are archived.
func (m *Manager) SetMediaDir(dir string) {
	cleanDir := strings.TrimSpace(dir)
	m.mediaDir = cleanDir
	if cleanDir != "" {
		m.mediaStore = storage.NewMediaStore(cleanDir, m.db)
	} else {
		m.mediaStore = nil
	}
}

func NewManager(db *gorm.DB, waStoreDSN string, pipeline *inbox.Pipeline, hub *ws.Hub) (*Manager, error) {
	ConfigureBrowserFingerprint()

	dsn := waStoreDSN
	if !strings.Contains(dsn, "?") {
		dsn += "?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=busy_timeout(5000)"
	}

	sqlDB, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open wa_store sqlite failed: %w", err)
	}
	if _, err := sqlDB.Exec("PRAGMA foreign_keys = ON; PRAGMA journal_mode = WAL; PRAGMA synchronous = NORMAL; PRAGMA busy_timeout = 5000;"); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("init wa_store pragmas failed: %w", err)
	}

	container := sqlstore.NewWithDB(sqlDB, "sqlite", nil)
	if err := container.Upgrade(context.Background()); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("upgrade wa_store schema failed: %w", err)
	}

	return &Manager{
		db:            db,
		waSQLDB:       sqlDB,
		container:     container,
		pipeline:      pipeline,
		hub:           hub,
		instances:     make(map[uint]*channelInstance),
		avatarChecked: make(map[string]time.Time),
		groupChecked:  make(map[string]cachedGroupMeta),
	}, nil
}

func (m *Manager) Close() error {
	m.mu.Lock()
	for _, inst := range m.instances {
		inst.stopIdleTimer()
		inst.cancel()
		if inst.client != nil {
			inst.client.Disconnect()
		}
	}
	m.instances = make(map[uint]*channelInstance)
	m.mu.Unlock()

	if m.waSQLDB != nil {
		return m.waSQLDB.Close()
	}
	return nil
}

// AutoRestorePairedSessions reconnects previously paired channels whose circuit breaker is closed.
func (m *Manager) AutoRestorePairedSessions() {
	var channels []model.WAChannel
	m.db.Where("jid != '' AND circuit_state = ? AND status != ?", model.CircuitClosed, model.ChannelStatusKicked).Find(&channels)
	for _, ch := range channels {
		if ch.DeviceNote == "SIMULATED" || ch.ChannelType == model.ChannelTypeWABAAPI {
			continue
		}
		go func(id uint) {
			_, _, _ = m.StartOrPairChannel(id)
		}(ch.ID)
	}
}

// GetLatestQR returns the cached Base64 PNG QR image if the channel is waiting for QR scan.
func (m *Manager) GetLatestQR(channelID uint) string {
	m.mu.RLock()
	inst, ok := m.instances[channelID]
	m.mu.RUnlock()
	if !ok {
		return ""
	}
	inst.qrMu.RLock()
	defer inst.qrMu.RUnlock()
	return inst.latestQRPNG
}

// StartOrPairChannel enforces the proxy Hard Circuit Breaker, initializes whatsmeow, and starts QR pairing or session reconnect.
func (m *Manager) StartOrPairChannel(channelID uint) (string, string, error) {
	var ch model.WAChannel
	if err := m.db.First(&ch, channelID).Error; err != nil {
		return "", "", errors.New("未找到该 WhatsApp 通道")
	}

	if ch.ChannelType == model.ChannelTypeWABAAPI {
		return "", ch.Status, errors.New("官方 Cloud API 通道无需扫码配对")
	}

	// Simulated sandbox channel bypasses network socket while testing full pipeline
	if ch.DeviceNote == "SIMULATED" {
		_ = m.db.Model(&ch).Updates(map[string]any{
			"status":        model.ChannelStatusOnline,
			"circuit_state": model.CircuitClosed,
		}).Error
		ch.Status = model.ChannelStatusOnline
		m.hub.BroadcastAdmins("channel.updated", ch)
		return "", ch.Status, nil
	}

	// 1. Hard Circuit Breaker pre-flight check: NEVER dial WhatsApp directly if proxy fails!
	if strings.TrimSpace(ch.ProxyURL) != "" {
		if err := ProbeProxy(context.Background(), ch.ProxyURL, 5*time.Second); err != nil {
			m.stopInstance(channelID)
			m.pipeline.HandleCircuitTripped(channelID, err.Error())
			return "", model.ChannelStatusOffline, err
		}
	}

	// Reset tripped state once proxy probe passes
	if ch.CircuitState == model.CircuitTripped {
		_ = m.db.Model(&ch).Updates(map[string]any{
			"circuit_state":  model.CircuitClosed,
			"circuit_reason": "",
		}).Error
	}

	// Stop existing instance if restarting
	m.stopInstance(channelID)

	ctx, cancel := context.WithCancel(context.Background())
	devStore, err := m.resolveDeviceStore(ctx, ch.JID)
	if err != nil {
		cancel()
		return "", "", fmt.Errorf("加载设备密钥库失败: %w", err)
	}

	cli := whatsmeow.NewClient(devStore, waLog.Stdout(fmt.Sprintf("WA#%d", channelID), "INFO", false))
	cli.DisableLoginAutoReconnect = true
	wsClient, mediaClient, err := BuildChannelHTTPClients(ch.ProxyURL)
	if err != nil {
		cancel()
		if strings.TrimSpace(ch.ProxyURL) != "" {
			m.pipeline.HandleCircuitTripped(channelID, "代理隧道初始化失败: "+err.Error())
		}
		return "", model.ChannelStatusOffline, err
	}
	cli.SetPreLoginHTTPClient(wsClient)
	cli.SetWebsocketHTTPClient(wsClient)
	cli.SetMediaHTTPClient(mediaClient)
	if strings.TrimSpace(ch.ProxyURL) != "" {
		// Disable blind auto-reconnect so every reconnect goes through ProbeProxy first!
		cli.EnableAutoReconnect = false
	}

	inst := &channelInstance{
		channelID:         channelID,
		proxyURL:          strings.TrimSpace(ch.ProxyURL),
		client:            cli,
		mediaClient:       mediaClient,
		ctx:               ctx,
		sendQueue:         make(chan OutboundTask, 128),
		cancel:            cancel,
		historyMediaQueue: make(chan historyMediaTask, 256),
		onDemandWaiters:   make(map[string][]chan onDemandSyncResult),
	}

	cli.AddEventHandler(func(evt any) {
		m.handleEvent(inst, evt)
	})

	m.mu.Lock()
	m.instances[channelID] = inst
	m.mu.Unlock()

	go m.runSingleWriterSendQueue(ctx, inst)
	go m.runHistoryMediaWorker(ctx, inst)

	// Unpaired device -> subscribe to QR channel before Connect()
	if cli.Store.ID == nil {
		qrChan, err := cli.GetQRChannel(ctx)
		if err != nil {
			m.stopInstance(channelID)
			return "", "", fmt.Errorf("获取登录二维码通道失败: %w", err)
		}

		firstQRCh := make(chan string, 1)
		go func() {
			sentFirst := false
			for item := range qrChan {
				switch item.Event {
				case "code":
					dataURL := encodeQRDataURL(item.Code)
					inst.qrMu.Lock()
					inst.latestQRPNG = dataURL
					inst.qrMu.Unlock()

					if !sentFirst {
						sentFirst = true
						select {
						case firstQRCh <- dataURL:
						default:
						}
					}
					m.hub.BroadcastAdmins("channel.qr", map[string]any{
						"channel_id": channelID,
						"qr_data":    dataURL,
					})
				case "success":
					inst.qrMu.Lock()
					inst.latestQRPNG = ""
					inst.qrMu.Unlock()
				case "timeout", "err-client-outdated":
					inst.qrMu.Lock()
					inst.latestQRPNG = ""
					inst.qrMu.Unlock()
					m.hub.BroadcastAdmins("channel.qr_expired", map[string]any{
						"channel_id": channelID,
						"reason":     item.Event,
					})
				}
			}
		}()

		if err := cli.Connect(); err != nil {
			m.stopInstance(channelID)
			if inst.proxyURL != "" {
				m.pipeline.HandleCircuitTripped(channelID, err.Error())
			}
			return "", model.ChannelStatusOffline, fmt.Errorf("连接 WhatsApp 失败: %w", err)
		}

		_ = m.db.Model(&model.WAChannel{}).Where("id = ?", channelID).Updates(map[string]any{
			"status":         model.ChannelStatusQRWait,
			"circuit_state":  model.CircuitClosed,
			"circuit_reason": "",
		}).Error
		var updatedCh model.WAChannel
		if m.db.First(&updatedCh, channelID).Error == nil {
			m.hub.BroadcastAdmins("channel.updated", updatedCh)
		}

		select {
		case qr := <-firstQRCh:
			return qr, model.ChannelStatusQRWait, nil
		case <-time.After(8 * time.Second):
			return inst.GetQR(), model.ChannelStatusQRWait, nil
		}
	}

	// Already paired -> connect directly (via proxy if configured)
	if err := cli.Connect(); err != nil {
		m.stopInstance(channelID)
		if inst.proxyURL != "" {
			m.pipeline.HandleCircuitTripped(channelID, err.Error())
		}
		return "", model.ChannelStatusOffline, fmt.Errorf("重连 WhatsApp 会话失败: %w", err)
	}

	return "", model.ChannelStatusOnline, nil
}

func (inst *channelInstance) GetQR() string {
	inst.qrMu.RLock()
	defer inst.qrMu.RUnlock()
	return inst.latestQRPNG
}

// StopChannel cleanly disconnects and removes a running WhatsApp channel instance.
func (m *Manager) StopChannel(channelID uint) {
	m.stopInstance(channelID)
}

// IsChannelConnected reports whether the channel currently has an active live WhatsApp socket.
func (m *Manager) IsChannelConnected(channelID uint) bool {
	m.mu.RLock()
	inst, ok := m.instances[channelID]
	m.mu.RUnlock()
	return ok && inst.client != nil && inst.client.IsConnected()
}

func (m *Manager) stopInstance(channelID uint) {
	m.mu.Lock()
	inst, ok := m.instances[channelID]
	if ok {
		delete(m.instances, channelID)
	}
	m.mu.Unlock()
	if ok {
		inst.stopIdleTimer()
		inst.cancel()
		if inst.client != nil {
			inst.client.Disconnect()
		}
	}
}

func (m *Manager) resolveDeviceStore(ctx context.Context, rawJID string) (*store.Device, error) {
	if strings.TrimSpace(rawJID) != "" {
		parsed, err := types.ParseJID(strings.TrimSpace(rawJID))
		if err == nil {
			dev, err := m.container.GetDevice(ctx, parsed)
			if err == nil && dev != nil {
				return dev, nil
			}
		}
	}
	return m.container.NewDevice(), nil
}

const (
	presenceRefreshInterval = 45 * time.Second
	presenceIdleTimeout     = 90 * time.Second
)

func cryptoRandDuration(minD, maxD time.Duration) time.Duration {
	if maxD <= minD {
		return minD
	}
	diff := int64(maxD - minD)
	v, err := rand.Int(rand.Reader, big.NewInt(diff+1))
	if err != nil {
		return minD
	}
	return minD + time.Duration(v.Int64())
}

func sleepWithContext(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx == nil || ctx.Err() == nil
	}
	if ctx == nil {
		time.Sleep(d)
		return true
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func (m *Manager) markInstanceOnline(ctx context.Context, inst *channelInstance) {
	if inst == nil || inst.client == nil || !inst.client.IsConnected() {
		return
	}
	if inst.client.Store == nil || len(inst.client.Store.PushName) == 0 {
		return
	}
	if ctx == nil {
		ctx = inst.ctx
	}
	if ctx == nil || ctx.Err() != nil {
		return
	}

	inst.presenceMu.Lock()
	now := time.Now()
	inst.lastActivityAt = now
	needSend := inst.lastAvailableAt.IsZero() || now.Sub(inst.lastAvailableAt) >= presenceRefreshInterval
	if inst.idleTimer != nil {
		inst.idleTimer.Stop()
	}
	inst.idleTimer = time.AfterFunc(presenceIdleTimeout, func() {
		m.markInstanceOfflineOnIdle(inst)
	})
	inst.presenceMu.Unlock()

	if needSend {
		pCtx, pCancel := context.WithTimeout(ctx, 5*time.Second)
		err := inst.client.SendPresence(pCtx, types.PresenceAvailable)
		pCancel()
		if err == nil {
			inst.presenceMu.Lock()
			inst.lastAvailableAt = time.Now()
			inst.presenceMu.Unlock()
		}
	}
}

func (m *Manager) markInstanceOfflineOnIdle(inst *channelInstance) {
	if inst == nil || inst.client == nil || !inst.client.IsConnected() {
		return
	}
	if inst.ctx == nil || inst.ctx.Err() != nil {
		return
	}
	if inst.client.Store == nil || len(inst.client.Store.PushName) == 0 {
		return
	}

	inst.presenceMu.Lock()
	if !inst.lastActivityAt.IsZero() && time.Since(inst.lastActivityAt) < presenceIdleTimeout-time.Second {
		inst.presenceMu.Unlock()
		return
	}
	inst.lastAvailableAt = time.Time{}
	inst.idleTimer = nil
	inst.presenceMu.Unlock()

	pCtx, pCancel := context.WithTimeout(inst.ctx, 5*time.Second)
	_ = inst.client.SendPresence(pCtx, types.PresenceUnavailable)
	pCancel()
}

func (m *Manager) hasChannelHistoryWithJID(channelID uint, targetJID string) bool {
	if m == nil || m.db == nil || channelID == 0 || strings.TrimSpace(targetJID) == "" {
		return false
	}
	parsed, err := types.ParseJID(strings.TrimSpace(targetJID))
	if err != nil || parsed.User == "" {
		return false
	}
	cleanJID := parsed.ToNonAD().String()

	var contactIDs []uint
	m.db.Model(&model.ContactIdentity{}).
		Where("id_value = ?", cleanJID).
		Pluck("contact_id", &contactIDs)
	if len(contactIDs) == 0 && parsed.Server == types.DefaultUserServer {
		m.db.Model(&model.Contact{}).
			Where("primary_phone = ?", "+"+parsed.User).
			Pluck("id", &contactIDs)
	}
	if len(contactIDs) == 0 {
		return false
	}

	var count int64
	m.db.Model(&model.Message{}).
		Where("channel_id = ? AND contact_id IN ? AND ack_status != ?", channelID, contactIDs, "blocked").
		Count(&count)
	return count > 0
}

func computeHumanTypingDelay(text string, mediaType string, isWarm bool) time.Duration {
	runeCount := len([]rune(strings.TrimSpace(text)))
	if mediaType != "" && runeCount == 0 {
		runeCount = 10
	}
	if isWarm {
		extra := time.Duration(runeCount) * 22 * time.Millisecond
		if extra > 650*time.Millisecond {
			extra = 650 * time.Millisecond
		}
		jitter := cryptoRandDuration(0, 350*time.Millisecond)
		d := 800*time.Millisecond + extra + jitter
		if d < 800*time.Millisecond {
			return 800 * time.Millisecond
		}
		if d > 1800*time.Millisecond {
			return 1800 * time.Millisecond
		}
		return d
	}

	extra := time.Duration(runeCount) * 40 * time.Millisecond
	if extra > 1400*time.Millisecond {
		extra = 1400 * time.Millisecond
	}
	jitter := cryptoRandDuration(0, 600*time.Millisecond)
	d := 2000*time.Millisecond + extra + jitter
	if d < 2000*time.Millisecond {
		return 2000 * time.Millisecond
	}
	if d > 4000*time.Millisecond {
		return 4000 * time.Millisecond
	}
	return d
}

// runSingleWriterSendQueue serializes outbound messages per WhatsApp number with human-paced presence simulation.
func (m *Manager) runSingleWriterSendQueue(ctx context.Context, inst *channelInstance) {
	for {
		select {
		case <-ctx.Done():
			return
		case task := <-inst.sendQueue:
			recipient, err := types.ParseJID(task.TargetJID)
			if err != nil {
				task.ResultCh <- OutboundResult{Err: fmt.Errorf("无效的目标 JID: %w", err)}
				continue
			}

			isWarm := m.hasChannelHistoryWithJID(inst.channelID, recipient.ToNonAD().String())
			if !isWarm && recipient.Server == types.DefaultUserServer && recipient.User != "" {
				checkCtx, checkCancel := context.WithTimeout(ctx, 8*time.Second)
				res, checkErr := inst.client.IsOnWhatsApp(checkCtx, []string{"+" + recipient.User})
				checkCancel()
				if checkErr == nil && len(res) > 0 {
					if !res[0].IsIn {
						task.ResultCh <- OutboundResult{Err: errors.New("目标号码未注册 WhatsApp，已自动拦截发送以防触发封号风控")}
						continue
					}
					if !res[0].JID.IsEmpty() {
						recipient = res[0].JID.ToNonAD()
					}
				}
				if !sleepWithContext(ctx, cryptoRandDuration(300*time.Millisecond, 600*time.Millisecond)) {
					task.ResultCh <- OutboundResult{Err: ctx.Err()}
					continue
				}
			}

			m.markInstanceOnline(ctx, inst)

			cpCtx, cpCancel := context.WithTimeout(ctx, 3*time.Second)
			_ = inst.client.SendChatPresence(cpCtx, recipient, types.ChatPresenceComposing, types.ChatPresenceMediaText)
			cpCancel()

			if !sleepWithContext(ctx, computeHumanTypingDelay(task.Text, task.MediaType, isWarm)) {
				pauseCtx, pauseCancel := context.WithTimeout(context.Background(), 2*time.Second)
				_ = inst.client.SendChatPresence(pauseCtx, recipient, types.ChatPresencePaused, types.ChatPresenceMediaText)
				pauseCancel()
				task.ResultCh <- OutboundResult{Err: ctx.Err()}
				continue
			}

			var wireMsg *waE2E.Message
			actualMediaType := task.MediaType
			if task.MediaType != "" && len(task.FileBytes) > 0 {
				var upErr error
				if task.MediaType == "document" {
					wireMsg, upErr = m.uploadAndBuildDocumentMsg(ctx, inst, task)
				} else {
					wireMsg, upErr = m.uploadAndBuildNativeMediaMsg(ctx, inst, task)
					if upErr != nil {
						finalErr := m.tripCircuitIfProxyFailed(ctx, inst, fmt.Errorf("上传媒体至 WhatsApp 失败: %w", upErr))
						if ctx.Err() == nil && inst.client != nil && inst.client.IsConnected() {
							if docMsg, docErr := m.uploadAndBuildDocumentMsg(ctx, inst, task); docErr == nil {
								wireMsg = docMsg
								actualMediaType = "document"
								upErr = nil
							}
						}
						if upErr != nil {
							pauseCtx, pauseCancel := context.WithTimeout(ctx, 2*time.Second)
							_ = inst.client.SendChatPresence(pauseCtx, recipient, types.ChatPresencePaused, types.ChatPresenceMediaText)
							pauseCancel()
							task.ResultCh <- OutboundResult{Err: finalErr}
							continue
						}
					}
				}
				if upErr != nil {
					pauseCtx, pauseCancel := context.WithTimeout(ctx, 2*time.Second)
					_ = inst.client.SendChatPresence(pauseCtx, recipient, types.ChatPresencePaused, types.ChatPresenceMediaText)
					pauseCancel()
					finalErr := m.tripCircuitIfProxyFailed(ctx, inst, fmt.Errorf("上传文档至 WhatsApp 失败: %w", upErr))
					task.ResultCh <- OutboundResult{Err: finalErr}
					continue
				}
			} else {
				wireMsg = &waE2E.Message{
					Conversation: proto.String(task.Text),
				}
			}

			preMsgID := inst.client.GenerateMessageID()
			inst.markSelfSent(string(preMsgID))
			resp, err := inst.client.SendMessage(ctx, recipient, wireMsg, whatsmeow.SendRequestExtra{ID: preMsgID})
			if err != nil {
				finalErr := m.tripCircuitIfProxyFailed(ctx, inst, err)
				if actualMediaType != "" && actualMediaType != "document" && len(task.FileBytes) > 0 && ctx.Err() == nil && inst.client != nil && inst.client.IsConnected() {
					if docMsg, docErr := m.uploadAndBuildDocumentMsg(ctx, inst, task); docErr == nil {
						docMsgID := inst.client.GenerateMessageID()
						inst.markSelfSent(string(docMsgID))
						if resp2, err2 := inst.client.SendMessage(ctx, recipient, docMsg, whatsmeow.SendRequestExtra{ID: docMsgID}); err2 == nil {
							resp = resp2
							err = nil
							actualMediaType = "document"
						} else {
							finalErr = m.tripCircuitIfProxyFailed(ctx, inst, err2)
						}
					}
				}
				if err != nil {
					task.ResultCh <- OutboundResult{Err: finalErr}
					continue
				}
			}
			if actualMediaType == "audio" && strings.TrimSpace(task.Text) != "" {
				capMsgID := inst.client.GenerateMessageID()
				inst.markSelfSent(string(capMsgID))
				_, _ = inst.client.SendMessage(ctx, recipient, &waE2E.Message{
					Conversation: proto.String(task.Text),
				}, whatsmeow.SendRequestExtra{ID: capMsgID})
			}
			task.ResultCh <- OutboundResult{
				WAMsgID:         string(resp.ID),
				ActualMediaType: actualMediaType,
				SentAt:          resp.Timestamp,
			}
		}
	}
}

func (m *Manager) uploadAndBuildDocumentMsg(ctx context.Context, inst *channelInstance, task OutboundTask) (*waE2E.Message, error) {
	upCtx, upCancel := context.WithTimeout(ctx, 180*time.Second)
	up, upErr := inst.client.Upload(upCtx, task.FileBytes, whatsmeow.MediaDocument)
	upCancel()
	if upErr != nil {
		return nil, upErr
	}
	return &waE2E.Message{
		DocumentMessage: &waE2E.DocumentMessage{
			Caption:       proto.String(task.Text),
			Title:         proto.String(task.FileName),
			FileName:      proto.String(task.FileName),
			Mimetype:      proto.String(task.MimeType),
			URL:           proto.String(up.URL),
			DirectPath:    proto.String(up.DirectPath),
			MediaKey:      up.MediaKey,
			FileEncSHA256: up.FileEncSHA256,
			FileSHA256:    up.FileSHA256,
			FileLength:    proto.Uint64(up.FileLength),
		},
	}, nil
}

func (m *Manager) uploadAndBuildNativeMediaMsg(ctx context.Context, inst *channelInstance, task OutboundTask) (*waE2E.Message, error) {
	var waMediaType whatsmeow.MediaType
	switch task.MediaType {
	case "image":
		waMediaType = whatsmeow.MediaImage
	case "video":
		waMediaType = whatsmeow.MediaVideo
	case "audio":
		waMediaType = whatsmeow.MediaAudio
	default:
		return nil, fmt.Errorf("unsupported media type: %s", task.MediaType)
	}

	upCtx, upCancel := context.WithTimeout(ctx, 180*time.Second)
	up, upErr := inst.client.Upload(upCtx, task.FileBytes, waMediaType)
	upCancel()
	if upErr != nil {
		return nil, upErr
	}

	switch task.MediaType {
	case "image":
		return &waE2E.Message{
			ImageMessage: &waE2E.ImageMessage{
				Caption:       proto.String(task.Text),
				Mimetype:      proto.String(task.MimeType),
				URL:           proto.String(up.URL),
				DirectPath:    proto.String(up.DirectPath),
				MediaKey:      up.MediaKey,
				FileEncSHA256: up.FileEncSHA256,
				FileSHA256:    up.FileSHA256,
				FileLength:    proto.Uint64(up.FileLength),
			},
		}, nil
	case "video":
		return &waE2E.Message{
			VideoMessage: &waE2E.VideoMessage{
				Caption:       proto.String(task.Text),
				Mimetype:      proto.String(task.MimeType),
				URL:           proto.String(up.URL),
				DirectPath:    proto.String(up.DirectPath),
				MediaKey:      up.MediaKey,
				FileEncSHA256: up.FileEncSHA256,
				FileSHA256:    up.FileSHA256,
				FileLength:    proto.Uint64(up.FileLength),
			},
		}, nil
	case "audio":
		return &waE2E.Message{
			AudioMessage: &waE2E.AudioMessage{
				Mimetype:      proto.String(task.MimeType),
				URL:           proto.String(up.URL),
				DirectPath:    proto.String(up.DirectPath),
				MediaKey:      up.MediaKey,
				FileEncSHA256: up.FileEncSHA256,
				FileSHA256:    up.FileSHA256,
				FileLength:    proto.Uint64(up.FileLength),
				PTT:           proto.Bool(false),
			},
		}, nil
	}
	return nil, fmt.Errorf("unsupported media type: %s", task.MediaType)
}

func (m *Manager) tripCircuitIfProxyFailed(ctx context.Context, inst *channelInstance, cause error) error {
	if inst == nil || inst.proxyURL == "" {
		return cause
	}
	if probeErr := ProbeProxy(ctx, inst.proxyURL, 3*time.Second); probeErr != nil {
		m.pipeline.HandleCircuitTripped(inst.channelID, probeErr.Error())
		if inst.client != nil {
			inst.client.Disconnect()
		}
		return probeErr
	}
	return cause
}

// EnqueueSend dispatches a workbench text message through the channel's single-writer queue (or sandbox simulator).
func (m *Manager) EnqueueSend(channelID uint, senderUserID uint, targetJID string, text string) (string, error) {
	waMsgID, _, err := m.EnqueueSendMedia(channelID, senderUserID, targetJID, "", "", "", nil, text)
	return waMsgID, err
}

// EnqueueSendMedia dispatches a workbench text, image, video, audio, or document message through the channel's single-writer queue.
func (m *Manager) EnqueueSendMedia(channelID uint, senderUserID uint, targetJID, mediaType, mimeType, fileName string, fileBytes []byte, caption string) (string, string, error) {
	var ch model.WAChannel
	if err := m.db.First(&ch, channelID).Error; err != nil {
		return "", "", errors.New("未找到发送通道")
	}
	if ch.CircuitState == model.CircuitTripped {
		return "", "", fmt.Errorf("该通道代理已触发硬熔断保护 (%s)，禁止发出消息以防暴露原生 IP", ch.CircuitReason)
	}

	if ch.DeviceNote == "SIMULATED" {
		simID := fmt.Sprintf("SIM-OUT-%d", time.Now().UnixNano())
		return simID, mediaType, nil
	}

	m.mu.RLock()
	inst, ok := m.instances[channelID]
	m.mu.RUnlock()
	if !ok || inst.client == nil || !inst.client.IsConnected() {
		return "", "", errors.New("该 WhatsApp 通道当前未在线，请先扫码连接")
	}

	resCh := make(chan OutboundResult, 1)
	inst.sendQueue <- OutboundTask{
		TargetJID:    targetJID,
		Text:         caption,
		MediaType:    mediaType,
		MimeType:     mimeType,
		FileName:     fileName,
		FileBytes:    fileBytes,
		SenderUserID: senderUserID,
		ResultCh:     resCh,
	}

	waitTimeout := 45 * time.Second
	if mediaType != "" {
		waitTimeout = 210 * time.Second
	}
	select {
	case res := <-resCh:
		return res.WAMsgID, res.ActualMediaType, res.Err
	case <-time.After(waitTimeout):
		return "", "", errors.New("发送排队超时")
	}
}

// SendReaction sends or removes an emoji reaction on a WhatsApp message via whatsmeow without typing delay.
func (m *Manager) SendReaction(ctx context.Context, channelID uint, targetChatJID string, targetSenderJID string, targetMsgFromMe bool, targetWAMsgID string, emoji string) (string, error) {
	var ch model.WAChannel
	if err := m.db.First(&ch, channelID).Error; err != nil {
		return "", errors.New("未找到发送通道")
	}
	if ch.CircuitState == model.CircuitTripped {
		return "", fmt.Errorf("该通道代理已触发硬熔断保护 (%s)，禁止发出消息以防暴露原生 IP", ch.CircuitReason)
	}
	if ch.DeviceNote == model.DeviceNoteSandboxLab {
		return fmt.Sprintf("SIM-REACT-%d", time.Now().UnixNano()), nil
	}

	m.mu.RLock()
	inst, ok := m.instances[channelID]
	m.mu.RUnlock()
	if !ok || inst.client == nil || !inst.client.IsConnected() {
		return "", errors.New("该 WhatsApp 通道当前未在线，请先扫码连接")
	}

	chatJID, err := types.ParseJID(strings.TrimSpace(targetChatJID))
	if err != nil || chatJID.User == "" {
		return "", fmt.Errorf("无效的目标 JID: %w", err)
	}

	var wireMsg *waE2E.Message
	if targetMsgFromMe {
		wireMsg = inst.client.BuildReaction(chatJID, types.EmptyJID, types.MessageID(targetWAMsgID), emoji)
	} else if chatJID.Server != types.GroupServer {
		wireMsg = inst.client.BuildReaction(chatJID, chatJID.ToNonAD(), types.MessageID(targetWAMsgID), emoji)
	} else {
		var parsedSender types.JID
		if strings.TrimSpace(targetSenderJID) != "" {
			if sj, sErr := types.ParseJID(strings.TrimSpace(targetSenderJID)); sErr == nil && !sj.IsEmpty() {
				parsedSender = sj.ToNonAD()
			}
		}
		if !parsedSender.IsEmpty() {
			wireMsg = inst.client.BuildReaction(chatJID, parsedSender, types.MessageID(targetWAMsgID), emoji)
		} else {
			// BuildMessageKey forces FromMe=true when sender is empty; construct Key explicitly for historical group messages.
			wireMsg = &waE2E.Message{
				ReactionMessage: &waE2E.ReactionMessage{
					Key: &waCommon.MessageKey{
						RemoteJID: proto.String(chatJID.String()),
						FromMe:    proto.Bool(false),
						ID:        proto.String(targetWAMsgID),
					},
					Text:              proto.String(emoji),
					SenderTimestampMS: proto.Int64(time.Now().UnixMilli()),
				},
			}
		}
	}

	m.markInstanceOnline(ctx, inst)
	preMsgID := inst.client.GenerateMessageID()
	inst.markSelfSent(string(preMsgID))
	resp, sendErr := inst.client.SendMessage(ctx, chatJID, wireMsg, whatsmeow.SendRequestExtra{ID: preMsgID})
	if sendErr != nil {
		return "", m.tripCircuitIfProxyFailed(ctx, inst, sendErr)
	}
	return string(resp.ID), nil
}

func (m *Manager) handleEvent(inst *channelInstance, rawEvt any) {
	switch evt := rawEvt.(type) {
	case *events.PairSuccess:
		log.Printf("[WA#%d] PairSuccess jid=%s lid=%s platform=%s", inst.channelID, evt.ID.String(), evt.LID.String(), evt.Platform)
		jidStr := evt.ID.String()
		phone := "+" + evt.ID.User
		_ = m.db.Model(&model.WAChannel{}).Where("id = ?", inst.channelID).Updates(map[string]any{
			"jid":           jidStr,
			"phone":         phone,
			"status":        model.ChannelStatusOnline,
			"circuit_state": model.CircuitClosed,
		}).Error
		var ch model.WAChannel
		if m.db.First(&ch, inst.channelID).Error == nil {
			m.hub.BroadcastAdmins("channel.updated", ch)
		}

	case *events.PairError:
		log.Printf("[WA#%d] PairError jid=%s err=%v", inst.channelID, evt.ID.String(), evt.Error)

	case *events.ManualLoginReconnect:
		log.Printf("[WA#%d] ManualLoginReconnect (515 restart required)", inst.channelID)
		go m.handleLoginReconnect(inst)

	case *events.Connected:
		log.Printf("[WA#%d] Connected authenticated session jid=%v", inst.channelID, inst.client.Store.ID)
		updates := map[string]any{
			"status":        model.ChannelStatusOnline,
			"circuit_state": model.CircuitClosed,
		}
		if inst.client.Store.ID != nil {
			updates["jid"] = inst.client.Store.ID.String()
			updates["phone"] = "+" + inst.client.Store.ID.User
		}
		_ = m.db.Model(&model.WAChannel{}).Where("id = ?", inst.channelID).Updates(updates).Error
		var ch model.WAChannel
		if m.db.First(&ch, inst.channelID).Error == nil {
			m.hub.BroadcastAdmins("channel.updated", ch)
		}
		go func() {
			if sleepWithContext(inst.ctx, cryptoRandDuration(500*time.Millisecond, 1200*time.Millisecond)) {
				m.markInstanceOnline(inst.ctx, inst)
			}
		}()
		go m.syncSelfChannelAvatar(inst, false)
		go m.backfillChannelAvatars(inst)
		go m.syncJoinedGroups(inst)

	case *events.AppStateSyncComplete:
		log.Printf("[WA#%d] AppStateSyncComplete", inst.channelID)
		go func() {
			if sleepWithContext(inst.ctx, cryptoRandDuration(500*time.Millisecond, 1200*time.Millisecond)) {
				m.markInstanceOnline(inst.ctx, inst)
			}
		}()

	case *events.OfflineSyncPreview:
		log.Printf("[WA#%d] OfflineSyncPreview total=%d msgs=%d notifications=%d receipts=%d appdata=%d",
			inst.channelID, evt.Total, evt.Messages, evt.Notifications, evt.Receipts, evt.AppDataChanges)

	case *events.OfflineSyncCompleted:
		log.Printf("[WA#%d] OfflineSyncCompleted count=%d", inst.channelID, evt.Count)

	case *events.ConnectFailure:
		log.Printf("[WA#%d] ConnectFailure reason=%s msg=%s", inst.channelID, evt.Reason.String(), evt.Message)
		if !evt.Reason.IsLoggedOut() {
			_ = m.db.Model(&model.WAChannel{}).Where("id = ?", inst.channelID).Update("status", model.ChannelStatusOffline).Error
			var offCh model.WAChannel
			if m.db.First(&offCh, inst.channelID).Error == nil {
				m.hub.BroadcastAdmins("channel.updated", offCh)
			}
		}

	case *events.StreamError:
		log.Printf("[WA#%d] StreamError code=%s raw=%v", inst.channelID, evt.Code, evt.Raw)

	case *events.LoggedOut:
		log.Printf("[WA#%d] LoggedOut reason=%s", inst.channelID, evt.Reason.String())
		inst.stopIdleTimer()
		inst.cancel()
		m.pipeline.HandleDeviceKicked(inst.channelID, evt.Reason.String())

	case *events.StreamReplaced:
		log.Printf("[WA#%d] StreamReplaced", inst.channelID)
		inst.stopIdleTimer()
		inst.cancel()
		m.pipeline.HandleDeviceKicked(inst.channelID, "会话被另一台关联设备强行顶替")

	case *events.Disconnected:
		log.Printf("[WA#%d] Disconnected", inst.channelID)
		go m.handleDisconnected(inst)

	case *events.Receipt:
		ids := make([]string, 0, len(evt.MessageIDs))
		for _, id := range evt.MessageIDs {
			ids = append(ids, string(id))
		}
		scope := buildChatScope(evt.MessageSource, "")
		switch evt.Type {
		case types.ReceiptTypeDelivered:
			m.pipeline.HandleReceiptWithScope(inst.channelID, ids, "delivered", scope)
		case types.ReceiptTypeRead, types.ReceiptTypePlayed:
			m.pipeline.HandleReceiptWithScope(inst.channelID, ids, "read", scope)
		}

	case *events.Picture:
		m.handlePictureEvent(inst, evt)

	case *events.GroupInfo:
		m.handleGroupInfoEvent(inst, evt)

	case *events.HistorySync:
		go m.handleHistorySyncEvent(inst, evt)

	case *events.Message:
		m.processMessageEvent(inst, evt)
	}
}

func (m *Manager) resolveGroupMeta(inst *channelInstance, groupJID types.JID) (string, string, int) {
	cleanJID := groupJID.ToNonAD().String()
	if cleanJID == "" {
		return "", "", 0
	}

	m.groupMu.Lock()
	if cached, ok := m.groupChecked[cleanJID]; ok && time.Since(cached.FetchedAt) < groupMetaCacheTTL {
		m.groupMu.Unlock()
		return cached.Name, cached.Topic, cached.MemberCount
	}
	m.groupMu.Unlock()

	if inst != nil && inst.client != nil && inst.client.IsConnected() {
		parentCtx := inst.ctx
		if parentCtx == nil {
			parentCtx = context.Background()
		}
		gCtx, cancel := context.WithTimeout(parentCtx, 6*time.Second)
		info, err := inst.client.GetGroupInfo(gCtx, groupJID.ToNonAD())
		cancel()
		if err == nil && info != nil {
			name := strings.TrimSpace(info.Name)
			topic := strings.TrimSpace(info.Topic)
			memberCount := info.ParticipantCount
			if memberCount == 0 && len(info.Participants) > 0 {
				memberCount = len(info.Participants)
			}
			m.groupMu.Lock()
			m.groupChecked[cleanJID] = cachedGroupMeta{
				Name:        name,
				Topic:       topic,
				MemberCount: memberCount,
				FetchedAt:   time.Now(),
			}
			m.groupMu.Unlock()
			return name, topic, memberCount
		}
	}

	if m.db != nil {
		var existing model.Contact
		if err := m.db.Select("display_name, group_topic, member_count").
			Where("is_group = ? AND group_jid = ?", true, cleanJID).
			Limit(1).
			Find(&existing).Error; err == nil && existing.ID != 0 {
			return existing.DisplayName, existing.GroupTopic, existing.MemberCount
		}
	}
	return "", "", 0
}

func classifyGroupParticipant(src types.MessageSource) (senderJID, senderPhone string) {
	if src.IsFromMe {
		return "", ""
	}
	var pn, lid string
	for _, j := range []types.JID{src.Sender, src.SenderAlt} {
		if j.User == "" {
			continue
		}
		clean := j.ToNonAD().String()
		switch j.Server {
		case types.DefaultUserServer:
			if pn == "" {
				pn = clean
			}
			if senderPhone == "" {
				senderPhone = "+" + j.User
			}
		case types.HiddenUserServer:
			if lid == "" {
				lid = clean
			}
		}
	}
	if pn != "" {
		return pn, senderPhone
	}
	if lid != "" {
		return lid, ""
	}
	if src.Sender.User != "" {
		return src.Sender.ToNonAD().String(), ""
	}
	return "", ""
}

func (m *Manager) handleGroupInfoEvent(_ *channelInstance, evt *events.GroupInfo) {
	if evt == nil || evt.JID.User == "" || evt.JID.Server != types.GroupServer || m.db == nil {
		return
	}
	cleanJID := evt.JID.ToNonAD().String()

	var contact model.Contact
	if err := m.db.Where("is_group = ? AND group_jid = ?", true, cleanJID).Limit(1).Find(&contact).Error; err != nil || contact.ID == 0 {
		return
	}

	updates := map[string]any{}
	newName := contact.DisplayName
	newTopic := contact.GroupTopic
	if evt.Name != nil {
		if trimmed := strings.TrimSpace(evt.Name.Name); trimmed != "" {
			if r := []rune(trimmed); len(r) > 128 {
				trimmed = string(r[:128])
			}
			updates["display_name"] = trimmed
			newName = trimmed
		}
	}
	if evt.Topic != nil {
		if evt.Topic.TopicDeleted {
			updates["group_topic"] = ""
			newTopic = ""
		} else {
			trimmed := strings.TrimSpace(evt.Topic.Topic)
			if r := []rune(trimmed); len(r) > 512 {
				trimmed = string(r[:512])
			}
			updates["group_topic"] = trimmed
			newTopic = trimmed
		}
	}

	m.groupMu.Lock()
	if len(evt.Join) > 0 || len(evt.Leave) > 0 {
		delete(m.groupChecked, cleanJID)
	} else if cached, ok := m.groupChecked[cleanJID]; ok {
		cached.Name = newName
		cached.Topic = newTopic
		cached.FetchedAt = time.Now()
		m.groupChecked[cleanJID] = cached
	}
	m.groupMu.Unlock()

	if len(updates) > 0 {
		_ = m.db.Model(&contact).Updates(updates).Error
		if m.hub != nil {
			m.hub.BroadcastAll("contact.updated", map[string]any{"contact_id": contact.ID})
		}
	}
}

func (m *Manager) processMessageEvent(inst *channelInstance, evt *events.Message) {
	channelID := inst.channelID
	chatServer := evt.Info.Chat.Server
	if chatServer == types.BroadcastServer || chatServer == types.NewsletterServer || evt.Info.IsIncomingBroadcast() {
		return // Ignore status broadcasts & channels
	}
	isGroupChat := evt.Info.IsGroup && chatServer == types.GroupServer
	if evt.Info.IsGroup && !isGroupChat {
		return // Ignore non-standard group/broadcast containers
	}

	// 1. Check Anti-Revoke Blackbox (ProtocolMessage REVOKE)
	if pm := evt.Message.GetProtocolMessage(); pm != nil && pm.GetType() == waE2E.ProtocolMessage_REVOKE {
		if targetID := pm.GetKey().GetID(); targetID != "" {
			scope := buildChatScope(evt.Info.MessageSource, pm.GetKey().GetRemoteJID())
			_, _ = m.pipeline.HandleRevokeWithScope(channelID, targetID, scope)
		}
		return
	}

	// 2. Handle inbound / mobile-app message reaction without creating a message row
	if rm := evt.Message.GetReactionMessage(); rm != nil {
		if evt.Info.IsFromMe && inst.isSelfSent(string(evt.Info.ID)) {
			return
		}
		targetID := strings.TrimSpace(rm.GetKey().GetID())
		if targetID == "" {
			return
		}
		emoji := strings.TrimSpace(rm.GetText())
		actorKey := "customer"
		actorName := strings.TrimSpace(evt.Info.PushName)
		if evt.Info.IsFromMe {
			actorKey = "self"
			actorName = "手机端"
		} else if isGroupChat {
			senderJID, senderPhone := classifyGroupParticipant(evt.Info.MessageSource)
			idToken := senderJID
			if idToken == "" {
				idToken = senderPhone
			}
			if idToken == "" {
				idToken = actorName
			}
			if idToken == "" {
				idToken = "member"
			}
			actorKey = "peer:" + idToken
			if actorName == "" {
				actorName = senderPhone
			}
			if actorName == "" {
				actorName = "群成员"
			}
		}
		ts := evt.Info.Timestamp
		if rm.GetSenderTimestampMS() > 0 {
			ts = time.UnixMilli(rm.GetSenderTimestampMS())
		}
		scope := buildChatScope(evt.Info.MessageSource, rm.GetKey().GetRemoteJID())
		_, _ = m.pipeline.HandleInboundReaction(inbox.InboundReactionInput{
			ChannelID:     channelID,
			TargetWAMsgID: targetID,
			GroupJID:      scope.GroupJID,
			ChatJID:       scope.ChatJID,
			AltJID:        scope.AltJID,
			ActorKey:      actorKey,
			ActorName:     actorName,
			FromMe:        evt.Info.IsFromMe,
			Emoji:         emoji,
			Timestamp:     ts,
		})
		return
	}

	text, msgType := extractMessageContent(evt.Message)
	if text == "" {
		return
	}
	if evt.Info.IsFromMe && inst.isSelfSent(string(evt.Info.ID)) {
		return // Ignore fast multi-device echo of Sealo-dispatched outbound message
	}

	direction := "in"
	source := "customer"
	if evt.Info.IsFromMe {
		direction = "out"
		source = "mobile_app" // If sent from Workbench, WAMsgID deduplication in Pipeline skips it!
	}

	in := inbox.IngestMsgInput{
		ChannelID: channelID,
		WAMsgID:   string(evt.Info.ID),
		PushName:  evt.Info.PushName,
		Direction: direction,
		Source:    source,
		MsgType:   msgType,
		Content:   text,
		MediaURL:  "",
		SentAt:    evt.Info.Timestamp,
	}

	var pnJID, lidJID string
	var groupJIDStr string
	if isGroupChat {
		groupJIDStr = evt.Info.Chat.ToNonAD().String()
		gName, gTopic, gMemberCount := m.resolveGroupMeta(inst, evt.Info.Chat)
		senderJID, senderPhone := classifyGroupParticipant(evt.Info.MessageSource)
		participantName := strings.TrimSpace(evt.Info.PushName)
		if participantName == "" && !evt.Info.IsFromMe {
			if senderPhone != "" {
				participantName = senderPhone
			} else if senderJID != "" {
				userPart := strings.Split(senderJID, "@")[0]
				if len(userPart) > 6 {
					userPart = userPart[len(userPart)-6:]
				}
				participantName = "群成员 " + userPart
			} else {
				participantName = "群成员"
			}
		}
		in.GroupJID = groupJIDStr
		in.GroupName = gName
		in.GroupTopic = gTopic
		in.MemberCount = gMemberCount
		in.ParticipantName = participantName
		in.SenderPhone = senderPhone
		in.SenderJID = senderJID
	} else {
		pnJID, lidJID = classifyJIDPair(evt.Info.MessageSource)
		in.PNJID = pnJID
		in.LIDJID = lidJID
	}

	msg, contact, ingestErr := m.pipeline.IngestMessage(in)
	if ingestErr == nil && msg != nil && msg.MediaURL == "" && (evt.Message.GetImageMessage() != nil || evt.Message.GetVideoMessage() != nil || evt.Message.GetAudioMessage() != nil || evt.Message.GetDocumentMessage() != nil || evt.Message.GetStickerMessage() != nil) {
		rawMsg := evt.Message
		msgID := msg.ID
		go func() {
			if downloadedURL := m.tryDownloadInboundMedia(inst, rawMsg); downloadedURL != "" {
				m.pipeline.AttachInboundMedia(msgID, downloadedURL)
			}
		}()
	}
	if ingestErr == nil && contact != nil && !m.hasLocalAvatarFile(contact.AvatarURL) {
		if isGroupChat {
			go m.syncContactAvatar(inst, contact.ID, false, groupJIDStr)
		} else {
			go m.syncContactAvatar(inst, contact.ID, false, pnJID, lidJID)
		}
	}
}

func (m *Manager) handleLoginReconnect(inst *channelInstance) {
	if inst == nil || inst.client == nil {
		return
	}
	backoffs := []time.Duration{1 * time.Second, 2 * time.Second, 4 * time.Second, 6 * time.Second, 8 * time.Second}
	for i, delay := range backoffs {
		if !sleepWithContext(inst.ctx, delay) {
			return
		}
		if inst.proxyURL != "" {
			if err := ProbeProxy(inst.ctx, inst.proxyURL, 4*time.Second); err != nil {
				log.Printf("[WA#%d] post-515 reconnect attempt %d/%d proxy probe failed: %v", inst.channelID, i+1, len(backoffs), err)
				inst.stopIdleTimer()
				inst.cancel()
				inst.client.Disconnect()
				m.pipeline.HandleCircuitTripped(inst.channelID, err.Error())
				return
			}
		}
		inst.client.Disconnect()
		log.Printf("[WA#%d] post-515 reconnect attempt %d/%d", inst.channelID, i+1, len(backoffs))
		if err := inst.client.Connect(); err == nil {
			log.Printf("[WA#%d] post-515 reconnect Connect() succeeded on attempt %d", inst.channelID, i+1)
			return
		} else {
			log.Printf("[WA#%d] post-515 reconnect attempt %d/%d failed: %v", inst.channelID, i+1, len(backoffs), err)
		}
	}
	_ = m.db.Model(&model.WAChannel{}).Where("id = ?", inst.channelID).Update("status", model.ChannelStatusOffline).Error
	var offCh model.WAChannel
	if m.db.First(&offCh, inst.channelID).Error == nil {
		m.hub.BroadcastAdmins("channel.updated", offCh)
	}
}

func (m *Manager) handleDisconnected(inst *channelInstance) {
	if inst == nil || inst.client == nil {
		return
	}
	if inst.proxyURL != "" {
		if err := ProbeProxy(context.Background(), inst.proxyURL, 4*time.Second); err != nil {
			inst.stopIdleTimer()
			inst.cancel()
			inst.client.Disconnect()
			m.pipeline.HandleCircuitTripped(inst.channelID, err.Error())
			return
		}
		// Guarded reconnect only for already-paired sessions when proxy is still healthy
		if inst.client.Store.ID != nil {
			time.Sleep(3 * time.Second)
			if ProbeProxy(context.Background(), inst.proxyURL, 4*time.Second) == nil {
				_ = inst.client.Connect()
			} else {
				m.pipeline.HandleCircuitTripped(inst.channelID, "重连前代理探针失败")
			}
			return
		}
	}
	_ = m.db.Model(&model.WAChannel{}).Where("id = ?", inst.channelID).Update("status", model.ChannelStatusOffline).Error
	var offCh model.WAChannel
	if m.db.First(&offCh, inst.channelID).Error == nil {
		m.hub.BroadcastAdmins("channel.updated", offCh)
	}
}

func (m *Manager) hasLocalAvatarFile(avatarURL string) bool {
	if m.mediaStore == nil || !strings.HasPrefix(avatarURL, "/api/v1/media/") {
		return false
	}
	return m.mediaStore.Exists(context.Background(), avatarURL)
}

func (m *Manager) notifyContactAvatar(contact model.Contact) {
	payload := map[string]any{
		"contact_id": contact.ID,
		"avatar_url": contact.AvatarURL,
	}
	if contact.OwnerUserID != nil {
		m.hub.SendToUser(*contact.OwnerUserID, true, "contact.avatar", payload)
	} else {
		m.hub.BroadcastAdmins("contact.avatar", payload)
	}
}

func (m *Manager) handlePictureEvent(inst *channelInstance, evt *events.Picture) {
	if evt == nil || evt.JID.User == "" {
		return
	}
	if evt.JID.Server != types.DefaultUserServer && evt.JID.Server != types.HiddenUserServer && evt.JID.Server != types.GroupServer {
		return
	}
	cleanJID := evt.JID.ToNonAD().String()

	if inst != nil && inst.client != nil && inst.client.Store != nil && inst.client.Store.ID != nil {
		if cleanJID == inst.client.Store.ID.ToNonAD().String() {
			if evt.Remove {
				m.removeChannelAvatarFiles(inst.channelID, "")
				_ = m.db.Model(&model.WAChannel{}).Where("id = ?", inst.channelID).Update("avatar_url", "").Error
				m.hub.BroadcastAll("user.updated", map[string]any{"channel_id": inst.channelID})
			} else {
				go m.syncSelfChannelAvatar(inst, true)
			}
		}
	}

	var ident model.ContactIdentity
	if err := m.db.Where("id_value = ?", cleanJID).Limit(1).Find(&ident).Error; err != nil || ident.ID == 0 {
		return
	}
	if evt.Remove {
		var contact model.Contact
		if err := m.db.First(&contact, ident.ContactID).Error; err != nil {
			return
		}
		if strings.HasPrefix(contact.AvatarURL, "/api/v1/media/avatar_") && m.mediaStore != nil {
			m.mediaStore.Delete(context.Background(), contact.AvatarURL)
		}
		contact.AvatarURL = ""
		_ = m.db.Model(&model.Contact{}).Where("id = ?", contact.ID).Update("avatar_url", "").Error
		m.notifyContactAvatar(contact)
		return
	}
	go m.syncContactAvatar(inst, ident.ContactID, true, cleanJID)
}

func (m *Manager) backfillChannelAvatars(inst *channelInstance) {
	if inst == nil || inst.ctx == nil {
		return
	}
	if !sleepWithContext(inst.ctx, cryptoRandDuration(3000*time.Millisecond, 5500*time.Millisecond)) {
		return
	}

	seen := make(map[uint]bool)
	orderedIDs := make([]uint, 0, 30)

	// Only backfill avatars for contacts that have actual conversations on THIS channel (never probe strangers from other channels).
	var convs []model.Conversation
	m.db.Where("channel_id = ?", inst.channelID).Order("updated_at desc").Limit(30).Find(&convs)
	for _, cv := range convs {
		if !seen[cv.ContactID] {
			seen[cv.ContactID] = true
			orderedIDs = append(orderedIDs, cv.ContactID)
		}
	}
	if len(orderedIDs) == 0 {
		return
	}

	var contacts []model.Contact
	m.db.Where("id IN ?", orderedIDs).Find(&contacts)
	contactMap := make(map[uint]model.Contact, len(contacts))
	for _, ct := range contacts {
		contactMap[ct.ID] = ct
	}

	for _, cid := range orderedIDs {
		if inst.ctx.Err() != nil {
			return
		}
		ct, ok := contactMap[cid]
		if !ok || m.hasLocalAvatarFile(ct.AvatarURL) {
			continue
		}
		m.syncContactAvatar(inst, cid, false)
		if !sleepWithContext(inst.ctx, cryptoRandDuration(1500*time.Millisecond, 3000*time.Millisecond)) {
			return
		}
	}
}

func sanitizeAvatarToken(raw string) string {
	var b strings.Builder
	for _, r := range raw {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
		if b.Len() >= 28 {
			break
		}
	}
	if b.Len() > 0 {
		return b.String()
	}
	rnd := make([]byte, 6)
	_, _ = rand.Read(rnd)
	return hex.EncodeToString(rnd)
}

func (m *Manager) syncContactAvatar(inst *channelInstance, contactID uint, force bool, extraJIDs ...string) {
	if m.mediaStore == nil || inst == nil || inst.client == nil || inst.mediaClient == nil || !inst.client.IsConnected() {
		return
	}

	var contact model.Contact
	if err := m.db.First(&contact, contactID).Error; err != nil || contact.ID == 0 {
		return
	}
	if !force && m.hasLocalAvatarFile(contact.AvatarURL) {
		return
	}

	cooldownKey := fmt.Sprintf("%d:%d", inst.channelID, contactID)
	m.avatarMu.Lock()
	if !force {
		if last, ok := m.avatarChecked[cooldownKey]; ok && time.Since(last) < 2*time.Hour {
			m.avatarMu.Unlock()
			return
		}
	}
	m.avatarChecked[cooldownKey] = time.Now()
	m.avatarMu.Unlock()

	var idents []model.ContactIdentity
	m.db.Where("contact_id = ?", contactID).Find(&idents)

	seenJID := make(map[string]bool)
	candidates := make([]string, 0, len(idents)+len(extraJIDs)+1)
	addCandidate := func(raw string) {
		s := strings.TrimSpace(raw)
		if s == "" || seenJID[s] {
			return
		}
		seenJID[s] = true
		candidates = append(candidates, s)
	}

	// Prefer group JID for groups, or standard phone JID (s.whatsapp.net) then LID JID for 1-on-1 contacts
	for _, id := range idents {
		if id.IDType == "wa_group" {
			addCandidate(id.IDValue)
		}
	}
	if contact.IsGroup && strings.TrimSpace(contact.GroupJID) != "" {
		addCandidate(contact.GroupJID)
	}
	for _, id := range idents {
		if id.IDType == "pn_jid" {
			addCandidate(id.IDValue)
		}
	}
	for _, raw := range extraJIDs {
		if strings.HasSuffix(raw, "@"+types.DefaultUserServer) {
			addCandidate(raw)
		}
	}
	if digits := strings.TrimPrefix(strings.TrimSpace(contact.PrimaryPhone), "+"); digits != "" {
		addCandidate(digits + "@" + types.DefaultUserServer)
	}
	for _, id := range idents {
		if id.IDType == "lid_jid" {
			addCandidate(id.IDValue)
		}
	}
	for _, raw := range extraJIDs {
		addCandidate(raw)
	}

	if len(candidates) == 0 {
		return
	}

	picID, data, ext, ok := m.downloadProfilePicture(inst, candidates)
	if !ok {
		return
	}

	savedName := fmt.Sprintf("avatar_%d_%s%s", contactID, sanitizeAvatarToken(picID), ext)
	newAvatarURL, err := m.mediaStore.Save(context.Background(), savedName, data, "")
	if err != nil {
		return
	}

	if contact.AvatarURL != "" && contact.AvatarURL != newAvatarURL && strings.HasPrefix(contact.AvatarURL, "/api/v1/media/avatar_") {
		m.mediaStore.Delete(context.Background(), contact.AvatarURL)
	}

	contact.AvatarURL = newAvatarURL
	if err := m.db.Model(&model.Contact{}).Where("id = ?", contactID).Update("avatar_url", newAvatarURL).Error; err != nil {
		return
	}
	m.notifyContactAvatar(contact)
}

func (m *Manager) downloadProfilePicture(inst *channelInstance, candidates []string) (string, []byte, string, bool) {
	if inst == nil || inst.client == nil || inst.mediaClient == nil || len(candidates) == 0 {
		return "", nil, "", false
	}
	parentCtx := inst.ctx
	if parentCtx == nil {
		parentCtx = context.Background()
	}

	var picInfo *types.ProfilePictureInfo
	for _, rawJID := range candidates {
		parsed, err := types.ParseJID(rawJID)
		if err != nil || parsed.User == "" {
			continue
		}
		// Prefer HD profile photo (640x640) for crisp Retina rendering & zoom, fallback to preview thumbnail
		qCtx, qCancel := context.WithTimeout(parentCtx, 10*time.Second)
		infoFull, errFull := inst.client.GetProfilePictureInfo(qCtx, parsed.ToNonAD(), &whatsmeow.GetProfilePictureParams{
			Preview: false,
		})
		qCancel()
		if errFull == nil && infoFull != nil && strings.TrimSpace(infoFull.URL) != "" {
			picInfo = infoFull
			break
		}
		if errors.Is(errFull, whatsmeow.ErrProfilePictureNotSet) || errors.Is(errFull, whatsmeow.ErrProfilePictureUnauthorized) {
			continue
		}

		qCtx2, qCancel2 := context.WithTimeout(parentCtx, 10*time.Second)
		infoThumb, errThumb := inst.client.GetProfilePictureInfo(qCtx2, parsed.ToNonAD(), &whatsmeow.GetProfilePictureParams{
			Preview: true,
		})
		qCancel2()
		if errThumb == nil && infoThumb != nil && strings.TrimSpace(infoThumb.URL) != "" {
			picInfo = infoThumb
			break
		}
	}

	if picInfo == nil || strings.TrimSpace(picInfo.URL) == "" {
		return "", nil, "", false
	}

	dlCtx, dlCancel := context.WithTimeout(parentCtx, 18*time.Second)
	defer dlCancel()
	req, err := http.NewRequestWithContext(dlCtx, http.MethodGet, picInfo.URL, nil)
	if err != nil {
		return "", nil, "", false
	}
	resp, err := inst.mediaClient.Do(req)
	if err != nil {
		return "", nil, "", false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", nil, "", false
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 5*1024*1024))
	if err != nil || len(data) == 0 {
		return "", nil, "", false
	}

	ext := resolveMediaExt(resp.Header.Get("Content-Type"), "", ".jpg")
	return picInfo.ID, data, ext, true
}

func (m *Manager) removeChannelAvatarFiles(channelID uint, keepName string) {
	if m.mediaStore == nil {
		return
	}
	m.mediaStore.DeleteByPrefix(context.Background(), fmt.Sprintf("ch_avatar_%d_", channelID), keepName)
}

func (m *Manager) seedChannelAvatarFromContacts(ch *model.WAChannel) bool {
	if m == nil || m.mediaStore == nil || ch == nil || ch.ID == 0 {
		return false
	}
	phone := strings.TrimSpace(ch.Phone)
	if phone == "" && strings.TrimSpace(ch.JID) != "" {
		if parsed, err := types.ParseJID(strings.TrimSpace(ch.JID)); err == nil && parsed.User != "" && parsed.Server == types.DefaultUserServer {
			phone = "+" + parsed.User
		}
	}
	if phone == "" {
		return false
	}

	var contacts []model.Contact
	m.db.Where("primary_phone = ? AND avatar_url != ''", phone).Order("updated_at desc").Find(&contacts)
	if len(contacts) == 0 {
		var idents []model.ContactIdentity
		m.db.Where("raw_phone = ?", phone).Find(&idents)
		if len(idents) > 0 {
			cids := make([]uint, 0, len(idents))
			for _, id := range idents {
				cids = append(cids, id.ContactID)
			}
			m.db.Where("id IN ? AND avatar_url != ''", cids).Order("updated_at desc").Find(&contacts)
		}
	}

	for _, ct := range contacts {
		if !m.hasLocalAvatarFile(ct.AvatarURL) {
			continue
		}
		srcBase, ok := storage.ExtractFilename(ct.AvatarURL)
		if !ok {
			continue
		}
		data, err := m.mediaStore.ReadBytes(context.Background(), srcBase)
		if err != nil || len(data) == 0 {
			continue
		}
		ext := filepath.Ext(srcBase)
		if ext == "" {
			ext = ".jpg"
		}
		savedName := fmt.Sprintf("ch_avatar_%d_seed%s", ch.ID, ext)
		newURL, err := m.mediaStore.Save(context.Background(), savedName, data, "")
		if err != nil {
			return false
		}
		m.removeChannelAvatarFiles(ch.ID, savedName)
		if err := m.db.Model(&model.WAChannel{}).Where("id = ?", ch.ID).Update("avatar_url", newURL).Error; err != nil {
			return false
		}
		ch.AvatarURL = newURL
		return true
	}
	return false
}

// SeedChannelAvatarsFromContacts populates missing channel avatars from cached contact avatars sharing the same phone number.
func (m *Manager) SeedChannelAvatarsFromContacts() {
	if m == nil || m.mediaStore == nil {
		return
	}
	var channels []model.WAChannel
	m.db.Order("id asc").Find(&channels)
	for i := range channels {
		ch := &channels[i]
		if m.hasLocalAvatarFile(ch.AvatarURL) {
			continue
		}
		m.seedChannelAvatarFromContacts(ch)
	}
}

func (m *Manager) syncSelfChannelAvatar(inst *channelInstance, force bool) {
	if m.mediaStore == nil || inst == nil || inst.client == nil || inst.mediaClient == nil || !inst.client.IsConnected() {
		return
	}

	var ch model.WAChannel
	if err := m.db.First(&ch, inst.channelID).Error; err != nil || ch.ID == 0 {
		return
	}
	if !force && m.hasLocalAvatarFile(ch.AvatarURL) {
		return
	}

	cooldownKey := fmt.Sprintf("ch:%d", inst.channelID)
	m.avatarMu.Lock()
	if !force {
		if last, ok := m.avatarChecked[cooldownKey]; ok && time.Since(last) < 20*time.Minute {
			m.avatarMu.Unlock()
			return
		}
	}
	m.avatarChecked[cooldownKey] = time.Now()
	m.avatarMu.Unlock()

	seenJID := make(map[string]bool)
	candidates := make([]string, 0, 3)
	addCandidate := func(raw string) {
		s := strings.TrimSpace(raw)
		if s == "" || seenJID[s] {
			return
		}
		seenJID[s] = true
		candidates = append(candidates, s)
	}
	if inst.client.Store != nil && inst.client.Store.ID != nil {
		addCandidate(inst.client.Store.ID.ToNonAD().String())
	}
	if strings.TrimSpace(ch.JID) != "" {
		if parsed, err := types.ParseJID(strings.TrimSpace(ch.JID)); err == nil && parsed.User != "" {
			addCandidate(parsed.ToNonAD().String())
		}
	}
	if digits := strings.TrimPrefix(strings.TrimSpace(ch.Phone), "+"); digits != "" {
		addCandidate(digits + "@" + types.DefaultUserServer)
	}

	picID, data, ext, ok := m.downloadProfilePicture(inst, candidates)
	if !ok {
		if !m.hasLocalAvatarFile(ch.AvatarURL) && m.seedChannelAvatarFromContacts(&ch) {
			m.hub.BroadcastAll("user.updated", map[string]any{"channel_id": ch.ID})
		}
		return
	}

	savedName := fmt.Sprintf("ch_avatar_%d_%s%s", ch.ID, sanitizeAvatarToken(picID), ext)
	newAvatarURL, err := m.mediaStore.Save(context.Background(), savedName, data, "")
	if err != nil {
		return
	}

	m.removeChannelAvatarFiles(ch.ID, savedName)
	if err := m.db.Model(&model.WAChannel{}).Where("id = ?", ch.ID).Update("avatar_url", newAvatarURL).Error; err != nil {
		return
	}
	m.hub.BroadcastAll("user.updated", map[string]any{"channel_id": ch.ID})
}

func (m *Manager) saveMediaBytes(data []byte, ext, mimeType string) string {
	if m.mediaStore == nil || len(data) == 0 {
		return ""
	}
	rnd := make([]byte, 12)
	_, _ = rand.Read(rnd)
	savedName := fmt.Sprintf("wa_%s_%s%s", time.Now().Format("20060102"), hex.EncodeToString(rnd), ext)
	savedURL, err := m.mediaStore.Save(context.Background(), savedName, data, mimeType)
	if err != nil {
		return ""
	}
	return savedURL
}

func (m *Manager) tryDownloadInboundMedia(inst *channelInstance, msg *waE2E.Message) string {
	if m.mediaStore == nil || inst == nil || inst.client == nil || msg == nil {
		return ""
	}
	var dl whatsmeow.DownloadableMessage
	ext := ".bin"
	mimeType := ""
	var fallbackThumb []byte
	if img := msg.GetImageMessage(); img != nil {
		dl = img
		mimeType = img.GetMimetype()
		ext = resolveMediaExt(mimeType, "", ".jpg")
	} else if vid := msg.GetVideoMessage(); vid != nil {
		dl = vid
		mimeType = vid.GetMimetype()
		ext = resolveMediaExt(mimeType, "", ".mp4")
	} else if aud := msg.GetAudioMessage(); aud != nil {
		dl = aud
		mimeType = aud.GetMimetype()
		ext = resolveMediaExt(mimeType, "", ".ogg")
	} else if doc := msg.GetDocumentMessage(); doc != nil {
		dl = doc
		mimeType = doc.GetMimetype()
		ext = resolveMediaExt(mimeType, doc.GetFileName(), ".pdf")
	} else if stk := msg.GetStickerMessage(); stk != nil {
		fallbackThumb = stk.GetPngThumbnail()
		mimeType = strings.TrimSpace(stk.GetMimetype())
		if stk.GetIsLottie() || strings.Contains(strings.ToLower(mimeType), "application/was") {
			if len(fallbackThumb) > 0 {
				return m.saveMediaBytes(fallbackThumb, ".png", "image/png")
			}
			return ""
		}
		if mimeType == "" {
			mimeType = "image/webp"
		}
		dl = stk
		ext = resolveMediaExt(mimeType, "", ".webp")
	} else {
		return ""
	}

	parentCtx := inst.ctx
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	dlCtx, cancel := context.WithTimeout(parentCtx, 90*time.Second)
	defer cancel()
	data, err := inst.client.Download(dlCtx, dl)
	if err != nil || len(data) == 0 {
		if len(fallbackThumb) > 0 {
			return m.saveMediaBytes(fallbackThumb, ".png", "image/png")
		}
		return ""
	}
	return m.saveMediaBytes(data, ext, mimeType)
}

func resolveMediaExt(mimeType, origName, fallback string) string {
	if origName != "" {
		if e := strings.ToLower(filepath.Ext(origName)); len(e) >= 2 && len(e) <= 13 {
			return e
		}
	}
	mt := strings.ToLower(strings.TrimSpace(strings.Split(mimeType, ";")[0]))
	switch mt {
	case "image/jpeg", "image/jpg":
		return ".jpg"
	case "image/png":
		return ".png"
	case "image/webp":
		return ".webp"
	case "image/gif":
		return ".gif"
	case "video/mp4":
		return ".mp4"
	case "video/quicktime":
		return ".mov"
	case "video/webm":
		return ".webm"
	case "video/3gpp":
		return ".3gp"
	case "audio/mpeg", "audio/mp3":
		return ".mp3"
	case "audio/mp4", "audio/x-m4a":
		return ".m4a"
	case "audio/aac":
		return ".aac"
	case "audio/ogg", "audio/opus":
		return ".ogg"
	case "audio/wav", "audio/x-wav":
		return ".wav"
	case "audio/amr":
		return ".amr"
	case "audio/flac":
		return ".flac"
	case "application/pdf":
		return ".pdf"
	}
	if exts, err := mime.ExtensionsByType(mt); err == nil && len(exts) > 0 {
		return exts[0]
	}
	return fallback
}

func buildChatScope(src types.MessageSource, remoteJID string) inbox.ChatScope {
	normRemote := normalizeJIDString(remoteJID)
	if src.Chat.Server == types.GroupServer {
		return inbox.ChatScope{GroupJID: src.Chat.ToNonAD().String()}
	}
	if strings.HasSuffix(normRemote, "@"+types.GroupServer) {
		return inbox.ChatScope{GroupJID: normRemote}
	}
	pnJID, lidJID := classifyJIDPair(src)
	var chatJID, altJID string
	for _, cand := range []string{pnJID, lidJID, normRemote, normalizeJIDString(src.Chat.ToNonAD().String())} {
		if cand == "" || strings.HasSuffix(cand, "@"+types.GroupServer) {
			continue
		}
		if chatJID == "" {
			chatJID = cand
		} else if altJID == "" && cand != chatJID {
			altJID = cand
		}
	}
	return inbox.ChatScope{ChatJID: chatJID, AltJID: altJID}
}

func classifyJIDPair(src types.MessageSource) (pnJID, lidJID string) {
	candidates := []types.JID{src.Chat}
	if !src.IsFromMe {
		candidates = append(candidates, src.Sender, src.SenderAlt)
	} else {
		candidates = append(candidates, src.RecipientAlt)
	}
	for _, j := range candidates {
		if j.User == "" {
			continue
		}
		clean := j.ToNonAD().String()
		switch j.Server {
		case types.HiddenUserServer: // "lid"
			if lidJID == "" {
				lidJID = clean
			}
		case types.DefaultUserServer: // "s.whatsapp.net"
			if pnJID == "" {
				pnJID = clean
			}
		}
	}
	return pnJID, lidJID
}

func extractMessageContent(msg *waE2E.Message) (string, string) {
	if msg == nil {
		return "", ""
	}
	if s := msg.GetConversation(); s != "" {
		return s, "text"
	}
	if ext := msg.GetExtendedTextMessage(); ext != nil && ext.GetText() != "" {
		return ext.GetText(), "text"
	}
	if img := msg.GetImageMessage(); img != nil {
		cap := img.GetCaption()
		if cap == "" {
			cap = "[图片消息]"
		}
		return cap, "image"
	}
	if vid := msg.GetVideoMessage(); vid != nil {
		cap := vid.GetCaption()
		if cap == "" {
			cap = "[视频消息]"
		}
		return cap, "video"
	}
	if doc := msg.GetDocumentMessage(); doc != nil {
		title := strings.TrimSpace(doc.GetFileName())
		if title == "" {
			title = "[文档附件]"
		}
		if cap := strings.TrimSpace(doc.GetCaption()); cap != "" && cap != title {
			return title + "\n" + cap, "document"
		}
		return title, "document"
	}
	if aud := msg.GetAudioMessage(); aud != nil {
		return "[语音消息]", "audio"
	}
	if stk := msg.GetStickerMessage(); stk != nil {
		if em := strings.TrimSpace(stk.GetEmojis()); em != "" {
			return "[贴纸 " + em + "]", "sticker"
		}
		return "[贴纸表情]", "sticker"
	}
	if vc := msg.GetContactMessage(); vc != nil {
		return "[名片] " + vc.GetDisplayName() + "\n" + vc.GetVcard(), "vcard"
	}
	return "", ""
}

func encodeQRDataURL(code string) string {
	pngBytes, err := qrcode.Encode(code, qrcode.Low, 360)
	if err != nil {
		return ""
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes)
}
