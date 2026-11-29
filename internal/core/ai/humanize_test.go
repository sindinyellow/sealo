package ai

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sindinyellow/sealo/internal/model"
)

func TestSanitizeChatBubbleText_PreservesNumbersAndStripsMarkdown(t *testing.T) {
	raw := `# HD-420 报价说明
**核心单价**
1) TEE-280: 50件起 $7.5/件，规格 ` + "`280gsm`" + `
2. HD-420: 50件起 $14.8/件，重磅 420gsm
- 常规颜色黑色、花灰现货`

	got := SanitizeChatBubbleText(raw)
	if strings.Contains(got, "**") || strings.Contains(got, "#") || strings.Contains(got, "`") {
		t.Fatalf("expected markdown syntax stripped, got:\n%s", got)
	}
	if strings.Contains(got, "1) ") || strings.Contains(got, "2. ") || strings.Contains(got, "- 常规") {
		t.Fatalf("expected list prefixes stripped, got:\n%s", got)
	}
	for _, want := range []string{"$7.5/件", "$14.8/件", "420gsm", "HD-420", "TEE-280"} {
		if !strings.Contains(got, want) {
			t.Fatalf("expected %q preserved, got:\n%s", want, got)
		}
	}
}

func TestSplitIntoHumanBubbles_ShortVsMultiBubble(t *testing.T) {
	// 1. Short single sentence must remain 1 bubble (preserving TestM13 / concise replies)
	shortEn := "Hello! MOQ is 500 pcs and lead time is 15 days."
	b1 := SplitIntoHumanBubbles(shortEn, 3)
	if len(b1) != 1 || b1[0] != shortEn {
		t.Fatalf("expected short English sentence to stay 1 bubble, got %#v", b1)
	}

	shortZh := "您好，我们全店 30 件起支持混批，您主要看中哪一款呢？"
	b2 := SplitIntoHumanBubbles(shortZh, 3)
	if len(b2) != 1 || b2[0] != shortZh {
		t.Fatalf("expected short Chinese sentence to stay 1 bubble, got %#v", b2)
	}

	// 2. Price decimals must not break a sentence, and multi-paragraph / question splits cleanly
	multi := "Sure, our wholesale tier starts from 30 pcs mixed at $14.8 per hoodie and $7.5 per tee.\nWhich style are you planning to order?"
	b3 := SplitIntoHumanBubbles(multi, 3)
	if len(b3) != 2 {
		t.Fatalf("expected 2 bubbles for multi-part reply, got %d: %#v", len(b3), b3)
	}
	if !strings.Contains(b3[0], "$14.8") || !strings.Contains(b3[0], "$7.5") {
		t.Fatalf("expected decimal prices kept intact in bubble 0, got: %q", b3[0])
	}
	if b3[1] != "Which style are you planning to order?" {
		t.Fatalf("expected trailing question in bubble 1, got: %q", b3[1])
	}

	// 3. Cap at maxBubbles when LLM returns 4 paragraphs
	fourParas := "Hi there, thanks for reaching out!\nAll wholesale items start from 30 pcs mixed across colors.\nWe usually ship within 10 to 12 working days after deposit.\nWhich style would you like to quote first?"
	b4 := SplitIntoHumanBubbles(fourParas, 2)
	if len(b4) != 2 {
		t.Fatalf("expected cap at maxBubbles=2, got %d: %#v", len(b4), b4)
	}
	if !strings.Contains(b4[1], "Which style would you like to quote first?") {
		t.Fatalf("expected trailing question kept in final bubble, got: %#v", b4)
	}
}

