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
	"github.com/sindinyellow/sealo/internal/core/identity"
	"github.com/sindinyellow/sealo/internal/core/server"
	"github.com/sindinyellow/sealo/internal/model"
)

func TestM2LIDMergeCircuitBreakerAndBlackbox(t *testing.T) {
	tmpDir := t.TempDir()
	cfg := &config.Config{
		HTTPAddr:   ":0",
		DataDir:    tmpDir,
		DBDriver:   "sqlite",
		DBDSN:      filepath.Join(tmpDir, "m2_sealo.db"),
		WAStoreDSN: filepath.Join(tmpDir, "m2_wa.db"),
		JWTSecret:  "m2-test-secret-key-at-least-32-bytes!!",
	}

	db, err := model.OpenDB(cfg.DBDriver, cfg.DBDSN)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = model.CloseDB(db) })

	// 1. Test delayed LID <-> PN JID auto-merge in identity engine
	c1, err := identity.ResolveOrMerge(db, identity.ResolveInput{
		LIDJID:   "77889900@lid",
		PushName: "Mystery Buyer",
	})
	if err != nil {
		t.Fatalf("resolve lid only: %v", err)
	}
	c2, err := identity.ResolveOrMerge(db, identity.ResolveInput{
		PNJID:    "447911123456@s.whatsapp.net",
		PushName: "Arthur Pendragon",
	})
	if err != nil {
		t.Fatalf("resolve pn only: %v", err)
	}
	if c1.ID == c2.ID {
		t.Fatalf("expected separate contacts before mapping is known")
	}

	// Now WhatsApp reveals 77889900@lid and 447911123456@s.whatsapp.net are the same customer!
	merged, err := identity.ResolveOrMerge(db, identity.ResolveInput{
		PNJID:  "447911123456@s.whatsapp.net",
		LIDJID: "77889900@lid",
	})
	if err != nil {
		t.Fatalf("merge contacts: %v", err)
	}
	if merged.ID != c1.ID || merged.PrimaryPhone != "+447911123456" || merged.CountryCode != "GB" {
		t.Fatalf("unexpected merged contact: %+v", merged)
	}

	// 2. Boot Server & Admin
	srv := server.New(cfg, db)
	t.Cleanup(func() { _ = srv.Close() })
	srv.AutoRestoreChannels()
	r := srv.Router()

	initBody, _ := json.Marshal(map[string]string{
		"company_name": "测试外贸集团",
		"username":     "admin",
		"display_name": "陈总",
		"password":     "admin123456",
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/bootstrap/init", bytes.NewReader(initBody))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	var initResp struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &initResp)
	authHeader := "Bearer " + initResp.Token

	// 2b. Verify simulation is disabled by default, then enable opt-in Sandbox Simulation Mode
	disabledBody, _ := json.Marshal(map[string]string{"action": "inbound_main_pn"})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/sim/scenario", bytes.NewReader(disabledBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", authHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when sandbox simulation disabled by default, got %d: %s", rec.Code, rec.Body.String())
	}

	enableSimBody, _ := json.Marshal(map[string]bool{"enable_sandbox_sim": true})
	req = httptest.NewRequest(http.MethodPut, "/api/v1/settings", bytes.NewReader(enableSimBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", authHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("enable sandbox sim setting failed (%d): %s", rec.Code, rec.Body.String())
	}

	// 3. Run Simulation Scenarios (Main inbound -> Cross-channel LID merge -> Mobile send & revoke -> Device kicked)
	for _, action := range []string{"inbound_main_pn", "cross_channel_lid_merge", "mobile_send_and_revoke", "device_kicked"} {
		body, _ := json.Marshal(map[string]string{"action": action})
		req = httptest.NewRequest(http.MethodPost, "/api/v1/sim/scenario", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", authHeader)
		rec = httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("sim scenario %s failed (%d): %s", action, rec.Code, rec.Body.String())
		}
	}

	// Verify Carlos Mendes timeline has 3 merged messages (including 1 revoked blackbox message!)
	var carlos model.Contact
	if err := db.Where("primary_phone = ?", "+5511987651042").First(&carlos).Error; err != nil {
		t.Fatalf("carlos not found: %v", err)
	}

	req = httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/contacts/%d/timeline", carlos.ID), nil)
	req.Header.Set("Authorization", authHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("timeline failed: %d", rec.Code)
	}
	var tlResp struct {
		Identities []model.ContactIdentity `json:"identities"`
		Messages   []model.Message         `json:"messages"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &tlResp)
	if len(tlResp.Identities) != 2 {
		t.Fatalf("expected 2 merged identities (PN + LID), got %d", len(tlResp.Identities))
	}
	if len(tlResp.Messages) != 3 || !tlResp.Messages[2].IsRevoked || tlResp.Messages[2].Content == "" {
		t.Fatalf("expected 3 messages with preserved revoked blackbox text, got: %+v", tlResp.Messages)
	}

	// 4. Test real Proxy Hard Circuit Breaker on an unreachable SOCKS5 port
	var ch model.WAChannel
	db.First(&ch)
	deadProxy := "socks5://127.0.0.1:19998"
	patchBody, _ := json.Marshal(map[string]string{"proxy_url": deadProxy})
	// Clear SIMULATED note so real whatsmeow + proxy guard executes
	db.Model(&ch).Update("device_note", "")

	req = httptest.NewRequest(http.MethodPatch, fmt.Sprintf("/api/v1/channels/%d", ch.ID), bytes.NewReader(patchBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", authHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("patch proxy failed: %d %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/channels/%d/connect", ch.ID), nil)
	req.Header.Set("Authorization", authHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("expected 502 circuit breaker trip on dead proxy, got %d: %s", rec.Code, rec.Body.String())
	}

	db.First(&ch, ch.ID)
	if ch.CircuitState != model.CircuitTripped {
		t.Fatalf("expected channel circuit_state=tripped, got %s", ch.CircuitState)
	}
}
