package server

import (
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/sindinyellow/sealo/internal/core/ai"
	"github.com/sindinyellow/sealo/internal/core/auth"
	"github.com/sindinyellow/sealo/internal/core/knowledge"
	"github.com/sindinyellow/sealo/internal/model"
)

const maxKnowledgeImportBytes = 5 << 20 // 5 MB

type knowledgeCategoryView struct {
	model.KnowledgeCategory
	ItemCount int64 `json:"item_count"`
}

func (s *Server) handleKnowledgeOverview(c *gin.Context) {
	knowledge.EnsureDefaultCategories(s.db)

	var cats []model.KnowledgeCategory
	s.db.Order("sort_order asc, id asc").Find(&cats)

	var items []model.KnowledgeItem
	s.db.Select("id, category, enabled, chunk_count, embed_status, hit_count").Find(&items)

	catCounts := make(map[string]int64)
	var totalItems, enabledItems, totalChunks, embeddedItems, failedItems, pendingItems, totalHits int64
	for _, it := range items {
		totalItems++
		catCounts[it.Category]++
		totalChunks += int64(it.ChunkCount)
		totalHits += it.HitCount
		if it.Enabled {
			enabledItems++
		}
		switch it.EmbedStatus {
		case model.KnowledgeEmbedReady:
			embeddedItems++
		case model.KnowledgeEmbedFailed:
			failedItems++
		case model.KnowledgeEmbedPending:
			pendingItems++
		}
	}

	catViews := make([]knowledgeCategoryView, 0, len(cats))
	knownCats := make(map[string]struct{}, len(cats))
	for _, ct := range cats {
		knownCats[ct.Name] = struct{}{}
		catViews = append(catViews, knowledgeCategoryView{
			KnowledgeCategory: ct,
			ItemCount:         catCounts[ct.Name],
		})
	}
	for catName, cnt := range catCounts {
		if _, ok := knownCats[catName]; !ok && strings.TrimSpace(catName) != "" {
			catViews = append(catViews, knowledgeCategoryView{
				KnowledgeCategory: model.KnowledgeCategory{Name: catName, Color: "slate"},
				ItemCount:         cnt,
			})
		}
	}

	aiCfg := ai.LoadConfig(s.db)
	embedCfg := aiCfg.ToEmbedConfig()

	c.JSON(http.StatusOK, gin.H{
		"stats": gin.H{
			"total_items":    totalItems,
			"enabled_items":  enabledItems,
			"total_chunks":   totalChunks,
			"embedded_items": embeddedItems,
			"failed_items":   failedItems,
			"pending_items":  pendingItems,
			"total_hits":     totalHits,
		},
		"categories":      catViews,
		"reindex":         s.kbIndexer.Status(),
		"embedding_ready": embedCfg.IsActive(),
		"embedding_model": embedCfg.Model,
	})
}

type createKnowledgeCategoryReq struct {
	Name  string `json:"name" binding:"required"`
	Color string `json:"color"`
}

func (s *Server) handleCreateKnowledgeCategory(c *gin.Context) {
	var req createKnowledgeCategoryReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请输入分类名称"})
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "分类名称不能为空"})
		return
	}
	if runes := []rune(name); len(runes) > 64 {
		name = string(runes[:64])
	}

	var dup int64
	s.db.Model(&model.KnowledgeCategory{}).Where("name = ?", name).Count(&dup)
	if dup > 0 {
		c.JSON(http.StatusConflict, gin.H{"error": fmt.Sprintf("分类「%s」已存在", name)})
		return
	}

	var maxSort int
	_ = s.db.Model(&model.KnowledgeCategory{}).Select("COALESCE(MAX(sort_order), 0)").Scan(&maxSort).Error

	cat := model.KnowledgeCategory{
		Name:      name,
		Color:     model.NormalizeDictColor(req.Color),
		SortOrder: maxSort + 1,
	}
	if err := s.db.Create(&cat).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "创建分类失败"})
		return
	}
	c.JSON(http.StatusCreated, gin.H{"category": cat})
}

