package server_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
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

func TestM12AlertNotifierCRUDAndRealAlertDispatch(t *testing.T) {
	tmpDir := t.TempDir()
	cfg := &config.Config{
		HTTPAddr:   ":0",
		DataDir:    tmpDir,
		DBDriver:   "sqlite",
		DBDSN:      filepath.Join(tmpDir, "m12_sealo.db"),
		WAStoreDSN: filepath.Join(tmpDir, "m12_wa.db"),
		JWTSecret:  "m12-notifier-secret-key-at-least-32-bytes!",
	}

	db, err := model.OpenDB(cfg.DBDriver, cfg.DBDSN)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = model.CloseDB(db) })

	srv := server.New(cfg, db)
	t.Cleanup(func() { _ = srv.Close() })
	r := srv.Router()

	// 1. Bootstrap Admin
	initBody, _ := json.Marshal(map[string]string{
		"company_name": "深圳精工出海",
		"username":     "boss",
		"display_name": "陈总",
		"password":     "boss123456",
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/bootstrap/init", bytes.NewReader(initBody))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("bootstrap init failed: %d %s", rec.Code, rec.Body.String())
	}
	var bossInit struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &bossInit)
	bossHeader := "Bearer " + bossInit.Token

	// 2. Create Agent seat & login -> verify Agent is blocked from /api/v1/alert-notifiers (403)
	agBody, _ := json.Marshal(map[string]string{
		"username":     "sales01",
		"display_name": "小李",
		"password":     "sales123456",
		"role":         "agent",
	})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/users", bytes.NewReader(agBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", bossHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create agent failed: %d %s", rec.Code, rec.Body.String())
	}

	loginB, _ := json.Marshal(map[string]string{"username": "sales01", "password": "sales123456"})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(loginB))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	var agLogin struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &agLogin)
	agentHeader := "Bearer " + agLogin.Token

	req = httptest.NewRequest(http.MethodGet, "/api/v1/alert-notifiers", nil)
	req.Header.Set("Authorization", agentHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected agent to receive 403 on alert-notifiers, got %d", rec.Code)
	}

	// 3. Setup mock external Webhook receiver
	var mu sync.Mutex
	var received []map[string]any
	failNext := false
	mockHook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		shouldFail := failNext
		failNext = false
		mu.Unlock()
		if shouldFail {
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte(`upstream failed`))
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		received = append(received, body)
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer mockHook.Close()

	// 4. Create AlertNotifier via Admin API & verify secret masking
	createPayload, _ := json.Marshal(map[string]any{
		"name":         "风控总部 Webhook",
		"provider":     "webhook",
		"webhook_url":  mockHook.URL + "/hooks/super-secret-token-9876",
		"secret":       "my-super-hmac-secret-abcd",
		"min_severity": "critical",
		"enabled":      true,
	})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/alert-notifiers", bytes.NewReader(createPayload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", bossHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create notifier failed: %d %s", rec.Code, rec.Body.String())
	}
	rawCreateResp := rec.Body.String()
	if strings.Contains(rawCreateResp, "super-secret-token-9876") || strings.Contains(rawCreateResp, "my-super-hmac-secret-abcd") {
		t.Fatalf("plaintext credentials must NOT be exposed in API response: %s", rawCreateResp)
	}
	var createResp struct {
		Notifier model.AlertNotifier `json:"notifier"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &createResp)
	if !createResp.Notifier.HasWebhookURL || !strings.HasSuffix(createResp.Notifier.WebhookURLPreview, "9876") {
		t.Fatalf("expected masked webhook preview ending with 9876, got %+v", createResp.Notifier)
	}
	if !createResp.Notifier.HasSecret || !strings.Contains(createResp.Notifier.SecretPreview, "****") {
		t.Fatalf("expected masked secret preview, got %+v", createResp.Notifier)
	}
	notifierID := createResp.Notifier.ID

	// 5. PATCH leaving secrets blank preserves them; "__CLEAR__" clears secret
	patchKeep, _ := json.Marshal(map[string]any{
		"name":       "风控总部 Webhook v2",
		"secret":     "",
		"webhook_url": "",
	})
	req = httptest.NewRequest(http.MethodPatch, "/api/v1/alert-notifiers/"+itoaUint(notifierID), bytes.NewReader(patchKeep))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", bossHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("patch notifier failed: %d %s", rec.Code, rec.Body.String())
	}
	var patchResp struct {
		Notifier model.AlertNotifier `json:"notifier"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &patchResp)
	if !patchResp.Notifier.HasSecret || !patchResp.Notifier.HasWebhookURL {
		t.Fatalf("blank patch should preserve existing secret and webhook url: %+v", patchResp.Notifier)
	}

	patchClear, _ := json.Marshal(map[string]any{"secret": "__CLEAR__"})
	req = httptest.NewRequest(http.MethodPatch, "/api/v1/alert-notifiers/"+itoaUint(notifierID), bytes.NewReader(patchClear))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", bossHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("clear secret patch failed: %d %s", rec.Code, rec.Body.String())
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &patchResp)
	if patchResp.Notifier.HasSecret {
		t.Fatalf("expected __CLEAR__ to remove secret")
	}

	// 6. Test endpoint: failure returns 502 + updates last_status=error; success returns 200 + last_status=ok
	mu.Lock()
	failNext = true
	mu.Unlock()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/alert-notifiers/"+itoaUint(notifierID)+"/test", nil)
	req.Header.Set("Authorization", bossHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("expected 502 when test target fails, got %d %s", rec.Code, rec.Body.String())
	}
	var errTestResp struct {
		Notifier model.AlertNotifier `json:"notifier"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &errTestResp)
	if errTestResp.Notifier.LastStatus != "error" || errTestResp.Notifier.LastError == "" {
		t.Fatalf("expected last_status=error after failed test, got %+v", errTestResp.Notifier)
	}

	req = httptest.NewRequest(http.MethodPost, "/api/v1/alert-notifiers/"+itoaUint(notifierID)+"/test", nil)
	req.Header.Set("Authorization", bossHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on test success, got %d %s", rec.Code, rec.Body.String())
	}
	var okTestResp struct {
		Notifier model.AlertNotifier `json:"notifier"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &okTestResp)
	if okTestResp.Notifier.LastStatus != "ok" || okTestResp.Notifier.LastSentAt == nil {
		t.Fatalf("expected last_status=ok and last_sent_at set, got %+v", okTestResp.Notifier)
	}

	// 7. Trigger a real RiskAlert (workbench blocked + warn alert filtered out by min_severity=critical)
	mainCh := model.WAChannel{
		Name:         "官网主号",
		ChannelType:  model.ChannelTypePersonalQR,
		ShareMode:    model.ShareModeMain,
		Status:       model.ChannelStatusOnline,
		CircuitState: model.CircuitClosed,
		DeviceNote:   "SIMULATED",
	}
	db.Create(&mainCh)

	pipe := inbox.NewPipeline(db, ws.NewHub())
	_, contact, err := pipe.IngestMessage(inbox.IngestMsgInput{
		ChannelID: mainCh.ID,
		WAMsgID:   "M12-IN-1",
		PNJID:     "5511998877665@s.whatsapp.net",
		PushName:  "Ana Silva",
		Direction: "in",
		Source:    "customer",
		Content:   "Hello, quote please?",
	})
	if err != nil {
		t.Fatalf("ingest inbound failed: %v", err)
	}

	// Clear last_status before real async dispatch so we can verify async DB status update
	db.Model(&model.AlertNotifier{}).Where("id = ?", notifierID).Update("last_status", "")

	// Warn-level alert should NOT be delivered to min_severity=critical notifier
	pipe.RecordRiskAlert(model.RiskAlert{
		Severity:  "warn",
		EventType: "msg_revoked",
		ChannelID: &mainCh.ID,
		ContactID: &contact.ID,
		Summary:   "customer revoked msg",
	})

	// Workbench rogue USDT payment triggers critical RiskAlert -> MUST be pushed asynchronously!
	sendBody, _ := json.Marshal(map[string]any{
		"channel_id": mainCh.ID,
		"content":    "Please transfer USDT to TQn9Y2khEsLJW1ChVWFMSMeRDow5KcbLSE",
	})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/contacts/"+itoaUint(contact.ID)+"/messages", bytes.NewReader(sendBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", bossHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected shield 403 block, got %d %s", rec.Code, rec.Body.String())
	}

	// Wait up to 3s for async dispatch AND DB status update
	deadline := time.Now().Add(3 * time.Second)
	var latestNotifier model.AlertNotifier
	for time.Now().Before(deadline) {
		mu.Lock()
		cnt := len(received)
		mu.Unlock()
		db.First(&latestNotifier, notifierID)
		if cnt >= 2 && latestNotifier.LastStatus == "ok" {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	if latestNotifier.LastStatus != "ok" {
		t.Fatalf("expected async notifier last_status=ok, got %+v", latestNotifier)
	}

	mu.Lock()
	gotReceived := append([]map[string]any(nil), received...)
	mu.Unlock()
	if len(gotReceived) != 2 {
		t.Fatalf("expected 2 webhook deliveries (1 test + 1 critical), got %d", len(gotReceived))
	}
	realEv := gotReceived[1]
	if realEv["event"] != "alert.created" || realEv["company_name"] != "深圳精工出海" {
		t.Fatalf("unexpected webhook event payload: %+v", realEv)
	}
	alertMap, _ := realEv["alert"].(map[string]any)
	if alertMap["contact_addr"] != "+5511998877665" || alertMap["event_type"] != "rogue_payment_blocked" {
		t.Fatalf("expected full contact phone & event_type in webhook alert payload, got %+v", alertMap)
	}

	// 8. Delete notifier
	req = httptest.NewRequest(http.MethodDelete, "/api/v1/alert-notifiers/"+itoaUint(notifierID), nil)
	req.Header.Set("Authorization", bossHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete notifier failed: %d %s", rec.Code, rec.Body.String())
	}
}

func itoaUint(v uint) string {
	b, _ := json.Marshal(v)
	return string(b)
}
