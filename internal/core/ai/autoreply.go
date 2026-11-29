package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/sindinyellow/sealo/internal/core/knowledge"
	"github.com/sindinyellow/sealo/internal/model"
)

// AutoReplyInput contains sanitized conversation context for the external customer-facing AI profile.
type AutoReplyInput struct {
	SessionKey         string
	Contact            model.Contact
	TargetLang         string
	CompanyName        string
	RecentMessages     []model.Message
	LatestInboundBatch string
	CategoryFilter     string
}

// AutoReplyDecision represents the structured output from the external customer_auto_reply profile.
type AutoReplyDecision struct {
	ShouldReply   bool     `json:"should_reply"`
	ReplyText     string   `json:"reply_text"`
	ReplySegments []string `json:"reply_segments,omitempty"`
	ZhTranslation string   `json:"zh_translation"`
	ZhSegments    []string `json:"zh_segments,omitempty"`
	NeedHuman     bool     `json:"need_human"`
	HandoffReason string   `json:"handoff_reason"`
	IsDemo        bool     `json:"is_demo"`
}

// EffectiveBubbles returns the ordered list of WhatsApp text bubbles to dispatch.
func (d *AutoReplyDecision) EffectiveBubbles() []string {
	if d == nil || !d.ShouldReply || d.NeedHuman {
		return nil
	}
	if len(d.ReplySegments) > 0 {
		out := make([]string, 0, len(d.ReplySegments))
		for _, seg := range d.ReplySegments {
			if t := strings.TrimSpace(seg); t != "" {
				out = append(out, t)
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	if t := strings.TrimSpace(d.ReplyText); t != "" {
		return []string{t}
	}
	return nil
}

// EffectiveZhNoteForBubble returns the Chinese original/translation note for bubble idx out of total.
func (d *AutoReplyDecision) EffectiveZhNoteForBubble(idx, total int) string {
	if d == nil {
		return ""
	}
	if idx >= 0 && idx < len(d.ZhSegments) {
		if t := strings.TrimSpace(d.ZhSegments[idx]); t != "" {
			return t
		}
	}
	if full := strings.TrimSpace(d.ZhTranslation); full != "" && (total <= 1 || idx == total-1) {
		return full
	}
	return ""
}

type autoReplyCoreResult struct {
	Decision       *AutoReplyDecision
	RetrievedHits  []knowledge.SearchResult
	RetrievalMode  string
	Traces         []ToolTrace
	SystemPrompt   string
	UserPrompt     string
	ModelName      string
	RawErrorOutput string
}

const defaultEmptyKnowledgeFallback = "暂无额外产品文档；请礼貌确认客户具体型号、数量与交付国家，不要凭空编造价格、交期或收款信息。"

var autoReplyRequiredJSONKeys = []string{
	`"should_reply"`,
	`"reply_text"`,
	`"zh_translation"`,
	`"need_human"`,
	`"handoff_reason"`,
}

// BuildAutoReplySystemPrompt renders the configurable customer auto-reply system prompt template
// in a single pass and appends a JSON output constraint fallback if any required JSON keys are missing.
func BuildAutoReplySystemPrompt(cfg Config, companyName, replyLangLabel string) string {
	return BuildAutoReplySystemPromptWithKnowledge(cfg, companyName, replyLangLabel, "")
}

// BuildAutoReplySystemPromptWithKnowledge renders the customer auto-reply system prompt template,
// injecting dynamic RAG knowledge context when knowledgeBlock is provided.
func BuildAutoReplySystemPromptWithKnowledge(cfg Config, companyName, replyLangLabel, knowledgeBlock string) string {
	company := strings.TrimSpace(companyName)
	if company == "" {
		company = "Our Company"
	}
	persona := strings.TrimSpace(cfg.CompanyPersona)
	if persona == "" {
		persona = DefaultConfig().CompanyPersona
	}
	knowledgeTxt := strings.TrimSpace(knowledgeBlock)
	if knowledgeTxt == "" {
		knowledgeTxt = strings.TrimSpace(cfg.KnowledgeBase)
	}
	if knowledgeTxt == "" {
		knowledgeTxt = defaultEmptyKnowledgeFallback
	}
	handoffRules := strings.TrimSpace(cfg.HandoffRules)
	if handoffRules == "" {
		handoffRules = DefaultConfig().HandoffRules
	}
	lang := strings.TrimSpace(replyLangLabel)
	if lang == "" {
		lang = "English"
	}
	tpl := strings.TrimSpace(cfg.AutoReplySystemPrompt)
	if tpl == "" {
		tpl = DefaultAutoReplySystemPrompt()
	}

	rendered := strings.NewReplacer(
		"{{company_name}}", company,
		"{{persona}}", persona,
		"{{knowledge_base}}", knowledgeTxt,
		"{{handoff_rules}}", handoffRules,
		"{{target_lang}}", lang,
	).Replace(tpl)

	if cfg.HumanLikeReply && !strings.Contains(rendered, `"reply_segments"`) {
		maxBubbles := cfg.MaxReplyBubbles
		if maxBubbles <= 0 {
			maxBubbles = 3
		}
		rendered += fmt.Sprintf(`

【真人即时聊天与拆气泡表达约束】
1. 像真人在 WhatsApp 手机端聊天：使用地道口语短句，总篇幅控制在 1~3 句；若客户提问宽泛，先答核心规则再顺势追问 1 个关键问题，严禁一次罗列整张目录/价格表，严禁使用 **、#、1) 2) 3) 或 - 列表排版符号。
2. 如回复包含“核心结论 + 补充或追问”，请拆为 2~%d 条独立短气泡放入 "reply_segments" 数组（并在 "zh_segments" 提供对应简体中文译文），简单 1 句话答复只放 1 条。`, maxBubbles)
	}

	missingJSONKey := false
	for _, k := range autoReplyRequiredJSONKeys {
		if !strings.Contains(rendered, k) {
			missingJSONKey = true
			break
		}
	}
	if missingJSONKey {
		rendered += fmt.Sprintf(`


【系统输出格式硬性约束（自动补齐）】
请使用 %s 编写回复内容（放入 "reply_text" 及 "reply_segments"），在 "zh_translation" / "zh_segments" 提供简体中文译文；必须且仅输出一个合法的 JSON 对象，严格包含以下字段：
{"should_reply": boolean, "reply_text": string, "reply_segments": string[], "zh_translation": string, "zh_segments": string[], "need_human": boolean, "handoff_reason": string}`, lang)
	}
	return rendered
}

// GenerateCustomerAutoReply executes the strictly sandboxed `customer_auto_reply` profile.
// It has ZERO access to internal CRM query or send tools to prevent prompt-injection data leaks.
func GenerateCustomerAutoReply(ctx context.Context, db *gorm.DB, in AutoReplyInput) (*AutoReplyDecision, error) {
	startedAt := time.Now()
	cfg := LoadConfig(db)
	if !cfg.Enabled || !cfg.AutoReplyEnabled {
		return &AutoReplyDecision{ShouldReply: false}, nil
	}

	sessionKey := strings.TrimSpace(in.SessionKey)
	if sessionKey == "" {
		sessionKey = fmt.Sprintf("autoreply:contact:%d", in.Contact.ID)
	}
	contactID := in.Contact.ID

	res, err := runCustomerAutoReplyCore(ctx, db, cfg, in, true)
	if err != nil {
		outSum := err.Error()
		if res != nil && strings.TrimSpace(res.RawErrorOutput) != "" {
			outSum = res.RawErrorOutput
		}
		var sysP, usrP, tracesJSON string
		modelName := cfg.Model
		if res != nil {
			sysP = res.SystemPrompt
			usrP = res.UserPrompt
			tracesJSON = marshalTraces(res.Traces)
			if res.ModelName != "" {
				modelName = res.ModelName
			}
		}
		RecordRunLog(db, model.AIRunLog{
			SessionKey:    sessionKey,
			Profile:       model.AIProfileCustomerAutoReply,
			EntryChannel:  model.AIEntryWhatsApp,
			ContactID:     &contactID,
			ModelName:     modelName,
			InputSummary:  truncateRunes(in.LatestInboundBatch, 800),
			SystemPrompt:  sysP,
			UserPrompt:    usrP,
			ToolCallsJSON: tracesJSON,
			OutputSummary: truncateRunes(outSum, 800),
			Status:        "error",
			DurationMs:    time.Since(startedAt).Milliseconds(),
		})
		return nil, err
	}

	dec := res.Decision
	status := "ok"
	outSum := dec.ReplyText
	if dec.IsDemo {
		status = "demo_fallback"
		if dec.NeedHuman {
			status = "handoff"
			outSum = dec.HandoffReason
		} else if dec.ReplyText == "" {
			outSum = dec.ZhTranslation
		}
	} else if dec.NeedHuman {
		status = "handoff"
		outSum = dec.HandoffReason
	} else if !dec.ShouldReply {
		status = "ok"
		outSum = "[no reply needed]"
	}

	RecordRunLog(db, model.AIRunLog{
		SessionKey:    sessionKey,
		Profile:       model.AIProfileCustomerAutoReply,
		EntryChannel:  model.AIEntryWhatsApp,
		ContactID:     &contactID,
		ModelName:     res.ModelName,
		InputSummary:  truncateRunes(in.LatestInboundBatch, 800),
		SystemPrompt:  res.SystemPrompt,
		UserPrompt:    res.UserPrompt,
		ToolCallsJSON: marshalTraces(res.Traces),
		OutputSummary: truncateRunes(outSum, 800),
		Status:        status,
		DurationMs:    time.Since(startedAt).Milliseconds(),
	})

	return dec, nil
}

func runCustomerAutoReplyCore(ctx context.Context, db *gorm.DB, cfg Config, in AutoReplyInput, recordHit bool) (*autoReplyCoreResult, error) {
	targetLang := strings.TrimSpace(in.TargetLang)
	if targetLang == "" {
		targetLang = ResolveContactOutboundLang(db, in.Contact)
	}
	isChineseTarget := targetLang == model.OutboundLangRaw || isChineseRegionContact(in.Contact)
	replyLangLabel := targetLang
	if isChineseTarget {
		replyLangLabel = "Simplified Chinese"
	}

	enabledKBCount := countEnabledKnowledgeItems(db)
	translatedHint := collectInboundTranslationHint(in.RecentMessages)

	if strings.TrimSpace(cfg.APIKey) == "" {
		dec, hits, mode, traces := builtinDemoCustomerAutoReply(ctx, db, cfg, in, targetLang, isChineseTarget, enabledKBCount > 0, translatedHint, recordHit)
		return &autoReplyCoreResult{
			Decision:      dec,
			RetrievedHits: hits,
			RetrievalMode: mode,
			Traces:        traces,
			ModelName:     "builtin-demo",
		}, nil
	}

	var convHist strings.Builder
	for _, m := range in.RecentMessages {
		body := strings.TrimSpace(m.Content)
		if body == "" {
			continue
		}
		speaker := "Customer"
		if m.Direction == "out" {
			speaker = "Our Team"
		}
		convHist.WriteString(fmt.Sprintf("[%s]: %s\n", speaker, truncateRunes(body, 400)))
	}

	customerName := strings.TrimSpace(in.Contact.DisplayName)
	if customerName == "" {
		customerName = "Customer"
	}
	userPrompt := fmt.Sprintf(
		"Customer Name: %s\nCustomer Country: %s\nTarget Reply Language: %s\n\nRecent Conversation History:\n%s\nLatest Inbound Message(s) to Respond To:\n%s",
		customerName,
		strings.TrimSpace(in.Contact.CountryCode),
		replyLangLabel,
		convHist.String(),
		strings.TrimSpace(in.LatestInboundBatch),
	)

	// Preserve 100% identical prompt & single-shot completion behavior when no structured KnowledgeItem rows exist.
	if enabledKBCount == 0 {
		systemPrompt := BuildAutoReplySystemPrompt(cfg, in.CompanyName, replyLangLabel)
		respMsg, err := callChatCompletionFull(ctx, cfg, []ChatMessage{
			{Role: "system", Content: systemPrompt},
			{Role: "user", Content: userPrompt},
		}, nil, 0.3)
		if err != nil {
			return &autoReplyCoreResult{
				SystemPrompt: systemPrompt,
				UserPrompt:   userPrompt,
				ModelName:    cfg.Model,
			}, err
		}
		dec, parseErr := parseAutoReplyDecision(respMsg.Content)
		if parseErr != nil {
			return &autoReplyCoreResult{
				SystemPrompt:   systemPrompt,
				UserPrompt:     userPrompt,
				ModelName:      cfg.Model,
				RawErrorOutput: respMsg.Content,
			}, parseErr
		}
		normalizeAutoReplyDecisionWithConfig(dec, cfg)
		return &autoReplyCoreResult{
			Decision:     dec,
			SystemPrompt: systemPrompt,
			UserPrompt:   userPrompt,
			ModelName:    cfg.Model,
		}, nil
	}

	// Structured Knowledge Base Hybrid RAG + Read-Only Tool Loop
	preStarted := time.Now()
	embedCfg := cfg.ToEmbedConfig()
	hits, mode, _ := knowledge.Search(ctx, db, embedCfg, knowledge.SearchRequest{
		Query:           in.LatestInboundBatch,
		TranslatedQuery: translatedHint,
		Category:        strings.TrimSpace(in.CategoryFilter),
		TopK:            cfg.KnowledgeTopK,
		MinScore:        cfg.KnowledgeMinScore,
		RecordHit:       recordHit,
	})
	preTrace := buildPreRetrieveTrace(in.LatestInboundBatch, mode, hits, time.Since(preStarted).Milliseconds())
	traces := []ToolTrace{preTrace}

	categories := listEnabledKnowledgeCategories(db)
	knowledgeBlock := buildStructuredKnowledgeBlock(cfg.KnowledgeBase, hits, categories)
	systemPrompt := BuildAutoReplySystemPromptWithKnowledge(cfg, in.CompanyName, replyLangLabel, knowledgeBlock)
	kbTools := buildCustomerKnowledgeTools(db, cfg, recordHit)

	rawReply, loopTraces, err := executeCompletionLoop(ctx, cfg, model.AIProfileCustomerAutoReply, []ChatMessage{
		{Role: "system", Content: systemPrompt},
		{Role: "user", Content: userPrompt},
	}, kbTools, 3, 0.3)
	traces = append(traces, loopTraces...)
	if err != nil {
		return &autoReplyCoreResult{
			RetrievedHits: hits,
			RetrievalMode: mode,
			Traces:        traces,
			SystemPrompt:  systemPrompt,
			UserPrompt:    userPrompt,
			ModelName:     cfg.Model,
		}, err
	}

	dec, parseErr := parseAutoReplyDecision(rawReply)
	if parseErr != nil {
		return &autoReplyCoreResult{
			RetrievedHits:  hits,
			RetrievalMode:  mode,
			Traces:         traces,
			SystemPrompt:   systemPrompt,
			UserPrompt:     userPrompt,
			ModelName:      cfg.Model,
			RawErrorOutput: rawReply,
		}, parseErr
	}
	normalizeAutoReplyDecisionWithConfig(dec, cfg)

	return &autoReplyCoreResult{
		Decision:      dec,
		RetrievedHits: hits,
		RetrievalMode: mode,
		Traces:        traces,
		SystemPrompt:  systemPrompt,
		UserPrompt:    userPrompt,
		ModelName:     cfg.Model,
	}, nil
}

func normalizeAutoReplyDecision(dec *AutoReplyDecision) {
	normalizeAutoReplyDecisionWithConfig(dec, DefaultConfig())
}

func normalizeAutoReplyDecisionWithConfig(dec *AutoReplyDecision, cfg Config) {
	if dec == nil {
		return
	}
	if dec.NeedHuman {
		dec.ShouldReply = false
		dec.ReplySegments = nil
		dec.ZhSegments = nil
		if strings.TrimSpace(dec.HandoffReason) == "" {
			dec.HandoffReason = "AI 识别到需要人工介入跟进的诉求"
		}
		return
	}
	hasSegment := false
	for _, seg := range dec.ReplySegments {
		if strings.TrimSpace(seg) != "" {
			hasSegment = true
			break
		}
	}
	if !dec.ShouldReply || (strings.TrimSpace(dec.ReplyText) == "" && !hasSegment) {
		dec.ShouldReply = false
		dec.ReplySegments = nil
		dec.ZhSegments = nil
		return
	}
	FinalizeHumanLikeDecision(dec, cfg)
}

func countEnabledKnowledgeItems(db *gorm.DB) int64 {
	if db == nil {
		return 0
	}
	var cnt int64
	if err := db.Model(&model.KnowledgeItem{}).Where("enabled = ?", true).Count(&cnt).Error; err != nil {
		return 0
	}
	return cnt
}

func listEnabledKnowledgeCategories(db *gorm.DB) []string {
	if db == nil {
		return nil
	}
	var cats []string
	_ = db.Model(&model.KnowledgeItem{}).
		Where("enabled = ?", true).
		Distinct("category").
		Order("category asc").
		Pluck("category", &cats).Error
	return cats
}

func collectInboundTranslationHint(recent []model.Message) string {
	var hints []string
	for i := len(recent) - 1; i >= 0; i-- {
		if recent[i].Direction != "in" {
			break
		}
		tr := strings.TrimSpace(recent[i].TranslatedText)
		if tr == "" || strings.HasPrefix(tr, "[演示译文") || strings.HasPrefix(tr, "中文原稿：") {
			continue
		}
		hints = append([]string{tr}, hints...)
	}
	return strings.Join(hints, "\n")
}

func buildStructuredKnowledgeBlock(legacyBase string, hits []knowledge.SearchResult, categories []string) string {
	var b strings.Builder
	if cleanLegacy := strings.TrimSpace(legacyBase); cleanLegacy != "" {
		b.WriteString("[全局基础补充说明]\n")
		b.WriteString(cleanLegacy)
		b.WriteString("\n\n")
	}

	b.WriteString("[知识库检索命中内容]\n")
	if len(hits) == 0 {
		b.WriteString("暂未在企业知识库中自动检索到高相关条目。若客户询问了具体产品、参数、起订量、交期或政策，请调用 `search_knowledge` 工具换用中英文核心词或型号补搜；若仍未找到可靠依据，请谨慎核实或转人工处理。\n")
	} else {
		for i, h := range hits {
			b.WriteString(fmt.Sprintf("%d. [条目ID:#%d | 分类:%s | 标题:%s | 匹配度:%.0f%%]\n", i+1, h.ItemID, h.Category, h.Title, h.FinalScore*100))
			if strings.TrimSpace(h.Keywords) != "" {
				b.WriteString(fmt.Sprintf("   关键词: %s\n", strings.TrimSpace(h.Keywords)))
			}
			body := strings.TrimSpace(h.FullContent)
			if len([]rune(body)) > 700 {
				body = strings.TrimSpace(h.MatchedChunk)
			}
			b.WriteString("   内容: " + truncateRunes(body, 750) + "\n")
		}
		b.WriteString("\n提示：若上述已命中知识足以解答，请直接基于其准确答复；若客户还问及上述未覆盖的其它问题，或需要查看长文完整细节，可调用 `search_knowledge` 或 `get_knowledge_item` 工具继续查询。\n")
	}

	if len(categories) > 0 {
		b.WriteString("\n[可用知识分类目录]: " + strings.Join(categories, "、"))
	}
	return strings.TrimSpace(b.String())
}

func buildPreRetrieveTrace(query, mode string, hits []knowledge.SearchResult, durationMs int64) ToolTrace {
	argsJSON, _ := json.Marshal(map[string]any{
		"query": truncateRunes(query, 160),
		"mode":  mode,
	})
	titles := make([]string, 0, len(hits))
	for _, h := range hits {
		titles = append(titles, fmt.Sprintf("#%d %s(%.0f%%)", h.ItemID, truncateRunes(h.Title, 32), h.FinalScore*100))
	}
	resJSON, _ := json.Marshal(map[string]any{
		"hit_count": len(hits),
		"mode":      mode,
		"hits":      titles,
	})
	return ToolTrace{
		Tool:          "pre_retrieve_knowledge",
		Args:          string(argsJSON),
		ResultSummary: string(resJSON),
		DurationMs:    durationMs,
	}
}

// buildCustomerKnowledgeTools creates strictly read-only knowledge lookup tools for external customer auto-reply.
// Internal CRM, customer, channel, and alert tools are NEVER exposed here.
func buildCustomerKnowledgeTools(db *gorm.DB, cfg Config, recordHit bool) []ToolSpec {
	embedCfg := cfg.ToEmbedConfig()
	return []ToolSpec{
		{
			Name:        "search_knowledge",
			Description: "按中英文关键词、产品型号或分类检索企业专属客服知识库，返回最相关的产品规格、MOQ、交期、售后政策与常见问题解答。",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query":    map[string]any{"type": "string", "description": "搜索关键词、产品型号或问题意图（支持中英文或多语种）"},
					"category": map[string]any{"type": "string", "description": "可选分类名称筛选"},
					"top_k":    map[string]any{"type": "integer", "description": "返回条数，默认 5，最大 10"},
				},
				"required": []string{"query"},
			},
			Handler: func(ctx context.Context, raw json.RawMessage) (string, error) {
				var args struct {
					Query    string `json:"query"`
					Category string `json:"category"`
					TopK     int    `json:"top_k"`
				}
				if err := json.Unmarshal(raw, &args); err != nil {
					return `{"error":"invalid arguments"}`, nil
				}
				topK := args.TopK
				if topK <= 0 {
					topK = cfg.KnowledgeTopK
				}
				if topK > 10 {
					topK = 10
				}
				results, mode, err := knowledge.Search(ctx, db, embedCfg, knowledge.SearchRequest{
					Query:     args.Query,
					Category:  args.Category,
					TopK:      topK,
					MinScore:  cfg.KnowledgeMinScore,
					RecordHit: recordHit,
				})
				if err != nil {
					return fmt.Sprintf(`{"error":%q}`, err.Error()), nil
				}
				type kbBrief struct {
					ItemID       uint    `json:"item_id"`
					ItemType     string  `json:"item_type"`
					Category     string  `json:"category"`
					Title        string  `json:"title"`
					Keywords     string  `json:"keywords,omitempty"`
					MatchedChunk string  `json:"matched_chunk"`
					FullContent  string  `json:"full_content"`
					Score        float64 `json:"score"`
				}
				out := make([]kbBrief, 0, len(results))
				for _, r := range results {
					out = append(out, kbBrief{
						ItemID:       r.ItemID,
						ItemType:     r.ItemType,
						Category:     r.Category,
						Title:        r.Title,
						Keywords:     r.Keywords,
						MatchedChunk: truncateRunes(r.MatchedChunk, 450),
						FullContent:  truncateRunes(r.FullContent, 900),
						Score:        r.FinalScore,
					})
				}
				b, _ := json.Marshal(map[string]any{
					"retrieval_mode": mode,
					"count":          len(out),
					"items":          out,
				})
				return string(b), nil
			},
		},
		{
			Name:        "get_knowledge_item",
			Description: "按知识条目 ID 读取完整的知识正文或产品参数说明。",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"item_id": map[string]any{"type": "integer", "description": "知识条目 ID"},
				},
				"required": []string{"item_id"},
			},
			Handler: func(_ context.Context, raw json.RawMessage) (string, error) {
				var args struct {
					ItemID uint `json:"item_id"`
				}
				if err := json.Unmarshal(raw, &args); err != nil || args.ItemID == 0 {
					return `{"error":"invalid item_id"}`, nil
				}
				var item model.KnowledgeItem
				if err := db.Where("id = ? AND enabled = ?", args.ItemID, true).First(&item).Error; err != nil {
					return `{"error":"knowledge item not found"}`, nil
				}
				b, _ := json.Marshal(map[string]any{
					"item_id":   item.ID,
					"item_type": item.ItemType,
					"category":  item.Category,
					"title":     item.Title,
					"keywords":  item.Keywords,
					"content":   truncateRunes(item.Content, 3000),
				})
				return string(b), nil
			},
		},
	}
}