type updateKnowledgeCategoryReq struct {
	Name  *string `json:"name"`
	Color *string `json:"color"`
}

func (s *Server) handleUpdateKnowledgeCategory(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的分类 ID"})
		return
	}

	var cat model.KnowledgeCategory
	if err := s.db.First(&cat, id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "分类不存在"})
		return
	}

	var req updateKnowledgeCategoryReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请求参数错误"})
		return
	}

	oldName := cat.Name
	newName := oldName
	if req.Name != nil {
		clean := strings.TrimSpace(*req.Name)
		if clean == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "分类名称不能为空"})
			return
		}
		if runes := []rune(clean); len(runes) > 64 {
			clean = string(runes[:64])
		}
		if clean != oldName {
			var dup int64
			s.db.Model(&model.KnowledgeCategory{}).Where("name = ? AND id != ?", clean, cat.ID).Count(&dup)
			if dup > 0 {
				c.JSON(http.StatusConflict, gin.H{"error": fmt.Sprintf("分类「%s」已存在", clean)})
				return
			}
			newName = clean
		}
	}
	if req.Color != nil {
		cat.Color = model.NormalizeDictColor(*req.Color)
	}
	cat.Name = newName
	cat.UpdatedAt = time.Now()

	if err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(&cat).Error; err != nil {
			return err
		}
		if newName != oldName {
			if err := tx.Model(&model.KnowledgeItem{}).Where("category = ?", oldName).Updates(map[string]any{
				"category": newName,
				"version":  gorm.Expr("COALESCE(version, 0) + 1"),
			}).Error; err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "更新分类失败"})
		return
	}

	if newName != oldName {
		knowledge.InvalidateCache(s.db)
	}
	c.JSON(http.StatusOK, gin.H{"category": cat})
}

func (s *Server) handleDeleteKnowledgeCategory(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的分类 ID"})
		return
	}

	var cat model.KnowledgeCategory
	if err := s.db.First(&cat, id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "分类不存在"})
		return
	}
	if cat.Name == "默认分类" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "「默认分类」用于兜底归集，不可删除"})
		return
	}

	var movedCount int64
	if err := s.db.Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&model.KnowledgeItem{}).Where("category = ?", cat.Name).Updates(map[string]any{
			"category": "默认分类",
			"version":  gorm.Expr("COALESCE(version, 0) + 1"),
		})
		if res.Error != nil {
			return res.Error
		}
		movedCount = res.RowsAffected
		if movedCount > 0 {
			var defCat model.KnowledgeCategory
			if err := tx.Where("name = ?", "默认分类").Limit(1).Find(&defCat).Error; err == nil && defCat.ID == 0 {
				var maxSort int
				_ = tx.Model(&model.KnowledgeCategory{}).Select("COALESCE(MAX(sort_order), 0)").Scan(&maxSort).Error
				now := time.Now()
				_ = tx.Create(&model.KnowledgeCategory{
					Name:      "默认分类",
					Color:     "slate",
					SortOrder: maxSort + 1,
					CreatedAt: now,
					UpdatedAt: now,
				}).Error
			}
		}
		return tx.Delete(&model.KnowledgeCategory{}, cat.ID).Error
	}); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "删除分类失败"})
		return
	}

	knowledge.InvalidateCache(s.db)
	c.JSON(http.StatusOK, gin.H{"deleted": true, "moved_items": movedCount})
}

