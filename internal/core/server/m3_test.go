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

func TestM3BilingualInboxTransferReadOnlyAndRouting(t *testing.T) {
	tmpDir := t.TempDir()
	cfg := &config.Config{
		HTTPAddr:   ":0",
		DataDir:    tmpDir,
		DBDriver:   "sqlite",
		DBDSN:      filepath.Join(tmpDir, "m3_sealo.db"),
		WAStoreDSN: filepath.Join(tmpDir, "m3_wa.db"),
		JWTSecret:  "m3-test-secret-key-at-least-32-bytes!!",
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
		"company_name": "远航外贸集团",
		"username":     "boss",
		"display_name": "张总",
		"password":     "boss123456",
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/bootstrap/init", bytes.NewReader(initBody))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	var bossAuth struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &bossAuth)
	bossHeader := "Bearer " + bossAuth.Token

	// 2. Create Sales A & Sales B
	createAgent := func(uname, dname string) (uint, string) {
		b, _ := json.Marshal(map[string]string{
			"username":     uname,
			"display_name": dname,
			"password":     "agent123456",
			"role":         "agent",
		})
		rq := httptest.NewRequest(http.MethodPost, "/api/v1/users", bytes.NewReader(b))
		rq.Header.Set("Content-Type", "application/json")
		rq.Header.Set("Authorization", bossHeader)
		rc := httptest.NewRecorder()
		r.ServeHTTP(rc, rq)
		if rc.Code != http.StatusCreated {
			t.Fatalf("create %s failed: %d %s", uname, rc.Code, rc.Body.String())
		}
		var uResp struct {
			User model.User `json:"user"`
		}
		_ = json.Unmarshal(rc.Body.Bytes(), &uResp)

		loginB, _ := json.Marshal(map[string]string{"username": uname, "password": "agent123456"})
		lrq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(loginB))
		lrq.Header.Set("Content-Type", "application/json")
		lrc := httptest.NewRecorder()
		r.ServeHTTP(lrc, lrq)
		var lResp struct {
			Token string `json:"token"`
		}
		_ = json.Unmarshal(lrc.Body.Bytes(), &lResp)
		return uResp.User.ID, "Bearer " + lResp.Token
	}

	salesAID, salesAHeader := createAgent("sales_a", "李娜")
	salesBID, salesBHeader := createAgent("sales_b", "王强")

	// 3. Create 1 Shared Main Channel & 1 Bound Private Channel owned by Sales A
	mainCh := model.WAChannel{
		Name:         "公司官网主号",
		ChannelType:  model.ChannelTypePersonalQR,
		ShareMode:    model.ShareModeMain,
		Status:       model.ChannelStatusOnline,
		CircuitState: model.CircuitClosed,
		DeviceNote:   "SIMULATED",
	}
	db.Create(&mainCh)

	privACh := model.WAChannel{
		Name:         "李娜的工作私号",
		ChannelType:  model.ChannelTypePersonalQR,
		ShareMode:    model.ShareModePrivate,
		OwnerUserID:  &salesAID,
		Status:       model.ChannelStatusOnline,
		CircuitState: model.CircuitClosed,
		DeviceNote:   "SIMULATED",
	}
	db.Create(&privACh)

	// 4. Test Round-Robin Lead Assignment + Automatic Inbound Chinese Translation
	pipe := inbox.NewPipeline(db, ws.NewHub())
	inMsg1, cust1, err := pipe.IngestMessage(inbox.IngestMsgInput{
		ChannelID: mainCh.ID,
		WAMsgID:   "IN-CUST-1",
		PNJID:     "5511999990001@s.whatsapp.net",
		PushName:  "Pedro Silva",
		Direction: "in",
		Source:    "customer",
		Content:   "Olá! Vi o catálogo, gostaria de cotar 500 peças.",
	})
	if err != nil {
		t.Fatal(err)
	}
	if cust1.OwnerUserID == nil || *cust1.OwnerUserID != salesAID {
		t.Fatalf("expected 1st lead assigned to Sales A (%d), got %v", salesAID, cust1.OwnerUserID)
	}
	if inMsg1.TranslatedText == "" {
		t.Fatal("expected inbound foreign message to receive Chinese translation")
	}

	_, cust2, err := pipe.IngestMessage(inbox.IngestMsgInput{
		ChannelID: mainCh.ID,
		WAMsgID:   "IN-CUST-2",
		PNJID:     "525588887777@s.whatsapp.net",
		PushName:  "Diego Lopez",
		Direction: "in",
		Source:    "customer",
		Content:   "Please send price and MOQ.",
	})
	if err != nil {
		t.Fatal(err)
	}
	if cust2.OwnerUserID == nil || *cust2.OwnerUserID != salesBID {
		t.Fatalf("expected 2nd lead round-robin assigned to Sales B (%d), got %v", salesBID, cust2.OwnerUserID)
	}

	// 5. Sales A follows up with Cust 1 using Sales A's Bound Private Channel
	sendA, _ := json.Marshal(map[string]any{
		"channel_id":     privACh.ID,
		"content":        "你好 Pedro，报价单已经整理好了，一共 500 件。",
		"auto_translate": true,
	})
	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/contacts/%d/messages", cust1.ID), bytes.NewReader(sendA))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", salesAHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("Sales A send via own private channel failed: %d %s", rec.Code, rec.Body.String())
	}

	// 6. Admin transfers Cust 1 from Sales A to Sales B!
	tfBody, _ := json.Marshal(map[string]uint{"target_user_id": salesBID})
	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/contacts/%d/transfer", cust1.ID), bytes.NewReader(tfBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", bossHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("transfer failed: %d %s", rec.Code, rec.Body.String())
	}

	// 7. Sales B fetches Cust 1 timeline:
	// - Must see Sales A's historical message (read-only history)
	// - Default channel must fall back to mainCh (NOT privACh!)
	req = httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/contacts/%d/timeline", cust1.ID), nil)
	req.Header.Set("Authorization", salesBHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("Sales B timeline view failed: %d %s", rec.Code, rec.Body.String())
	}
	var bTimeline struct {
		DefaultChannelID uint            `json:"default_channel_id"`
		Messages         []model.Message `json:"messages"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &bTimeline)
	if len(bTimeline.Messages) != 2 {
		t.Fatalf("expected Sales B to read-only view 2 historical messages, got %d", len(bTimeline.Messages))
	}
	if bTimeline.DefaultChannelID != mainCh.ID {
		t.Fatalf("expected default_channel_id to fall back to mainCh (%d), got %d", mainCh.ID, bTimeline.DefaultChannelID)
	}

	// 8. Sales B attempts to send via Sales A's private channel -> MUST be 403 Forbidden!
	illegalSend, _ := json.Marshal(map[string]any{
		"channel_id": privACh.ID,
		"content":    "Trying to use Sales A's private phone",
	})
	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/contacts/%d/messages", cust1.ID), bytes.NewReader(illegalSend))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", salesBHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when Sales B tries to send via Sales A private channel, got %d", rec.Code)
	}

	// 9. Sales B sends via Shared Main Channel with auto_translate -> MUST succeed & translate to Portuguese!
	legalSend, _ := json.Marshal(map[string]any{
		"channel_id":     mainCh.ID,
		"content":        "我是新接手的客户经理王强，随时为您跟进订单。",
		"auto_translate": true,
	})
	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/contacts/%d/messages", cust1.ID), bytes.NewReader(legalSend))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", salesBHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("Sales B send via main channel failed: %d %s", rec.Code, rec.Body.String())
	}
	var sentResp struct {
		Message model.Message `json:"message"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &sentResp)
	if !strings.Contains(sentResp.Message.TranslatedText, "中文原稿：") {
		t.Fatalf("expected Chinese original note saved, got: %+v", sentResp.Message)
	}
}