func parseAutoReplyDecision(raw string) (*AutoReplyDecision, error) {
	cleaned := strings.TrimSpace(raw)
	if strings.HasPrefix(cleaned, "```") {
		cleaned = strings.TrimPrefix(cleaned, "```json")
		cleaned = strings.TrimPrefix(cleaned, "```JSON")
		cleaned = strings.TrimPrefix(cleaned, "```")
		if idx := strings.LastIndex(cleaned, "```"); idx >= 0 {
			cleaned = cleaned[:idx]
		}
		cleaned = strings.TrimSpace(cleaned)
	}
	if start := strings.Index(cleaned, "{"); start >= 0 {
		if end := strings.LastIndex(cleaned, "}"); end > start {
			cleaned = cleaned[start : end+1]
		}
	}
	var dec AutoReplyDecision
	if err := json.Unmarshal([]byte(cleaned), &dec); err != nil {
		return nil, fmt.Errorf("解析 AI 自动回复结果失败: %w", err)
	}
	dec.ReplyText = strings.TrimSpace(dec.ReplyText)
	dec.ZhTranslation = strings.TrimSpace(dec.ZhTranslation)
	dec.HandoffReason = strings.TrimSpace(dec.HandoffReason)
	for i := range dec.ReplySegments {
		dec.ReplySegments[i] = strings.TrimSpace(dec.ReplySegments[i])
	}
	for i := range dec.ZhSegments {
		dec.ZhSegments[i] = strings.TrimSpace(dec.ZhSegments[i])
	}
	return &dec, nil
}