func (s *Server) handleListKnowledgeItems(c *gin.Context) {
	q := s.db.Model(&model.KnowledgeItem{})
	if cat := strings.TrimSpace(c.Query("category")); cat != "" && cat != "all" {
		q = q.Where("category = ?", cat)
	}
	if itemType := strings.TrimSpace(c.Query("item_type")); itemType != "" && itemType != "all" {
		q = q.Where("item_type = ?", knowledge.NormalizeItemType(itemType))
	}
	if embedStatus := strings.TrimSpace(c.Query("embed_status")); embedStatus != "" && embedStatus != "all" {
		q = q.Where("embed_status = ?", embedStatus)
	}
	if enabledRaw := strings.TrimSpace(c.Query("enabled")); enabledRaw == "true" || enabledRaw == "false" {
		q = q.Where("enabled = ?", enabledRaw == "true")
	}
	if kw := strings.TrimSpace(c.Query("q")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("(title LIKE ? OR aliases LIKE ? OR keywords LIKE ? OR content LIKE ?)", like, like, like, like)
	}

	var items []model.KnowledgeItem
	q.Order("updated_at desc, id desc").Find(&items)
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (s *Server) handleGetKnowledgeItem(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的知识条目 ID"})
		return
	}
	var item model.KnowledgeItem
	if err := s.db.First(&item, id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "知识条目不存在"})
		return
	}
	var chunks []model.KnowledgeChunk
	s.db.Where("item_id = ?", item.ID).Order("chunk_index asc").Find(&chunks)
	c.JSON(http.StatusOK, gin.H{
		"item":   item,
		"chunks": chunks,
	})
}

type upsertKnowledgeItemReq struct {
	ItemType string `json:"item_type"`
	Category string `json:"category"`
	Title    string `json:"title" binding:"required"`
	Aliases  string `json:"aliases"`
	Keywords string `json:"keywords"`
	Content  string `json:"content" binding:"required"`
	Enabled  *bool  `json:"enabled"`
}

func (s *Server) handleCreateKnowledgeItem(c *gin.Context) {
	var req upsertKnowledgeItemReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请完整填写知识标题（或标准问）与答案正文"})
		return
	}
	user := auth.CurrentUser(c)
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}

	embedCfg := ai.LoadConfig(s.db).ToEmbedConfig()
	item, err := knowledge.SaveItemWithChunks(c.Request.Context(), s.db, embedCfg, model.KnowledgeItem{
		ItemType:        req.ItemType,
		Category:        req.Category,
		Title:           req.Title,
		Aliases:         req.Aliases,
		Keywords:        req.Keywords,
		Content:         req.Content,
		Enabled:         enabled,
		UpdatedByUserID: &user.ID,
	}, true)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, gin.H{"item": item})
}

func (s *Server) handleUpdateKnowledgeItem(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的知识条目 ID"})
		return
	}
	var existing model.KnowledgeItem
	if err := s.db.First(&existing, id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "知识条目不存在"})
		return
	}
	var req upsertKnowledgeItemReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请完整填写知识标题（或标准问）与答案正文"})
		return
	}

	user := auth.CurrentUser(c)
	if strings.TrimSpace(req.ItemType) != "" {
		existing.ItemType = req.ItemType
	}
	if strings.TrimSpace(req.Category) != "" {
		existing.Category = req.Category
	}
	existing.Title = req.Title
	existing.Aliases = req.Aliases
	existing.Keywords = req.Keywords
	existing.Content = req.Content
	if req.Enabled != nil {
		existing.Enabled = *req.Enabled
	}
	existing.UpdatedByUserID = &user.ID

	embedCfg := ai.LoadConfig(s.db).ToEmbedConfig()
	updated, err := knowledge.SaveItemWithChunks(c.Request.Context(), s.db, embedCfg, existing, true)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"item": updated})
}

type toggleKnowledgeItemReq struct {
	Enabled *bool `json:"enabled"`
}

func (s *Server) handleToggleKnowledgeItem(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的知识条目 ID"})
		return
	}
	var req toggleKnowledgeItemReq
	if err := c.ShouldBindJSON(&req); err != nil || req.Enabled == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "参数错误"})
		return
	}
	var item model.KnowledgeItem
	if err := s.db.First(&item, id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "知识条目不存在"})
		return
	}
	if err := s.db.Model(&item).Updates(map[string]any{
		"enabled":    *req.Enabled,
		"version":    gorm.Expr("COALESCE(version, 0) + 1"),
		"updated_at": time.Now(),
	}).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "状态更新失败"})
		return
	}
	item.Enabled = *req.Enabled
	knowledge.InvalidateCache(s.db)

	if item.Enabled {
		embedCfg := ai.LoadConfig(s.db).ToEmbedConfig()
		if embedCfg.IsActive() && (item.EmbedStatus != model.KnowledgeEmbedReady || item.EmbedModel != embedCfg.Model) {
			_, _, _ = s.kbIndexer.TriggerReindex(embedCfg, false)
		}
	}
	c.JSON(http.StatusOK, gin.H{"item": item})
}

