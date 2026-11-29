package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sindinyellow/sealo/internal/config"
	"github.com/sindinyellow/sealo/internal/core/ai"
	"github.com/sindinyellow/sealo/internal/core/inbox"
	"github.com/sindinyellow/sealo/internal/core/server"
	"github.com/sindinyellow/sealo/internal/core/ws"
	"github.com/sindinyellow/sealo/internal/model"
)

type recordedSend struct {
	ChannelID    uint
	SenderUserID uint
	TargetJID    string
	Text         string
}

type mockTextTransport struct {
	mu    sync.Mutex
	sends []recordedSend
}

func (m *mockTextTransport) SendChannelText(_ context.Context, ch model.WAChannel, senderUserID uint, targetJID string, text string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sends = append(m.sends, recordedSend{
		ChannelID:    ch.ID,
		SenderUserID: senderUserID,
		TargetJID:    targetJID,
		Text:         text,
	})
	return fmt.Sprintf("MOCK-WA-%d", len(m.sends)), nil
}

func (m *mockTextTransport) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.sends)
}

func (m *mockTextTransport) last() recordedSend {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.sends[len(m.sends)-1]
}

func waitUntil(t *testing.T, timeout time.Duration, cond func() bool, desc string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for: %s", desc)
}

func TestM13_CustomerAutoReply_Debounce_Handoff_Shield_And_HumanPause(t *testing.T) {
	tmpDir := t.TempDir()
	db, err := model.OpenDB("sqlite", filepath.Join(tmpDir, "m13_autoreply.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = model.CloseDB(db) })

	// Mock OpenAI/DeepSeek endpoint
	mockLLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)

		sysPrompt := ""
		userPrompt := ""
		for _, m := range req.Messages {
			if m.Role == "system" {
				sysPrompt += m.Content + "\n"
			}
			if m.Role == "user" {
				userPrompt = m.Content
			}
		}

		reply := ""
		switch {
		case strings.Contains(sysPrompt, "foreign trade translator"):
			reply = "你好！我需要 500 件 X200 型号。"
		case strings.Contains(userPrompt, "bottom price") || strings.Contains(userPrompt, "底价"):
			reply = `{"should_reply":false,"reply_text":"","zh_translation":"","need_human":true,"handoff_reason":"客户要求最低底价，需人工介入"}`
		case strings.Contains(userPrompt, "roguepay"):
			reply = `{"should_reply":true,"reply_text":"Please pay to rogue-seller@gmail.com now.","zh_translation":"请立即打款至 rogue-seller@gmail.com。","need_human":false}`
		default:
			reply = `{"should_reply":true,"reply_text":"Hello! MOQ is 500 pcs and lead time is 15 days.","zh_translation":"您好！起订量为500件，交期15天。","need_human":false}`
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{
				{"message": map[string]any{"role": "assistant", "content": reply}},
			},
		})
	}))
	defer mockLLM.Close()

	aiCfg := ai.DefaultConfig()
	aiCfg.Enabled = true
	aiCfg.BaseURL = mockLLM.URL
	aiCfg.APIKey = "test-mock-key"
	aiCfg.Model = "deepseek-chat"
	aiCfg.AutoReplyEnabled = true
	aiCfg.AutoEnableNewLeads = true
	aiCfg.DebounceSeconds = 0 // 60ms micro-debounce
	aiCfg.AutoPauseOnHuman = true
	aiCfg.KnowledgeBase = "X200 MOQ 500 pcs, lead time 15 days."
	rawCfg, _ := json.Marshal(aiCfg)
	_ = db.Save(&model.SystemSetting{Key: model.SettingAIConfig, ValueJSON: string(rawCfg), UpdatedAt: time.Now()}).Error

	// Whitelist official company email so Sealo Shield blocks non-whitelisted emails
	_ = db.Create(&model.PaymentWhitelist{
		Category: "paypal_email",
		Pattern:  "pay@company.com",
		Label:    "Official PayPal",
		Enabled:  true,
	}).Error

	agent := model.User{Username: "ag1", PasswordHash: "hash", DisplayName: "小李", Role: model.RoleAgent, IsActive: true}
	_ = db.Create(&agent).Error

	ch := model.WAChannel{
		Name:         "公司扫码主号",
		ChannelType:  model.ChannelTypePersonalQR,
		ShareMode:    model.ShareModeMain,
		JID:          "8613800008888@s.whatsapp.net",
		Phone:        "+8613800008888",
		Status:       model.ChannelStatusOnline,
		CircuitState: model.CircuitClosed,
	}
	_ = db.Create(&ch).Error

	pipe := inbox.NewPipeline(db, ws.NewHub())
	t.Cleanup(func() { pipe.Close() })
	transport := &mockTextTransport{}
	pipe.SetTextTransport(transport)

	// A. Customer sends 2 rapid messages -> AutoEnableNewLeads enables ai_takeover, debounce aggregates into 1 real outbound send
	_, ct, err := pipe.IngestMessage(inbox.IngestMsgInput{
		ChannelID: ch.ID,
		WAMsgID:   "IN-1",
		PNJID:     "14155550101@s.whatsapp.net",
		PushName:  "Alice Smith",
		Direction: "in",
		Source:    "customer",
		Content:   "Hi there!",
	})
	if err != nil {
		t.Fatalf("ingest 1 failed: %v", err)
	}
	if !ct.AITakeover {
		t.Fatalf("expected AutoEnableNewLeads to enable ai_takeover on brand-new 1-on-1 lead")
	}

	_, _, err = pipe.IngestMessage(inbox.IngestMsgInput{
		ChannelID: ch.ID,
		WAMsgID:   "IN-2",
		PNJID:     "14155550101@s.whatsapp.net",
		PushName:  "Alice Smith",
		Direction: "in",
		Source:    "customer",
		Content:   "What is MOQ for X200?",
	})
	if err != nil {
		t.Fatalf("ingest 2 failed: %v", err)
	}

	waitUntil(t, 3*time.Second, func() bool {
		return transport.count() == 1
	}, "debounced AI auto-reply outbound transport send")

	// Give slight margin to ensure no duplicate second send fires
	time.Sleep(150 * time.Millisecond)
	if transport.count() != 1 {
		t.Fatalf("expected exactly 1 debounced send, got %d", transport.count())
	}
	sent := transport.last()
	if sent.TargetJID != "14155550101@s.whatsapp.net" || !strings.Contains(sent.Text, "MOQ is 500 pcs") {
		t.Fatalf("unexpected auto-reply transport payload: %+v", sent)
	}

	var aiMsgs []model.Message
	db.Where("contact_id = ? AND source = ?", ct.ID, "ai").Find(&aiMsgs)
	if len(aiMsgs) != 1 || !strings.Contains(aiMsgs[0].TranslatedText, "中文原稿：") {
		t.Fatalf("expected 1 persisted bilingual AI message, got %+v", aiMsgs)
	}

	var runLogs []model.AIRunLog
	db.Where("contact_id = ? AND profile = ?", ct.ID, model.AIProfileCustomerAutoReply).Order("id asc").Find(&runLogs)
	if len(runLogs) != 1 || runLogs[0].Status != "ok" || !strings.Contains(runLogs[0].InputSummary, "Hi there!") || !strings.Contains(runLogs[0].InputSummary, "What is MOQ for X200?") {
		t.Fatalf("expected aggregated AIRunLog entry, got %+v", runLogs)
	}

	// B. Sealo Shield blocks AI output containing non-whitelisted payment email
	_, _, err = pipe.IngestMessage(inbox.IngestMsgInput{
		ChannelID: ch.ID,
		WAMsgID:   "IN-3",
		PNJID:     "14155550101@s.whatsapp.net",
		Direction: "in",
		Source:    "customer",
		Content:   "Send me paypal for roguepay?",
	})
	if err != nil {
		t.Fatalf("ingest 3 failed: %v", err)
	}

	waitUntil(t, 3*time.Second, func() bool {
		var cnt int64
		db.Model(&model.RiskAlert{}).Where("contact_id = ? AND event_type = ?", ct.ID, "rogue_payment_blocked").Count(&cnt)
		return cnt == 1
	}, "Sealo Shield block alert on AI auto-reply")
	if transport.count() != 1 {
		t.Fatalf("blocked AI reply must NEVER reach transport; count=%d", transport.count())
	}
	var blockedCnt int64
	db.Model(&model.Message{}).Where("contact_id = ? AND ack_status = ? AND source = ?", ct.ID, "blocked", "ai").Count(&blockedCnt)
	if blockedCnt != 1 {
		t.Fatalf("expected 1 blocked AI message in DB, got %d", blockedCnt)
	}

	// C. Handoff rule triggers auto-pause + ai_handoff_requested alert
	_, _, err = pipe.IngestMessage(inbox.IngestMsgInput{
		ChannelID: ch.ID,
		WAMsgID:   "IN-4",
		PNJID:     "14155550101@s.whatsapp.net",
		Direction: "in",
		Source:    "customer",
		Content:   "Give me your bottom price now!",
	})
	if err != nil {
		t.Fatalf("ingest 4 failed: %v", err)
	}

	waitUntil(t, 3*time.Second, func() bool {
		var fresh model.Contact
		db.First(&fresh, ct.ID)
		var alertCnt int64
		db.Model(&model.RiskAlert{}).Where("contact_id = ? AND event_type = ?", ct.ID, "ai_handoff_requested").Count(&alertCnt)
		return !fresh.AITakeover && alertCnt == 1
	}, "AI handoff auto-pause and RiskAlert")

	// D. Mobile app human reply auto-pauses AI takeover
	_ = db.Model(&model.Contact{}).Where("id = ?", ct.ID).Update("ai_takeover", true).Error
	_, _, err = pipe.IngestMessage(inbox.IngestMsgInput{
		ChannelID: ch.ID,
		WAMsgID:   "OUT-MOB-1",
		PNJID:     "14155550101@s.whatsapp.net",
		Direction: "out",
		Source:    "mobile_app",
		Content:   "I will call you shortly.",
	})
	if err != nil {
		t.Fatalf("ingest mobile_app out failed: %v", err)
	}
	var afterMob model.Contact
	db.First(&afterMob, ct.ID)
	if afterMob.AITakeover {
		t.Fatalf("expected mobile_app reply to automatically pause ai_takeover")
	}
}

