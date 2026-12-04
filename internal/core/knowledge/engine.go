package knowledge

import (
	"context"
	"errors"
	"math"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"gorm.io/gorm"

	"github.com/sindinyellow/sealo/internal/model"
)

// SearchRequest specifies query parameters for hybrid knowledge retrieval.
type SearchRequest struct {
	Query           string
	TranslatedQuery string
	Category        string
	TopK            int
	MinScore        float64
	RecordHit       bool
}

// SearchResult represents a deduplicated KnowledgeItem hit with detailed scoring telemetry.
type SearchResult struct {
	ItemID        uint    `json:"item_id"`
	ItemType      string  `json:"item_type"`
	Category      string  `json:"category"`
	Title         string  `json:"title"`
	Aliases       string  `json:"aliases,omitempty"`
	Keywords      string  `json:"keywords,omitempty"`
	MatchedChunk  string  `json:"matched_chunk"`
	FullContent   string  `json:"full_content"`
	FinalScore    float64 `json:"final_score"`
	VectorScore   float64 `json:"vector_score"`
	LexicalScore  float64 `json:"lexical_score"`
	RetrievalMode string  `json:"retrieval_mode"` // hybrid | vector | lexical | lexical_fallback
	EmbedModel    string  `json:"embed_model,omitempty"`
}