func builtinDemoCustomerAutoReply(
	ctx context.Context,
	db *gorm.DB,
	cfg Config,
	in AutoReplyInput,
	targetLang string,
	isChinese bool,
	hasKB bool,
	translatedHint string,
	recordHit bool,
) (*AutoReplyDecision, []knowledge.SearchResult, string, []ToolTrace) {
	lower := strings.ToLower(in.LatestInboundBatch)
	handoffKeywords := []string{
		"bottom price", "lowest price", "best discount", "refund", "complaint", "broken", "claim",
		"human", "real person", "call me", "底价", "最低价", "索赔", "投诉", "转人工", "找经理",
	}
	for _, kw := range handoffKeywords {
		if strings.Contains(lower, kw) {
			return &AutoReplyDecision{
				ShouldReply:   false,
				NeedHuman:     true,
				HandoffReason: fmt.Sprintf("客户消息触发转人工关键词（%s），请业务员介入报价或处理", kw),
				IsDemo:        true,
			}, nil, "lexical", nil
		}
	}

	var hits []knowledge.SearchResult
	mode := "lexical"
	var traces []ToolTrace
	zhDraft := ""

	if hasKB && db != nil {
		started := time.Now()
		embedCfg := cfg.ToEmbedConfig()
		hits, mode, _ = knowledge.Search(ctx, db, embedCfg, knowledge.SearchRequest{
			Query:           in.LatestInboundBatch,
			TranslatedQuery: translatedHint,
			Category:        strings.TrimSpace(in.CategoryFilter),
			TopK:            cfg.KnowledgeTopK,
			MinScore:        cfg.KnowledgeMinScore,
			RecordHit:       recordHit,
		})
		traces = append(traces, buildPreRetrieveTrace(in.LatestInboundBatch, mode, hits, time.Since(started).Milliseconds()))
		if len(hits) > 0 {
			summary := summarizeKnowledgeSnippet(hits[0].FullContent, 2)
			if summary != "" {
				zhDraft = fmt.Sprintf("您好！%s\n您大概需要什么款式、数量多少呢？", summary)
			} else {
				zhDraft = fmt.Sprintf("您好！%s 我们可以安排，您看中哪款、大约需要多少件？", hits[0].Title)
			}
		}
	}

	if zhDraft == "" {
		zhDraft = "您好！已收到，这边都可以支持。\n请问您大概看中哪款、预计需要多少件呢？"
		switch {
		case strings.Contains(lower, "moq") || strings.Contains(lower, "minimum") || strings.Contains(lower, "起订"):
			zhDraft = "您好！常规款式起订门槛都很灵活。\n您看中哪一款、大概打算拿多少件呢？"
		case strings.Contains(lower, "price") || strings.Contains(lower, "quote") || strings.Contains(lower, "catálogo") || strings.Contains(lower, "报价"):
			zhDraft = "您好！我们的报价主要按款式和采购量阶梯核算。\n请问您看中哪款、预计大概多少件？"
		case strings.Contains(lower, "sample") || strings.Contains(lower, "寄样") || strings.Contains(lower, "样品"):
			zhDraft = "您好！我们支持先寄样确认品质。\n方便发下收件国家和看中的款式吗？"
		}
	}

	var dec *AutoReplyDecision
	if isChinese {
		dec = &AutoReplyDecision{
			ShouldReply:   true,
			ReplyText:     zhDraft,
			ZhTranslation: zhDraft,
			IsDemo:        true,
		}
	} else {
		translated, _, err := TranslateOutbound(ctx, db, zhDraft, targetLang)
		if err != nil || strings.TrimSpace(translated) == "" {
			translated = "Hi there! We can support your order.\nWhich style are you interested in and roughly how many pcs do you need?"
		}
		dec = &AutoReplyDecision{
			ShouldReply:   true,
			ReplyText:     translated,
			ZhTranslation: zhDraft,
			IsDemo:        true,
		}
	}
	normalizeAutoReplyDecisionWithConfig(dec, cfg)
	return dec, hits, mode, traces
}