func (s *Server) handleDeleteKnowledgeItem(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的知识条目 ID"})
		return
	}
	if err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("item_id = ?", id).Delete(&model.KnowledgeChunk{}).Error; err != nil {
			return err
		}
		return tx.Delete(&model.KnowledgeItem{}, id).Error
	}); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "删除失败"})
		return
	}
	knowledge.InvalidateCache(s.db)
	c.JSON(http.StatusOK, gin.H{"deleted": true})
}

type batchDeleteKnowledgeReq struct {
	IDs []uint `json:"ids" binding:"required"`
}

func (s *Server) handleBatchDeleteKnowledgeItems(c *gin.Context) {
	var req batchDeleteKnowledgeReq
	if err := c.ShouldBindJSON(&req); err != nil || len(req.IDs) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请选择要删除的知识条目"})
		return
	}
	if err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("item_id IN ?", req.IDs).Delete(&model.KnowledgeChunk{}).Error; err != nil {
			return err
		}
		return tx.Where("id IN ?", req.IDs).Delete(&model.KnowledgeItem{}).Error
	}); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "批量删除失败"})
		return
	}
	knowledge.InvalidateCache(s.db)
	c.JSON(http.StatusOK, gin.H{"deleted_count": len(req.IDs)})
}

type importKnowledgeJSONReq struct {
	Filename        string `json:"filename"`
	Content         string `json:"content"`
	DefaultCategory string `json:"default_category"`
}

func (s *Server) handleImportKnowledge(c *gin.Context) {
	user := auth.CurrentUser(c)
	contentType := strings.ToLower(c.GetHeader("Content-Type"))

	var filename, content, defaultCategory string

	if strings.Contains(contentType, "multipart/form-data") {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxKnowledgeImportBytes+(1<<20))
		if err := c.Request.ParseMultipartForm(maxKnowledgeImportBytes); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "导入文件过大（最大 5MB）或格式错误"})
			return
		}
		defaultCategory = strings.TrimSpace(c.PostForm("default_category"))
		fh, err := c.FormFile("file")
		if err == nil && fh != nil {
			if fh.Size > maxKnowledgeImportBytes {
				c.JSON(http.StatusBadRequest, gin.H{"error": "导入文件不能超过 5MB"})
				return
			}
			f, openErr := fh.Open()
			if openErr != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "读取上传文件失败"})
				return
			}
			rawBytes, readErr := io.ReadAll(io.LimitReader(f, maxKnowledgeImportBytes+1))
			_ = f.Close()
			if readErr != nil || int64(len(rawBytes)) > maxKnowledgeImportBytes {
				c.JSON(http.StatusBadRequest, gin.H{"error": "读取文件内容失败或超出 5MB 限制"})
				return
			}
			filename = fh.Filename
			content = string(rawBytes)
		} else {
			filename = strings.TrimSpace(c.PostForm("filename"))
			content = c.PostForm("content")
		}
	} else {
		var req importKnowledgeJSONReq
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "导入请求格式错误"})
			return
		}
		filename = req.Filename
		content = req.Content
		defaultCategory = req.DefaultCategory
	}

	parsed, err := knowledge.ParseBatchImport(filename, content, defaultCategory)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if len(parsed) > 500 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "单次批量导入最多支持 500 条知识条目，请分批导入"})
		return
	}

	embedCfg := ai.LoadConfig(s.db).ToEmbedConfig()
	saved := make([]model.KnowledgeItem, 0, len(parsed))
	for i := range parsed {
		parsed[i].UpdatedByUserID = &user.ID
		it, saveErr := knowledge.SaveItemWithChunks(c.Request.Context(), s.db, embedCfg, parsed[i], false)
		if saveErr == nil && it != nil {
			saved = append(saved, *it)
		}
	}
	if len(saved) == 0 {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "导入知识入库失败"})
		return
	}

	reindexStarted, queued := false, 0
	if embedCfg.IsActive() {
		reindexStarted, queued, _ = s.kbIndexer.TriggerReindex(embedCfg, false)
	}

	c.JSON(http.StatusCreated, gin.H{
		"imported_count":  len(saved),
		"items":           saved,
		"reindex_started": reindexStarted,
		"reindex_queued":  queued,
	})
}

