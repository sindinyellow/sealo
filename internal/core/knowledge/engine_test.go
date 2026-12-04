package knowledge

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/sindinyellow/sealo/internal/model"
)

func openKnowledgeTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := model.OpenDB("sqlite", filepath.Join(t.TempDir(), "knowledge_test.db"))
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	t.Cleanup(func() {
		InvalidateCache(db)
		_ = model.CloseDB(db)
	})
	return db
}

type blockingEmbedServer struct {
	srv         *httptest.Server
	failNext    atomic.Bool
	blockFirst  atomic.Bool
	enteredCh   chan struct{}
	releaseCh   chan struct{}
	callCounter atomic.Int32
}

func newBlockingEmbedServer() *blockingEmbedServer {
	b := &blockingEmbedServer{
		enteredCh: make(chan struct{}),
		releaseCh: make(chan struct{}),
	}
	b.blockFirst.Store(true)
	b.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Input []string `json:"input"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)

		callNum := b.callCounter.Add(1)
		if callNum == 1 && b.blockFirst.Load() {
			close(b.enteredCh)
			<-b.releaseCh
		}

		w.Header().Set("Content-Type", "application/json")
		if b.failNext.Load() {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error":{"message":"mock embed failure"}}`))
			return
		}
		data := make([]map[string]any, len(req.Input))
		for i := range req.Input {
			vec := []float32{0.8, 0.2, 0.1, float32(callNum) * 0.05}
			data[i] = map[string]any{
				"index":     i,
				"embedding": vec,
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
	}))
	return b
}

func (b *blockingEmbedServer) close() {
	b.srv.Close()
}

