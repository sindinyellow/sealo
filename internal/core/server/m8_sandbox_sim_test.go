package server_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/sindinyellow/sealo/internal/config"
	"github.com/sindinyellow/sealo/internal/core/inbox"
	"github.com/sindinyellow/sealo/internal/core/server"
	"github.com/sindinyellow/sealo/internal/core/ws"
	"github.com/sindinyellow/sealo/internal/model"
)

func TestM8_SandboxSimDefaultOffHideAndPurge(t *testing.T) {
	tmp := t.TempDir()
	cfg := &config.Config{
		HTTPAddr:   ":0",
		DataDir:    tmp,
		DBDriver:   "sqlite",
		DBDSN:      filepath.Join(tmp, "sealo_m8.db"),
		WAStoreDSN: filepath.Join(tmp, "wa_m8.db"),
		JWTSecret:  "test-secret-m8-key-at-least-32-bytes!!",
	}
	db, err := model.OpenDB(cfg.DBDriver, cfg.DBDSN)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = model.CloseDB(db) })
	srv := server.New(cfg, db)
	t.Cleanup(func() { _ = srv.Close() })
	r := srv.Router()

	// 1. Bootstrap admin
	initBody, _ := json.Marshal(map[string]string{
		"company_name": "Sealo Prod Co",
		"username":     "boss",
		"display_name": "Boss",
		"password":     "boss123456",
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/bootstrap/init", bytes.NewReader(initBody))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("bootstrap failed: %d %s", rec.Code, rec.Body.String())
	}
	var initResp struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &initResp)
	authHeader := "Bearer " + initResp.Token

	// 2. Assert default /api/v1/me & /api/v1/settings have enable_sandbox_sim = false
	req = httptest.NewRequest(http.MethodGet, "/api/v1/me", nil)
	req.Header.Set("Authorization", authHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("get me failed: %d", rec.Code)
	}
	var meResp struct {
		EnableSandboxSim bool `json:"enable_sandbox_sim"`
		Stats            struct {
			TotalChannels int64 `json:"total_channels"`
		} `json:"stats"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &meResp)
	if meResp.EnableSandboxSim {
		t.Fatalf("expected enable_sandbox_sim to be false by default")
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/settings", nil)
	req.Header.Set("Authorization", authHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("get settings failed: %d", rec.Code)
	}
	var setResp struct {
		EnableSandboxSim bool `json:"enable_sandbox_sim"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &setResp)
	if setResp.EnableSandboxSim {
		t.Fatalf("expected settings enable_sandbox_sim to be false by default")
	}

	// 3. Assert POST /api/v1/sim/scenario is blocked (403) when disabled
	simBody, _ := json.Marshal(map[string]string{"action": "inbound_main_pn"})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/sim/scenario", bytes.NewReader(simBody))
	req.Header.Set("Authorization", authHeader)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on /sim/scenario when disabled, got %d: %s", rec.Code, rec.Body.String())
	}

	// 4. Seed real channel (prod_main) + real contact (Alice), PLUS residual Simulation Lab channels + Carlos Mendes
	realCh := model.WAChannel{
		Name:         "prod_main",
		ChannelType:  model.ChannelTypePersonalQR,
		ShareMode:    model.ShareModeMain,
		JID:          "8613800001001@s.whatsapp.net",
		Phone:        "+8613800001001",
		Status:       model.ChannelStatusOnline,
		CircuitState: model.CircuitClosed,
		DeviceNote:   "SIMULATED", // Even if mocked for tests, Name is real "prod_main", NOT Simulation Lab!
	}
	if err := db.Create(&realCh).Error; err != nil {
		t.Fatalf("create realCh: %v", err)
	}

	simMainCh := model.WAChannel{
		Name:         "🏢 模拟·官网总机主号",
		ChannelType:  model.ChannelTypePersonalQR,
		ShareMode:    model.ShareModeMain,
		JID:          "8613800000001@s.whatsapp.net",
		Phone:        "+8613800000001",
		Status:       model.ChannelStatusOnline,
		CircuitState: model.CircuitClosed,
		DeviceNote:   model.DeviceNoteSandboxLab,
	}
	if err := db.Create(&simMainCh).Error; err != nil {
		t.Fatalf("create simMainCh: %v", err)
	}
	simPrivCh := model.WAChannel{
		Name:         "📱 模拟·业务员绑定私号",
		ChannelType:  model.ChannelTypePersonalQR,
		ShareMode:    model.ShareModePrivate,
		JID:          "8613900000002@s.whatsapp.net",
		Phone:        "+8613900000002",
		Status:       model.ChannelStatusOnline,
		CircuitState: model.CircuitClosed,
		DeviceNote:   model.DeviceNoteSandboxLab,
	}
	if err := db.Create(&simPrivCh).Error; err != nil {
		t.Fatalf("create simPrivCh: %v", err)
	}

	pipe := inbox.NewPipeline(db, ws.NewHub())
	_, realContact, err := pipe.IngestMessage(inbox.IngestMsgInput{
		ChannelID: realCh.ID,
		WAMsgID:   "REAL-IN-1",
		PNJID:     "14155550100@s.whatsapp.net",
		PushName:  "Alice",
		Direction: "in",
		Source:    "customer",
		Content:   "Hello, real inquiry",
	})
	if err != nil {
		t.Fatalf("ingest realContact: %v", err)
	}
	_, simContact, err := pipe.IngestMessage(inbox.IngestMsgInput{
		ChannelID: simMainCh.ID,
		WAMsgID:   "SIM-IN-1",
		PNJID:     "5511987651042@s.whatsapp.net",
		PushName:  "Carlos Mendes (Brazil)",
		Direction: "in",
		Source:    "customer",
		Content:   "Olá! Sim test",
	})
	if err != nil {
		t.Fatalf("ingest simContact: %v", err)
	}

	// 5. While disabled, verify simulation channels & simulated contacts are hidden everywhere
	req = httptest.NewRequest(http.MethodGet, "/api/v1/channels", nil)
	req.Header.Set("Authorization", authHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("list channels failed: %d", rec.Code)
	}
	var chListResp struct {
		Channels []model.WAChannel `json:"channels"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &chListResp)
	if len(chListResp.Channels) != 1 || chListResp.Channels[0].ID != realCh.ID {
		t.Fatalf("expected only real channel prod_main, got: %+v", chListResp.Channels)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/me", nil)
	req.Header.Set("Authorization", authHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	_ = json.Unmarshal(rec.Body.Bytes(), &meResp)
	if meResp.Stats.TotalChannels != 1 {
		t.Fatalf("expected stats.total_channels == 1, got %d", meResp.Stats.TotalChannels)
	}

	req = httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/contacts/%d/timeline", realContact.ID), nil)
	req.Header.Set("Authorization", authHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("timeline failed: %d", rec.Code)
	}
	var tlResp struct {
		SendableChannels []model.WAChannel `json:"sendable_channels"`
		DefaultChannelID uint              `json:"default_channel_id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &tlResp)
	if len(tlResp.SendableChannels) != 1 || tlResp.SendableChannels[0].ID != realCh.ID {
		t.Fatalf("expected sendable_channels to contain ONLY prod_main, got: %+v", tlResp.SendableChannels)
	}
	if tlResp.DefaultChannelID != realCh.ID {
		t.Fatalf("expected default_channel_id=%d, got %d", realCh.ID, tlResp.DefaultChannelID)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/contacts", nil)
	req.Header.Set("Authorization", authHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("list contacts failed: %d", rec.Code)
	}
	var ctResp struct {
		Contacts []model.Contact `json:"contacts"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &ctResp)
	if len(ctResp.Contacts) != 1 || ctResp.Contacts[0].ID != realContact.ID {
		t.Fatalf("expected only real contact Alice when sandbox disabled, got: %+v", ctResp.Contacts)
	}

	// Sending via disabled sim channel ID must return 403
	sendSimBody, _ := json.Marshal(map[string]any{
		"channel_id": simMainCh.ID,
		"content":    "test via disabled sim",
	})
	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/contacts/%d/messages", realContact.ID), bytes.NewReader(sendSimBody))
	req.Header.Set("Authorization", authHeader)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when sending via disabled sim channel, got %d: %s", rec.Code, rec.Body.String())
	}

	// 6. Enable opt-in Sandbox Simulation Mode -> channels reappear & sim scenario works
	enableBody, _ := json.Marshal(map[string]bool{"enable_sandbox_sim": true})
	req = httptest.NewRequest(http.MethodPut, "/api/v1/settings", bytes.NewReader(enableBody))
	req.Header.Set("Authorization", authHeader)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("enable sandbox setting failed: %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/channels", nil)
	req.Header.Set("Authorization", authHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	_ = json.Unmarshal(rec.Body.Bytes(), &chListResp)
	if len(chListResp.Channels) != 3 {
		t.Fatalf("expected 3 channels when sandbox enabled, got %d", len(chListResp.Channels))
	}

	req = httptest.NewRequest(http.MethodPost, "/api/v1/sim/scenario", bytes.NewReader(simBody))
	req.Header.Set("Authorization", authHeader)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on /sim/scenario after enabling, got %d: %s", rec.Code, rec.Body.String())
	}

	// 7. Purge simulated data -> deletes simulated channels & Carlos Mendes, keeps realCh (prod_main) & realContact (Alice)
	req = httptest.NewRequest(http.MethodDelete, "/api/v1/sim/purge", nil)
	req.Header.Set("Authorization", authHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("purge simulation data failed: %d %s", rec.Code, rec.Body.String())
	}
	var purgeResp struct {
		PurgedChannels int `json:"purged_channels"`
		PurgedContacts int `json:"purged_contacts"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &purgeResp)
	if purgeResp.PurgedChannels != 2 || purgeResp.PurgedContacts != 1 {
		t.Fatalf("expected purged_channels=2, purged_contacts=1, got %+v", purgeResp)
	}

	var remainingChannels []model.WAChannel
	db.Find(&remainingChannels)
	if len(remainingChannels) != 1 || remainingChannels[0].ID != realCh.ID {
		t.Fatalf("expected only realCh remaining after purge, got %+v", remainingChannels)
	}
	var remainingContacts []model.Contact
	db.Find(&remainingContacts)
	if len(remainingContacts) != 1 || remainingContacts[0].ID != realContact.ID || remainingContacts[0].ID == simContact.ID {
		t.Fatalf("expected only realContact remaining after purge, got %+v", remainingContacts)
	}
}