type reindexKnowledgeReq struct {
	ForceAll bool `json:"force_all"`
}

func (s *Server) handleReindexKnowledge(c *gin.Context) {
	var req reindexKnowledgeReq
	_ = c.ShouldBindJSON(&req)

	embedCfg := ai.LoadConfig(s.db).ToEmbedConfig()
	started, queued, err := s.kbIndexer.TriggerReindex(embedCfg, req.ForceAll)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"started": started,
		"queued":  queued,
		"status":  s.kbIndexer.Status(),
	})
}

type testEmbeddingReq struct {
	BaseURL string `json:"base_url"`
	APIKey  string `json:"api_key"`
	Model   string `json:"model"`
}

func (s *Server) handleTestEmbedding(c *gin.Context) {
	var req testEmbeddingReq
	_ = c.ShouldBindJSON(&req)

	aiCfg := ai.LoadConfig(s.db)
	testCfg := aiCfg.ToEmbedConfig()
	testCfg.Enabled = true

	if b := strings.TrimSpace(req.BaseURL); b != "" {
		if !strings.EqualFold(strings.TrimRight(b, "/"), strings.TrimRight(testCfg.BaseURL, "/")) {
			testCfg.APIKey = ""
		}
		testCfg.BaseURL = b
	}
	if m := strings.TrimSpace(req.Model); m != "" {
		testCfg.Model = m
	}
	if k := strings.TrimSpace(req.APIKey); k != "" {
		testCfg.APIKey = k
	}

	dim, latencyMs, err := knowledge.TestConnection(c.Request.Context(), testCfg)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{
			"ok":         false,
			"error":      err.Error(),
			"latency_ms": latencyMs,
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"ok":         true,
		"dim":        dim,
		"latency_ms": latencyMs,
		"model":      testCfg.Model,
		"message":    fmt.Sprintf("向量接口连通成功！模型 %s，向量维度 %d 维，耗时 %d ms", testCfg.Model, dim, latencyMs),
	})
}

type searchTestKnowledgeReq struct {
	Query    string  `json:"query" binding:"required"`
	Category string  `json:"category"`
	TopK     int     `json:"top_k"`
	MinScore float64 `json:"min_score"`
}

func (s *Server) handleSearchTestKnowledge(c *gin.Context) {
	var req searchTestKnowledgeReq
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.Query) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请输入要测试检索的问题或关键词"})
		return
	}

	aiCfg := ai.LoadConfig(s.db)
	results, mode, err := knowledge.Search(c.Request.Context(), s.db, aiCfg.ToEmbedConfig(), knowledge.SearchRequest{
		Query:     req.Query,
		Category:  req.Category,
		TopK:      req.TopK,
		MinScore:  req.MinScore,
		RecordHit: false,
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if results == nil {
		results = []knowledge.SearchResult{}
	}
	c.JSON(http.StatusOK, gin.H{
		"results":        results,
		"retrieval_mode": mode,
	})
}

func (s *Server) handleKnowledgePlayground(c *gin.Context) {
	var req ai.PlaygroundRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "模拟对话请求参数错误"})
		return
	}
	resp, err := ai.SimulateAutoReplyPlayground(c.Request.Context(), s.db, req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, resp)
}