func TestReindexSingleItemConcurrencyCAS(t *testing.T) {
	t.Run("concurrent_edit_during_embed_wait_preserves_new_content_and_chunks", func(t *testing.T) {
		for _, failStale := range []bool{false, true} {
			name := "stale_succeeds"
			if failStale {
				name = "stale_fails"
			}
			t.Run(name, func(t *testing.T) {
				db := openKnowledgeTestDB(t)
				bs := newBlockingEmbedServer()
				defer bs.close()
				bs.failNext.Store(failStale)

				item, err := SaveItemWithChunks(context.Background(), db, EmbedConfig{}, model.KnowledgeItem{
					ItemType: model.KnowledgeTypeFAQ,
					Category: "产品与规格",
					Title:    "Old Title",
					Content:  "Old body content V1",
					Enabled:  true,
				}, false)
				if err != nil {
					t.Fatalf("seed item: %v", err)
				}

				embedCfg := EmbedConfig{Enabled: true, BaseURL: bs.srv.URL, Model: "mock-v1"}
				errCh := make(chan error, 1)
				go func() {
					errCh <- ReindexSingleItem(context.Background(), db, embedCfg, item.ID)
				}()

				<-bs.enteredCh

				// Concurrent edit succeeds with fresh embedding & ready status while call 1 is blocked
				bs.failNext.Store(false)
				item.Title = "New Title V2"
				item.Content = "New body content V2"
				updated, err := SaveItemWithChunks(context.Background(), db, embedCfg, *item, true)
				if err != nil {
					t.Fatalf("concurrent update failed: %v", err)
				}
				if updated.EmbedStatus != model.KnowledgeEmbedReady {
					t.Fatalf("expected updated item status ready, got %q", updated.EmbedStatus)
				}

				// Now set desired stale outcome and release the stale ReindexSingleItem call
				bs.failNext.Store(failStale)
				close(bs.releaseCh)
				_ = <-errCh

				var finalItem model.KnowledgeItem
				if err := db.First(&finalItem, item.ID).Error; err != nil {
					t.Fatalf("load final item: %v", err)
				}
				if finalItem.Content != "New body content V2" {
					t.Fatalf("expected new content preserved, got %q", finalItem.Content)
				}
				if finalItem.EmbedStatus != model.KnowledgeEmbedReady || finalItem.EmbedError != "" {
					t.Fatalf("stale reindex overwrote status=%q error=%q", finalItem.EmbedStatus, finalItem.EmbedError)
				}
				var chunks []model.KnowledgeChunk
				db.Where("item_id = ?", item.ID).Find(&chunks)
				if len(chunks) != 1 || chunks[0].ChunkText == "" || chunks[0].ChunkIndex != 0 {
					t.Fatalf("unexpected chunks after stale reindex: %+v", chunks)
				}
				if chunks[0].ChunkText[0] == 0 || !containsSub(chunks[0].ChunkText, "New body content V2") {
					t.Fatalf("stale reindex replaced new chunk text: %q", chunks[0].ChunkText)
				}
			})
		}
	})

	t.Run("concurrent_disable_during_embed_wait_is_not_clobbered", func(t *testing.T) {
		for _, failStale := range []bool{false, true} {
			name := "stale_succeeds"
			if failStale {
				name = "stale_fails"
			}
			t.Run(name, func(t *testing.T) {
				db := openKnowledgeTestDB(t)
				bs := newBlockingEmbedServer()
				defer bs.close()

				item, err := SaveItemWithChunks(context.Background(), db, EmbedConfig{}, model.KnowledgeItem{
					ItemType: model.KnowledgeTypeFAQ,
					Category: "产品与规格",
					Title:    "Disable Target",
					Content:  "Body to disable",
					Enabled:  true,
				}, false)
				if err != nil {
					t.Fatalf("seed item: %v", err)
				}

				embedCfg := EmbedConfig{Enabled: true, BaseURL: bs.srv.URL, Model: "mock-v1"}
				errCh := make(chan error, 1)
				go func() {
					errCh <- ReindexSingleItem(context.Background(), db, embedCfg, item.ID)
				}()

				<-bs.enteredCh

				// Concurrent disable
				if err := db.Model(&model.KnowledgeItem{}).Where("id = ?", item.ID).Updates(map[string]any{
					"enabled": false,
					"version": gorm.Expr("version + 1"),
				}).Error; err != nil {
					t.Fatalf("disable item: %v", err)
				}
				InvalidateCache(db)

				bs.failNext.Store(failStale)
				close(bs.releaseCh)
				_ = <-errCh

				var finalItem model.KnowledgeItem
				db.First(&finalItem, item.ID)
				if finalItem.Enabled {
					t.Fatalf("expected item to remain disabled")
				}
				if finalItem.EmbedStatus != model.KnowledgeEmbedNone {
					t.Fatalf("expected disabled item embed_status to remain 'none', got %q", finalItem.EmbedStatus)
				}
				var chunk model.KnowledgeChunk
				db.Where("item_id = ?", item.ID).First(&chunk)
				if len(chunk.EmbeddingBlob) != 0 || chunk.EmbedModel != "" {
					t.Fatalf("stale reindex wrote vectors onto disabled item chunks")
				}
			})
		}
	})

	t.Run("concurrent_delete_during_embed_wait_leaves_zero_orphan_chunks", func(t *testing.T) {
		for _, failStale := range []bool{false, true} {
			name := "stale_succeeds"
			if failStale {
				name = "stale_fails"
			}
			t.Run(name, func(t *testing.T) {
				db := openKnowledgeTestDB(t)
				bs := newBlockingEmbedServer()
				defer bs.close()

				item, err := SaveItemWithChunks(context.Background(), db, EmbedConfig{}, model.KnowledgeItem{
					ItemType: model.KnowledgeTypeFAQ,
					Category: "产品与规格",
					Title:    "Delete Target",
					Content:  "Body to delete completely",
					Enabled:  true,
				}, false)
				if err != nil {
					t.Fatalf("seed item: %v", err)
				}

				embedCfg := EmbedConfig{Enabled: true, BaseURL: bs.srv.URL, Model: "mock-v1"}
				errCh := make(chan error, 1)
				go func() {
					errCh <- ReindexSingleItem(context.Background(), db, embedCfg, item.ID)
				}()

				<-bs.enteredCh

				// Concurrent delete of item & chunks
				if err := db.Transaction(func(tx *gorm.DB) error {
					if err := tx.Where("item_id = ?", item.ID).Delete(&model.KnowledgeChunk{}).Error; err != nil {
						return err
					}
					return tx.Delete(&model.KnowledgeItem{}, item.ID).Error
				}); err != nil {
					t.Fatalf("delete item: %v", err)
				}
				InvalidateCache(db)

				bs.failNext.Store(failStale)
				close(bs.releaseCh)
				_ = <-errCh

				var itemCnt, chunkCnt int64
				db.Model(&model.KnowledgeItem{}).Where("id = ?", item.ID).Count(&itemCnt)
				db.Model(&model.KnowledgeChunk{}).Where("item_id = ?", item.ID).Count(&chunkCnt)
				if itemCnt != 0 || chunkCnt != 0 {
					t.Fatalf("expected item deleted with 0 orphan chunks, got itemCnt=%d chunkCnt=%d", itemCnt, chunkCnt)
				}
			})
		}
	})
}