func TestFinalizeHumanLikeDecision_AlignsSegmentsAndCapsMax(t *testing.T) {
	cfg := DefaultConfig()
	cfg.HumanLikeReply = true
	cfg.MaxReplyBubbles = 2

	dec := &AutoReplyDecision{
		ShouldReply:   true,
		ReplySegments: []string{"**全店 30 件起混批**。", "支持混款混码。", "您大概看中哪一款？"},
		ZhSegments:    []string{"全店 30 件起混批。", "支持混款混码。", "您大概看中哪一款？"},
	}
	FinalizeHumanLikeDecision(dec, cfg)
	if len(dec.ReplySegments) != 2 {
		t.Fatalf("expected segments capped at 2, got %d: %#v", len(dec.ReplySegments), dec.ReplySegments)
	}
	if strings.Contains(dec.ReplyText, "**") {
		t.Fatalf("expected markdown stripped from ReplyText, got %q", dec.ReplyText)
	}

	// Fallback when ZhSegments omitted but ZhTranslation has matching Chinese sentences
	dec2 := &AutoReplyDecision{
		ShouldReply:   true,
		ReplySegments: []string{"Sure, we start at 30 pcs mixed.", "Which style do you prefer?"},
		ZhTranslation: "可以的，我们 30 件起就可以混批。您看中哪一款呢？",
	}
	FinalizeHumanLikeDecision(dec2, cfg)
	if len(dec2.ZhSegments) != 2 || dec2.ZhSegments[0] == "" || dec2.ZhSegments[1] == "" {
		t.Fatalf("expected zh_segments auto-aligned, got %#v", dec2.ZhSegments)
	}

	// Disabled HumanLikeReply collapses into 1 single bubble
	cfgOff := DefaultConfig()
	cfgOff.HumanLikeReply = false
	decOff := &AutoReplyDecision{
		ShouldReply:   true,
		ReplySegments: []string{"Line 1.", "Line 2."},
		ZhSegments:    []string{"第一行。", "第二行。"},
	}
	FinalizeHumanLikeDecision(decOff, cfgOff)
	if len(decOff.ReplySegments) != 1 || !strings.Contains(decOff.ReplyText, "Line 1.") || !strings.Contains(decOff.ReplyText, "Line 2.") {
		t.Fatalf("expected single bubble when HumanLikeReply=false, got segs=%#v text=%q", decOff.ReplySegments, decOff.ReplyText)
	}
}

func TestLoadConfig_UpgradesLegacyDefaultPromptButPreservesCustom(t *testing.T) {
	db, err := model.OpenDB("sqlite", filepath.Join(t.TempDir(), "upgrade_cfg.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = model.CloseDB(db) })

	// Save legacy defaults without new human_like_reply fields
	legacyPayload, _ := json.Marshal(map[string]any{
		"enabled":                  true,
		"auto_reply_enabled":       true,
		"company_persona":          legacyDefaultCompanyPersonaV1,
		"auto_reply_system_prompt": legacyDefaultAutoReplySystemPromptV1,
	})
	if err := db.Save(&model.SystemSetting{Key: model.SettingAIConfig, ValueJSON: string(legacyPayload), UpdatedAt: time.Now()}).Error; err != nil {
		t.Fatalf("save legacy config: %v", err)
	}

	loaded := LoadConfig(db)
	if !loaded.HumanLikeReply || loaded.MaxReplyBubbles != 3 || loaded.InterBubbleDelayMs != 1200 {
		t.Fatalf("expected human-like defaults applied on legacy config, got %+v", loaded)
	}
	if loaded.AutoReplySystemPrompt == legacyDefaultAutoReplySystemPromptV1 || !strings.Contains(loaded.AutoReplySystemPrompt, "reply_segments") {
		t.Fatalf("expected legacy default prompt upgraded automatically")
	}
	if loaded.CompanyPersona == legacyDefaultCompanyPersonaV1 {
		t.Fatalf("expected legacy default persona upgraded automatically")
	}

	// Custom prompt must be preserved verbatim
	customPrompt := "你是定制外贸助手 {{company_name}}，请用 {{target_lang}} 解答 {{knowledge_base}}。"
	customPayload, _ := json.Marshal(map[string]any{
		"enabled":                  true,
		"auto_reply_enabled":       true,
		"human_like_reply":         false,
		"max_reply_bubbles":        2,
		"auto_reply_system_prompt": customPrompt,
	})
	_ = db.Save(&model.SystemSetting{Key: model.SettingAIConfig, ValueJSON: string(customPayload), UpdatedAt: time.Now()}).Error

	loadedCustom := LoadConfig(db)
	if loadedCustom.AutoReplySystemPrompt != customPrompt {
		t.Fatalf("expected custom prompt preserved verbatim, got: %q", loadedCustom.AutoReplySystemPrompt)
	}
	if loadedCustom.HumanLikeReply || loadedCustom.MaxReplyBubbles != 2 {
		t.Fatalf("expected explicit human-like flags preserved, got %+v", loadedCustom)
	}
}
