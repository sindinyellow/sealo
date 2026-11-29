package server_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sindinyellow/sealo/internal/config"
	"github.com/sindinyellow/sealo/internal/core/inbox"
	"github.com/sindinyellow/sealo/internal/core/server"
	"github.com/sindinyellow/sealo/internal/core/ws"
	"github.com/sindinyellow/sealo/internal/model"
)

func TestM6WorkbenchTreeQualificationPoolAndFollowUps(t *testing.T) {
	tmpDir := t.TempDir()
	cfg := &config.Config{
		HTTPAddr:   ":0",
		DataDir:    tmpDir,
		DBDriver:   "sqlite",
		DBDSN:      filepath.Join(tmpDir, "m6_sealo.db"),
		WAStoreDSN: filepath.Join(tmpDir, "m6_wa.db"),
		JWTSecret:  "m6-test-secret-key-at-least-32-bytes!!",
	}

	db, err := model.OpenDB(cfg.DBDriver, cfg.DBDSN)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = model.CloseDB(db) })

	srv := server.New(cfg, db)
	t.Cleanup(func() { _ = srv.Close() })
	r := srv.Router()

	// 1. Bootstrap Admin
	initBody, _ := json.Marshal(map[string]string{
		"company_name": "星海厨柜外贸",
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

	// 2. Create two agents with group_name
	createAgent := func(uname, dname, grp string) (uint, string) {
		b, _ := json.Marshal(map[string]string{
			"username":     uname,
			"display_name": dname,
			"password":     "agent123456",
			"role":         "agent",
			"group_name":   grp,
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

	a1ID, a1Header := createAgent("yan", "闫腔", "to C 一组")
	_, a2Header := createAgent("shu", "舒海蓉", "to C 一组")

	// 3. Create Main WABA Channel + Private Channel for Agent 1
	mainCh := model.WAChannel{
		Name:         "公司 API 号 8613800003003",
		ChannelType:  model.ChannelTypeWABAAPI,
		ShareMode:    model.ShareModeMain,
		Status:       model.ChannelStatusOnline,
		CircuitState: model.CircuitClosed,
		DeviceNote:   "SIMULATED",
	}
	db.Create(&mainCh)

	privCh := model.WAChannel{
		Name:         "闫腔个人号",
		ChannelType:  model.ChannelTypePersonalQR,
		ShareMode:    model.ShareModePrivate,
		OwnerUserID:  &a1ID,
		Status:       model.ChannelStatusOnline,
		CircuitState: model.CircuitClosed,
		DeviceNote:   "SIMULATED",
	}
	db.Create(&privCh)

	// 4. Ingest inbound message 2 hours ago so 24h window should have ~22h remaining
	pipe := inbox.NewPipeline(db, ws.NewHub())
	_, contact, err := pipe.IngestMessage(inbox.IngestMsgInput{
		ChannelID: mainCh.ID,
		WAMsgID:   "IN-M6-1",
		PNJID:     "27761456333@s.whatsapp.net",
		PushName:  "Mrs Shezi",
		Direction: "in",
		Source:    "customer",
		Content:   "Good morning I'm looking for the kitchen cabinet.",
		SentAt:    time.Now().Add(-2 * time.Hour),
	})
	if err != nil {
		t.Fatalf("ingest failed: %v", err)
	}
	if contact.OwnerUserID == nil || *contact.OwnerUserID != a1ID {
		t.Fatalf("expected contact assigned to agent1 (%d), got %v", a1ID, contact.OwnerUserID)
	}

	// 5. Verify Agent 2 cannot access Agent 1's owned contact timeline
	req = httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/contacts/%d/timeline", contact.ID), nil)
	req.Header.Set("Authorization", a2Header)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for agent2 on agent1 owned contact, got %d", rec.Code)
	}

	// 6. Agent 1 updates qual_status, ai_takeover, is_pinned, email, and notes
	patchBody, _ := json.Marshal(map[string]any{
		"qual_status": "valid",
		"ai_takeover": true,
		"is_pinned":   true,
		"email":       "shezi@kitchenstudio.co.za",
		"notes":       "工程承包商 · 预计MOQ 500套",
	})
	req = httptest.NewRequest(http.MethodPatch, fmt.Sprintf("/api/v1/contacts/%d", contact.ID), bytes.NewReader(patchBody))
	req.Header.Set("Authorization", a1Header)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("patch contact failed: %d %s", rec.Code, rec.Body.String())
	}

	// Verify GET /api/v1/contacts returns unreplied_minutes >= 115 and last_channel_mode == shared_main
	req = httptest.NewRequest(http.MethodGet, "/api/v1/contacts", nil)
	req.Header.Set("Authorization", a1Header)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("list contacts failed: %d %s", rec.Code, rec.Body.String())
	}
	var listResp struct {
		Contacts []struct {
			ID               uint   `json:"id"`
			UnrepliedMinutes int64  `json:"unreplied_minutes"`
			LastChannelMode  string `json:"last_channel_mode"`
		} `json:"contacts"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &listResp)
	if len(listResp.Contacts) != 1 || listResp.Contacts[0].UnrepliedMinutes < 115 || listResp.Contacts[0].LastChannelMode != model.ShareModeMain {
		t.Fatalf("expected unreplied_minutes >= 115 and last_channel_mode=shared_main, got %+v", listResp.Contacts)
	}

	// 7. Agent 1 adds manual follow-up note & internal whisper note
	fuBody, _ := json.Marshal(map[string]string{
		"content": "客户周日发厨房平面图，优先跟进L型柜方案。",
	})
	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/contacts/%d/followups", contact.ID), bytes.NewReader(fuBody))
	req.Header.Set("Authorization", a1Header)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create followup failed: %d %s", rec.Code, rec.Body.String())
	}

	// Only manual note so far -> last_whisper_id must remain 0
	req = httptest.NewRequest(http.MethodGet, "/api/v1/contacts", nil)
	req.Header.Set("Authorization", a1Header)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	var beforeWhisperContacts struct {
		Contacts []struct {
			ID            uint `json:"id"`
			LastWhisperID uint `json:"last_whisper_id"`
		} `json:"contacts"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &beforeWhisperContacts)
	if len(beforeWhisperContacts.Contacts) != 1 || beforeWhisperContacts.Contacts[0].LastWhisperID != 0 {
		t.Fatalf("expected last_whisper_id=0 when only manual note exists, got %+v", beforeWhisperContacts.Contacts)
	}

	whisperBody, _ := json.Marshal(map[string]string{
		"content":    "@陈总 请审批底价",
		"entry_type": "whisper",
	})
	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/contacts/%d/followups", contact.ID), bytes.NewReader(whisperBody))
	req.Header.Set("Authorization", a1Header)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create whisper followup failed: %d %s", rec.Code, rec.Body.String())
	}
	var whisperResp struct {
		FollowUp model.ContactFollowUp `json:"follow_up"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &whisperResp)
	if whisperResp.FollowUp.EntryType != "whisper" {
		t.Fatalf("expected whisper entry_type, got %+v", whisperResp.FollowUp)
	}

	// Verify /api/v1/contacts surfaces latest whisper metadata
	req = httptest.NewRequest(http.MethodGet, "/api/v1/contacts", nil)
	req.Header.Set("Authorization", bossHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("list contacts for boss failed: %d %s", rec.Code, rec.Body.String())
	}
	var afterWhisperContacts struct {
		Contacts []struct {
			ID                  uint   `json:"id"`
			LastWhisperID       uint   `json:"last_whisper_id"`
			LastWhisperAuthorID *uint  `json:"last_whisper_author_id"`
			LastWhisperAuthor   string `json:"last_whisper_author"`
			LastWhisperPreview  string `json:"last_whisper_preview"`
		} `json:"contacts"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &afterWhisperContacts)
	if len(afterWhisperContacts.Contacts) != 1 {
		t.Fatalf("expected 1 contact, got %+v", afterWhisperContacts.Contacts)
	}
	wc := afterWhisperContacts.Contacts[0]
	if wc.LastWhisperID != whisperResp.FollowUp.ID ||
		wc.LastWhisperAuthorID == nil || *wc.LastWhisperAuthorID != a1ID ||
		wc.LastWhisperAuthor != "闫腔" ||
		wc.LastWhisperPreview != "@陈总 请审批底价" {
		t.Fatalf("unexpected whisper metadata on contact list: %+v", wc)
	}

	// 8. Check timeline returns follow_ups (system + manual + whisper), notes & 24h channel_windows
	req = httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/contacts/%d/timeline", contact.ID), nil)
	req.Header.Set("Authorization", a1Header)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("timeline failed: %d %s", rec.Code, rec.Body.String())
	}
	var tlResp struct {
		Contact        model.Contact           `json:"contact"`
		FollowUps      []model.ContactFollowUp `json:"follow_ups"`
		ChannelWindows []struct {
			ChannelID          uint  `json:"channel_id"`
			HasInbound         bool  `json:"has_inbound"`
			WindowRemainingSec int64 `json:"window_remaining_sec"`
		} `json:"channel_windows"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &tlResp)
	if tlResp.Contact.QualStatus != model.QualValid || !tlResp.Contact.AITakeover || !tlResp.Contact.IsPinned {
		t.Fatalf("expected updated qual/ai/pin flags, got %+v", tlResp.Contact)
	}
	if tlResp.Contact.Notes != "工程承包商 · 预计MOQ 500套" {
		t.Fatalf("expected saved contact notes, got %q", tlResp.Contact.Notes)
	}
	if len(tlResp.FollowUps) < 4 {
		t.Fatalf("expected >= 4 follow-up records (qual + ai + manual + whisper), got %d", len(tlResp.FollowUps))
	}
	foundMainWindow := false
	for _, cw := range tlResp.ChannelWindows {
		if cw.ChannelID == mainCh.ID && cw.HasInbound && cw.WindowRemainingSec > 20*3600 && cw.WindowRemainingSec <= 22*3600+60 {
			foundMainWindow = true
		}
	}
	if !foundMainWindow {
		t.Fatalf("expected ~22h remaining window on mainCh, got %+v", tlResp.ChannelWindows)
	}

	// Check /api/v1/inbox/tree for Agent 1 shows mine=1 and ai_takeover=1
	req = httptest.NewRequest(http.MethodGet, "/api/v1/inbox/tree", nil)
	req.Header.Set("Authorization", a1Header)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	var a1Tree struct {
		PoolCounts struct {
			Mine       int64 `json:"mine"`
			AITakeover int64 `json:"ai_takeover"`
		} `json:"pool_counts"`
		Admins []struct {
			UserID      uint   `json:"user_id"`
			DisplayName string `json:"display_name"`
		} `json:"admins"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &a1Tree)
	if a1Tree.PoolCounts.Mine != 1 || a1Tree.PoolCounts.AITakeover != 1 {
		t.Fatalf("expected mine=1 and ai_takeover=1 for agent1, got %+v", a1Tree.PoolCounts)
	}
	if len(a1Tree.Admins) != 1 || a1Tree.Admins[0].UserID == 0 || a1Tree.Admins[0].DisplayName != "陈总" {
		t.Fatalf("expected active admin brief in /api/v1/inbox/tree for agent1, got %+v", a1Tree.Admins)
	}

	// 9. Agent 1 releases contact back to public pool -> owner_user_id becomes nil -> tree shows pool_unassigned=1
	relBody, _ := json.Marshal(map[string]string{"action": "release"})
	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/contacts/%d/pool", contact.ID), bytes.NewReader(relBody))
	req.Header.Set("Authorization", a1Header)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("release to pool failed: %d %s", rec.Code, rec.Body.String())
	}

	// Verify DB owner_user_id is actually nil
	var reloaded model.Contact
	_ = db.First(&reloaded, contact.ID).Error
	if reloaded.OwnerUserID != nil {
		t.Fatalf("expected owner_user_id=nil after release, got %v", *reloaded.OwnerUserID)
	}

	// Verify /api/v1/inbox/tree as Admin sees all seats & pool_unassigned=1
	req = httptest.NewRequest(http.MethodGet, "/api/v1/inbox/tree", nil)
	req.Header.Set("Authorization", bossHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("inbox tree failed: %d %s", rec.Code, rec.Body.String())
	}
	var treeResp struct {
		PoolCounts struct {
			All            int64 `json:"all"`
			PoolUnassigned int64 `json:"pool_unassigned"`
		} `json:"pool_counts"`
		Seats []struct {
			UserID               uint   `json:"user_id"`
			GroupName            string `json:"group_name"`
			PrivateChannelOnline bool   `json:"private_channel_online"`
		} `json:"seats"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &treeResp)
	if treeResp.PoolCounts.All != 1 || treeResp.PoolCounts.PoolUnassigned != 1 {
		t.Fatalf("unexpected pool counts after release: %+v", treeResp.PoolCounts)
	}
	if len(treeResp.Seats) != 3 {
		t.Fatalf("expected 3 active seats visible to admin, got %d", len(treeResp.Seats))
	}

	// Verify /api/v1/inbox/tree as Agent 2 only returns self seat
	req = httptest.NewRequest(http.MethodGet, "/api/v1/inbox/tree", nil)
	req.Header.Set("Authorization", a2Header)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	var a2Tree struct {
		Seats []any `json:"seats"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &a2Tree)
	if len(a2Tree.Seats) != 1 {
		t.Fatalf("expected agent2 to see only 1 self seat, got %d", len(a2Tree.Seats))
	}

	// 10. Agent 2 claims the released pool contact!
	claimBody, _ := json.Marshal(map[string]string{"action": "claim"})
	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/contacts/%d/pool", contact.ID), bytes.NewReader(claimBody))
	req.Header.Set("Authorization", a2Header)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("agent2 claim failed: %d %s", rec.Code, rec.Body.String())
	}

	// Now Agent 1 must get 403 Forbidden since Agent 2 owns it!
	req = httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/contacts/%d/timeline", contact.ID), nil)
	req.Header.Set("Authorization", a1Header)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for agent1 after agent2 claimed contact, got %d", rec.Code)
	}

	// 11. Agent 2 sends outbound reply with quote_preview and verifies it appears in timeline
	sendQuoteBody, _ := json.Marshal(map[string]any{
		"channel_id":    mainCh.ID,
		"content":       "Sure, we have solid oak & lacquered cabinet finishes ready.",
		"quote_preview": "Good morning I'm looking for the kitchen cabinet.",
	})
	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/contacts/%d/messages", contact.ID), bytes.NewReader(sendQuoteBody))
	req.Header.Set("Authorization", a2Header)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("send message with quote_preview failed: %d %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/contacts/%d/timeline", contact.ID), nil)
	req.Header.Set("Authorization", a2Header)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	var a2TL struct {
		Messages []model.Message `json:"messages"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &a2TL)
	foundQuote := false
	for _, m := range a2TL.Messages {
		if m.QuotePreview == "Good morning I'm looking for the kitchen cabinet." {
			foundQuote = true
			break
		}
	}
	if !foundQuote {
		t.Fatalf("expected quote_preview preserved in timeline messages, got %+v", a2TL.Messages)
	}
}

func TestContactPoolMoveTransitions(t *testing.T) {
	tmpDir := t.TempDir()
	cfg := &config.Config{
		HTTPAddr:   ":0",
		DataDir:    tmpDir,
		DBDriver:   "sqlite",
		DBDSN:      filepath.Join(tmpDir, "m6_pool_move.db"),
		WAStoreDSN: filepath.Join(tmpDir, "m6_pool_move_wa.db"),
		JWTSecret:  "m6-pool-move-secret-key-at-least-32-bytes!!",
	}

	db, err := model.OpenDB(cfg.DBDriver, cfg.DBDSN)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = model.CloseDB(db) })

	srv := server.New(cfg, db)
	t.Cleanup(func() { _ = srv.Close() })
	r := srv.Router()

	// Bootstrap admin & create one agent
	initBody, _ := json.Marshal(map[string]string{
		"company_name": "海风外贸",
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

	agentReqBody, _ := json.Marshal(map[string]string{
		"username":     "agent1",
		"display_name": "张三",
		"password":     "agent123456",
		"role":         "agent",
		"group_name":   "一线销售组",
	})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/users", bytes.NewReader(agentReqBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", bossHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create user failed: %d %s", rec.Code, rec.Body.String())
	}
	var uResp struct {
		User model.User `json:"user"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &uResp)
	a1ID := uResp.User.ID

	loginBody, _ := json.Marshal(map[string]string{"username": "agent1", "password": "agent123456"})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(loginBody))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	var loginResp struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &loginResp)
	a1Header := "Bearer " + loginResp.Token

	mainCh := model.WAChannel{
		Name:         "主号 8613300001111",
		ChannelType:  model.ChannelTypeWABAAPI,
		ShareMode:    model.ShareModeMain,
		Status:       model.ChannelStatusOnline,
		CircuitState: model.CircuitClosed,
		DeviceNote:   "SIMULATED",
	}
	db.Create(&mainCh)

	pipe := inbox.NewPipeline(db, ws.NewHub())
	_, contact, err := pipe.IngestMessage(inbox.IngestMsgInput{
		ChannelID: mainCh.ID,
		WAMsgID:   "IN-POOL-1",
		PNJID:     "14155550101@s.whatsapp.net",
		PushName:  "Alex Buyer",
		Direction: "in",
		Source:    "customer",
		Content:   "Hi, please quote 200 pcs.",
		SentAt:    time.Now(),
	})
	if err != nil {
		t.Fatalf("ingest failed: %v", err)
	}
	if contact.OwnerUserID == nil || *contact.OwnerUserID != a1ID {
		t.Fatalf("expected initial owner %d, got %v", a1ID, contact.OwnerUserID)
	}

	postPool := func(authHeader string, payload map[string]any) {
		t.Helper()
		b, _ := json.Marshal(payload)
		rq := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/contacts/%d/pool", contact.ID), bytes.NewReader(b))
		rq.Header.Set("Authorization", authHeader)
		rq.Header.Set("Content-Type", "application/json")
		rc := httptest.NewRecorder()
		r.ServeHTTP(rc, rq)
		if rc.Code != http.StatusOK {
			t.Fatalf("pool action %v failed: %d %s", payload, rc.Code, rc.Body.String())
		}
	}

	type treePoolCounts struct {
		All            int64 `json:"all"`
		Mine           int64 `json:"mine"`
		PoolUnassigned int64 `json:"pool_unassigned"`
		PoolKey        int64 `json:"pool_key"`
		PoolValid      int64 `json:"pool_valid"`
		PoolNurture    int64 `json:"pool_nurture"`
		PoolInvalid    int64 `json:"pool_invalid"`
	}
	getTree := func(authHeader string) treePoolCounts {
		t.Helper()
		rq := httptest.NewRequest(http.MethodGet, "/api/v1/inbox/tree", nil)
		rq.Header.Set("Authorization", authHeader)
		rc := httptest.NewRecorder()
		r.ServeHTTP(rc, rq)
		if rc.Code != http.StatusOK {
			t.Fatalf("get inbox tree failed: %d %s", rc.Code, rc.Body.String())
		}
		var out struct {
			PoolCounts treePoolCounts `json:"pool_counts"`
		}
		_ = json.Unmarshal(rc.Body.Bytes(), &out)
		return out.PoolCounts
	}

	reloadContact := func() model.Contact {
		t.Helper()
		var ct model.Contact
		if err := db.First(&ct, contact.ID).Error; err != nil {
			t.Fatalf("reload contact failed: %v", err)
		}
		return ct
	}

	// 1. Move to pool_key -> retains owner a1ID, qual=key, pool_key=1, mine=1, pool_unassigned=0
	postPool(a1Header, map[string]any{
		"action":      "move",
		"target_pool": "pool_key",
	})
	ct := reloadContact()
	if ct.OwnerUserID == nil || *ct.OwnerUserID != a1ID || ct.QualStatus != model.QualKey {
		t.Fatalf("expected pool_key to retain owner %d and set qual=key, got owner=%v qual=%q", a1ID, ct.OwnerUserID, ct.QualStatus)
	}
	counts := getTree(a1Header)
	if counts.PoolKey != 1 || counts.Mine != 1 || counts.PoolUnassigned != 0 {
		t.Fatalf("unexpected tree counts after pool_key: %+v", counts)
	}

	// 2. Move to pool_valid -> retains owner a1ID, qual=valid, pool_valid=1, mine=1
	postPool(a1Header, map[string]any{
		"action":      "move",
		"target_pool": "pool_valid",
	})
	ct = reloadContact()
	if ct.OwnerUserID == nil || *ct.OwnerUserID != a1ID || ct.QualStatus != model.QualValid {
		t.Fatalf("expected pool_valid to retain owner %d and set qual=valid, got owner=%v qual=%q", a1ID, ct.OwnerUserID, ct.QualStatus)
	}
	counts = getTree(a1Header)
	if counts.PoolValid != 1 || counts.PoolKey != 0 || counts.Mine != 1 {
		t.Fatalf("unexpected tree counts after pool_valid: %+v", counts)
	}

	// 3. Move unarchived contact to pool_nurture -> retains owner, decoupled from CRM archive & stage, noise-reduced from mine (mine=0)
	origStage := ct.Stage
	postPool(a1Header, map[string]any{
		"action":      "move",
		"target_pool": "pool_nurture",
	})
	ct = reloadContact()
	if ct.OwnerUserID == nil || *ct.OwnerUserID != a1ID || ct.QualStatus != model.QualNurture {
		t.Fatalf("expected pool_nurture default to retain owner %d and set qual=nurture, got owner=%v qual=%q", a1ID, ct.OwnerUserID, ct.QualStatus)
	}
	if ct.IsCRMArchived || ct.Stage != origStage || ct.Stage == "lost" {
		t.Fatalf("expected pool_nurture to stay decoupled from CRM archive and stage=%q, got archived=%v stage=%q", origStage, ct.IsCRMArchived, ct.Stage)
	}
	counts = getTree(a1Header)
	if counts.PoolNurture != 1 || counts.Mine != 0 || counts.PoolUnassigned != 0 {
		t.Fatalf("unexpected tree counts after nurture keep-owner (expected mine=0 noise reduction): %+v", counts)
	}

	// 4. Inbound message from customer in pool_nurture auto-activates back to unprocessed and returns to mine=1
	_, _, err = pipe.IngestMessage(inbox.IngestMsgInput{
		ChannelID: mainCh.ID,
		WAMsgID:   "IN-POOL-REACTIVATE-1",
		PNJID:     "14155550101@s.whatsapp.net",
		PushName:  "Alex Buyer",
		Direction: "in",
		Source:    "customer",
		Content:   "Hello again, we are ready to place the trial order now.",
		SentAt:    time.Now(),
	})
	if err != nil {
		t.Fatalf("inbound reactivation ingest failed: %v", err)
	}
	ct = reloadContact()
	if ct.QualStatus != model.QualUnprocessed {
		t.Fatalf("expected inbound message to auto-activate nurture lead to unprocessed, got %q", ct.QualStatus)
	}
	counts = getTree(a1Header)
	if counts.PoolNurture != 0 || counts.Mine != 1 {
		t.Fatalf("expected pool_nurture=0 and mine=1 after auto-activation, got %+v", counts)
	}
	var sysFollowUps []model.ContactFollowUp
	if err := db.Where("contact_id = ? AND entry_type = ?", contact.ID, "system").Order("id desc").Find(&sysFollowUps).Error; err != nil {
		t.Fatalf("query system follow-ups failed: %v", err)
	}
	foundAutoActivateLog := false
	for _, fu := range sysFollowUps {
		if strings.Contains(fu.Content, "待培育池") && strings.Contains(fu.Content, "激活") {
			foundAutoActivateLog = true
			break
		}
	}
	if !foundAutoActivateLog {
		t.Fatalf("expected system follow-up log for nurture auto-activation, got %+v", sysFollowUps)
	}

	// 5. Move to pool_nurture with release_owner=true -> owner nil, pool_nurture=1, pool_unassigned=0, mine=0; then claim back
	postPool(a1Header, map[string]any{
		"action":        "move",
		"target_pool":   "pool_nurture",
		"release_owner": true,
	})
	ct = reloadContact()
	if ct.OwnerUserID != nil || ct.QualStatus != model.QualNurture {
		t.Fatalf("expected owner nil and qual=nurture when release_owner=true, got owner=%v qual=%q", ct.OwnerUserID, ct.QualStatus)
	}
	counts = getTree(a1Header)
	if counts.PoolNurture != 1 || counts.PoolUnassigned != 0 || counts.Mine != 0 {
		t.Fatalf("unexpected tree counts after nurture release-owner: %+v", counts)
	}
	postPool(a1Header, map[string]any{"action": "claim"})
	ct = reloadContact()
	if ct.OwnerUserID == nil || *ct.OwnerUserID != a1ID || ct.QualStatus != model.QualUnprocessed {
		t.Fatalf("expected claim from nurture to assign owner %d and reset qual=unprocessed, got owner=%v qual=%q", a1ID, ct.OwnerUserID, ct.QualStatus)
	}

	// 6. Move to pool_invalid -> auto releases owner, pool_invalid=1, pool_unassigned=0, mine=0
	postPool(a1Header, map[string]any{
		"action":      "move",
		"target_pool": "pool_invalid",
	})
	ct = reloadContact()
	if ct.OwnerUserID != nil || ct.QualStatus != model.QualInvalid {
		t.Fatalf("expected owner=nil and qual=invalid, got owner=%v qual=%q", ct.OwnerUserID, ct.QualStatus)
	}
	counts = getTree(a1Header)
	if counts.PoolInvalid != 1 || counts.PoolUnassigned != 0 || counts.Mine != 0 {
		t.Fatalf("unexpected tree counts after pool_invalid: %+v", counts)
	}

	// 7. Claim from pool_invalid -> restores owner and resets qual_status to unprocessed
	postPool(a1Header, map[string]any{"action": "claim"})
	ct = reloadContact()
	if ct.OwnerUserID == nil || *ct.OwnerUserID != a1ID || ct.QualStatus != model.QualUnprocessed {
		t.Fatalf("expected claim from invalid to assign owner %d and reset qual=unprocessed, got owner=%v qual=%q", a1ID, ct.OwnerUserID, ct.QualStatus)
	}

	// 8. Move from pool_invalid to pool_unassigned -> resets qual_status to unprocessed and enters pool_unassigned=1
	postPool(a1Header, map[string]any{
		"action":      "move",
		"target_pool": "pool_invalid",
	})
	postPool(a1Header, map[string]any{
		"action":      "move",
		"target_pool": "pool_unassigned",
	})
	ct = reloadContact()
	if ct.OwnerUserID != nil || ct.QualStatus != model.QualUnprocessed {
		t.Fatalf("expected pool_unassigned move to release owner and reset qual=unprocessed, got owner=%v qual=%q", ct.OwnerUserID, ct.QualStatus)
	}
	counts = getTree(a1Header)
	if counts.PoolUnassigned != 1 || counts.PoolInvalid != 0 {
		t.Fatalf("unexpected tree counts after moving invalid -> unassigned: %+v", counts)
	}
}