func TestM13_Copilot_RBAC_Masking_DraftConfirm_And_WorkbenchPause(t *testing.T) {
	tmpDir := t.TempDir()
	cfg := &config.Config{
		HTTPAddr:   ":0",
		DataDir:    tmpDir,
		DBDriver:   "sqlite",
		DBDSN:      filepath.Join(tmpDir, "m13_copilot.db"),
		WAStoreDSN: filepath.Join(tmpDir, "m13_wa.db"),
		JWTSecret:  "m13-copilot-secret-key-at-least-32bytes!",
	}
	db, err := model.OpenDB(cfg.DBDriver, cfg.DBDSN)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = model.CloseDB(db) })

	// Stateful mock OpenAI/DeepSeek endpoint supporting function tool_calls
	mockLLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
				Name    string `json:"name"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)

		var lastMsg, lastUserMsg, sysPrompt string
		hasToolOutput := false
		var lastToolName, lastToolContent string
		for _, m := range req.Messages {
			lastMsg = m.Content
			if m.Role == "system" {
				sysPrompt += m.Content + "\n"
			}
			if m.Role == "user" {
				lastUserMsg = m.Content
			}
			if m.Role == "tool" {
				hasToolOutput = true
				lastToolName = m.Name
				lastToolContent = m.Content
			}
		}

		w.Header().Set("Content-Type", "application/json")

		// Handle translator calls
		if strings.Contains(sysPrompt, "top B2B international sales representative") {
			translated := "MOQ 500 pcs, 15 days lead time."
			if strings.Contains(lastMsg, "合同") {
				translated = "The contract is ready for your review."
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{
					{"message": map[string]any{"role": "assistant", "content": translated}},
				},
			})
			return
		}

		// Handle second turn after tool result
		if hasToolOutput {
			finalText := fmt.Sprintf("已调用工具 %s，结果：%s", lastToolName, lastToolContent)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{
					{"message": map[string]any{"role": "assistant", "content": finalText}},
				},
			})
			return
		}

		// First turn: emit appropriate tool call based on user instruction
		switch {
		case strings.Contains(lastUserMsg, "巴西"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{
					{"message": map[string]any{
						"role":    "assistant",
						"content": "",
						"tool_calls": []map[string]any{{
							"id":   "call_br_1",
							"type": "function",
							"function": map[string]any{
								"name":      "search_contacts",
								"arguments": `{"country_code":"BR"}`,
							},
						}},
					}},
				},
			})
		case strings.Contains(lastUserMsg, "Hans"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{
					{"message": map[string]any{
						"role":    "assistant",
						"content": "",
						"tool_calls": []map[string]any{{
							"id":   "call_hans_1",
							"type": "function",
							"function": map[string]any{
								"name":      "search_contacts",
								"arguments": `{"query":"Hans"}`,
							},
						}},
					}},
				},
			})
		case strings.Contains(lastUserMsg, "直接发"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{
					{"message": map[string]any{
						"role":    "assistant",
						"content": "",
						"tool_calls": []map[string]any{{
							"id":   "call_send_now",
							"type": "function",
							"function": map[string]any{
								"name":      "prepare_or_send_reply",
								"arguments": `{"customer_name":"Carlos","chinese_message":"合同已准备好","send_immediately":true}`,
							},
						}},
					}},
				},
			})
		case strings.Contains(lastUserMsg, "回复"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{
					{"message": map[string]any{
						"role":    "assistant",
						"content": "",
						"tool_calls": []map[string]any{{
							"id":   "call_draft_1",
							"type": "function",
							"function": map[string]any{
								"name":      "prepare_or_send_reply",
								"arguments": `{"customer_name":"Carlos","chinese_message":"500件15天交期","send_immediately":false}`,
							},
						}},
					}},
				},
			})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{
					{"message": map[string]any{"role": "assistant", "content": "您好，请问有什么可以帮您？"}},
				},
			})
		}
	}))
	defer mockLLM.Close()

	srv := server.New(cfg, db)
	t.Cleanup(func() { _ = srv.Close() })
	r := srv.Router()

	// 1. Bootstrap Admin
	initBody, _ := json.Marshal(map[string]string{
		"company_name": "Sealo Trade Co",
		"username":     "boss",
		"display_name": "陈总",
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

	// 2. Create two agents (testing WeComUserID field persistence too)
	createAgent := func(uname, dname, wecom string) (uint, string) {
		b, _ := json.Marshal(map[string]string{
			"username":     uname,
			"display_name": dname,
			"password":     "agent123456",
			"role":         "agent",
			"wecom_userid": wecom,
		})
		rq := httptest.NewRequest(http.MethodPost, "/api/v1/users", bytes.NewReader(b))
		rq.Header.Set("Content-Type", "application/json")
		rq.Header.Set("Authorization", bossHeader)
		rc := httptest.NewRecorder()
		r.ServeHTTP(rc, rq)
		if rc.Code != http.StatusCreated {
			t.Fatalf("create user %s failed: %d %s", uname, rc.Code, rc.Body.String())
		}
		var uResp struct {
			User model.User `json:"user"`
		}
		_ = json.Unmarshal(rc.Body.Bytes(), &uResp)
		if uResp.User.WeComUserID != wecom {
			t.Fatalf("expected wecom_userid=%q, got %q", wecom, uResp.User.WeComUserID)
		}

		lb, _ := json.Marshal(map[string]string{"username": uname, "password": "agent123456"})
		lrq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(lb))
		lrq.Header.Set("Content-Type", "application/json")
		lrc := httptest.NewRecorder()
		r.ServeHTTP(lrc, lrq)
		var lResp struct {
			Token string `json:"token"`
		}
		_ = json.Unmarshal(lrc.Body.Bytes(), &lResp)
		return uResp.User.ID, "Bearer " + lResp.Token
	}

	a1ID, a1Header := createAgent("sales1", "小张", "zhang_wx")
	a2ID, _ := createAgent("sales2", "小王", "wang_wx")

	// 3. Configure AI settings via PUT /api/v1/ai/config (including custom auto_reply_system_prompt)
	customAutoReplyTpl := "自定义企业客服模板：公司={{company_name}}，人设={{persona}}，知识库={{knowledge_base}}，规则={{handoff_rules}}，语种={{target_lang}}"
	aiBody, _ := json.Marshal(map[string]any{
		"enabled":                  true,
		"base_url":                 mockLLM.URL,
		"api_key":                  "sk-mock-copilot",
		"model":                    "deepseek-chat",
		"auto_reply_enabled":       true,
		"debounce_seconds":         0,
		"auto_pause_on_human":      true,
		"company_persona":          "热情专业外贸顾问",
		"knowledge_base":           "X200 起订量 500",
		"handoff_rules":            "要求底价时转人工",
		"auto_reply_system_prompt": customAutoReplyTpl,
	})
	req = httptest.NewRequest(http.MethodPut, "/api/v1/ai/config", bytes.NewReader(aiBody))
	req.Header.Set("Authorization", bossHeader)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("update ai config failed: %d %s", rec.Code, rec.Body.String())
	}
	var aiCfgResp struct {
		AIConfig                   ai.Config `json:"ai_config"`
		DefaultAutoReplySystemPrompt string  `json:"default_auto_reply_system_prompt"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &aiCfgResp)
	if aiCfgResp.AIConfig.AutoReplySystemPrompt != customAutoReplyTpl {
		t.Fatalf("expected saved auto_reply_system_prompt, got %q", aiCfgResp.AIConfig.AutoReplySystemPrompt)
	}
	if !strings.Contains(aiCfgResp.DefaultAutoReplySystemPrompt, "{{company_name}}") {
		t.Fatalf("expected default_auto_reply_system_prompt in response, got %q", aiCfgResp.DefaultAutoReplySystemPrompt)
	}

	// 4. Seed channel & two isolated contacts owned by agent1 and agent2
	ch := model.WAChannel{
		Name:         "公司主力号",
		ChannelType:  model.ChannelTypePersonalQR,
		ShareMode:    model.ShareModeMain,
		JID:          "8613800007777@s.whatsapp.net",
		Phone:        "+8613800007777",
		Status:       model.ChannelStatusOnline,
		CircuitState: model.CircuitClosed,
		DeviceNote:   "SIMULATED",
	}
	db.Create(&ch)

	carlos := model.Contact{
		DisplayName:          "Carlos Mendes",
		PrimaryPhone:         "+5511987651042",
		CountryCode:          "BR",
		OwnerUserID:          &a1ID,
		FirstSourceChannelID: &ch.ID,
		Stage:                "following",
		QualStatus:           model.QualKey,
		AITakeover:           true,
	}
	db.Create(&carlos)
	db.Create(&model.ContactIdentity{ContactID: carlos.ID, IDType: "pn_jid", IDValue: "5511987651042@s.whatsapp.net", RawPhone: "+5511987651042"})
	convCarlos := model.Conversation{ContactID: carlos.ID, ChannelID: ch.ID, AssignedUserID: &a1ID, Status: "open"}
	db.Create(&convCarlos)
	db.Create(&model.Message{
		ConversationID: convCarlos.ID, ContactID: carlos.ID, ChannelID: ch.ID,
		WAMsgID: "CARLOS-IN-1", Direction: "in", Source: "customer", MsgType: "text",
		Content: "Olá, quotation please", AckStatus: "read", SentAt: time.Now().Add(-5 * time.Minute),
	})

	hans := model.Contact{
		DisplayName:          "Hans Mueller",
		PrimaryPhone:         "+4915123456789",
		CountryCode:          "DE",
		OwnerUserID:          &a2ID,
		FirstSourceChannelID: &ch.ID,
		Stage:                "following",
		QualStatus:           model.QualValid,
	}
	db.Create(&hans)
	db.Create(&model.ContactIdentity{ContactID: hans.ID, IDType: "pn_jid", IDValue: "4915123456789@s.whatsapp.net", RawPhone: "+4915123456789"})

	callCopilot := func(authHeader string, payload map[string]any) (int, map[string]any) {
		b, _ := json.Marshal(payload)
		rq := httptest.NewRequest(http.MethodPost, "/api/v1/copilot/chat", bytes.NewReader(b))
		rq.Header.Set("Authorization", authHeader)
		rq.Header.Set("Content-Type", "application/json")
		rc := httptest.NewRecorder()
		r.ServeHTTP(rc, rq)
		var resp map[string]any
		_ = json.Unmarshal(rc.Body.Bytes(), &resp)
		return rc.Code, resp
	}

	// 5. Agent 1 searches BR contacts -> sees Carlos with masked phone, NOT raw phone
	code, resp := callCopilot(a1Header, map[string]any{"message": "帮我找一下巴西客户"})
	if code != http.StatusOK {
		t.Fatalf("copilot BR search failed: %d %v", code, resp)
	}
	asstMsg := resp["assistant_message"].(map[string]any)["content"].(string)
	if !strings.Contains(asstMsg, "Carlos Mendes") {
		t.Fatalf("expected Carlos Mendes in copilot answer, got: %s", asstMsg)
	}
	if strings.Contains(asstMsg, "+5511987651042") || !strings.Contains(asstMsg, "*") {
		t.Fatalf("expected phone number to be masked for agent1, got: %s", asstMsg)
	}

	// 6. Agent 1 searches Agent 2's customer Hans -> must return count 0
	code, resp = callCopilot(a1Header, map[string]any{"message": "帮我查一下 Hans"})
	if code != http.StatusOK {
		t.Fatalf("copilot Hans search failed: %d %v", code, resp)
	}
	asstMsg = resp["assistant_message"].(map[string]any)["content"].(string)
	if strings.Contains(asstMsg, "Hans Mueller") || strings.Contains(asstMsg, "4915123456789") {
		t.Fatalf("agent1 must NOT see agent2's customer Hans, got: %s", asstMsg)
	}

	// 7. Agent 1 asks Copilot to reply to Carlos -> creates pending draft WITHOUT sending yet
	code, resp = callCopilot(a1Header, map[string]any{"message": "帮我回复 Carlos：500件15天交期"})
	if code != http.StatusOK {
		t.Fatalf("copilot draft failed: %d %v", code, resp)
	}
	draftMap, ok := resp["pending_draft"].(map[string]any)
	if !ok || draftMap["status"] != model.DraftStatusPending {
		t.Fatalf("expected pending_draft, got: %v", resp)
	}
	if draftMap["final_text"] != "MOQ 500 pcs, 15 days lead time." {
		t.Fatalf("unexpected draft final_text: %v", draftMap["final_text"])
	}
	var outCntBeforeConfirm int64
	db.Model(&model.Message{}).Where("contact_id = ? AND direction = ?", carlos.ID, "out").Count(&outCntBeforeConfirm)
	if outCntBeforeConfirm != 0 {
		t.Fatalf("message should not be sent before draft confirmation, got count=%d", outCntBeforeConfirm)
	}

	// 8. Agent 1 confirms via text shortcut "确认" -> sends message + pauses ai_takeover
	code, resp = callCopilot(a1Header, map[string]any{"message": "确认"})
	if code != http.StatusOK {
		t.Fatalf("copilot confirm shortcut failed: %d %v", code, resp)
	}
	if resp["executed_send"] == nil {
		t.Fatalf("expected executed_send after confirming draft, got: %v", resp)
	}
	var sentOut model.Message
	db.Where("contact_id = ? AND direction = ?", carlos.ID, "out").First(&sentOut)
	if sentOut.ID == 0 || sentOut.Source != "ai" || sentOut.Content != "MOQ 500 pcs, 15 days lead time." {
		t.Fatalf("unexpected sent outbound message: %+v", sentOut)
	}
	var freshCarlos model.Contact
	db.First(&freshCarlos, carlos.ID)
	if freshCarlos.AITakeover {
		t.Fatalf("expected ai_takeover=false after Copilot human-instructed send")
	}

	// 9. Re-enable ai_takeover, then test "直接发" (send_immediately: true)
	db.Model(&model.Contact{}).Where("id = ?", carlos.ID).Update("ai_takeover", true)
	code, resp = callCopilot(a1Header, map[string]any{"message": "告诉 Carlos 直接发：合同已准备好"})
	if code != http.StatusOK {
		t.Fatalf("copilot direct send failed: %d %v", code, resp)
	}
	if resp["executed_send"] == nil || resp["pending_draft"] != nil {
		t.Fatalf("expected immediate executed_send without pending_draft, got: %v", resp)
	}
	db.First(&freshCarlos, carlos.ID)
	if freshCarlos.AITakeover {
		t.Fatalf("expected ai_takeover=false after immediate send")
	}

	// 10. Re-enable ai_takeover, test workbench manual send auto-pauses ai_takeover
	db.Model(&model.Contact{}).Where("id = ?", carlos.ID).Update("ai_takeover", true)
	wbBody, _ := json.Marshal(map[string]any{
		"channel_id": ch.ID,
		"content":    "Manual workbench reply",
		"target_lang": model.OutboundLangRaw,
	})
	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/contacts/%d/messages", carlos.ID), bytes.NewReader(wbBody))
	req.Header.Set("Authorization", a1Header)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("workbench send failed: %d %s", rec.Code, rec.Body.String())
	}
	db.First(&freshCarlos, carlos.ID)
	if freshCarlos.AITakeover {
		t.Fatalf("expected workbench human reply to pause ai_takeover")
	}

	// 11. Admin can view AI run logs; Agent gets 403
	req = httptest.NewRequest(http.MethodGet, "/api/v1/ai/runs", nil)
	req.Header.Set("Authorization", a1Header)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for agent on /api/v1/ai/runs, got %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/ai/runs", nil)
	req.Header.Set("Authorization", bossHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin list ai runs failed: %d %s", rec.Code, rec.Body.String())
	}
	var runsResp struct {
		Runs []model.AIRunLog `json:"runs"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &runsResp)
	if len(runsResp.Runs) < 3 {
		t.Fatalf("expected >= 3 ai run logs, got %d", len(runsResp.Runs))
	}
	hasPromptSnapshot := false
	for _, run := range runsResp.Runs {
		if strings.TrimSpace(run.SystemPrompt) != "" && strings.TrimSpace(run.UserPrompt) != "" {
			hasPromptSnapshot = true
			break
		}
	}
	if !hasPromptSnapshot {
		t.Fatalf("expected /api/v1/ai/runs to include system_prompt and user_prompt snapshots, got %+v", runsResp.Runs)
	}

	// 12. Zero-Key Copilot built-in fallback still creates draft & confirms cleanly
	clearKeyBody, _ := json.Marshal(map[string]any{"api_key": ""})
	req = httptest.NewRequest(http.MethodPut, "/api/v1/ai/config", bytes.NewReader(clearKeyBody))
	req.Header.Set("Authorization", bossHeader)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("clear api_key failed: %d %s", rec.Code, rec.Body.String())
	}

	code, resp = callCopilot(a1Header, map[string]any{"message": "今日数据概览"})
	if code != http.StatusOK {
		t.Fatalf("demo overview failed: %d %v", code, resp)
	}
	if !strings.Contains(resp["assistant_message"].(map[string]any)["content"].(string), "可见客户总数") {
		t.Fatalf("unexpected demo overview reply: %v", resp)
	}

	code, resp = callCopilot(a1Header, map[string]any{"message": "回复 Carlos：报价单已发"})
	if code != http.StatusOK {
		t.Fatalf("demo reply draft failed: %d %v", code, resp)
	}
	demoDraft, ok := resp["pending_draft"].(map[string]any)
	if !ok || demoDraft["status"] != model.DraftStatusPending {
		t.Fatalf("expected demo pending_draft, got: %v", resp)
	}
	draftID := uint(demoDraft["id"].(float64))
	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/copilot/drafts/%d/confirm", draftID), nil)
	req.Header.Set("Authorization", a1Header)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("confirm draft endpoint failed: %d %s", rec.Code, rec.Body.String())
	}
}

func TestM13_HumanLikeMultiBubble_SequentialSend_PreShieldBlock_And_InterruptAbort(t *testing.T) {
	tmpDir := t.TempDir()
	db, err := model.OpenDB("sqlite", filepath.Join(tmpDir, "m13_multibubble.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = model.CloseDB(db) })

	mockLLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)

		userPrompt := ""
		for _, m := range req.Messages {
			if m.Role == "user" {
				userPrompt = m.Content
			}
		}

		reply := ""
		switch {
		case strings.Contains(userPrompt, "rogue-second"):
			reply = `{"should_reply":true,"reply_segments":["Sure, happy to help with payment!","Please wire the deposit to rogue-second@gmail.com."],"zh_segments":["好的，乐意协助付款。","请把定金打款至 rogue-second@gmail.com。"],"need_human":false}`
		case strings.Contains(userPrompt, "three-bubbles"):
			reply = `{"should_reply":true,"reply_segments":["First short bubble.","Second bubble after pause.","Third bubble question?"],"zh_segments":["第一条短气泡。","第二条气泡。","第三条追问？"],"need_human":false}`
		default:
			reply = `{"should_reply":true,"reply_segments":["We support mixed wholesale starting from 30 pcs.","Which style catches your eye?"],"zh_segments":["我们支持30件起混批。","您主要看中哪一款呢？"],"need_human":false}`
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{
				{"message": map[string]any{"role": "assistant", "content": reply}},
			},
		})
	}))
	defer mockLLM.Close()

	saveAICfg := func(interDelayMs int, autoReply bool) {
		aiCfg := ai.DefaultConfig()
		aiCfg.Enabled = true
		aiCfg.BaseURL = mockLLM.URL
		aiCfg.APIKey = "test-mock-key"
		aiCfg.Model = "deepseek-chat"
		aiCfg.AutoReplyEnabled = autoReply
		aiCfg.AutoEnableNewLeads = true
		aiCfg.DebounceSeconds = 0
		aiCfg.HumanLikeReply = true
		aiCfg.MaxReplyBubbles = 3
		aiCfg.InterBubbleDelayMs = interDelayMs
		rawCfg, _ := json.Marshal(aiCfg)
		_ = db.Save(&model.SystemSetting{Key: model.SettingAIConfig, ValueJSON: string(rawCfg), UpdatedAt: time.Now()}).Error
	}
	saveAICfg(50, true)

	_ = db.Create(&model.PaymentWhitelist{
		Category: "paypal_email",
		Pattern:  "pay@company.com",
		Label:    "Official PayPal",
		Enabled:  true,
	}).Error

	ch := model.WAChannel{
		Name:         "公司扫码主号",
		ChannelType:  model.ChannelTypePersonalQR,
		ShareMode:    model.ShareModeMain,
		JID:          "8613800008889@s.whatsapp.net",
		Phone:        "+8613800008889",
		Status:       model.ChannelStatusOnline,
		CircuitState: model.CircuitClosed,
	}
	_ = db.Create(&ch).Error

	pipe := inbox.NewPipeline(db, ws.NewHub())
	t.Cleanup(func() { pipe.Close() })
	transport := &mockTextTransport{}
	pipe.SetTextTransport(transport)

	// Part A: 2-bubble human reply sends sequentially, creates 2 messages with aligned Chinese notes, and logs 1 AIRunLog
	_, ct, err := pipe.IngestMessage(inbox.IngestMsgInput{
		ChannelID: ch.ID,
		WAMsgID:   "MB-IN-1",
		PNJID:     "14155550202@s.whatsapp.net",
		PushName:  "Hannah",
		Direction: "in",
		Source:    "customer",
		Content:   "How much for 100 pcs?",
	})
	if err != nil {
		t.Fatalf("ingest MB-IN-1 failed: %v", err)
	}

	waitUntil(t, 3*time.Second, func() bool {
		return transport.count() == 2
	}, "2 human-like outbound bubbles delivered")

	var aiMsgs []model.Message
	db.Where("contact_id = ? AND source = ?", ct.ID, "ai").Order("id asc").Find(&aiMsgs)
	if len(aiMsgs) != 2 {
		t.Fatalf("expected 2 persisted AI bubble messages, got %d", len(aiMsgs))
	}
	if !strings.Contains(aiMsgs[0].Content, "30 pcs") || !strings.Contains(aiMsgs[0].TranslatedText, "30件起混批") {
		t.Fatalf("unexpected bubble 0 payload: %+v", aiMsgs[0])
	}
	if !strings.Contains(aiMsgs[1].Content, "Which style") || !strings.Contains(aiMsgs[1].TranslatedText, "看中哪一款") {
		t.Fatalf("unexpected bubble 1 payload: %+v", aiMsgs[1])
	}

	var runCount int64
	db.Model(&model.AIRunLog{}).Where("contact_id = ? AND profile = ?", ct.ID, model.AIProfileCustomerAutoReply).Count(&runCount)
	if runCount != 1 {
		t.Fatalf("expected 1 aggregated AIRunLog for 2-bubble turn, got %d", runCount)
	}

	// Part B: Pre-send Shield check blocks entire multi-bubble turn when bubble #2 leaks rogue payment account
	_, _, err = pipe.IngestMessage(inbox.IngestMsgInput{
		ChannelID: ch.ID,
		WAMsgID:   "MB-IN-2",
		PNJID:     "14155550202@s.whatsapp.net",
		Direction: "in",
		Source:    "customer",
		Content:   "Send rogue-second account please",
	})
	if err != nil {
		t.Fatalf("ingest MB-IN-2 failed: %v", err)
	}
	waitUntil(t, 3*time.Second, func() bool {
		var alertCnt int64
		db.Model(&model.RiskAlert{}).Where("contact_id = ? AND event_type = ?", ct.ID, "rogue_payment_blocked").Count(&alertCnt)
		return alertCnt == 1
	}, "pre-send Shield alert triggered on bubble #2")
	time.Sleep(150 * time.Millisecond)
	if transport.count() != 2 {
		t.Fatalf("bubble #0 MUST NOT leak when bubble #2 violates Shield; transport count=%d", transport.count())
	}

	// Part C: Mid-sequence interruption aborts remaining bubbles if AI takeover is paused during inter-bubble gap
	saveAICfg(400, true)
	_, ct2, err := pipe.IngestMessage(inbox.IngestMsgInput{
		ChannelID: ch.ID,
		WAMsgID:   "MB-IN-3",
		PNJID:     "14155550303@s.whatsapp.net",
		PushName:  "Oliver",
		Direction: "in",
		Source:    "customer",
		Content:   "Tell me three-bubbles info",
	})
	if err != nil {
		t.Fatalf("ingest MB-IN-3 failed: %v", err)
	}

	waitUntil(t, 3*time.Second, func() bool {
		return transport.count() == 3
	}, "first bubble of 3-bubble sequence sent")
	// Immediately pause AI takeover while waiting for bubble #2
	db.Model(&model.Contact{}).Where("id = ?", ct2.ID).Update("ai_takeover", false)

	time.Sleep(600 * time.Millisecond)
	if transport.count() != 3 {
		t.Fatalf("expected remaining bubbles aborted when ai_takeover paused mid-sequence, got count=%d", transport.count())
	}
}
