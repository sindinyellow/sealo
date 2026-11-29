package server_test

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sindinyellow/sealo/internal/config"
	"github.com/sindinyellow/sealo/internal/core/inbox"
	"github.com/sindinyellow/sealo/internal/core/server"
	"github.com/sindinyellow/sealo/internal/core/ws"
	"github.com/sindinyellow/sealo/internal/model"
)

func TestM7WABACloudAPIWebhookAndPersonalQRNo24hLimit(t *testing.T) {
	tmpDir := t.TempDir()
	cfg := &config.Config{
		HTTPAddr:   ":0",
		DataDir:    tmpDir,
		DBDriver:   "sqlite",
		DBDSN:      filepath.Join(tmpDir, "m7_sealo.db"),
		WAStoreDSN: filepath.Join(tmpDir, "m7_wa.db"),
		JWTSecret:  "m7-test-secret-key-at-least-32-bytes!!",
	}

	db, err := model.OpenDB(cfg.DBDriver, cfg.DBDSN)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = model.CloseDB(db) })

	srv := server.New(cfg, db)
	t.Cleanup(func() { _ = srv.Close() })
	r := srv.Router()

	// 1. Bootstrap admin & create 1 agent
	initBody, _ := json.Marshal(map[string]string{
		"company_name": "Sealo WABA Lab",
		"username":     "boss",
		"display_name": "老板",
		"password":     "boss123456",
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/bootstrap/init", bytes.NewReader(initBody))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("bootstrap failed: %d %s", rec.Code, rec.Body.String())
	}
	var bossInit struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &bossInit)
	bossHeader := "Bearer " + bossInit.Token

	agentBody, _ := json.Marshal(map[string]string{
		"username":     "alice",
		"display_name": "Alice",
		"password":     "agent123456",
		"role":         "agent",
	})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/users", bytes.NewReader(agentBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", bossHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create agent failed: %d %s", rec.Code, rec.Body.String())
	}
	var userResp struct {
		User model.User `json:"user"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &userResp)

	loginBody, _ := json.Marshal(map[string]string{
		"username": "alice",
		"password": "agent123456",
	})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(loginBody))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	var loginResp struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &loginResp)
	agentHeader := "Bearer " + loginResp.Token

	// 2. Verify personal_qr + shared_main channel has NO 24h limit even if inbound was 48h ago
	qrMainCh := model.WAChannel{
		Name:         "扫码公共主号",
		ChannelType:  model.ChannelTypePersonalQR,
		ShareMode:    model.ShareModeMain,
		JID:          "8613800000088@s.whatsapp.net",
		Phone:        "+8613800000088",
		Status:       model.ChannelStatusOnline,
		CircuitState: model.CircuitClosed,
		DeviceNote:   "SIMULATED",
	}
	if err := db.Create(&qrMainCh).Error; err != nil {
		t.Fatalf("create qrMainCh: %v", err)
	}

	pipe := inbox.NewPipeline(db, ws.NewHub())
	_, qrContact, err := pipe.IngestMessage(inbox.IngestMsgInput{
		ChannelID: qrMainCh.ID,
		WAMsgID:   "QR-OLD-48H",
		PNJID:     "14155550199@s.whatsapp.net",
		PushName:  "QR Buyer",
		Direction: "in",
		Source:    "customer",
		Content:   "Hello via QR 48h ago",
		SentAt:    time.Now().Add(-48 * time.Hour),
	})
	if err != nil {
		t.Fatalf("ingest QR 48h msg: %v", err)
	}
	_ = db.Model(&model.Contact{}).Where("id = ?", qrContact.ID).Update("owner_user_id", userResp.User.ID).Error

	req = httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/contacts/%d/timeline", qrContact.ID), nil)
	req.Header.Set("Authorization", agentHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("qr timeline failed: %d %s", rec.Code, rec.Body.String())
	}
	var qrTL struct {
		ChannelWindows []struct {
			ChannelID         uint   `json:"channel_id"`
			ChannelType       string `json:"channel_type"`
			Requires24hWindow bool   `json:"requires_24h_window"`
			WindowOpen        bool   `json:"window_open"`
		} `json:"channel_windows"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &qrTL)
	foundQRWin := false
	for _, cw := range qrTL.ChannelWindows {
		if cw.ChannelID == qrMainCh.ID {
			foundQRWin = true
			if cw.Requires24hWindow || !cw.WindowOpen {
				t.Fatalf("expected personal_qr shared_main to have requires_24h_window=false & window_open=true, got %+v", cw)
			}
		}
	}
	if !foundQRWin {
		t.Fatalf("qrMainCh missing in channel_windows: %+v", qrTL.ChannelWindows)
	}

	// Sending on personal_qr shared_main 48h after customer's last message MUST succeed!
	qrSendBody, _ := json.Marshal(map[string]any{
		"channel_id": qrMainCh.ID,
		"content":    "Hi, following up after 48h on QR main channel!",
	})
	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/contacts/%d/messages", qrContact.ID), bytes.NewReader(qrSendBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", agentHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 on personal_qr 48h reply, got %d %s", rec.Code, rec.Body.String())
	}

	// 3. Spin up Mock Meta Graph API server & create a waba_api channel via API
	var graphMu sync.Mutex
	var sentBodies []map[string]any
	const expectedPhoneID = "987654321000111"
	const expectedToken = "EAAG-TEST-SECRET-TOKEN-99887766"
	const expectedVerifyToken = "verify_sealo_waba_123"
	const appSecret = "meta_app_secret_xyz"

	mockGraph := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, rq *http.Request) {
		if rq.Header.Get("Authorization") != "Bearer "+expectedToken {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"message":"Invalid OAuth access token"}}`))
			return
		}
		if rq.Method == http.MethodGet && rq.URL.Path == "/"+expectedPhoneID {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"display_phone_number":"+1 650-555-0142","verified_name":"Sealo Official"}`))
			return
		}
		if rq.Method == http.MethodPost && rq.URL.Path == "/"+expectedPhoneID+"/messages" {
			var payload map[string]any
			_ = json.NewDecoder(rq.Body).Decode(&payload)
			graphMu.Lock()
			sentBodies = append(sentBodies, payload)
			idx := len(sentBodies)
			graphMu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(fmt.Sprintf(`{"messaging_product":"whatsapp","messages":[{"id":"wamid.HBgLM12345_%d"}]}`, idx)))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer mockGraph.Close()

	createWabaBody, _ := json.Marshal(map[string]any{
		"name":                 "Meta 官方 Cloud API 号",
		"channel_type":         model.ChannelTypeWABAAPI,
		"share_mode":           model.ShareModeMain,
		"waba_phone_number_id": expectedPhoneID,
		"waba_business_id":     "waba_biz_001",
		"waba_access_token":    expectedToken,
		"waba_verify_token":    expectedVerifyToken,
		"waba_app_secret":      appSecret,
		"waba_base_url":        mockGraph.URL,
	})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/channels", bytes.NewReader(createWabaBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", bossHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create waba channel failed: %d %s", rec.Code, rec.Body.String())
	}
	var createWabaResp struct {
		Channel model.WAChannel `json:"channel"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &createWabaResp)
	wabaCh := createWabaResp.Channel
	if wabaCh.WABATokenPreview == "" || strings.Contains(wabaCh.WABATokenPreview, expectedToken) {
		t.Fatalf("expected masked waba_token_preview for admin, got %q", wabaCh.WABATokenPreview)
	}

	// Verify credentials via /connect -> populates phone from Graph API
	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/channels/%d/connect", wabaCh.ID), nil)
	req.Header.Set("Authorization", bossHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("verify waba channel failed: %d %s", rec.Code, rec.Body.String())
	}
	var connResp struct {
		Status  string          `json:"status"`
		Channel model.WAChannel `json:"channel"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &connResp)
	if connResp.Status != model.ChannelStatusOnline || connResp.Channel.Phone != "+1 650-555-0142" {
		t.Fatalf("unexpected verified channel state: %+v", connResp)
	}

	// Agent listing channels must NOT see raw/preview token or verify_token, only has_waba_token: true
	req = httptest.NewRequest(http.MethodGet, "/api/v1/channels", nil)
	req.Header.Set("Authorization", agentHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("agent list channels failed: %d", rec.Code)
	}
	var agentChResp struct {
		Channels []model.WAChannel `json:"channels"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &agentChResp)
	for _, ch := range agentChResp.Channels {
		if ch.ID == wabaCh.ID {
			if !ch.HasWABAToken || ch.WABATokenPreview != "" || ch.WABAVerifyTokenView != "" {
				t.Fatalf("agent channel view leaked secrets or missed HasWABAToken: %+v", ch)
			}
		}
	}

	// 4. Meta Webhook Challenge Verification (GET /api/v1/webhooks/whatsapp)
	req = httptest.NewRequest(http.MethodGet, "/api/v1/webhooks/whatsapp?hub.mode=subscribe&hub.verify_token=wrong&hub.challenge=112233", nil)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for wrong verify_token, got %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/webhooks/whatsapp?hub.mode=subscribe&hub.verify_token="+expectedVerifyToken+"&hub.challenge=99887766", nil)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != "99887766" {
		t.Fatalf("expected 200 challenge echo, got %d %q", rec.Code, rec.Body.String())
	}

	// 5. Meta Webhook POST with HMAC-SHA256 verification ingesting a 30h-old message
	signBody := func(body []byte) string {
		mac := hmac.New(sha256.New, []byte(appSecret))
		_, _ = mac.Write(body)
		return "sha256=" + hex.EncodeToString(mac.Sum(nil))
	}
	buildWebhookJSON := func(waID, msgID, text string, ts time.Time) []byte {
		b, _ := json.Marshal(map[string]any{
			"object": "whatsapp_business_account",
			"entry": []any{
				map[string]any{
					"id": "waba_biz_001",
					"changes": []any{
						map[string]any{
							"field": "messages",
							"value": map[string]any{
								"messaging_product": "whatsapp",
								"metadata": map[string]any{
									"display_phone_number": "+1 650-555-0142",
									"phone_number_id":      expectedPhoneID,
								},
								"contacts": []any{
									map[string]any{
										"wa_id":   waID,
										"profile": map[string]any{"name": "WABA Buyer"},
									},
								},
								"messages": []any{
									map[string]any{
										"from":      waID,
										"id":        msgID,
										"timestamp": strconv.FormatInt(ts.Unix(), 10),
										"type":      "text",
										"text":      map[string]any{"body": text},
									},
								},
							},
						},
					},
				},
			},
		})
		return b
	}

	oldWebhook := buildWebhookJSON("447700900123", "wamid.IN.OLD30H", "Asked 30h ago", time.Now().Add(-30*time.Hour))
	req = httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/whatsapp", bytes.NewReader(oldWebhook))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Hub-Signature-256", "sha256=deadbeef")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on invalid X-Hub-Signature-256, got %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/whatsapp", bytes.NewReader(oldWebhook))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Hub-Signature-256", signBody(oldWebhook))
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("valid webhook ingest failed: %d %s", rec.Code, rec.Body.String())
	}

	var wabaContact model.Contact
	if err := db.Where("primary_phone LIKE ?", "%447700900123").First(&wabaContact).Error; err != nil {
		t.Fatalf("wabaContact not created: %v", err)
	}
	_ = db.Model(&wabaContact).Update("owner_user_id", userResp.User.ID).Error

	// Attempt outbound send on waba_api while latest inbound is 30h old -> MUST fail with WABA_24H_WINDOW_CLOSED!
	wabaReplyBody, _ := json.Marshal(map[string]any{
		"channel_id": wabaCh.ID,
		"content":    "Trying after 30h should be rejected",
	})
	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/contacts/%d/messages", wabaContact.ID), bytes.NewReader(wabaReplyBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", agentHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "WABA_24H_WINDOW_CLOSED") {
		t.Fatalf("expected 403 WABA_24H_WINDOW_CLOSED, got %d %s", rec.Code, rec.Body.String())
	}

	// 6. Fresh inbound webhook re-opens the 24h window -> outbound send hits mock Graph API & succeeds!
	freshWebhook := buildWebhookJSON("447700900123", "wamid.IN.FRESH", "I am back right now", time.Now())
	req = httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/whatsapp", bytes.NewReader(freshWebhook))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Hub-Signature-256", signBody(freshWebhook))
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("fresh webhook failed: %d", rec.Code)
	}

	wabaReplyOK, _ := json.Marshal(map[string]any{
		"channel_id": wabaCh.ID,
		"content":    "Welcome back! Here is your quotation.",
	})
	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/contacts/%d/messages", wabaContact.ID), bytes.NewReader(wabaReplyOK))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", agentHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 after window re-opened, got %d %s", rec.Code, rec.Body.String())
	}

	var sentMsgResp struct {
		Message model.Message `json:"message"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &sentMsgResp)
	if !strings.HasPrefix(sentMsgResp.Message.WAMsgID, "wamid.HBgLM12345_") {
		t.Fatalf("expected Graph API wamid, got %q", sentMsgResp.Message.WAMsgID)
	}
	graphMu.Lock()
	graphCount := len(sentBodies)
	graphMu.Unlock()
	if graphCount != 1 {
		t.Fatalf("expected 1 Graph API /messages call, got %d", graphCount)
	}

	// Status receipt webhook updates ack_status -> "read"
	statusWebhook, _ := json.Marshal(map[string]any{
		"object": "whatsapp_business_account",
		"entry": []any{
			map[string]any{
				"id": "waba_biz_001",
				"changes": []any{
					map[string]any{
						"field": "messages",
						"value": map[string]any{
							"messaging_product": "whatsapp",
							"metadata":          map[string]any{"phone_number_id": expectedPhoneID},
							"statuses": []any{
								map[string]any{
									"id":     sentMsgResp.Message.WAMsgID,
									"status": "read",
								},
							},
						},
					},
				},
			},
		},
	})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/whatsapp", bytes.NewReader(statusWebhook))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Hub-Signature-256", signBody(statusWebhook))
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status webhook failed: %d", rec.Code)
	}
	var updatedMsg model.Message
	_ = db.First(&updatedMsg, sentMsgResp.Message.ID).Error
	if updatedMsg.AckStatus != "read" {
		t.Fatalf("expected ack_status 'read', got %q", updatedMsg.AckStatus)
	}
}