// ReindexStatus reports the current state of background embedding index generation.
type ReindexStatus struct {
	Running    bool       `json:"running"`
	Total      int        `json:"total"`
	Processed  int        `json:"processed"`
	Succeeded  int        `json:"succeeded"`
	Failed     int        `json:"failed"`
	LastError  string     `json:"last_error,omitempty"`
	Model      string     `json:"model,omitempty"`
	StartedAt  *time.Time `json:"started_at,omitempty"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
}

type indexedChunk struct {
	ChunkID    uint
	ItemID     uint
	ChunkIndex int
	ChunkText  string
	Vec        []float32
	EmbedModel string
	MetaTokens map[string]int
	BodyTokens map[string]int
	SKUTokens  map[string]struct{}
	BodyLen    int
}

type cachedIndex struct {
	items       map[uint]model.KnowledgeItem
	hitCounts   map[uint]*atomic.Int64
	chunks      []indexedChunk
	idf         map[string]float64
	avgBodyLen  float64
	queryVecs   map[string][]float32
	queryVecCap int
}

var (
	indexCacheMu   sync.RWMutex
	indexCaches    = make(map[*gorm.DB]*cachedIndex)
	indexCacheGens = make(map[*gorm.DB]uint64)

	testBeforeCacheCommit func()
)

// InvalidateCache removes the cached in-memory index for db and advances its generation
// so any concurrent in-flight loadOrBuildIndex cannot repopulate a stale snapshot.
func InvalidateCache(db *gorm.DB) {
	if db == nil {
		return
	}
	indexCacheMu.Lock()
	indexCacheGens[db]++
	delete(indexCaches, db)
	indexCacheMu.Unlock()
}

// DefaultCategories returns the built-in foreign-trade customer service knowledge categories.
func DefaultCategories() []model.KnowledgeCategory {
	return []model.KnowledgeCategory{
		{Name: "产品与规格", Color: "blue", SortOrder: 1},
		{Name: "价格与MOQ", Color: "indigo", SortOrder: 2},
		{Name: "物流与交期", Color: "emerald", SortOrder: 3},
		{Name: "售后与质保", Color: "amber", SortOrder: 4},
		{Name: "公司与资质", Color: "violet", SortOrder: 5},
	}
}

// EnsureDefaultCategories seeds default knowledge categories once when the categories table is empty.
func EnsureDefaultCategories(db *gorm.DB) {
	if db == nil {
		return
	}
	var count int64
	if err := db.Model(&model.KnowledgeCategory{}).Count(&count).Error; err != nil || count > 0 {
		return
	}
	now := time.Now()
	for _, cat := range DefaultCategories() {
		cat.CreatedAt = now
		cat.UpdatedAt = now
		_ = db.Where("name = ?", cat.Name).FirstOrCreate(&cat).Error
	}
}

// EnsureCategoryExists creates a knowledge category idempotently if it does not yet exist.
func EnsureCategoryExists(db *gorm.DB, name string) {
	if db == nil {
		return
	}
	clean := strings.TrimSpace(name)
	if clean == "" {
		return
	}
	var existing model.KnowledgeCategory
	if err := db.Where("name = ?", clean).Limit(1).Find(&existing).Error; err == nil && existing.ID != 0 {
		return
	}
	var maxSort int
	_ = db.Model(&model.KnowledgeCategory{}).Select("COALESCE(MAX(sort_order), 0)").Scan(&maxSort).Error
	now := time.Now()
	_ = db.Create(&model.KnowledgeCategory{
		Name:      clean,
		Color:     "blue",
		SortOrder: maxSort + 1,
		CreatedAt: now,
		UpdatedAt: now,
	}).Error
}

// MigrateLegacyKnowledgeText performs a one-time idempotent migration of legacy ai_config.knowledge_base text
// into a structured KnowledgeItem when upgrading from older versions.
func MigrateLegacyKnowledgeText(db *gorm.DB, legacyText string) {
	if db == nil {
		return
	}
	var st model.SystemSetting
	if err := db.Where("key = ?", model.SettingMigrationKnowledgeV1).Limit(1).Find(&st).Error; err == nil && strings.TrimSpace(st.ValueJSON) == "true" {
		return
	}

	trimmed := strings.TrimSpace(legacyText)
	if trimmed != "" {
		var itemCnt int64
		if err := db.Model(&model.KnowledgeItem{}).Count(&itemCnt).Error; err == nil && itemCnt == 0 {
			EnsureDefaultCategories(db)
			item := model.KnowledgeItem{
				ItemType:   model.KnowledgeTypeArticle,
				Category:   "产品与规格",
				Title:      "企业基础产品与问答知识",
				Keywords:   "产品目录, 基础规则",
				Content:    trimmed,
				SourceName: "旧版系统迁移",
				Enabled:    true,
			}
			_, _ = SaveItemWithChunks(context.Background(), db, EmbedConfig{}, item, false)
		}
	}

	_ = db.Save(&model.SystemSetting{
		Key:       model.SettingMigrationKnowledgeV1,
		ValueJSON: "true",
		UpdatedAt: time.Now(),
	}).Error
}

// SaveItemWithChunks validates, chunks, optionally embeds synchronously, and persists a KnowledgeItem inside a transaction.
func SaveItemWithChunks(ctx context.Context, db *gorm.DB, embedCfg EmbedConfig, item model.KnowledgeItem, syncEmbed bool) (*model.KnowledgeItem, error) {
	if db == nil {
		return nil, errors.New("database unavailable")
	}

	item.ItemType = NormalizeItemType(item.ItemType)
	item.Category = strings.TrimSpace(item.Category)
	if item.Category == "" {
		item.Category = "产品与规格"
	}
	item.Title = strings.TrimSpace(item.Title)
	item.Aliases = strings.TrimSpace(item.Aliases)
	item.Keywords = strings.TrimSpace(item.Keywords)
	item.Content = strings.TrimSpace(item.Content)
	item.SourceName = strings.TrimSpace(item.SourceName)

	if item.Title == "" {
		return nil, errors.New("知识标题或标准问题不能为空")
	}
	if item.Content == "" {
		return nil, errors.New("知识正文或标准答案不能为空")
	}

	EnsureCategoryExists(db, item.Category)

	drafts := BuildItemChunks(item)
	chunkTexts := make([]string, len(drafts))
	for i, d := range drafts {
		chunkTexts[i] = d.Text
	}

	var vectors [][]float32
	embedStatus := model.KnowledgeEmbedNone
	embedModel := ""
	embedError := ""

	if item.Enabled && embedCfg.IsActive() {
		if syncEmbed {
			vecs, err := EmbedTexts(ctx, embedCfg, chunkTexts)
			if err != nil {
				embedStatus = model.KnowledgeEmbedFailed
				embedModel = strings.TrimSpace(embedCfg.Model)
				embedError = truncateKnowledgeErr(err.Error(), 240)
			} else {
				vectors = vecs
				embedStatus = model.KnowledgeEmbedReady
				embedModel = strings.TrimSpace(embedCfg.Model)
			}
		} else {
			embedStatus = model.KnowledgeEmbedPending
		}
	}

	now := time.Now()
	item.ChunkCount = len(drafts)
	item.EmbedStatus = embedStatus
	item.EmbedModel = embedModel
	item.EmbedError = embedError
	item.UpdatedAt = now
	if item.CreatedAt.IsZero() {
		item.CreatedAt = now
	}

	err := db.Transaction(func(tx *gorm.DB) error {
		if item.ID == 0 {
			item.Version = 1
			if err := tx.Create(&item).Error; err != nil {
				return err
			}
		} else {
			res := tx.Model(&model.KnowledgeItem{}).Where("id = ?", item.ID).Updates(map[string]any{
				"item_type":          item.ItemType,
				"category":           item.Category,
				"title":              item.Title,
				"aliases":            item.Aliases,
				"keywords":           item.Keywords,
				"content":            item.Content,
				"source_name":        item.SourceName,
				"enabled":            item.Enabled,
				"chunk_count":        item.ChunkCount,
				"embed_status":       item.EmbedStatus,
				"embed_model":        item.EmbedModel,
				"embed_error":        item.EmbedError,
				"version":            gorm.Expr("COALESCE(version, 0) + 1"),
				"updated_by_user_id": item.UpdatedByUserID,
				"updated_at":         now,
			})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected == 0 {
				return gorm.ErrRecordNotFound
			}
			if err := tx.Where("item_id = ?", item.ID).Delete(&model.KnowledgeChunk{}).Error; err != nil {
				return err
			}
		}

		for i, d := range drafts {
			row := model.KnowledgeChunk{
				ItemID:        item.ID,
				ChunkIndex:    d.Index,
				ChunkText:     d.Text,
				TokenEstimate: d.TokenEstimate,
				CreatedAt:     now,
				UpdatedAt:     now,
			}
			if i < len(vectors) && len(vectors[i]) > 0 {
				row.EmbeddingBlob = EncodeFloat32(vectors[i])
				row.EmbeddingDim = len(vectors[i])
				row.EmbedModel = embedModel
			}
			if err := tx.Create(&row).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	InvalidateCache(db)
	return &item, nil
}

// ReindexSingleItem recomputes chunks and embedding vectors for a single KnowledgeItem.
// All state & chunk mutations verify an item snapshot CAS so concurrent edits, disables, or deletions are never overwritten.
func ReindexSingleItem(ctx context.Context, db *gorm.DB, embedCfg EmbedConfig, itemID uint) error {
	if db == nil || itemID == 0 {
		return errors.New("invalid item")
	}
	var snap model.KnowledgeItem
	if err := db.First(&snap, itemID).Error; err != nil {
		return err
	}
	if !snap.Enabled {
		return nil
	}
	if !embedCfg.IsActive() {
		return errors.New("向量模型未启用")
	}

	drafts := BuildItemChunks(snap)
	texts := make([]string, len(drafts))
	for i, d := range drafts {
		texts[i] = d.Text
	}

	vecs, embedErr := EmbedTexts(ctx, embedCfg, texts)
	if ctx.Err() != nil {
		return ctx.Err()
	}

	applyCASWhere := func(q *gorm.DB) *gorm.DB {
		return q.Where(
			"id = ? AND enabled = ? AND COALESCE(version, 0) = ?",
			snap.ID, true, snap.Version,
		)
	}

	now := time.Now()
	if embedErr != nil {
		res := applyCASWhere(db.Model(&model.KnowledgeItem{})).Updates(map[string]any{
			"embed_status": model.KnowledgeEmbedFailed,
			"embed_model":  strings.TrimSpace(embedCfg.Model),
			"embed_error":  truncateKnowledgeErr(embedErr.Error(), 240),
			"version":      gorm.Expr("COALESCE(version, 0) + 1"),
			"updated_at":   now,
		})
		if res.Error == nil && res.RowsAffected > 0 {
			InvalidateCache(db)
		}
		return embedErr
	}

	modelName := strings.TrimSpace(embedCfg.Model)
	applied := false
	err := db.Transaction(func(tx *gorm.DB) error {
		// Claim and verify the CAS row FIRST inside the write transaction before touching KnowledgeChunk rows.
		res := applyCASWhere(tx.Model(&model.KnowledgeItem{})).Updates(map[string]any{
			"chunk_count":  len(drafts),
			"embed_status": model.KnowledgeEmbedReady,
			"embed_model":  modelName,
			"embed_error":  "",
			"version":      gorm.Expr("COALESCE(version, 0) + 1"),
			"updated_at":   now,
		})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return nil
		}
		applied = true

		if err := tx.Where("item_id = ?", snap.ID).Delete(&model.KnowledgeChunk{}).Error; err != nil {
			return err
		}
		for i, d := range drafts {
			row := model.KnowledgeChunk{
				ItemID:        snap.ID,
				ChunkIndex:    d.Index,
				ChunkText:     d.Text,
				TokenEstimate: d.TokenEstimate,
				CreatedAt:     now,
				UpdatedAt:     now,
			}
			if i < len(vecs) && len(vecs[i]) > 0 {
				row.EmbeddingBlob = EncodeFloat32(vecs[i])
				row.EmbeddingDim = len(vecs[i])
				row.EmbedModel = modelName
			}
			if err := tx.Create(&row).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err == nil && applied {
		InvalidateCache(db)
	}
	return err
}

// Search performs hybrid (multilingual cosine vector + BM25-style lexical & SKU) retrieval over enabled knowledge chunks.
// If the embedding endpoint is disabled or temporarily fails, it transparently degrades to lexical retrieval.
func Search(ctx context.Context, db *gorm.DB, embedCfg EmbedConfig, req SearchRequest) ([]SearchResult, string, error) {
	if db == nil {
		return nil, "lexical", nil
	}
	cleanQuery := strings.TrimSpace(req.Query)
	cleanTrans := strings.TrimSpace(req.TranslatedQuery)
	if cleanQuery == "" && cleanTrans == "" {
		return nil, "lexical", nil
	}

	topK := req.TopK
	if topK <= 0 {
		topK = embedCfg.TopK
	}
	if topK <= 0 {
		topK = 5
	} else if topK > 20 {
		topK = 20
	}

	minScore := req.MinScore
	if minScore <= 0 {
		minScore = embedCfg.MinScore
	}
	if minScore <= 0 {
		minScore = 0.25
	}

	idx, err := loadOrBuildIndex(db)
	if err != nil {
		return nil, "lexical", err
	}
	if len(idx.chunks) == 0 {
		return nil, "lexical", nil
	}

	activeModel := strings.TrimSpace(embedCfg.Model)
	hasMatchingVectors := false
	if embedCfg.IsActive() && activeModel != "" {
		for _, ch := range idx.chunks {
			if len(ch.Vec) > 0 && ch.EmbedModel == activeModel {
				hasMatchingVectors = true
				break
			}
		}
	}

	var queryVec []float32
	retrievalMode := "lexical"
	if embedCfg.IsActive() && hasMatchingVectors {
		vecQuery := cleanQuery
		if vecQuery == "" {
			vecQuery = cleanTrans
		}
		qVec, vecErr := getOrEmbedQueryVector(ctx, db, idx, embedCfg, vecQuery)
		if vecErr != nil {
			retrievalMode = "lexical_fallback"
		} else if len(qVec) > 0 {
			queryVec = qVec
			retrievalMode = "hybrid"
		}
	} else if embedCfg.IsActive() && !hasMatchingVectors {
		retrievalMode = "lexical_fallback"
	}

	qTokens, qSKUs := buildQueryTokenWeights(cleanQuery, cleanTrans)
	catFilter := strings.TrimSpace(req.Category)

	bestByItem := make(map[uint]SearchResult)
	anyVecScored := false

	for _, ch := range idx.chunks {
		item, ok := idx.items[ch.ItemID]
		if !ok || !item.Enabled {
			continue
		}
		if catFilter != "" && !strings.EqualFold(strings.TrimSpace(item.Category), catFilter) {
			continue
		}

		vecScore := 0.0
		chunkHasVec := false
		if len(queryVec) > 0 && len(ch.Vec) == len(queryVec) && ch.EmbedModel == activeModel {
			vecScore = DotProduct(queryVec, ch.Vec)
			if vecScore < 0 {
				vecScore = 0
			} else if vecScore > 1 {
				vecScore = 1
			}
			chunkHasVec = true
			anyVecScored = true
		}

		lexScore, skuBonus := computeLexicalScore(ch, qTokens, qSKUs, idx.idf, idx.avgBodyLen)

		var finalScore float64
		if chunkHasVec {
			finalScore = 0.72*vecScore + 0.28*lexScore + skuBonus
		} else {
			finalScore = lexScore + skuBonus
		}
		if finalScore > 1.0 {
			finalScore = 1.0
		}

		effThreshold := minScore
		if !chunkHasVec {
			if effThreshold > 0.12 {
				effThreshold = 0.12
			}
		}
		if finalScore < effThreshold {
			continue
		}

		prev, exists := bestByItem[item.ID]
		if !exists || finalScore > prev.FinalScore {
			mode := retrievalMode
			if !chunkHasVec && retrievalMode == "hybrid" {
				mode = "lexical_fallback"
			}
			bestByItem[item.ID] = SearchResult{
				ItemID:        item.ID,
				ItemType:      item.ItemType,
				Category:      item.Category,
				Title:         item.Title,
				Aliases:       item.Aliases,
				Keywords:      item.Keywords,
				MatchedChunk:  ch.ChunkText,
				FullContent:   item.Content,
				FinalScore:    roundScore(finalScore),
				VectorScore:   roundScore(vecScore),
				LexicalScore:  roundScore(lexScore),
				RetrievalMode: mode,
				EmbedModel:    ch.EmbedModel,
			}
		}
	}

	if len(queryVec) > 0 && anyVecScored && retrievalMode == "hybrid" {
		// Check whether lexical signal contributed; if pure semantic match, keep "hybrid" as unified hybrid mode
	}

	results := make([]SearchResult, 0, len(bestByItem))
	for _, r := range bestByItem {
		results = append(results, r)
	}
	sort.Slice(results, func(i, j int) bool {
		if results[i].FinalScore != results[j].FinalScore {
			return results[i].FinalScore > results[j].FinalScore
		}
		var hi, hj int64
		if c := idx.hitCounts[results[i].ItemID]; c != nil {
			hi = c.Load()
		}
		if c := idx.hitCounts[results[j].ItemID]; c != nil {
			hj = c.Load()
		}
		if hi != hj {
			return hi > hj
		}
		return results[i].ItemID < results[j].ItemID
	})
	if len(results) > topK {
		results = results[:topK]
	}

	if req.RecordHit && len(results) > 0 {
		hitIDs := make([]uint, len(results))
		for i, r := range results {
			hitIDs[i] = r.ItemID
		}
		now := time.Now()
		_ = db.Model(&model.KnowledgeItem{}).
			Where("id IN ?", hitIDs).
			UpdateColumns(map[string]any{
				"hit_count":   gorm.Expr("hit_count + 1"),
				"last_hit_at": now,
			}).Error

		indexCacheMu.RLock()
		cur := indexCaches[db]
		indexCacheMu.RUnlock()
		if cur != nil {
			for _, id := range hitIDs {
				if ctr := cur.hitCounts[id]; ctr != nil {
					ctr.Add(1)
				}
			}
		}
	}

	return results, retrievalMode, nil
}

func getOrEmbedQueryVector(ctx context.Context, db *gorm.DB, idx *cachedIndex, cfg EmbedConfig, query string) ([]float32, error) {
	cacheKey := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/") + "\x00" + strings.TrimSpace(cfg.Model) + "\x00" + strings.TrimSpace(query)

	indexCacheMu.RLock()
	if cur, ok := indexCaches[db]; ok && cur == idx {
		if vec, hit := cur.queryVecs[cacheKey]; hit {
			indexCacheMu.RUnlock()
			return vec, nil
		}
	}
	indexCacheMu.RUnlock()

	vecs, err := EmbedTexts(ctx, cfg, []string{query})
	if err != nil || len(vecs) == 0 {
		return nil, err
	}
	vec := vecs[0]

	indexCacheMu.Lock()
	if cur, ok := indexCaches[db]; ok && cur == idx {
		if len(cur.queryVecs) >= cur.queryVecCap {
			cur.queryVecs = make(map[string][]float32, cur.queryVecCap)
		}
		cur.queryVecs[cacheKey] = vec
	}
	indexCacheMu.Unlock()

	return vec, nil
}

func loadOrBuildIndex(db *gorm.DB) (*cachedIndex, error) {
	indexCacheMu.RLock()
	if cur, ok := indexCaches[db]; ok {
		indexCacheMu.RUnlock()
		return cur, nil
	}
	startGen := indexCacheGens[db]
	indexCacheMu.RUnlock()

	var items []model.KnowledgeItem
	if err := db.Where("enabled = ?", true).Find(&items).Error; err != nil {
		return nil, err
	}
	itemMap := make(map[uint]model.KnowledgeItem, len(items))
	hitCounts := make(map[uint]*atomic.Int64, len(items))
	itemIDs := make([]uint, 0, len(items))
	for _, it := range items {
		itemMap[it.ID] = it
		ctr := &atomic.Int64{}
		ctr.Store(it.HitCount)
		hitCounts[it.ID] = ctr
		itemIDs = append(itemIDs, it.ID)
	}

	var chunks []model.KnowledgeChunk
	if len(itemIDs) > 0 {
		if err := db.Where("item_id IN ?", itemIDs).Order("item_id asc, chunk_index asc").Find(&chunks).Error; err != nil {
			return nil, err
		}
	}

	indexed := make([]indexedChunk, 0, len(chunks))
	docFreq := make(map[string]int)
	totalBodyLen := 0

	for _, ch := range chunks {
		it, ok := itemMap[ch.ItemID]
		if !ok {
			continue
		}
		metaStr := strings.Join([]string{it.Category, it.Title, it.Aliases, it.Keywords}, " ")
		metaTokens, metaSKUs := tokenizeWithSKUs(metaStr)
		bodyTokens, bodySKUs := tokenizeWithSKUs(ch.ChunkText)

		allSKUs := make(map[string]struct{}, len(metaSKUs)+len(bodySKUs))
		for k := range metaSKUs {
			allSKUs[k] = struct{}{}
		}
		for k := range bodySKUs {
			allSKUs[k] = struct{}{}
		}

		bodyLen := 0
		seenInDoc := make(map[string]struct{}, len(metaTokens)+len(bodyTokens))
		for tok := range metaTokens {
			seenInDoc[tok] = struct{}{}
		}
		for tok, cnt := range bodyTokens {
			bodyLen += cnt
			seenInDoc[tok] = struct{}{}
		}
		for tok := range seenInDoc {
			docFreq[tok]++
		}
		totalBodyLen += bodyLen

		var vec []float32
		if len(ch.EmbeddingBlob) > 0 {
			vec = DecodeFloat32(ch.EmbeddingBlob)
		}

		indexed = append(indexed, indexedChunk{
			ChunkID:    ch.ID,
			ItemID:     ch.ItemID,
			ChunkIndex: ch.ChunkIndex,
			ChunkText:  ch.ChunkText,
			Vec:        vec,
			EmbedModel: ch.EmbedModel,
			MetaTokens: metaTokens,
			BodyTokens: bodyTokens,
			SKUTokens:  allSKUs,
			BodyLen:    bodyLen,
		})
	}

	numDocs := float64(len(indexed))
	idf := make(map[string]float64, len(docFreq))
	for tok, df := range docFreq {
		idf[tok] = math.Log(1.0 + (numDocs-float64(df)+0.5)/(float64(df)+0.5))
	}
	avgLen := 1.0
	if len(indexed) > 0 {
		avgLen = float64(totalBodyLen) / float64(len(indexed))
		if avgLen < 1.0 {
			avgLen = 1.0
		}
	}

	built := &cachedIndex{
		items:       itemMap,
		hitCounts:   hitCounts,
		chunks:      indexed,
		idf:         idf,
		avgBodyLen:  avgLen,
		queryVecs:   make(map[string][]float32, 64),
		queryVecCap: 128,
	}

	if testBeforeCacheCommit != nil {
		testBeforeCacheCommit()
	}

	indexCacheMu.Lock()
	if indexCacheGens[db] == startGen {
		indexCaches[db] = built
	}
	indexCacheMu.Unlock()

	return built, nil
}

func buildQueryTokenWeights(query, translatedQuery string) (map[string]float64, map[string]struct{}) {
	weights := make(map[string]float64)
	skus := make(map[string]struct{})

	qTokens, qSKUs := tokenizeWithSKUs(query)
	for tok := range qTokens {
		weights[tok] = 1.0
	}
	for s := range qSKUs {
		skus[s] = struct{}{}
	}

	if strings.TrimSpace(translatedQuery) != "" {
		tTokens, tSKUs := tokenizeWithSKUs(translatedQuery)
		for tok := range tTokens {
			if prev := weights[tok]; prev < 0.85 {
				weights[tok] = 0.85
			}
		}
		for s := range tSKUs {
			skus[s] = struct{}{}
		}
	}
	return weights, skus
}

func computeLexicalScore(ch indexedChunk, qTokens map[string]float64, qSKUs map[string]struct{}, idf map[string]float64, avgLen float64) (lexScore float64, skuBonus float64) {
	if len(qTokens) == 0 && len(qSKUs) == 0 {
		return 0, 0
	}

	// Exact SKU / alphanumeric model bonus
	skuHits := 0
	for s := range qSKUs {
		if _, ok := ch.SKUTokens[s]; ok {
			skuHits++
		}
	}
	if skuHits > 0 {
		skuBonus = 0.25
		if skuHits > 1 {
			skuBonus = 0.32
		}
	}

	if len(qTokens) == 0 {
		return 0, skuBonus
	}

	const k1 = 1.2
	const b = 0.5
	docLenRatio := float64(ch.BodyLen) / avgLen
	if docLenRatio <= 0 {
		docLenRatio = 1.0
	}

	var matchedMass, totalMass float64
	for tok, qW := range qTokens {
		tokIDF := idf[tok]
		if tokIDF <= 0.1 {
			tokIDF = 0.5
		}
		termWeight := qW * tokIDF
		totalMass += termWeight

		metaTF := float64(ch.MetaTokens[tok])
		bodyTF := float64(ch.BodyTokens[tok])
		combinedTF := metaTF*2.5 + bodyTF*1.0
		if combinedTF > 0 {
			tfSat := (combinedTF * (k1 + 1.0)) / (combinedTF + k1*(1.0-b+b*docLenRatio))
			// Normalize tfSat (~0..2.2) into [0..1] contribution weighted by termWeight
			normSat := tfSat / 1.8
			if normSat > 1.0 {
				normSat = 1.0
			}
			matchedMass += termWeight * normSat
		}
	}

	if totalMass <= 0 {
		return 0, skuBonus
	}
	lexScore = matchedMass / totalMass
	if lexScore > 1.0 {
		lexScore = 1.0
	}
	return lexScore, skuBonus
}

// tokenizeWithSKUs extracts lowercase Latin/numeric tokens, CJK phrases/bigrams, and alphanumeric SKU tokens.
func tokenizeWithSKUs(text string) (map[string]int, map[string]struct{}) {
	tokens := make(map[string]int)
	skus := make(map[string]struct{})

	runes := []rune(strings.ToLower(text))
	var latinBuf []rune
	var hanBuf []rune

	flushLatin := func() {
		if len(latinBuf) == 0 {
			return
		}
		tok := string(latinBuf)
		latinBuf = latinBuf[:0]
		if len(tok) < 2 && !isAllDigits(tok) {
			return
		}
		if isStopLatin(tok) {
			return
		}
		tokens[tok]++
		if hasLetterAndDigit(tok) && len(tok) >= 2 && len(tok) <= 24 {
			skus[tok] = struct{}{}
		}
	}

	flushHan := func() {
		n := len(hanBuf)
		if n == 0 {
			return
		}
		if n == 1 {
			tokens[string(hanBuf)]++
		} else {
			for i := 0; i < n-1; i++ {
				bg := string(hanBuf[i : i+2])
				tokens[bg]++
			}
			if n <= 4 {
				tokens[string(hanBuf)]++
			}
		}
		hanBuf = hanBuf[:0]
	}

	for _, r := range runes {
		switch {
		case unicode.Is(unicode.Han, r):
			flushLatin()
			hanBuf = append(hanBuf, r)
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_':
			flushHan()
			if r == '-' || r == '_' {
				// Keep hyphenated SKU intact in latinBuf only if already started, and also split
				if len(latinBuf) > 0 {
					latinBuf = append(latinBuf, r)
				}
			} else {
				latinBuf = append(latinBuf, r)
			}
		default:
			flushLatin()
			flushHan()
		}
	}
	flushLatin()
	flushHan()

	// Also index clean parts of hyphenated/underscored tokens (e.g. "x-200" -> "x200")
	for tok := range tokens {
		if strings.ContainsAny(tok, "-_") {
			compact := strings.NewReplacer("-", "", "_", "").Replace(tok)
			if len(compact) >= 2 {
				tokens[compact]++
				if hasLetterAndDigit(compact) {
					skus[compact] = struct{}{}
				}
			}
		}
	}

	return tokens, skus
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func hasLetterAndDigit(s string) bool {
	var hasL, hasD bool
	for _, r := range s {
		if r >= 'a' && r <= 'z' {
			hasL = true
		} else if r >= '0' && r <= '9' {
			hasD = true
		}
	}
	return hasL && hasD
}

func isStopLatin(s string) bool {
	switch s {
	case "the", "and", "for", "with", "you", "your", "are", "this", "that", "can", "how", "what", "when", "does", "please", "hello", "hi", "from", "have", "has":
		return true
	default:
		return false
	}
}

func roundScore(v float64) float64 {
	return math.Round(v*10000) / 10000
}

func truncateKnowledgeErr(s string, maxRunes int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxRunes {
		return string(r)
	}
	return string(r[:maxRunes]) + "..."
}

// IndexCoordinator manages asynchronous background embedding index builds with clean shutdown coordination.
type IndexCoordinator struct {
	db             *gorm.DB
	mu             sync.Mutex
	running        bool
	rescanPending  bool
	rescanForceAll bool
	latestCfg      EmbedConfig
	total          int
	processed      int
	succeeded      int
	failed         int
	lastError      string
	model          string
	startedAt      *time.Time
	finishedAt     *time.Time
	cancelFn       context.CancelFunc
	closed         bool
	wg             sync.WaitGroup
}

// NewIndexCoordinator creates a background embedding coordinator bound to db.
func NewIndexCoordinator(db *gorm.DB) *IndexCoordinator {
	return &IndexCoordinator{db: db}
}

// Status returns a snapshot of the current or most recent reindex job.
func (c *IndexCoordinator) Status() ReindexStatus {
	if c == nil {
		return ReindexStatus{}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return ReindexStatus{
		Running:    c.running,
		Total:      c.total,
		Processed:  c.processed,
		Succeeded:  c.succeeded,
		Failed:     c.failed,
		LastError:  c.lastError,
		Model:      c.model,
		StartedAt:  c.startedAt,
		FinishedAt: c.finishedAt,
	}
}

func (c *IndexCoordinator) findPendingItemIDs(modelName string, forceAll bool) ([]uint, error) {
	var items []model.KnowledgeItem
	q := c.db.Select("id").Where("enabled = ?", true)
	if !forceAll {
		q = q.Where("(embed_status IN ? OR COALESCE(embed_model, '') != ?)", []string{
			model.KnowledgeEmbedNone,
			model.KnowledgeEmbedPending,
			model.KnowledgeEmbedFailed,
		}, modelName)
	}
	if err := q.Order("id asc").Find(&items).Error; err != nil {
		return nil, err
	}
	ids := make([]uint, len(items))
	for i, it := range items {
		ids[i] = it.ID
	}
	return ids, nil
}

// TriggerReindex starts an asynchronous background job to compute missing or outdated item embeddings.
func (c *IndexCoordinator) TriggerReindex(embedCfg EmbedConfig, forceAll bool) (started bool, queued int, err error) {
	if c == nil || c.db == nil {
		return false, 0, errors.New("indexer unavailable")
	}
	if !embedCfg.IsActive() {
		return false, 0, errors.New("向量模型未启用，请先配置接口地址与模型名称")
	}

	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return false, 0, errors.New("indexer closed")
	}
	if c.running {
		c.rescanPending = true
		c.latestCfg = embedCfg
		if forceAll {
			c.rescanForceAll = true
		}
		q := c.total - c.processed
		if q < 1 {
			q = 1
		}
		c.mu.Unlock()
		return false, q, nil
	}

	modelName := strings.TrimSpace(embedCfg.Model)
	itemIDs, err := c.findPendingItemIDs(modelName, forceAll)
	if err != nil {
		c.mu.Unlock()
		return false, 0, err
	}
	if len(itemIDs) == 0 {
		c.mu.Unlock()
		return false, 0, nil
	}

	ctx, cancel := context.WithCancel(context.Background())
	now := time.Now()
	c.running = true
	c.rescanPending = false
	c.rescanForceAll = false
	c.latestCfg = embedCfg
	c.total = len(itemIDs)
	c.processed = 0
	c.succeeded = 0
	c.failed = 0
	c.lastError = ""
	c.model = modelName
	c.startedAt = &now
	c.finishedAt = nil
	c.cancelFn = cancel
	c.wg.Add(1)
	c.mu.Unlock()

	go func(curIDs []uint, curCfg EmbedConfig) {
		defer c.wg.Done()
		defer cancel()

		for {
			for _, id := range curIDs {
				if ctx.Err() != nil {
					break
				}
				err := ReindexSingleItem(ctx, c.db, curCfg, id)
				c.mu.Lock()
				c.processed++
				if err != nil {
					c.failed++
					c.lastError = truncateKnowledgeErr(err.Error(), 240)
				} else {
					c.succeeded++
				}
				c.mu.Unlock()
			}

			InvalidateCache(c.db)

			c.mu.Lock()
			if !c.closed && ctx.Err() == nil && c.rescanPending {
				nextCfg := c.latestCfg
				nextForce := c.rescanForceAll
				c.rescanPending = false
				c.rescanForceAll = false
				nextModel := strings.TrimSpace(nextCfg.Model)
				nextIDs, scanErr := c.findPendingItemIDs(nextModel, nextForce)
				if scanErr == nil && len(nextIDs) > 0 {
					c.total += len(nextIDs)
					c.model = nextModel
					curIDs = nextIDs
					curCfg = nextCfg
					c.mu.Unlock()
					continue
				}
			}

			doneAt := time.Now()
			c.running = false
			c.rescanPending = false
			c.rescanForceAll = false
			c.finishedAt = &doneAt
			c.cancelFn = nil
			c.mu.Unlock()
			break
		}
	}(itemIDs, embedCfg)

	return true, len(itemIDs), nil
}

// Close cancels any running background embedding job and waits until all database access has stopped.
func (c *IndexCoordinator) Close() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.closed = true
	if c.cancelFn != nil {
		c.cancelFn()
	}
	c.mu.Unlock()
	c.wg.Wait()
}
