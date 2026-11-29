package server_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sindinyellow/sealo/internal/config"
	"github.com/sindinyellow/sealo/internal/core/ai"
	"github.com/sindinyellow/sealo/internal/core/knowledge"
	"github.com/sindinyellow/sealo/internal/core/server"
	"github.com/sindinyellow/sealo/internal/model"
)

func TestM14_KnowledgeBase_HybridMultilingualRAG_Tools_Playground_And_Copilot(t *testing.T) {
	tmpDir := t.TempDir()
	cfg := &config.Config{
		HTTPAddr:   ":0",
		DataDir:    tmpDir,
		DBDriver:   "sqlite",
		DBDSN:      filepath.Join(tmpDir, "m14_kb.db"),
		WAStoreDSN: filepath.Join(tmpDir, "m14_wa.db"),
		JWTSecret:  "m14-knowledge-secret-key-32-bytes!",
	}
	db, err := model.OpenDB(cfg.DBDriver, cfg.DBDSN)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = model.CloseDB(db) })

	var mu sync.Mutex
	var capturedSysPrompts []string

	// Mock OpenAI/DeepSeek + Multilingual Embedding Endpoint
	mockAI := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")

		if strings.HasSuffix(r.URL.Path, "/embeddings") {
			var req struct {
				Model string   `json:"model"`
				Input []string `json:"input"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)

			data := make([]map[string]any, 0, len(req.Input))
			for idx, text := range req.Input {
				lower := strings.ToLower(text)
				var vec []float32
				switch {
				case strings.Contains(lower, "起订") || strings.Contains(lower, "交期") ||
					strings.Contains(lower, "pedido mínimo") || strings.Contains(lower, "prazo"):
					vec = []float32{0.96, 0.15, 0.05, 0.0}
				case strings.Contains(lower, "保修") || strings.Contains(lower, "质保") ||
					strings.Contains(lower, "garantia") || strings.Contains(lower, "warranty"):
					vec = []float32{0.05, 0.96, 0.15, 0.0}
				case strings.Contains(lower, "认证") || strings.Contains(lower, "iso") ||
					strings.Contains(lower, "certificado"):
					vec = []float32{0.05, 0.10, 0.96, 0.10}
				default:
					vec = []float32{0.10, 0.10, 0.10, 0.95}
				}
				data = append(data, map[string]any{
					"index":     idx,
					"embedding": vec,
				})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
			return
		}

		var chatReq struct {
			Messages []struct {
				Role       string `json:"role"`
				Content    string `json:"content"`
				Name       string `json:"name"`
				ToolCallID string `json:"tool_call_id"`
			} `json:"messages"`
			Tools []any `json:"tools"`
		}
		_ = json.NewDecoder(r.Body).Decode(&chatReq)

		var sysPrompt, lastUserMsg, lastToolName, lastToolContent string
		hasToolOutput := false
		for _, m := range chatReq.Messages {
			switch m.Role {
			case "system":
				sysPrompt += m.Content + "\n"
			case "user":
				lastUserMsg = m.Content
			case "tool":
				hasToolOutput = true
				lastToolName = m.Name
				lastToolContent = m.Content
			}
		}

		mu.Lock()
		capturedSysPrompts = append(capturedSysPrompts, sysPrompt)
		mu.Unlock()

		// Internal Copilot turn
		if strings.Contains(sysPrompt, "internal_copilot") {
			if hasToolOutput {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"choices": []map[string]any{
						{"message": map[string]any{
							"role":    "assistant",
							"content": fmt.Sprintf("根据企业知识库工具 %s 检索结果：%s", lastToolName, lastToolContent),
						}},
					},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{
					{"message": map[string]any{
						"role":    "assistant",
						"content": "",
						"tool_calls": []map[string]any{{
							"id":   "call_copilot_kb_1",
							"type": "function",
							"function": map[string]any{
								"name":      "search_knowledge",
								"arguments": `{"query":"X200","limit":3}`,
							},
						}},
					}},
				},
			})
			return
		}

		// Customer Auto-Reply with Tool Calling verification
		if strings.Contains(lastUserMsg, "certificado") && !hasToolOutput {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{
					{"message": map[string]any{
						"role":    "assistant",
						"content": "",
						"tool_calls": []map[string]any{{
							"id":   "call_ar_kb_1",
							"type": "function",
							"function": map[string]any{
								"name":      "search_knowledge",
								"arguments": `{"query":"认证","top_k":3}`,
							},
						}},
					}},
				},
			})
			return
		}

		if strings.Contains(lastUserMsg, "rogue-kb") {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{
					{"message": map[string]any{
						"role":    "assistant",
						"content": `{"should_reply":true,"reply_text":"Please pay directly to rogue-kb@gmail.com.","zh_translation":"请打款到 rogue-kb@gmail.com。","need_human":false,"handoff_reason":""}`,
					}},
				},
			})
			return
		}

		if hasToolOutput && strings.Contains(lastToolContent, "ISO9001") {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{
					{"message": map[string]any{
						"role":    "assistant",
						"content": `{"should_reply":true,"reply_text":"Olá! Temos certificação CE, RoHS e ISO9001.","zh_translation":"您好！我们具备 CE、RoHS 与 ISO9001 认证。","need_human":false,"handoff_reason":""}`,
					}},
				},
			})
			return
		}

		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{
				{"message": map[string]any{
					"role":    "assistant",
					"content": `{"should_reply":true,"reply_text":"Olá! Nosso pedido mínimo padrão é de 500 unidades com prazo de 15 dias úteis.","zh_translation":"您好！我们的标准起订量为 500 台，常规交期 15 个工作日。","need_human":false,"handoff_reason":""}`,
				}},
			},
		})
	}))
	defer mockAI.Close()

	srv := server.New(cfg, db)
	t.Cleanup(func() { _ = srv.Close() })
	r := srv.Router()

	doJSON := func(method, path, auth string, body any) (int, []byte) {
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		req := httptest.NewRequest(method, path, &buf)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec.Code, rec.Body.Bytes()
	}

	// 1. Bootstrap Admin & create an Agent seat
	code, raw := doJSON(http.MethodPost, "/api/v1/bootstrap/init", "", map[string]string{
		"company_name": "Sealo Robotics",
		"username":     "boss",
		"display_name": "老板",
		"password":     "boss123456",
	})
	if code != http.StatusOK {
		t.Fatalf("bootstrap failed: %d %s", code, string(raw))
	}
	var boot struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(raw, &boot)
	adminAuth := "Bearer " + boot.Token

	code, _ = doJSON(http.MethodPost, "/api/v1/users", adminAuth, map[string]string{
		"username":     "sales1",
		"display_name": "小陈",
		"password":     "sales123456",
		"role":         "agent",
	})
	if code != http.StatusCreated {
		t.Fatalf("create agent failed: %d", code)
	}
	_, loginRaw := doJSON(http.MethodPost, "/api/v1/auth/login", "", map[string]string{
		"username": "sales1",
		"password": "sales123456",
	})
	var agentLogin struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(loginRaw, &agentLogin)
	agentAuth := "Bearer " + agentLogin.Token

	// Agent must get 403 on admin knowledge endpoints
	code, _ = doJSON(http.MethodGet, "/api/v1/knowledge/overview", agentAuth, nil)
	if code != http.StatusForbidden {
		t.Fatalf("expected 403 for agent on /api/v1/knowledge/overview, got %d", code)
	}

	// 2. Verify seeded default categories + category CRUD
	code, raw = doJSON(http.MethodGet, "/api/v1/knowledge/overview", adminAuth, nil)
	if code != http.StatusOK {
		t.Fatalf("overview failed: %d %s", code, string(raw))
	}
	var ov struct {
		Categories []model.KnowledgeCategory `json:"categories"`
	}
	_ = json.Unmarshal(raw, &ov)
	if len(ov.Categories) < 5 {
		t.Fatalf("expected >=5 seeded categories, got %d", len(ov.Categories))
	}

	code, raw = doJSON(http.MethodPost, "/api/v1/knowledge/categories", adminAuth, map[string]string{
		"name":  "临时分类",
		"color": "cyan",
	})
	if code != http.StatusCreated {
		t.Fatalf("create category failed: %d %s", code, string(raw))
	}
	var catResp struct {
		Category model.KnowledgeCategory `json:"category"`
	}
	_ = json.Unmarshal(raw, &catResp)

	// 3. Configure AI + Multilingual Embedding endpoint
	code, raw = doJSON(http.MethodPut, "/api/v1/ai/config", adminAuth, map[string]any{
		"enabled":              true,
		"base_url":             mockAI.URL,
		"api_key":              "sk-test-chat",
		"model":                "deepseek-chat",
		"auto_reply_enabled":   true,
		"embedding_enabled":    true,
		"embedding_base_url":   mockAI.URL,
		"embedding_api_key":    "sk-test-embed",
		"embedding_model":      "BAAI/bge-m3",
		"knowledge_top_k":      5,
		"knowledge_min_score":  0.30,
	})
	if code != http.StatusOK {
		t.Fatalf("update ai config failed: %d %s", code, string(raw))
	}

	// Test Embedding connectivity
	code, raw = doJSON(http.MethodPost, "/api/v1/knowledge/embedding/test", adminAuth, map[string]string{
		"base_url": mockAI.URL,
		"api_key":  "sk-test-embed",
		"model":    "BAAI/bge-m3",
	})
	if code != http.StatusOK || !strings.Contains(string(raw), `"dim":4`) {
		t.Fatalf("embedding test failed: %d %s", code, string(raw))
	}

	// 4. Create FAQ item (in Chinese, zero Portuguese words) + long Markdown Article (auto-chunked)
	code, raw = doJSON(http.MethodPost, "/api/v1/knowledge/items", adminAuth, map[string]any{
		"item_type": "faq",
		"category":  "临时分类",
		"title":     "产品起订量与大货生产周期是多少？",
		"keywords":  "起订量, 生产周期",
		"content":   "标准起订量为 500 台，常规大货交期为收到定金后 15 个工作日。",
	})
	if code != http.StatusCreated {
		t.Fatalf("create FAQ failed: %d %s", code, string(raw))
	}
	var faqResp struct {
		Item model.KnowledgeItem `json:"item"`
	}
	_ = json.Unmarshal(raw, &faqResp)
	if faqResp.Item.EmbedStatus != model.KnowledgeEmbedReady || faqResp.Item.ChunkCount != 1 {
		t.Fatalf("expected FAQ chunk_count=1 and embed_status=ready, got %+v", faqResp.Item)
	}

	// Rename category -> verify item follows, then delete category -> verify item moves to 默认分类
	code, _ = doJSON(http.MethodPatch, fmt.Sprintf("/api/v1/knowledge/categories/%d", catResp.Category.ID), adminAuth, map[string]string{
		"name": "商务政策",
	})
	if code != http.StatusOK {
		t.Fatalf("rename category failed: %d", code)
	}
	var movedItem model.KnowledgeItem
	db.First(&movedItem, faqResp.Item.ID)
	if movedItem.Category != "商务政策" {
		t.Fatalf("expected item category to follow rename to '商务政策', got %q", movedItem.Category)
	}
	code, _ = doJSON(http.MethodDelete, fmt.Sprintf("/api/v1/knowledge/categories/%d", catResp.Category.ID), adminAuth, nil)
	if code != http.StatusOK {
		t.Fatalf("delete category failed: %d", code)
	}
	db.First(&movedItem, faqResp.Item.ID)
	if movedItem.Category != "默认分类" {
		t.Fatalf("expected item category to move to '默认分类', got %q", movedItem.Category)
	}

	// Create long multi-section Markdown article to verify auto-chunking > 1 chunk
	longDoc := strings.Join([]string{
		"## 质保政策说明",
		strings.Repeat("全系列主机提供 12 个月质量保修，非人为损坏免费寄送替换配件，支持远程视频排查故障。", 12),
		"## 包装与装箱规格",
		strings.Repeat("每台设备采用双层加厚珍珠棉防震包装，支持海运整柜与空运快递交付。", 12),
	}, "\n\n")
	code, raw = doJSON(http.MethodPost, "/api/v1/knowledge/items", adminAuth, map[string]any{
		"item_type": "article",
		"category":  "售后与质保",
		"title":     "质保售后与出口包装规范",
		"keywords":  "保修, 质保, 包装",
		"content":   longDoc,
	})
	if code != http.StatusCreated {
		t.Fatalf("create long article failed: %d %s", code, string(raw))
	}
	var artResp struct {
		Item model.KnowledgeItem `json:"item"`
	}
	_ = json.Unmarshal(raw, &artResp)
	if artResp.Item.ChunkCount < 2 {
		t.Fatalf("expected long article to be split into >=2 chunks, got %d", artResp.Item.ChunkCount)
	}
	code, raw = doJSON(http.MethodGet, fmt.Sprintf("/api/v1/knowledge/items/%d", artResp.Item.ID), adminAuth, nil)
	if code != http.StatusOK || !strings.Contains(string(raw), "章节: 质保政策说明") {
		t.Fatalf("expected chunk section header in item detail: %d %s", code, string(raw))
	}

	// 5. Batch import CSV (multipart upload) & Markdown Q&A (JSON)
	csvBody := "\xEF\xBB\xBF问题,答案,分类,关键词,相似问法,类型\n" +
		`"你们有哪些工厂和产品认证？","公司通过 ISO9001 质量体系认证，产品全线具备 CE 与 RoHS 认证。","公司与资质","认证,ISO9001,CE,RoHS","factory certificates","faq"` + "\n"
	var mpBuf bytes.Buffer
	mw := multipart.NewWriter(&mpBuf)
	_ = mw.WriteField("default_category", "公司与资质")
	fw, _ := mw.CreateFormFile("file", "certs.csv")
	_, _ = fw.Write([]byte(csvBody))
	_ = mw.Close()

	impReq := httptest.NewRequest(http.MethodPost, "/api/v1/knowledge/import", &mpBuf)
	impReq.Header.Set("Authorization", adminAuth)
	impReq.Header.Set("Content-Type", mw.FormDataContentType())
	impRec := httptest.NewRecorder()
	r.ServeHTTP(impRec, impReq)
	if impRec.Code != http.StatusCreated || !strings.Contains(impRec.Body.String(), `"imported_count":1`) {
		t.Fatalf("CSV import failed: %d %s", impRec.Code, impRec.Body.String())
	}

	mdText := "Q: X200 支持样品测试吗？\n关键词: X200, 样品\nA: 支持购买 1 台 X200 样机测试，批量下单后全额退还样品差价。\n"
	code, raw = doJSON(http.MethodPost, "/api/v1/knowledge/import", adminAuth, map[string]string{
		"filename":         "sample.md",
		"content":          mdText,
		"default_category": "产品与规格",
	})
	if code != http.StatusCreated || !strings.Contains(string(raw), `"imported_count":1`) {
		t.Fatalf("Markdown import failed: %d %s", code, string(raw))
	}

	// Wait for background reindex triggered by import to finish embedding imported items
	waitUntil(t, 5*time.Second, func() bool {
		c, b := doJSON(http.MethodGet, "/api/v1/knowledge/overview", adminAuth, nil)
		if c != http.StatusOK {
			return false
		}
		var o struct {
			Stats struct {
				EnabledItems  int64 `json:"enabled_items"`
				EmbeddedItems int64 `json:"embedded_items"`
			} `json:"stats"`
			Reindex struct {
				Running bool `json:"running"`
			} `json:"reindex"`
		}
		_ = json.Unmarshal(b, &o)
		return !o.Reindex.Running && o.Stats.EnabledItems == 4 && o.Stats.EmbeddedItems == 4
	}, "background embedding reindex for imported items")

	// 6. Cross-lingual Multilingual Vector Search: Portuguese query with ZERO Chinese characters hits Chinese FAQ!
	code, raw = doJSON(http.MethodPost, "/api/v1/knowledge/playground", adminAuth, map[string]any{
		"query":        "Olá, qual é o pedido mínimo e prazo de entrega?",
		"target_lang":  "Portuguese",
		"country_code": "BR",
	})
	if code != http.StatusOK {
		t.Fatalf("playground failed: %d %s", code, string(raw))
	}
	var pgResp struct {
		Decision struct {
			ShouldReply   bool   `json:"should_reply"`
			ReplyText     string `json:"reply_text"`
			ZhTranslation string `json:"zh_translation"`
		} `json:"decision"`
		RetrievalMode string `json:"retrieval_mode"`
		RetrievedHits []struct {
			Title       string  `json:"title"`
			VectorScore float64 `json:"vector_score"`
			FinalScore  float64 `json:"final_score"`
		} `json:"retrieved_hits"`
	}
	_ = json.Unmarshal(raw, &pgResp)
	if pgResp.RetrievalMode != "hybrid" || len(pgResp.RetrievedHits) == 0 {
		t.Fatalf("expected hybrid retrieval hit for Portuguese query, got mode=%s hits=%+v", pgResp.RetrievalMode, pgResp.RetrievedHits)
	}
	if pgResp.RetrievedHits[0].Title != "产品起订量与大货生产周期是多少？" || pgResp.RetrievedHits[0].VectorScore < 0.85 {
		t.Fatalf("expected Portuguese query to vector-match Chinese FAQ, got %+v", pgResp.RetrievedHits[0])
	}
	if !pgResp.Decision.ShouldReply || !strings.Contains(pgResp.Decision.ReplyText, "500") {
		t.Fatalf("unexpected playground decision: %+v", pgResp.Decision)
	}

	// 7. Customer Auto-Reply Tool Calling + Sealo Shield + AIRunLog trace verification
	// Seed a real 1v1 contact with ai_takeover=true and whitelist an official email
	_ = db.Create(&model.PaymentWhitelist{
		Category: "paypal_email", Pattern: "pay@sealo.io", Label: "Official PayPal", Enabled: true,
	}).Error
	ch := model.WAChannel{
		Name: "公司扫码主号", ChannelType: model.ChannelTypePersonalQR, ShareMode: model.ShareModeMain,
		JID: "8613800009999@s.whatsapp.net", Phone: "+8613800009999",
		Status: model.ChannelStatusOnline, CircuitState: model.CircuitClosed, DeviceNote: "SIMULATED",
	}
	_ = db.Create(&ch).Error
	_, simRaw := doJSON(http.MethodPut, "/api/v1/settings", adminAuth, map[string]any{
		"company_name": "Sealo Robotics", "mask_contact_for_agent": true,
		"outbound_translate_mode": "preview", "enable_sandbox_sim": true,
	})
	_ = simRaw

	// Playground test for secondary agent tool call (`search_knowledge` -> "认证" -> ISO9001)
	code, raw = doJSON(http.MethodPost, "/api/v1/knowledge/playground", adminAuth, map[string]any{
		"query":        "Vocês possuem certificado oficial?",
		"target_lang":  "Portuguese",
		"country_code": "BR",
	})
	if code != http.StatusOK {
		t.Fatalf("playground tool-call test failed: %d %s", code, string(raw))
	}
	if !strings.Contains(string(raw), "ISO9001") || !strings.Contains(string(raw), `"tool":"search_knowledge"`) {
		t.Fatalf("expected search_knowledge tool trace and ISO9001 answer, got: %s", string(raw))
	}

	// Playground Sealo Shield check: rogue email blocked
	code, raw = doJSON(http.MethodPost, "/api/v1/knowledge/playground", adminAuth, map[string]any{
		"query":        "Send rogue-kb payment email",
		"target_lang":  "English",
		"country_code": "US",
	})
	if code != http.StatusOK || !strings.Contains(string(raw), `"shield_blocked":true`) {
		t.Fatalf("expected shield_blocked=true on rogue payment reply, got: %d %s", code, string(raw))
	}

	// Verify real customer_auto_reply execution records ToolCallsJSON (pre_retrieve_knowledge + search_knowledge) in AIRunLog and increments HitCount
	simBuyer := model.Contact{DisplayName: "Paulo Costa", PrimaryPhone: "+5511999990001", CountryCode: "BR", AITakeover: true}
	_ = db.Create(&simBuyer).Error
	dec, err := ai.GenerateCustomerAutoReply(t.Context(), db, ai.AutoReplyInput{
		SessionKey:         fmt.Sprintf("autoreply:contact:%d", simBuyer.ID),
		Contact:            simBuyer,
		TargetLang:         "Portuguese",
		CompanyName:        "Sealo Robotics",
		LatestInboundBatch: "Vocês possuem certificado oficial?",
	})
	if err != nil {
		t.Fatalf("GenerateCustomerAutoReply failed: %v", err)
	}
	if !dec.ShouldReply || !strings.Contains(dec.ReplyText, "ISO9001") {
		t.Fatalf("expected ISO9001 reply from real customer_auto_reply, got %+v", dec)
	}

	code, raw = doJSON(http.MethodGet, "/api/v1/ai/runs?profile=customer_auto_reply&limit=5", adminAuth, nil)
	if code != http.StatusOK || !strings.Contains(string(raw), "pre_retrieve_knowledge") || !strings.Contains(string(raw), "search_knowledge") {
		t.Fatalf("expected AIRunLog to record pre_retrieve_knowledge and search_knowledge tool traces, got %d %s", code, string(raw))
	}

	var certItem model.KnowledgeItem
	if err := db.Where("title = ?", "你们有哪些工厂和产品认证？").First(&certItem).Error; err != nil || certItem.HitCount < 1 {
		t.Fatalf("expected HitCount >= 1 on matched cert item, got err=%v item=%+v", err, certItem)
	}

	// 8. Internal Copilot uses `search_knowledge` tool cleanly as Agent role
	code, raw = doJSON(http.MethodPost, "/api/v1/copilot/chat", agentAuth, map[string]any{
		"message": "帮我查一下 X200 样品支持情况",
	})
	if code != http.StatusOK {
		t.Fatalf("agent copilot search_knowledge failed: %d %s", code, string(raw))
	}
	if !strings.Contains(string(raw), "search_knowledge") || !strings.Contains(string(raw), "样机测试") {
		t.Fatalf("expected Copilot to invoke search_knowledge and return sample policy, got: %s", string(raw))
	}

	// 9. Graceful fallback to lexical retrieval when Embedding endpoint is unreachable or disabled
	code, _ = doJSON(http.MethodPut, "/api/v1/ai/config", adminAuth, map[string]any{
		"enabled":              true,
		"base_url":             mockAI.URL,
		"api_key":              "sk-test-chat",
		"model":                "deepseek-chat",
		"auto_reply_enabled":   true,
		"embedding_enabled":    true,
		"embedding_base_url":   "http://127.0.0.1:1", // unreachable port
		"embedding_model":      "BAAI/bge-m3",
		"knowledge_top_k":      5,
		"knowledge_min_score":  0.30,
	})
	if code != http.StatusOK {
		t.Fatalf("update unreachable embed url failed: %d", code)
	}
	code, raw = doJSON(http.MethodPost, "/api/v1/knowledge/search-test", adminAuth, map[string]any{
		"query": "X200",
	})
	if code != http.StatusOK {
		t.Fatalf("lexical fallback search-test failed: %d %s", code, string(raw))
	}
	if !strings.Contains(string(raw), `"retrieval_mode":"lexical_fallback"`) || !strings.Contains(string(raw), "X200") {
		t.Fatalf("expected lexical_fallback to return X200 item, got: %s", string(raw))
	}
}

func TestM14_ApparelExampleFilesParseCleanly(t *testing.T) {
	csvBytes, err := os.ReadFile(filepath.Join("..", "..", "..", "examples", "apparel_knowledge_faq.csv"))
	if err != nil {
		t.Fatalf("read apparel_knowledge_faq.csv: %v", err)
	}
	if !bytes.HasPrefix(csvBytes, []byte{0xEF, 0xBB, 0xBF}) {
		t.Fatalf("expected UTF-8 BOM prefix on apparel_knowledge_faq.csv")
	}
	faqItems, err := knowledge.ParseBatchImport("apparel_knowledge_faq.csv", string(csvBytes), "默认分类")
	if err != nil {
		t.Fatalf("parse apparel_knowledge_faq.csv failed: %v", err)
	}
	if len(faqItems) != 18 {
		t.Fatalf("expected 18 FAQ items from CSV, got %d", len(faqItems))
	}
	for i, it := range faqItems {
		if it.ItemType != model.KnowledgeTypeFAQ {
			t.Fatalf("CSV item %d expected type faq, got %q", i, it.ItemType)
		}
		chunks := knowledge.BuildItemChunks(it)
		if len(chunks) == 0 {
			t.Fatalf("CSV item %d produced 0 chunks", i)
		}
	}

	mdBytes, err := os.ReadFile(filepath.Join("..", "..", "..", "examples", "apparel_product_handbook.md"))
	if err != nil {
		t.Fatalf("read apparel_product_handbook.md: %v", err)
	}
	articleItems, err := knowledge.ParseBatchImport("apparel_product_handbook.md", string(mdBytes), "产品与规格")
	if err != nil {
		t.Fatalf("parse apparel_product_handbook.md failed: %v", err)
	}
	if len(articleItems) != 4 {
		t.Fatalf("expected 4 article items from Markdown, got %d", len(articleItems))
	}
	totalChunks := 0
	for i, it := range articleItems {
		if it.ItemType != model.KnowledgeTypeArticle {
			t.Fatalf("MD item %d expected type article, got %q", i, it.ItemType)
		}
		chunks := knowledge.BuildItemChunks(it)
		if len(chunks) == 0 {
			t.Fatalf("MD item %d produced 0 chunks", i)
		}
		totalChunks += len(chunks)
	}
	if totalChunks < 6 {
		t.Fatalf("expected multi-section handbook articles to produce >=6 chunks, got %d", totalChunks)
	}
}
