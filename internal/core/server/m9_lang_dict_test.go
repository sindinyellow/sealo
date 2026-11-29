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
	"github.com/sindinyellow/sealo/internal/core/server"
	"github.com/sindinyellow/sealo/internal/model"
)

func TestM9_LanguageDictionaryRawSendAndCustomLang(t *testing.T) {
	tmpDir := t.TempDir()
	cfg := &config.Config{
		HTTPAddr:   ":0",
		DataDir:    tmpDir,
		DBDriver:   "sqlite",
		DBDSN:      filepath.Join(tmpDir, "m9_sealo.db"),
		WAStoreDSN: filepath.Join(tmpDir, "m9_wa.db"),
		JWTSecret:  "m9-test-secret-key-at-least-32-bytes!!",
	}

	db, err := model.OpenDB(cfg.DBDriver, cfg.DBDSN)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = model.CloseDB(db) })

	srv := server.New(cfg, db)
	t.Cleanup(func() { _ = srv.Close() })
	r := srv.Router()

	// 1. Bootstrap workspace
	initBody, _ := json.Marshal(map[string]string{
		"company_name": "蓝鲸智造外贸",
		"username":     "boss",
		"display_name": "王总",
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

	// 2. Verify GET /api/v1/dictionaries returns default languages list
	req = httptest.NewRequest(http.MethodGet, "/api/v1/dictionaries", nil)
	req.Header.Set("Authorization", authHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("get dictionaries failed: %d %s", rec.Code, rec.Body.String())
	}
	var dictResp struct {
		Languages []model.LangDictItem `json:"languages"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &dictResp)
	if len(dictResp.Languages) < 10 || dictResp.Languages[0].Code != "English" || !dictResp.Languages[0].IsDefault {
		t.Fatalf("unexpected default languages dictionary: %+v", dictResp.Languages)
	}

	// 3. Reject empty language dictionary update
	emptyBody, _ := json.Marshal(map[string]any{"languages": []any{}})
	req = httptest.NewRequest(http.MethodPut, "/api/v1/dictionaries/languages", bytes.NewReader(emptyBody))
	req.Header.Set("Authorization", authHeader)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty languages dictionary, got %d", rec.Code)
	}

	// 4. Update custom language dictionary (with case-insensitive dedup + custom default)
	updateLangsBody, _ := json.Marshal(map[string]any{
		"languages": []map[string]any{
			{"code": "Polish", "label": "波兰语", "is_default": true},
			{"code": "English", "label": "英语", "is_default": false},
			{"code": "polish", "label": "重复波兰语", "is_default": false},
			{"code": "__RAW__", "label": "应被过滤的原文占位", "is_default": false},
		},
	})
	req = httptest.NewRequest(http.MethodPut, "/api/v1/dictionaries/languages", bytes.NewReader(updateLangsBody))
	req.Header.Set("Authorization", authHeader)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("update language dictionary failed: %d %s", rec.Code, rec.Body.String())
	}
	var updResp struct {
		Languages []model.LangDictItem `json:"languages"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &updResp)
	if len(updResp.Languages) != 2 || updResp.Languages[0].Code != "Polish" || !updResp.Languages[0].IsDefault {
		t.Fatalf("unexpected cleaned languages: %+v", updResp.Languages)
	}

	// 5. Enable sandbox sim channel so we have a valid outbound channel, then create CN and unknown contacts
	simEnableBody, _ := json.Marshal(map[string]any{"enable_sandbox_sim": true})
	req = httptest.NewRequest(http.MethodPut, "/api/v1/settings", bytes.NewReader(simEnableBody))
	req.Header.Set("Authorization", authHeader)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("enable sandbox sim failed: %d %s", rec.Code, rec.Body.String())
	}

	simInBody, _ := json.Marshal(map[string]string{"action": "inbound_main_pn"})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/sim/scenario", bytes.NewReader(simInBody))
	req.Header.Set("Authorization", authHeader)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("sim scenario failed: %d %s", rec.Code, rec.Body.String())
	}

	var ch model.WAChannel
	if err := db.Where("device_note = ?", "SIMULATED").First(&ch).Error; err != nil {
		t.Fatalf("find sim channel: %v", err)
	}

	cnContact := model.Contact{
		DisplayName:  "张先生",
		PrimaryPhone: "+8613800138000",
		CountryCode:  "CN",
		QualStatus:   model.QualUnprocessed,
		Stage:        "following",
	}
	zzContact := model.Contact{
		DisplayName:  "Marek",
		PrimaryPhone: "+48123456789",
		CountryCode:  "PL",
		QualStatus:   model.QualUnprocessed,
		Stage:        "following",
	}
	if err := db.Create(&cnContact).Error; err != nil {
		t.Fatalf("create cn contact: %v", err)
	}
	if err := db.Create(&zzContact).Error; err != nil {
		t.Fatalf("create zz contact: %v", err)
	}

	// Verify CN contact defaults to __RAW__
	req = httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/contacts/%d/timeline", cnContact.ID), nil)
	req.Header.Set("Authorization", authHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("get cn timeline failed: %d %s", rec.Code, rec.Body.String())
	}
	var cnTimeline struct {
		InferredLang string `json:"inferred_lang"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &cnTimeline)
	if cnTimeline.InferredLang != model.OutboundLangRaw {
		t.Fatalf("expected CN contact inferred_lang=%s, got %q", model.OutboundLangRaw, cnTimeline.InferredLang)
	}

	// Verify PL contact falls back to team default language dictionary ("Polish")
	req = httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/contacts/%d/timeline", zzContact.ID), nil)
	req.Header.Set("Authorization", authHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("get pl timeline failed: %d %s", rec.Code, rec.Body.String())
	}
	var zzTimeline struct {
		InferredLang string `json:"inferred_lang"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &zzTimeline)
	if zzTimeline.InferredLang != "Polish" {
		t.Fatalf("expected PL contact inferred_lang=Polish from custom dict default, got %q", zzTimeline.InferredLang)
	}

	// 6. Patch PreferredLang on PL contact to custom "波兰语", verify persistence
	prefBody, _ := json.Marshal(map[string]any{"preferred_lang": "波兰语"})
	req = httptest.NewRequest(http.MethodPatch, fmt.Sprintf("/api/v1/contacts/%d", zzContact.ID), bytes.NewReader(prefBody))
	req.Header.Set("Authorization", authHeader)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("patch preferred_lang failed: %d %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/contacts/%d/timeline", zzContact.ID), nil)
	req.Header.Set("Authorization", authHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	_ = json.Unmarshal(rec.Body.Bytes(), &zzTimeline)
	if zzTimeline.InferredLang != "波兰语" {
		t.Fatalf("expected persisted preferred_lang 波兰语, got %q", zzTimeline.InferredLang)
	}

	// 7. Outbound send with __RAW__ must skip translation even when auto_translate=true
	rawSendBody, _ := json.Marshal(map[string]any{
		"channel_id":     ch.ID,
		"content":        "老板您好，这是您的中文报价单明细",
		"auto_translate": true,
		"target_lang":    model.OutboundLangRaw,
	})
	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/contacts/%d/messages", cnContact.ID), bytes.NewReader(rawSendBody))
	req.Header.Set("Authorization", authHeader)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK && rec.Code != http.StatusCreated {
		t.Fatalf("raw send failed: %d %s", rec.Code, rec.Body.String())
	}
	var rawMsg model.Message
	if err := db.Where("contact_id = ? AND direction = ?", cnContact.ID, "out").Order("id desc").First(&rawMsg).Error; err != nil {
		t.Fatalf("find raw outbound msg: %v", err)
	}
	if rawMsg.Content != "老板您好，这是您的中文报价单明细" || rawMsg.TranslatedText != "" {
		t.Fatalf("expected verbatim Chinese content with empty translated_text, got content=%q note=%q", rawMsg.Content, rawMsg.TranslatedText)
	}

	// 8. Outbound send with custom language "波兰语" translates and records Chinese original note
	customSendBody, _ := json.Marshal(map[string]any{
		"channel_id":     ch.ID,
		"content":        "您好，预计周五安排发货",
		"auto_translate": true,
		"target_lang":    "波兰语",
	})
	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/contacts/%d/messages", zzContact.ID), bytes.NewReader(customSendBody))
	req.Header.Set("Authorization", authHeader)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK && rec.Code != http.StatusCreated {
		t.Fatalf("custom lang send failed: %d %s", rec.Code, rec.Body.String())
	}
	var customMsg model.Message
	if err := db.Where("contact_id = ? AND direction = ?", zzContact.ID, "out").Order("id desc").First(&customMsg).Error; err != nil {
		t.Fatalf("find custom outbound msg: %v", err)
	}
	if !strings.Contains(customMsg.Content, "波兰语") || customMsg.TranslatedText != "中文原稿：您好，预计周五安排发货" {
		t.Fatalf("unexpected custom lang translated msg: content=%q note=%q", customMsg.Content, customMsg.TranslatedText)
	}
}