func containsSub(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || indexStr(s, sub) >= 0)
}

func indexStr(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

func TestInvalidateCachePreventsStaleLoadRepopulation(t *testing.T) {
	db := openKnowledgeTestDB(t)

	_, err := SaveItemWithChunks(context.Background(), db, EmbedConfig{}, model.KnowledgeItem{
		ItemType: model.KnowledgeTypeFAQ,
		Category: "产品与规格",
		Title:    "OldAlphaProduct",
		Content:  "Legacy specification alphaonly",
		Enabled:  true,
	}, false)
	if err != nil {
		t.Fatalf("seed item: %v", err)
	}

	entered := make(chan struct{})
	release := make(chan struct{})
	testBeforeCacheCommit = func() {
		close(entered)
		<-release
	}
	t.Cleanup(func() { testBeforeCacheCommit = nil })

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, _, _ = Search(context.Background(), db, EmbedConfig{}, SearchRequest{
			Query: "alphaonly",
			TopK:  5,
		})
	}()

	<-entered

	// Concurrent write + InvalidateCache happens AFTER Search read DB and BEFORE loadOrBuildIndex commits to cache!
	testBeforeCacheCommit = nil
	if _, err := SaveItemWithChunks(context.Background(), db, EmbedConfig{}, model.KnowledgeItem{
		ItemType: model.KnowledgeTypeFAQ,
		Category: "产品与规格",
		Title:    "NewBetaProduct",
		Content:  "Fresh specification betaonly",
		Enabled:  true,
	}, false); err != nil {
		t.Fatalf("concurrent insert failed: %v", err)
	}

	close(release)
	wg.Wait()

	// Next Search MUST NOT see stale cache from the first Search; it must find NewBetaProduct!
	results, _, err := Search(context.Background(), db, EmbedConfig{}, SearchRequest{
		Query: "betaonly",
		TopK:  5,
	})
	if err != nil {
		t.Fatalf("search failed: %v", err)
	}
	if len(results) != 1 || results[0].Title != "NewBetaProduct" {
		t.Fatalf("stale index cache defeated concurrent InvalidateCache! results=%+v", results)
	}
}

func TestConcurrentSearchWithRecordHitNoRaceAndAccurateHits(t *testing.T) {
	db := openKnowledgeTestDB(t)
	it, err := SaveItemWithChunks(context.Background(), db, EmbedConfig{}, model.KnowledgeItem{
		ItemType: model.KnowledgeTypeFAQ,
		Category: "产品与规格",
		Title:    "Warranty X200",
		Content:  "X200 comes with a 24 month factory warranty",
		Enabled:  true,
	}, false)
	if err != nil {
		t.Fatalf("seed item: %v", err)
	}

	// Warm cache
	if _, _, err := Search(context.Background(), db, EmbedConfig{}, SearchRequest{Query: "warranty"}); err != nil {
		t.Fatalf("warm search: %v", err)
	}

	const workers = 16
	const iters = 5
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < iters; i++ {
				res, _, err := Search(context.Background(), db, EmbedConfig{}, SearchRequest{
					Query:     "warranty",
					TopK:      3,
					MinScore:  0.05,
					RecordHit: true,
				})
				if err != nil || len(res) != 1 {
					t.Errorf("concurrent search error=%v len=%d", err, len(res))
				}
			}
		}()
	}
	wg.Wait()

	var fresh model.KnowledgeItem
	db.First(&fresh, it.ID)
	if fresh.HitCount != workers*iters {
		t.Fatalf("expected hit_count=%d, got %d (elapsed-free check)", workers*iters, fresh.HitCount)
	}
	_ = time.Second
}

