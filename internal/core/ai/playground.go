package ai

import (
	"context"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/sindinyellow/sealo/internal/core/knowledge"
	"github.com/sindinyellow/sealo/internal/core/shield"
	"github.com/sindinyellow/sealo/internal/model"
)

// PlaygroundMessage represents a single turn in a simulated buyer conversation.
type PlaygroundMessage struct {
	Direction string `json:"direction"` // in | out
	Content   string `json:"content"`
}

// PlaygroundRequest configures an end-to-end simulation of the customer_auto_reply RAG pipeline.
type PlaygroundRequest struct {
	Query       string              `json:"query"`
	History     []PlaygroundMessage `json:"history"`
	TargetLang  string              `json:"target_lang"`
	CountryCode string              `json:"country_code"`
	CompanyName string              `json:"company_name"`
	Category    string              `json:"category"`
}

// PlaygroundResponse returns retrieved knowledge chunks, tool traces, generated reply, and Shield inspection status.
type PlaygroundResponse struct {
	Decision      AutoReplyDecision        `json:"decision"`
	RetrievedHits []knowledge.SearchResult `json:"retrieved_hits"`
	RetrievalMode string                   `json:"retrieval_mode"`
	ToolTraces    []ToolTrace              `json:"tool_traces"`
	ShieldBlocked bool                     `json:"shield_blocked"`
	ShieldReason  string                   `json:"shield_reason,omitempty"`
	ShieldToken   string                   `json:"shield_token,omitempty"`
	EffectiveLang string                   `json:"effective_lang"`
	DurationMs    int64                    `json:"duration_ms"`
}

// SimulateAutoReplyPlayground executes the full customer_auto_reply RAG + tool-calling pipeline
// on a synthetic conversation without sending any WhatsApp message or incrementing real hit counters.
func SimulateAutoReplyPlayground(ctx context.Context, db *gorm.DB, req PlaygroundRequest) (*PlaygroundResponse, error) {
	startedAt := time.Now()
	cleanQuery := strings.TrimSpace(req.Query)
	if cleanQuery == "" {
		return nil, errors.New("请输入模拟客户提问内容")
	}

	cfg := LoadConfig(db)
	country := strings.ToUpper(strings.TrimSpace(req.CountryCode))
	targetLang := strings.TrimSpace(req.TargetLang)
	if targetLang == "" {
		if country == "CN" || country == "HK" || country == "MO" || country == "TW" {
			targetLang = model.OutboundLangRaw
		} else if country != "" {
			targetLang = InferTargetLanguage(country)
		} else {
			targetLang = model.DefaultLangCode(db)
		}
	}

	effectiveLang := targetLang
	if targetLang == model.OutboundLangRaw {
		effectiveLang = "Simplified Chinese"
	}

	recent := make([]model.Message, 0, len(req.History))
	for _, h := range req.History {
		body := strings.TrimSpace(h.Content)
		if body == "" {
			continue
		}
		dir := "in"
		if strings.EqualFold(strings.TrimSpace(h.Direction), "out") {
			dir = "out"
		}
		recent = append(recent, model.Message{
			Direction: dir,
			MsgType:   "text",
			Content:   body,
		})
	}

	companyName := strings.TrimSpace(req.CompanyName)
	if companyName == "" && db != nil {
		var st model.SystemSetting
		if err := db.Where("key = ?", model.SettingCompanyName).Limit(1).Find(&st).Error; err == nil && strings.TrimSpace(st.ValueJSON) != "" {
			companyName = strings.TrimSpace(st.ValueJSON)
		}
	}
	if companyName == "" {
		companyName = "Sealo Workspace"
	}

	simContact := model.Contact{
		DisplayName:   "模拟测试买家",
		CountryCode:   country,
		PreferredLang: targetLang,
	}

	res, err := runCustomerAutoReplyCore(ctx, db, cfg, AutoReplyInput{
		SessionKey:         "playground:sim",
		Contact:            simContact,
		TargetLang:         targetLang,
		CompanyName:        companyName,
		RecentMessages:     recent,
		LatestInboundBatch: cleanQuery,
		CategoryFilter:     strings.TrimSpace(req.Category),
	}, false)
	if err != nil {
		return nil, err
	}

	dec := AutoReplyDecision{}
	if res.Decision != nil {
		dec = *res.Decision
	}

	hits := res.RetrievedHits
	if hits == nil {
		hits = []knowledge.SearchResult{}
	}
	traces := res.Traces
	if traces == nil {
		traces = []ToolTrace{}
	}
	mode := res.RetrievalMode
	if mode == "" {
		mode = "lexical"
	}

	var shieldBlocked bool
	var shieldReason, shieldToken string
	if dec.ShouldReply && db != nil {
		for _, bubble := range dec.EffectiveBubbles() {
			if inspection := shield.Inspect(db, bubble); inspection != nil && inspection.Blocked {
				shieldBlocked = true
				shieldReason = inspection.Reason
				shieldToken = inspection.MatchedToken
				break
			}
		}
	}

	return &PlaygroundResponse{
		Decision:      dec,
		RetrievedHits: hits,
		RetrievalMode: mode,
		ToolTraces:    traces,
		ShieldBlocked: shieldBlocked,
		ShieldReason:  shieldReason,
		ShieldToken:   shieldToken,
		EffectiveLang: effectiveLang,
		DurationMs:    time.Since(startedAt).Milliseconds(),
	}, nil
}
