package server_test

import (
	"bytes"
	"context"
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
	"github.com/sindinyellow/sealo/internal/core/ai"
	"github.com/sindinyellow/sealo/internal/core/server"
	"github.com/sindinyellow/sealo/internal/model"
)

func signMetaWebhookBody(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func TestM15EmojiNoTranslateStickerAndMessageReactions(t *testing.T) {
	tmpDir := t.TempDir()
	cfg := &config.Config{
		HTTPAddr:   ":0",
		DataDir:    tmpDir,
		DBDriver:   "sqlite",
		DBDSN:      filepath.Join(tmpDir, "m15_sealo.db"),
		WAStoreDSN: filepath.Join(tmpDir, "m15_wa.db"),
		JWTSecret:  "m15-test-secret-key-at-least-32-bytes!!",
	}

	db, err := model.OpenDB(cfg.DBDriver, cfg.DBDSN)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = model.CloseDB(db) })

	// 1. Verify pure emoji / non-letter text detection and translation bypass
	if ai.HasTranslatableText("") || ai.HasTranslatableText("👍") || ai.HasTranslatableText("👍🎉😂") || ai.HasTranslatableText("12345 !?") {
		t.Fatalf("expected HasTranslatableText=false for non-letter inputs")
	}
	if !ai.HasTranslatableText("Hello 👍") || !ai.HasTranslatableText("好的👌") {
		t.Fatalf("expected HasTranslatableText=true when letters exist")
	}
	if got := ai.TranslateInboundToChinese(context.Background(), db, "👍🎉"); got != "" {
		t.Fatalf("expected empty inbound translation for pure emoji, got %q", got)
	}
	if out, _, err := ai.TranslateOutbound(context.Background(), db, "😊🙏", "English"); err != nil || out != "😊🙏" {
		t.Fatalf("expected verbatim outbound pure emoji, got out=%q err=%v", out, err)
	}

	srv := server.New(cfg, db)
	t.Cleanup(func() { _ = srv.Close() })
	r := srv.Router()

	// 2. Bootstrap Admin + create 1 Agent (with default masking enabled)
	initBody, _ := json.Marshal(map[string]string{
		"company_name": "Sealo Emoji Lab",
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
	var agentCreateResp struct {
		User model.User `json:"user"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &agentCreateResp)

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

	// 3. Spin up Mock Meta Graph API server for WABA sticker download & outbound reaction verification
	var graphMu sync.Mutex
	var sentBodies []map[string]any
	const expectedPhoneID = "1555000999111"
	const expectedToken = "EAAG-M15-TEST-TOKEN"
	const expectedVerifyToken = "verify_m15_token"
	const appSecret = "m15_app_secret"

	var mockGraph *httptest.Server
	mockGraph = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, rq *http.Request) {
		if rq.Header.Get("Authorization") != "Bearer "+expectedToken {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if rq.Method == http.MethodGet && rq.URL.Path == "/"+expectedPhoneID {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"display_phone_number":"+1 650-555-0199","verified_name":"Sealo Official"}`))
			return
		}
		if rq.Method == http.MethodGet && rq.URL.Path == "/stk_media_1" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(fmt.Sprintf(`{"url":"%s/download/stk1.webp","mime_type":"image/webp"}`, mockGraph.URL)))
			return
		}
		if rq.Method == http.MethodGet && rq.URL.Path == "/download/stk1.webp" {
			w.Header().Set("Content-Type", "image/webp")
			_, _ = w.Write([]byte("RIFF\x1a\x00\x00\x00WEBPVP8 \x0e\x00\x00\x00\x30\x01\x00\x9d\x01\x2a\x01\x00\x01\x00"))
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
			_, _ = w.Write([]byte(fmt.Sprintf(`{"messaging_product":"whatsapp","messages":[{"id":"wamid.out.%d"}]}`, idx)))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer mockGraph.Close()

	createWabaBody, _ := json.Marshal(map[string]any{
		"name":                 "WABA Sticker & Reaction Lab",
		"channel_type":         model.ChannelTypeWABAAPI,
		"share_mode":           model.ShareModeMain,
		"waba_phone_number_id": expectedPhoneID,
		"waba_business_id":     "biz_m15_001",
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

	// 4. Send inbound text + inbound sticker via Meta WABA Webhook
	const customerDigits = "5511998887766"
	const textWAMsgID = "wamid.in.text.1001"
	const stickerWAMsgID = "wamid.in.sticker.1002"
	nowUnix := strconv.FormatInt(time.Now().Add(-5*time.Minute).Unix(), 10)
	stkUnix := strconv.FormatInt(time.Now().Add(-4*time.Minute).Unix(), 10)

	webhookTextAndSticker, _ := json.Marshal(map[string]any{
		"object": "whatsapp_business_account",
		"entry": []map[string]any{
			{
				"id": "biz_m15_001",
				"changes": []map[string]any{
					{
						"field": "messages",
						"value": map[string]any{
							"messaging_product": "whatsapp",
							"metadata": map[string]any{
								"display_phone_number": "+1 650-555-0199",
								"phone_number_id":      expectedPhoneID,
							},
							"messages": []map[string]any{
								{
									"from":      customerDigits,
									"id":        textWAMsgID,
									"timestamp": nowUnix,
									"type":      "text",
									"text":      map[string]any{"body": "Hello, checking quote!"},
								},
								{
									"from":      customerDigits,
									"id":        stickerWAMsgID,
									"timestamp": stkUnix,
									"type":      "sticker",
									"sticker":   map[string]any{"id": "stk_media_1", "mime_type": "image/webp", "animated": false},
								},
							},
						},
					},
				},
			},
		},
	})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/whatsapp", bytes.NewReader(webhookTextAndSticker))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Hub-Signature-256", signMetaWebhookBody(appSecret, webhookTextAndSticker))
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("waba webhook text+sticker failed: %d %s", rec.Code, rec.Body.String())
	}

	var contact model.Contact
	if err := db.Where("primary_phone = ?", "+"+customerDigits).First(&contact).Error; err != nil {
		t.Fatalf("find contact: %v", err)
	}
	// Ensure assigned to alice so agent can view & react
	_ = db.Model(&contact).Update("owner_user_id", agentCreateResp.User.ID).Error

	req = httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/contacts/%d/timeline", contact.ID), nil)
	req.Header.Set("Authorization", bossHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("get timeline failed: %d %s", rec.Code, rec.Body.String())
	}
	var tlResp struct {
		Messages []struct {
			ID        uint                    `json:"id"`
			WAMsgID   string                  `json:"wa_msg_id"`
			MsgType   string                  `json:"msg_type"`
			Content   string                  `json:"content"`
			MediaURL  string                  `json:"media_url"`
			Reactions []model.MessageReaction `json:"reactions"`
		} `json:"messages"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &tlResp)
	if len(tlResp.Messages) != 2 {
		t.Fatalf("expected 2 messages (text + sticker), got %d", len(tlResp.Messages))
	}
	var textMsgID, stickerMsgID uint
	for _, m := range tlResp.Messages {
		if m.WAMsgID == textWAMsgID {
			textMsgID = m.ID
		}
		if m.WAMsgID == stickerWAMsgID {
			stickerMsgID = m.ID
			if m.MsgType != "sticker" || m.Content != "[贴纸表情]" || m.MediaURL == "" {
				t.Fatalf("unexpected sticker message fields: %+v", m)
			}
		}
	}
	if textMsgID == 0 || stickerMsgID == 0 {
		t.Fatalf("missing text or sticker message IDs: %+v", tlResp.Messages)
	}

	// 5. Workbench outbound reactions: set 👍 -> replace ❤️ -> clear ""
	sendReact := func(emoji string) []model.MessageReaction {
		body, _ := json.Marshal(map[string]string{"emoji": emoji})
		rq := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/contacts/%d/messages/%d/react", contact.ID, textMsgID), bytes.NewReader(body))
		rq.Header.Set("Content-Type", "application/json")
		rq.Header.Set("Authorization", agentHeader)
		rc := httptest.NewRecorder()
		r.ServeHTTP(rc, rq)
		if rc.Code != http.StatusOK {
			t.Fatalf("react %q failed: %d %s", emoji, rc.Code, rc.Body.String())
		}
		var out struct {
			MessageID uint                    `json:"message_id"`
			Reactions []model.MessageReaction `json:"reactions"`
		}
		_ = json.Unmarshal(rc.Body.Bytes(), &out)
		return out.Reactions
	}

	r1 := sendReact("👍")
	if len(r1) != 1 || r1[0].ActorKey != "self" || r1[0].Emoji != "👍" {
		t.Fatalf("expected single self 👍 reaction, got %+v", r1)
	}
	r2 := sendReact("❤️")
	if len(r2) != 1 || r2[0].ActorKey != "self" || r2[0].Emoji != "❤️" {
		t.Fatalf("expected self reaction replaced with ❤️, got %+v", r2)
	}
	r3 := sendReact("")
	if len(r3) != 0 {
		t.Fatalf("expected empty reactions after clear, got %+v", r3)
	}

	graphMu.Lock()
	if len(sentBodies) != 3 {
		graphMu.Unlock()
		t.Fatalf("expected 3 Meta Graph reaction requests, got %d", len(sentBodies))
	}
	expectedGraphEmojis := []string{"👍", "❤️", ""}
	for i, wantEmoji := range expectedGraphEmojis {
		gotType, _ := sentBodies[i]["type"].(string)
		reactObj, _ := sentBodies[i]["reaction"].(map[string]any)
		if gotType != "reaction" || reactObj["message_id"] != textWAMsgID || reactObj["emoji"] != wantEmoji {
			graphMu.Unlock()
			t.Fatalf("unexpected Meta Graph payload #%d: %+v", i, sentBodies[i])
		}
	}
	graphMu.Unlock()

	// 6. Customer inbound reaction via WABA webhook ("🙏" then "") + verify no extra message row & Agent masking
	sendWebhookReaction := func(emoji string) {
		payload, _ := json.Marshal(map[string]any{
			"object": "whatsapp_business_account",
			"entry": []map[string]any{
				{
					"id": "biz_m15_001",
					"changes": []map[string]any{
						{
							"field": "messages",
							"value": map[string]any{
								"messaging_product": "whatsapp",
								"metadata": map[string]any{
									"phone_number_id": expectedPhoneID,
								},
								"messages": []map[string]any{
									{
										"from":      customerDigits,
										"id":        fmt.Sprintf("wamid.in.react.%s", emoji),
										"timestamp": strconv.FormatInt(time.Now().Unix(), 10),
										"type":      "reaction",
										"reaction": map[string]any{
											"message_id": textWAMsgID,
											"emoji":      emoji,
										},
									},
								},
							},
						},
					},
				},
			},
		})
		rq := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/whatsapp", bytes.NewReader(payload))
		rq.Header.Set("Content-Type", "application/json")
		rq.Header.Set("X-Hub-Signature-256", signMetaWebhookBody(appSecret, payload))
		rc := httptest.NewRecorder()
		r.ServeHTTP(rc, rq)
		if rc.Code != http.StatusOK {
			t.Fatalf("waba webhook reaction %q failed: %d %s", emoji, rc.Code, rc.Body.String())
		}
	}

	sendWebhookReaction("🙏")

	var msgCount int64
	db.Model(&model.Message{}).Where("contact_id = ?", contact.ID).Count(&msgCount)
	if msgCount != 2 {
		t.Fatalf("expected reaction webhook not to create extra message rows, got count=%d", msgCount)
	}

	// Admin timeline sees raw customer phone actor_name
	req = httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/contacts/%d/timeline", contact.ID), nil)
	req.Header.Set("Authorization", bossHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	_ = json.Unmarshal(rec.Body.Bytes(), &tlResp)
	if len(tlResp.Messages[0].Reactions) != 1 || tlResp.Messages[0].Reactions[0].Emoji != "🙏" || tlResp.Messages[0].Reactions[0].ActorName != "+"+customerDigits {
		t.Fatalf("expected admin to see customer 🙏 reaction with phone actor_name, got %+v", tlResp.Messages[0].Reactions)
	}

	// Agent timeline MUST mask raw customer phone inside reaction actor_name
	req = httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/contacts/%d/timeline", contact.ID), nil)
	req.Header.Set("Authorization", agentHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	var agentTL struct {
		Messages []struct {
			Reactions []model.MessageReaction `json:"reactions"`
		} `json:"messages"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &agentTL)
	if len(agentTL.Messages[0].Reactions) != 1 || agentTL.Messages[0].Reactions[0].Emoji != "🙏" {
		t.Fatalf("expected agent to see 🙏 reaction, got %+v", agentTL.Messages[0].Reactions)
	}
	if strings.Contains(agentTL.Messages[0].Reactions[0].ActorName, customerDigits) {
		t.Fatalf("agent reaction actor_name leaked raw customer phone: %q", agentTL.Messages[0].Reactions[0].ActorName)
	}

	// Customer removes reaction
	sendWebhookReaction("")
	req = httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/contacts/%d/timeline", contact.ID), nil)
	req.Header.Set("Authorization", bossHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	var clearedTL struct {
		Messages []struct {
			Reactions []model.MessageReaction `json:"reactions"`
		} `json:"messages"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &clearedTL)
	if len(clearedTL.Messages[0].Reactions) != 0 {
		t.Fatalf("expected customer reaction removed, got %+v", clearedTL.Messages[0].Reactions)
	}
}
