package server_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sindinyellow/sealo/internal/config"
	"github.com/sindinyellow/sealo/internal/core/inbox"
	"github.com/sindinyellow/sealo/internal/core/server"
	"github.com/sindinyellow/sealo/internal/core/ws"
	"github.com/sindinyellow/sealo/internal/model"
)

func TestM4SealoShieldWhitelistMobileAuditAndMasking(t *testing.T) {
	tmpDir := t.TempDir()
	cfg := &config.Config{
		HTTPAddr:   ":0",
		DataDir:    tmpDir,
		DBDriver:   "sqlite",
		DBDSN:      filepath.Join(tmpDir, "m4_sealo.db"),
		WAStoreDSN: filepath.Join(tmpDir, "m4_wa.db"),
		JWTSecret:  "m4-open-secret-key-at-least-32-bytes!!",
	}

	db, err := model.OpenDB(cfg.DBDriver, cfg.DBDSN)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = model.CloseDB(db) })

	srv := server.New(cfg, db)
	t.Cleanup(func() { _ = srv.Close() })
	r := srv.Router()

	// 1. Bootstrap Boss Admin
	initBody, _ := json.Marshal(map[string]string{
		"company_name": "深圳盾牌精密外贸",
		"username":     "boss",
		"display_name": "林总",
		"password":     "boss123456",
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/bootstrap/init", bytes.NewReader(initBody))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	var bossResp struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &bossResp)
	bossHeader := "Bearer " + bossResp.Token

	// 2. Create Agent seat
	agBody, _ := json.Marshal(map[string]string{
		"username":     "agent01",
		"display_name": "小赵",
		"password":     "agent123456",
		"role":         "agent",
	})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/users", bytes.NewReader(agBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", bossHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	var agUserResp struct {
		User model.User `json:"user"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &agUserResp)

	loginB, _ := json.Marshal(map[string]string{"username": "agent01", "password": "agent123456"})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(loginB))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	var agLogin struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &agLogin)
	agentHeader := "Bearer " + agLogin.Token

	// 3. Configure Official Corporate Payment Whitelists
	whitelists := []map[string]string{
		{"category": "paypal_email", "pattern": "finance@sealotech.com", "label": "公司官方 PayPal"},
		{"category": "bank_account", "pattern": "8899", "label": "香港汇丰对公尾号"},
		{"category": "domain", "pattern": "pay.sealotech.com", "label": "官方独立站收银台"},
	}
	for _, wl := range whitelists {
		wb, _ := json.Marshal(wl)
		req = httptest.NewRequest(http.MethodPost, "/api/v1/whitelists", bytes.NewReader(wb))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", bossHeader)
		rec = httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create whitelist failed: %d %s", rec.Code, rec.Body.String())
		}
	}

	// 4. Create Simulated Main Channel & Inbound Customer message containing raw phone & email
	mainCh := model.WAChannel{
		Name:         "公司官方总机",
		ChannelType:  model.ChannelTypePersonalQR,
		ShareMode:    model.ShareModeMain,
		Status:       model.ChannelStatusOnline,
		CircuitState: model.CircuitClosed,
		DeviceNote:   "SIMULATED",
	}
	db.Create(&mainCh)

	pipe := inbox.NewPipeline(db, ws.NewHub())
	_, customer, err := pipe.IngestMessage(inbox.IngestMsgInput{
		ChannelID: mainCh.ID,
		WAMsgID:   "IN-MASK-1",
		PNJID:     "5511987651042@s.whatsapp.net",
		PushName:  "Marco Rossi",
		Direction: "in",
		Source:    "customer",
		Content:   "My direct WhatsApp is +55 11 98765-1042 and email is director@importadora.com.br",
	})
	if err != nil {
		t.Fatal(err)
	}

	// 5. Verify Dynamic Contact & Body Masking: Agent sees ***, Boss sees raw plain text!
	req = httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/contacts/%d/timeline", customer.ID), nil)
	req.Header.Set("Authorization", agentHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	agentTimelineRaw := rec.Body.String()
	if strings.Contains(agentTimelineRaw, "987651042") || strings.Contains(agentTimelineRaw, "98765-1042") || strings.Contains(agentTimelineRaw, "director@importadora.com.br") {
		t.Fatalf("expected phone & email to be masked for Agent, but leaked in: %s", agentTimelineRaw)
	}
	if !strings.Contains(agentTimelineRaw, "di***@importadora.com.br") {
		t.Fatalf("expected masked email di***@importadora.com.br, got: %s", agentTimelineRaw)
	}

	req = httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/contacts/%d/timeline", customer.ID), nil)
	req.Header.Set("Authorization", bossHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	bossTimelineRaw := rec.Body.String()
	if !strings.Contains(bossTimelineRaw, "+5511987651042") || !strings.Contains(bossTimelineRaw, "director@importadora.com.br") {
		t.Fatalf("expected Boss to see unmasked phone & email, got: %s", bossTimelineRaw)
	}

	// 6. Test Workbench Outbound Shield:
	// 6a. DHL Tracking Link + Official PayPal -> MUST PASS (201 Created)
	safeMsg, _ := json.Marshal(map[string]any{
		"channel_id": mainCh.ID,
		"content":    "Parcel shipped via https://www.dhl.com/en/express/tracking.html?AWB=998811. Official PayPal: finance@sealotech.com, HSBC account ending 6222021000008899",
	})
	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/contacts/%d/messages", customer.ID), bytes.NewReader(safeMsg))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", agentHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected official payment & DHL link to pass, got %d: %s", rec.Code, rec.Body.String())
	}

	// 6b. Rogue PayPal / Rogue USDT / Rogue paypal.me -> MUST BE PRE-SEND BLOCKED (403 Forbidden)!
	rogueCases := []string{
		"Pay to my personal PayPal: steal_order@hotmail.com for 5% off",
		"Send USDT to TRC20 wallet TXYZopYRdj2D9XRtbG411XZZ3kM5VkAeBf",
		"Quick checkout link: https://paypal.me/roguesales99",
	}
	for _, rcText := range rogueCases {
		rb, _ := json.Marshal(map[string]any{
			"channel_id": mainCh.ID,
			"content":    rcText,
		})
		req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/contacts/%d/messages", customer.ID), bytes.NewReader(rb))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", agentHeader)
		rec = httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected rogue outbound [%s] to be 403 blocked, got %d: %s", rcText, rec.Code, rec.Body.String())
		}
	}

	// 7. Test Bound Mobile App 1-Second Post-Send Audit:
	_, _, err = pipe.IngestMessage(inbox.IngestMsgInput{
		ChannelID:    mainCh.ID,
		WAMsgID:      "MOB-ROGUE-BANK-1",
		PNJID:        "5511987651042@s.whatsapp.net",
		Direction:    "out",
		Source:       "mobile_app",
		SenderUserID: &agUserResp.User.ID,
		Content:      "Wire deposit to bank account: 6228 4800 1234 9999",
	})
	if err != nil {
		t.Fatal(err)
	}

	var mobileAlertCount int64
	db.Model(&model.RiskAlert{}).Where("event_type = ?", "mobile_rogue_payment").Count(&mobileAlertCount)
	if mobileAlertCount == 0 {
		t.Fatal("expected mobile_rogue_payment critical alert to be recorded within 1s")
	}
}
