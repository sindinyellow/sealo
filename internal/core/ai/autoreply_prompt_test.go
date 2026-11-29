package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sindinyellow/sealo/internal/model"
)

func TestBuildAutoReplySystemPrompt_SinglePassAndJSONFallback(t *testing.T) {
	cfg := DefaultConfig()
	cfg.CompanyPersona = "专注工业设备出口顾问"
	// KnowledgeBase deliberately contains literal placeholder tokens to verify single-pass replacement
	cfg.KnowledgeBase = "Model A100 price USD 100. literal {{target_lang}} {{company_name}} note."
	cfg.HandoffRules = "要求账期时转人工"

	rendered := BuildAutoReplySystemPrompt(cfg, "Sealo Tech", "Portuguese")
	if !strings.Contains(rendered, "Sealo Tech") {
		t.Fatalf("expected company_name to be rendered, got: %s", rendered)
	}
	if !strings.Contains(rendered, "专注工业设备出口顾问") {
		t.Fatalf("expected persona to be rendered, got: %s", rendered)
	}
	if !strings.Contains(rendered, "Model A100 price USD 100. literal {{target_lang}} {{company_name}} note.") {
		t.Fatalf("expected knowledge_base placeholders not to be re-expanded, got: %s", rendered)
	}
	if !strings.Contains(rendered, "要求账期时转人工") {
		t.Fatalf("expected handoff_rules to be rendered, got: %s", rendered)
	}
	if !strings.Contains(rendered, "Portuguese") {
		t.Fatalf("expected target_lang to be rendered, got: %s", rendered)
	}
	if strings.Contains(rendered, "【系统输出格式硬性约束（自动补齐）】") {
		t.Fatalf("default template already contains JSON keys, fallback should not trigger")
	}

	// Custom template missing JSON schema keys triggers fallback appendix
	cfg.AutoReplySystemPrompt = "你是 {{company_name}} 客服，请用 {{target_lang}} 解答 {{knowledge_base}}。"
	customRendered := BuildAutoReplySystemPrompt(cfg, "Sealo Tech", "Spanish")
	if !strings.Contains(customRendered, "你是 Sealo Tech 客服，请用 Spanish 解答") {
		t.Fatalf("unexpected custom template rendering: %s", customRendered)
	}
	for _, k := range autoReplyRequiredJSONKeys {
		if !strings.Contains(customRendered, k) {
			t.Fatalf("expected JSON fallback key %s in rendered prompt, got: %s", k, customRendered)
		}
	}
}

func TestGenerateCustomerAutoReply_UsesCustomPromptAndRecordsPromptSnapshot(t *testing.T) {
	db, err := model.OpenDB("sqlite", filepath.Join(t.TempDir(), "autoreply_prompt.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = model.CloseDB(db) })

	var capturedSysPrompt, capturedUserPrompt string
	mockLLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []ChatMessage `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		for _, m := range req.Messages {
			switch m.Role {
			case "system":
				capturedSysPrompt = m.Content
			case "user":
				capturedUserPrompt = m.Content
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{
				{
					"message": map[string]any{
						"role":    "assistant",
						"content": `{"should_reply":true,"reply_text":"Olá! Temos estoque imediato.","zh_translation":"您好！我们有现货。","need_human":false,"handoff_reason":""}`,
					},
				},
			},
		})
	}))
	defer mockLLM.Close()

	cfg := DefaultConfig()
	cfg.Enabled = true
	cfg.AutoReplyEnabled = true
	cfg.BaseURL = mockLLM.URL
	cfg.APIKey = "sk-test"
	cfg.Model = "deepseek-chat"
	cfg.KnowledgeBase = "主力型号 X300 现货供应"
	cfg.AutoReplySystemPrompt = "自定义提示词：你是 {{company_name}} 顾问，回复语言 {{target_lang}}，产品资料：{{knowledge_base}}"
	raw, _ := json.Marshal(cfg)
	if err := db.Save(&model.SystemSetting{Key: model.SettingAIConfig, ValueJSON: string(raw), UpdatedAt: time.Now()}).Error; err != nil {
		t.Fatalf("save ai_config: %v", err)
	}

	dec, err := GenerateCustomerAutoReply(context.Background(), db, AutoReplyInput{
		SessionKey:         "autoreply:contact:1",
		Contact:            model.Contact{ID: 1, DisplayName: "Lucas", CountryCode: "BR"},
		TargetLang:         "Portuguese",
		CompanyName:        "Sealo Global",
		LatestInboundBatch: "Do you have X300 in stock?",
	})
	if err != nil {
		t.Fatalf("GenerateCustomerAutoReply failed: %v", err)
	}
	if !dec.ShouldReply || dec.ReplyText != "Olá! Temos estoque imediato." {
		t.Fatalf("unexpected auto-reply decision: %+v", dec)
	}
	if !strings.Contains(capturedSysPrompt, "自定义提示词：你是 Sealo Global 顾问，回复语言 Portuguese，产品资料：主力型号 X300 现货供应") {
		t.Fatalf("expected custom prompt to be sent to LLM, got: %s", capturedSysPrompt)
	}
	if !strings.Contains(capturedSysPrompt, `"should_reply"`) {
		t.Fatalf("expected JSON fallback constraint appended to custom prompt, got: %s", capturedSysPrompt)
	}
	if !strings.Contains(capturedUserPrompt, "Do you have X300 in stock?") {
		t.Fatalf("expected inbound message in user prompt, got: %s", capturedUserPrompt)
	}

	var logRow model.AIRunLog
	if err := db.Order("id desc").First(&logRow).Error; err != nil {
		t.Fatalf("query ai_run_logs: %v", err)
	}
	if logRow.SystemPrompt != capturedSysPrompt {
		t.Fatalf("expected SystemPrompt snapshot to match sent prompt")
	}
	if logRow.UserPrompt != capturedUserPrompt {
		t.Fatalf("expected UserPrompt snapshot to match sent prompt")
	}
}