func TestReindexSingleItemLegacyNullColumns(t *testing.T) {
	insertLegacyNullRow := func(t *testing.T, db *gorm.DB, title, content string, nullVersion bool) uint {
		t.Helper()
		stmt := &gorm.Statement{DB: db}
		if err := stmt.Parse(&model.KnowledgeItem{}); err != nil {
			t.Fatalf("parse KnowledgeItem: %v", err)
		}
		table := stmt.Schema.Table
		if nullVersion {
			// Simulate pre-versioning SQLite table where version column was added nullable without NOT NULL
			if err := db.Exec(`DROP TABLE ` + table).Error; err != nil {
				t.Fatalf("drop table: %v", err)
			}
			if err := db.Exec(`CREATE TABLE ` + table + ` (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				item_type TEXT NOT NULL DEFAULT 'faq',
				category TEXT NOT NULL DEFAULT '产品与规格',
				title TEXT NOT NULL,
				aliases TEXT,
				keywords TEXT,
				content TEXT NOT NULL,
				source_name TEXT,
				enabled NUMERIC NOT NULL DEFAULT 1,
				chunk_count INTEGER NOT NULL DEFAULT 0,
				embed_status TEXT NOT NULL DEFAULT 'none',
				embed_model TEXT,
				embed_error TEXT,
				hit_count INTEGER NOT NULL DEFAULT 0,
				last_hit_at DATETIME,
				version INTEGER,
				updated_by_user_id INTEGER,
				created_at DATETIME,
				updated_at DATETIME
			)`).Error; err != nil {
				t.Fatalf("recreate legacy table: %v", err)
			}
		}
		now := time.Now()
		var verArg any = 0
		if nullVersion {
			verArg = nil
		}
		if err := db.Exec(
			`INSERT INTO `+table+` (item_type, category, title, aliases, keywords, content, source_name, enabled, chunk_count, embed_status, embed_model, embed_error, hit_count, version, created_at, updated_at)
			 VALUES (?, ?, ?, NULL, NULL, ?, NULL, ?, 0, ?, NULL, NULL, 0, ?, ?, ?)`,
			model.KnowledgeTypeFAQ, "产品与规格", title, content, true, model.KnowledgeEmbedNone, verArg, now, now,
		).Error; err != nil {
			t.Fatalf("insert legacy null row: %v", err)
		}
		var id uint
		if err := db.Raw(`SELECT last_insert_rowid()`).Scan(&id).Error; err != nil || id == 0 {
			t.Fatalf("fetch inserted id: id=%d err=%v", id, err)
		}
		return id
	}

	t.Run("null_nullable_cols_and_null_version_success_and_failure", func(t *testing.T) {
		for _, nullVer := range []bool{false, true} {
			db := openKnowledgeTestDB(t)
			bs := newBlockingEmbedServer()
			bs.blockFirst.Store(false)
			defer bs.close()

			id := insertLegacyNullRow(t, db, "Legacy NULL FAQ", "Legacy answer with NULL metadata", nullVer)
			embedCfg := EmbedConfig{Enabled: true, BaseURL: bs.srv.URL, Model: "mock-v1"}

			// 1. Success path must update embed_status='ready', version=1, and write chunks
			if err := ReindexSingleItem(context.Background(), db, embedCfg, id); err != nil {
				t.Fatalf("nullVer=%v ReindexSingleItem success path failed: %v", nullVer, err)
			}
			var got model.KnowledgeItem
			if err := db.First(&got, id).Error; err != nil {
				t.Fatalf("load item: %v", err)
			}
			if got.EmbedStatus != model.KnowledgeEmbedReady || got.EmbedModel != "mock-v1" || got.ChunkCount == 0 || got.Version != 1 {
				t.Fatalf("nullVer=%v unexpected item after reindex success: %+v", nullVer, got)
			}
			var chunks []model.KnowledgeChunk
			db.Where("item_id = ?", id).Find(&chunks)
			if len(chunks) != got.ChunkCount || len(chunks[0].EmbeddingBlob) == 0 {
				t.Fatalf("nullVer=%v expected vector chunks written, got %+v", nullVer, chunks)
			}

			// 2. Failure path on a fresh NULL row must persist embed_status='failed' and embed_error
			idFail := insertLegacyNullRow(t, db, "Legacy NULL Fail", "Legacy answer fail", false)
			bs.failNext.Store(true)
			if err := ReindexSingleItem(context.Background(), db, embedCfg, idFail); err == nil {
				t.Fatalf("expected embed failure error")
			}
			var gotFail model.KnowledgeItem
			if err := db.First(&gotFail, idFail).Error; err != nil {
				t.Fatalf("load fail item: %v", err)
			}
			if gotFail.EmbedStatus != model.KnowledgeEmbedFailed || gotFail.EmbedError == "" || gotFail.Version != 1 {
				t.Fatalf("nullVer=%v expected embed_status=failed with embed_error and version=1, got %+v", nullVer, gotFail)
			}
		}
	})

	t.Run("legacy_null_row_still_blocks_stale_concurrent_edit_disable_delete", func(t *testing.T) {
		for _, op := range []string{"edit", "disable", "delete"} {
			t.Run(op, func(t *testing.T) {
				db := openKnowledgeTestDB(t)
				bs := newBlockingEmbedServer()
				defer bs.close()

				id := insertLegacyNullRow(t, db, "Legacy Concurrent "+op, "Initial NULL content", false)
				embedCfg := EmbedConfig{Enabled: true, BaseURL: bs.srv.URL, Model: "mock-v1"}

				errCh := make(chan error, 1)
				go func() {
					errCh <- ReindexSingleItem(context.Background(), db, embedCfg, id)
				}()
				<-bs.enteredCh

				switch op {
				case "edit":
					var cur model.KnowledgeItem
					db.First(&cur, id)
					cur.Content = "Updated content V2"
					if _, err := SaveItemWithChunks(context.Background(), db, EmbedConfig{}, cur, false); err != nil {
						t.Fatalf("concurrent SaveItemWithChunks: %v", err)
					}
				case "disable":
					if err := db.Model(&model.KnowledgeItem{}).Where("id = ?", id).Updates(map[string]any{
						"enabled": false,
						"version": gorm.Expr("COALESCE(version, 0) + 1"),
					}).Error; err != nil {
						t.Fatalf("concurrent disable: %v", err)
					}
				case "delete":
					_ = db.Where("item_id = ?", id).Delete(&model.KnowledgeChunk{}).Error
					_ = db.Delete(&model.KnowledgeItem{}, id).Error
				}

				close(bs.releaseCh)
				_ = <-errCh

				if op == "delete" {
					var itemCnt, chunkCnt int64
					db.Model(&model.KnowledgeItem{}).Where("id = ?", id).Count(&itemCnt)
					db.Model(&model.KnowledgeChunk{}).Where("item_id = ?", id).Count(&chunkCnt)
					if itemCnt != 0 || chunkCnt != 0 {
						t.Fatalf("stale reindex resurrected deleted NULL row or chunks: item=%d chunks=%d", itemCnt, chunkCnt)
					}
					return
				}

				var after model.KnowledgeItem
				db.First(&after, id)
				if after.EmbedStatus == model.KnowledgeEmbedReady {
					t.Fatalf("stale reindex clobbered %s on legacy NULL row: %+v", op, after)
				}
			})
		}
	})
}
