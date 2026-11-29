package server_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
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

func TestWhatsAppGroupSupportAndRiskIsolation(t *testing.T) {
	tmpDir := t.TempDir()
	cfg := &config.Config{
		HTTPAddr:   ":0",
		DataDir:    tmpDir,
		DBDriver:   "sqlite",
		DBDSN:      filepath.Join(tmpDir, "wa_group_sealo.db"),
		WAStoreDSN: filepath.Join(tmpDir, "wa_group_wa.db"),
		JWTSecret:  "wa-group-test-secret-key-32-bytes!!",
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
		"company_name": "星海集团",
		"username":     "boss",
		"display_name": "老板",
		"password":     "boss123456",
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/bootstrap/init", bytes.NewReader(initBody))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("bootstrap init failed: %d %s", rec.Code, rec.Body.String())
	}
	var initResp struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &initResp)
	bossHeader := "Bearer " + initResp.Token

	// 2. Create two Agent seats (alice & bob) and login
	createAndLoginAgent := func(username, displayName string) (uint, string) {
		agentBody, _ := json.Marshal(map[string]string{
			"username":     username,
			"display_name": displayName,
			"password":     "agent123456",
			"role":         "agent",
		})
		rq := httptest.NewRequest(http.MethodPost, "/api/v1/users", bytes.NewReader(agentBody))
		rq.Header.Set("Content-Type", "application/json")
		rq.Header.Set("Authorization", bossHeader)
		rc := httptest.NewRecorder()
		r.ServeHTTP(rc, rq)
		if rc.Code != http.StatusCreated {
			t.Fatalf("create agent %s failed: %d %s", username, rc.Code, rc.Body.String())
		}
		var agentCreateResp struct {
			User model.User `json:"user"`
		}
		_ = json.Unmarshal(rc.Body.Bytes(), &agentCreateResp)

		loginBody, _ := json.Marshal(map[string]string{
			"username": username,
			"password": "agent123456",
		})
		rq = httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(loginBody))
		rq.Header.Set("Content-Type", "application/json")
		rc = httptest.NewRecorder()
		r.ServeHTTP(rc, rq)
		if rc.Code != http.StatusOK {
			t.Fatalf("login agent %s failed: %d %s", username, rc.Code, rc.Body.String())
		}
		var loginResp struct {
			Token string `json:"token"`
		}
		_ = json.Unmarshal(rc.Body.Bytes(), &loginResp)
		return agentCreateResp.User.ID, "Bearer " + loginResp.Token
	}

	agentID, agentHeader := createAndLoginAgent("alice", "李娜")
	bobID, bobHeader := createAndLoginAgent("bob", "张三")

	// 3. Create channels: shared_main QR (in group), bound_private QR (in group), bob's bound_private QR, non-member QR, WABA
	mainCh := model.WAChannel{
		Name:         "公司扫码主号",
		ChannelType:  model.ChannelTypePersonalQR,
		ShareMode:    model.ShareModeMain,
		Status:       model.ChannelStatusOnline,
		CircuitState: model.CircuitClosed,
		DeviceNote:   "SIMULATED",
	}
	db.Create(&mainCh)

	privCh := model.WAChannel{
		Name:         "李娜绑定私号",
		ChannelType:  model.ChannelTypePersonalQR,
		ShareMode:    model.ShareModePrivate,
		OwnerUserID:  &agentID,
		Status:       model.ChannelStatusOnline,
		CircuitState: model.CircuitClosed,
		DeviceNote:   "SIMULATED",
	}
	db.Create(&privCh)

	bobPrivCh := model.WAChannel{
		Name:         "张三绑定私号",
		ChannelType:  model.ChannelTypePersonalQR,
		ShareMode:    model.ShareModePrivate,
		OwnerUserID:  &bobID,
		Status:       model.ChannelStatusOnline,
		CircuitState: model.CircuitClosed,
		DeviceNote:   "SIMULATED",
	}
	db.Create(&bobPrivCh)

	unjoinedCh := model.WAChannel{
		Name:         "未入群备号",
		ChannelType:  model.ChannelTypePersonalQR,
		ShareMode:    model.ShareModeMain,
		Status:       model.ChannelStatusOnline,
		CircuitState: model.CircuitClosed,
		DeviceNote:   "SIMULATED",
	}
	db.Create(&unjoinedCh)

	wabaCh := model.WAChannel{
		Name:         "官方WABA号",
		ChannelType:  model.ChannelTypeWABAAPI,
		ShareMode:    model.ShareModeMain,
		Status:       model.ChannelStatusOnline,
		CircuitState: model.CircuitClosed,
		DeviceNote:   "SIMULATED",
	}
	db.Create(&wabaCh)

	pipe := inbox.NewPipeline(db, ws.NewHub())

	// 4. First create a 1-on-1 direct contact with phone +5511987651042 and archive it in CRM
	directMsg, directContact, err := pipe.IngestMessage(inbox.IngestMsgInput{
		ChannelID: mainCh.ID,
		WAMsgID:   "DIRECT-MSG-1",
		PNJID:     "5511987651042@s.whatsapp.net",
		PushName:  "Carlos Mendes",
		Direction: "in",
		Source:    "customer",
		Content:   "Hello from 1-on-1 chat",
		SentAt:    time.Now().Add(-10 * time.Minute),
	})
	if err != nil || directMsg == nil || directContact == nil {
		t.Fatalf("ingest direct message failed: %v", err)
	}
	db.Model(directContact).Update("is_crm_archived", true)

	// 5. Ingest WhatsApp group message from the SAME phone (+5511987651042) inside a legacy group JID containing that phone
	groupJID := "5511987651042-1700000088@g.us"
	grpMsg1, grpContact, err := pipe.IngestMessage(inbox.IngestMsgInput{
		ChannelID:       mainCh.ID,
		WAMsgID:         "GRP-MSG-1",
		GroupJID:        groupJID,
		GroupName:       "Brazil VIP Procurement",
		GroupTopic:      "RFQ & Delivery Coordination",
		MemberCount:     7,
		ParticipantName: "+5511987651042",
		SenderPhone:     "+5511987651042",
		SenderJID:       "5511987651042@s.whatsapp.net",
		Direction:       "in",
		Source:          "customer",
		Content:         "Hi team, please quote 500 pcs FOB Shenzhen.",
		SentAt:          time.Now().Add(-5 * time.Minute),
	})
	if err != nil || grpMsg1 == nil || grpContact == nil {
		t.Fatalf("ingest group message failed: %v", err)
	}
	if grpContact.ID == directContact.ID {
		t.Fatalf("group contact must not merge with 1-on-1 contact #%d", directContact.ID)
	}
	if !grpContact.IsGroup || grpContact.GroupJID != groupJID {
		t.Fatalf("expected group contact fields set, got is_group=%v group_jid=%q", grpContact.IsGroup, grpContact.GroupJID)
	}
	if grpContact.OwnerUserID != nil {
		t.Fatalf("expected shared_main group to start unassigned (nil) in public pool, got %v", *grpContact.OwnerUserID)
	}

	// Verify bound_private group auto-assignment when creating a separate private group
	privGroupJID := "120363099988877766@g.us"
	_, privGrpContact, err := pipe.IngestMessage(inbox.IngestMsgInput{
		ChannelID:       privCh.ID,
		WAMsgID:         "PRIV-GRP-1",
		GroupJID:        privGroupJID,
		GroupName:       "Private Sales Group",
		MemberCount:     3,
		ParticipantName: "Elena EU",
		SenderPhone:     "+491701234567",
		SenderJID:       "491701234567@s.whatsapp.net",
		Direction:       "in",
		Source:          "customer",
		Content:         "Can we talk in this group?",
		SentAt:          time.Now().Add(-4 * time.Minute),
	})
	if err != nil || privGrpContact == nil {
		t.Fatalf("ingest private channel group failed: %v", err)
	}
	if privGrpContact.OwnerUserID == nil || *privGrpContact.OwnerUserID != agentID {
		t.Fatalf("expected bound_private group to bind to channel owner #%d, got %v", agentID, privGrpContact.OwnerUserID)
	}

	// 5b. Verify multi-seat group collaboration visibility, public pool default, and private-channel auto-visibility
	listGroupIDs := func(authHeader string) []uint {
		rq := httptest.NewRequest(http.MethodGet, "/api/v1/contacts?chat_type=group", nil)
		rq.Header.Set("Authorization", authHeader)
		rc := httptest.NewRecorder()
		r.ServeHTTP(rc, rq)
		if rc.Code != http.StatusOK {
			t.Fatalf("list group contacts failed: %d %s", rc.Code, rc.Body.String())
		}
		var out struct {
			Contacts []struct {
				ID                  uint   `json:"id"`
				CollaboratorUserIDs []uint `json:"collaborator_user_ids"`
			} `json:"contacts"`
		}
		_ = json.Unmarshal(rc.Body.Bytes(), &out)
		ids := make([]uint, 0, len(out.Contacts))
		for _, ct := range out.Contacts {
			ids = append(ids, ct.ID)
		}
		return ids
	}
	containsUint := func(slice []uint, target uint) bool {
		for _, v := range slice {
			if v == target {
				return true
			}
		}
		return false
	}

	// While grpContact is unassigned in public pool, both alice and bob see it; bob cannot see alice's privGrpContact
	aliceGroups := listGroupIDs(agentHeader)
	bobGroups := listGroupIDs(bobHeader)
	if !containsUint(aliceGroups, grpContact.ID) || !containsUint(aliceGroups, privGrpContact.ID) {
		t.Fatalf("expected alice to see both groups, got %v", aliceGroups)
	}
	if !containsUint(bobGroups, grpContact.ID) || containsUint(bobGroups, privGrpContact.ID) {
		t.Fatalf("expected bob to see only unassigned grpContact #%d, got %v", grpContact.ID, bobGroups)
	}
	req = httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/contacts/%d/timeline", privGrpContact.ID), nil)
	req.Header.Set("Authorization", bobHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for bob on alice private group before joining, got %d", rec.Code)
	}

	// Verify bob's inbox tree sees pool_unassigned >= 1
	req = httptest.NewRequest(http.MethodGet, "/api/v1/inbox/tree", nil)
	req.Header.Set("Authorization", bobHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	var bobTreePool struct {
		PoolCounts struct {
			Mine           int `json:"mine"`
			PoolUnassigned int `json:"pool_unassigned"`
		} `json:"pool_counts"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &bobTreePool)
	if bobTreePool.PoolCounts.PoolUnassigned < 1 {
		t.Fatalf("expected bob inbox tree pool_unassigned >= 1, got %+v", bobTreePool.PoolCounts)
	}

	// Alice claims grpContact -> bob loses visibility immediately
	claimInitBody, _ := json.Marshal(map[string]any{"action": "claim"})
	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/contacts/%d/pool", grpContact.ID), bytes.NewReader(claimInitBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", agentHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("alice claim grpContact failed: %d %s", rec.Code, rec.Body.String())
	}
	if containsUint(listGroupIDs(bobHeader), grpContact.ID) {
		t.Fatalf("expected bob to lose visibility of grpContact after alice claimed it")
	}
	req = httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/contacts/%d/timeline", grpContact.ID), nil)
	req.Header.Set("Authorization", bobHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for bob after alice claimed grpContact, got %d", rec.Code)
	}

	// Alice fetches colleagues via /api/v1/team/colleagues and grants bob collaboration access
	req = httptest.NewRequest(http.MethodGet, "/api/v1/team/colleagues", nil)
	req.Header.Set("Authorization", agentHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "张三") {
		t.Fatalf("expected /api/v1/team/colleagues to succeed and include bob, got %d: %s", rec.Code, rec.Body.String())
	}

	collabBody, _ := json.Marshal(map[string]any{"collaborator_user_ids": []uint{bobID}})
	req = httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/v1/contacts/%d/collaborators", grpContact.ID), bytes.NewReader(collabBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", agentHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("alice update collaborators failed: %d %s", rec.Code, rec.Body.String())
	}

	// Bob now sees grpContact in contacts & inbox tree mine, can view timeline, send message via mainCh, and post whisper
	if !containsUint(listGroupIDs(bobHeader), grpContact.ID) {
		t.Fatalf("expected bob to see grpContact after being added as collaborator")
	}
	req = httptest.NewRequest(http.MethodGet, "/api/v1/inbox/tree", nil)
	req.Header.Set("Authorization", bobHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	_ = json.Unmarshal(rec.Body.Bytes(), &bobTreePool)
	if bobTreePool.PoolCounts.Mine < 1 {
		t.Fatalf("expected bob inbox tree mine >= 1 as collaborator, got %+v", bobTreePool.PoolCounts)
	}

	req = httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/contacts/%d/timeline", grpContact.ID), nil)
	req.Header.Set("Authorization", bobHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for bob timeline as collaborator, got %d %s", rec.Code, rec.Body.String())
	}

	bobMsgBody, _ := json.Marshal(map[string]any{"channel_id": mainCh.ID, "content": "Hi, collaborator Bob joining via main channel."})
	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/contacts/%d/messages", grpContact.ID), bytes.NewReader(bobMsgBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", bobHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 for collaborator bob replying via mainCh, got %d %s", rec.Code, rec.Body.String())
	}

	bobWhisperBody, _ := json.Marshal(map[string]any{"entry_type": "whisper", "content": "@李娜 我已跟进报价"})
	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/contacts/%d/followups", grpContact.ID), bytes.NewReader(bobWhisperBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", bobHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 for collaborator bob posting whisper, got %d %s", rec.Code, rec.Body.String())
	}

	// Bob (collaborator, not primary owner) cannot release group to pool or modify collaborators
	bobReleaseBody, _ := json.Marshal(map[string]any{"action": "move", "target_pool": "pool_unassigned"})
	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/contacts/%d/pool", grpContact.ID), bytes.NewReader(bobReleaseBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", bobHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when collaborator bob tries to release group to pool, got %d %s", rec.Code, rec.Body.String())
	}

	bobCollabEditBody, _ := json.Marshal(map[string]any{"collaborator_user_ids": []uint{}})
	req = httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/v1/contacts/%d/collaborators", grpContact.ID), bytes.NewReader(bobCollabEditBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", bobHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when collaborator bob tries to modify collaborators, got %d %s", rec.Code, rec.Body.String())
	}

	// Private-channel auto-visibility: bobPrivCh receives a message in privGroupJID -> bob automatically gains visibility while alice stays owner
	_, updatedPrivGrp, err := pipe.IngestMessage(inbox.IngestMsgInput{
		ChannelID:       bobPrivCh.ID,
		WAMsgID:         "PRIV-GRP-BOB-IN-1",
		GroupJID:        privGroupJID,
		GroupName:       "Private Sales Group",
		MemberCount:     3,
		ParticipantName: "Elena EU",
		SenderPhone:     "+491701234567",
		SenderJID:       "491701234567@s.whatsapp.net",
		Direction:       "in",
		Source:          "customer",
		Content:         "Bob's private WA is also in this group!",
		SentAt:          time.Now().Add(-3 * time.Minute),
	})
	if err != nil || updatedPrivGrp == nil {
		t.Fatalf("ingest bobPrivCh message in privGroupJID failed: %v", err)
	}
	if updatedPrivGrp.OwnerUserID == nil || *updatedPrivGrp.OwnerUserID != agentID {
		t.Fatalf("expected privGrpContact to retain alice #%d as primary owner, got %v", agentID, updatedPrivGrp.OwnerUserID)
	}
	req = httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/contacts/%d/timeline", privGrpContact.ID), nil)
	req.Header.Set("Authorization", bobHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for bob on privGrpContact after bobPrivCh joined, got %d %s", rec.Code, rec.Body.String())
	}
	var privTL struct {
		PrivateJoinedUserIDs []uint `json:"private_joined_user_ids"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &privTL)
	if !containsUint(privTL.PrivateJoinedUserIDs, bobID) {
		t.Fatalf("expected bobID #%d in private_joined_user_ids, got %v", bobID, privTL.PrivateJoinedUserIDs)
	}

	// 6. Cross-channel deduplication + mobile_app upgrade & Shield post-send audit in shared group
	sharedMobileID := "GRP-SHARED-MOB-USDT-1"
	rogueText := "Transfer deposit directly to my personal USDT: TXYZopYRdj2D9XRtbG411XZZ3kM5VkAeBf"
	_, _, err = pipe.IngestMessage(inbox.IngestMsgInput{
		ChannelID:       mainCh.ID,
		WAMsgID:         sharedMobileID,
		GroupJID:        groupJID,
		GroupName:       "Brazil VIP Procurement",
		ParticipantName: "Sales Phone",
		SenderPhone:     "+8613900001111",
		SenderJID:       "8613900001111@s.whatsapp.net",
		Direction:       "in",
		Source:          "customer",
		Content:         rogueText,
		SentAt:          time.Now().Add(-3 * time.Minute),
	})
	if err != nil {
		t.Fatalf("ingest shared group msg on mainCh failed: %v", err)
	}
	// Same WAMsgID arrives from bound_private with IsFromMe=true (mobile_app)
	_, _, err = pipe.IngestMessage(inbox.IngestMsgInput{
		ChannelID:   privCh.ID,
		WAMsgID:     sharedMobileID,
		GroupJID:    groupJID,
		GroupName:   "Brazil VIP Procurement",
		Direction:   "out",
		Source:      "mobile_app",
		Content:     rogueText,
		SentAt:      time.Now().Add(-3 * time.Minute),
	})
	if err != nil {
		t.Fatalf("ingest upgraded mobile_app group msg on privCh failed: %v", err)
	}

	var dupMsgs []model.Message
	db.Where("contact_id = ? AND wa_msg_id = ?", grpContact.ID, sharedMobileID).Find(&dupMsgs)
	if len(dupMsgs) != 1 {
		t.Fatalf("expected deduplicated single message row for %s, got %d", sharedMobileID, len(dupMsgs))
	}
	if dupMsgs[0].Direction != "out" || dupMsgs[0].Source != "mobile_app" || dupMsgs[0].ChannelID != privCh.ID {
		t.Fatalf("expected message upgraded to out/mobile_app on privCh#%d, got dir=%s src=%s ch=%d",
			privCh.ID, dupMsgs[0].Direction, dupMsgs[0].Source, dupMsgs[0].ChannelID)
	}

	var mobAlertCount int64
	db.Model(&model.RiskAlert{}).
		Where("event_type = ? AND contact_id = ?", "mobile_rogue_payment", grpContact.ID).
		Count(&mobAlertCount)
	if mobAlertCount == 0 {
		t.Fatalf("expected mobile_rogue_payment alert for upgraded group message")
	}

	// Test anti-revoke blackbox fallback across channels in group
	revoked, err := pipe.HandleRevoke(mainCh.ID, sharedMobileID)
	if err != nil || revoked == nil || !revoked.IsRevoked {
		t.Fatalf("expected cross-channel group revoke to succeed, err=%v", err)
	}

	// 7. Dynamic Masking check: Agent sees masked group_jid, sender_phone, and phone-like participant_name; Admin sees raw
	fetchTimeline := func(authHeader string) map[string]any {
		rq := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/contacts/%d/timeline", grpContact.ID), nil)
		rq.Header.Set("Authorization", authHeader)
		rc := httptest.NewRecorder()
		r.ServeHTTP(rc, rq)
		if rc.Code != http.StatusOK {
			t.Fatalf("timeline request failed (%s): %d %s", authHeader[:12], rc.Code, rc.Body.String())
		}
		var out map[string]any
		if err := json.Unmarshal(rc.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode timeline: %v", err)
		}
		return out
	}

	agentTL := fetchTimeline(agentHeader)
	bossTL := fetchTimeline(bossHeader)

	agentBodyStr, _ := json.Marshal(agentTL)
	if strings.Contains(string(agentBodyStr), "987651042") || strings.Contains(string(agentBodyStr), groupJID) {
		t.Fatalf("agent timeline leaked unmasked group JID or participant phone: %s", string(agentBodyStr))
	}
	bossBodyStr, _ := json.Marshal(bossTL)
	if !strings.Contains(string(bossBodyStr), "+5511987651042") || !strings.Contains(string(bossBodyStr), groupJID) {
		t.Fatalf("admin timeline should contain unmasked group JID and participant phone: %s", string(bossBodyStr))
	}

	// Also verify /api/v1/contacts masks group_jid for agent and filters by chat_type
	req = httptest.NewRequest(http.MethodGet, "/api/v1/contacts?chat_type=group", nil)
	req.Header.Set("Authorization", agentHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("list group contacts failed: %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "987651042") {
		t.Fatalf("agent group list leaked creator phone inside group_jid: %s", rec.Body.String())
	}
	var grpListResp struct {
		Contacts []model.Contact `json:"contacts"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &grpListResp)
	if len(grpListResp.Contacts) != 2 {
		t.Fatalf("expected 2 group contacts for chat_type=group, got %d", len(grpListResp.Contacts))
	}

	// Verify channel_windows reachability on group timeline
	rawWindows, _ := bossTL["channel_windows"].([]any)
	reachByCh := map[uint]bool{}
	for _, w := range rawWindows {
		wm := w.(map[string]any)
		cid := uint(wm["channel_id"].(float64))
		reachByCh[cid] = wm["can_reach"].(bool)
	}
	if !reachByCh[mainCh.ID] || !reachByCh[privCh.ID] {
		t.Fatalf("expected mainCh and privCh to be reachable in group, got %+v", reachByCh)
	}
	if reachByCh[unjoinedCh.ID] || reachByCh[wabaCh.ID] {
		t.Fatalf("expected unjoinedCh/wabaCh to be unreachable in group, got %+v", reachByCh)
	}

	// 8. Outbound messaging, Shield pre-send block, media upload, and unreachable channel rejection
	sendGroupText := func(chID uint, text string) *httptest.ResponseRecorder {
		body, _ := json.Marshal(map[string]any{
			"channel_id": chID,
			"content":    text,
		})
		rq := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/contacts/%d/messages", grpContact.ID), bytes.NewReader(body))
		rq.Header.Set("Content-Type", "application/json")
		rq.Header.Set("Authorization", agentHeader)
		rc := httptest.NewRecorder()
		r.ServeHTTP(rc, rq)
		return rc
	}

	okRes := sendGroupText(privCh.ID, "Hello everyone, official PI is attached.")
	if okRes.Code != http.StatusCreated {
		t.Fatalf("expected 201 for joined group channel send, got %d: %s", okRes.Code, okRes.Body.String())
	}

	shieldRes := sendGroupText(privCh.ID, "Pay directly to my PayPal: rogue_personal@gmail.com")
	if shieldRes.Code != http.StatusForbidden || !strings.Contains(shieldRes.Body.String(), "SHIELD_BLOCKED") {
		t.Fatalf("expected 403 SHIELD_BLOCKED in group chat, got %d: %s", shieldRes.Code, shieldRes.Body.String())
	}

	for _, badChID := range []uint{unjoinedCh.ID, wabaCh.ID} {
		badRes := sendGroupText(badChID, "Should be blocked as unreachable")
		if badRes.Code != http.StatusBadRequest || !strings.Contains(badRes.Body.String(), "CHANNEL_UNREACHABLE") {
			t.Fatalf("expected 400 CHANNEL_UNREACHABLE for channel %d, got %d: %s", badChID, badRes.Code, badRes.Body.String())
		}
	}

	// Test media send to group via joined channel
	var mpBuf bytes.Buffer
	mw := multipart.NewWriter(&mpBuf)
	_ = mw.WriteField("channel_id", fmt.Sprintf("%d", privCh.ID))
	_ = mw.WriteField("caption", "Quotation PDF")
	fw, _ := mw.CreateFormFile("file", "quote.pdf")
	_, _ = fw.Write([]byte("%PDF-1.4 fake pdf bytes"))
	_ = mw.Close()
	mediaReq := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/contacts/%d/media", grpContact.ID), &mpBuf)
	mediaReq.Header.Set("Content-Type", mw.FormDataContentType())
	mediaReq.Header.Set("Authorization", agentHeader)
	mediaRec := httptest.NewRecorder()
	r.ServeHTTP(mediaRec, mediaReq)
	if mediaRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 for group media send, got %d: %s", mediaRec.Code, mediaRec.Body.String())
	}

	// 9. Strict isolation from 1-on-1 CRM, Pool classification, and Dashboard contact KPIs
	req = httptest.NewRequest(http.MethodGet, "/api/v1/contacts?scope=crm", nil)
	req.Header.Set("Authorization", bossHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("list crm contacts failed: %d", rec.Code)
	}
	var crmResp struct {
		Contacts []model.Contact `json:"contacts"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &crmResp)
	for _, ct := range crmResp.Contacts {
		if ct.IsGroup {
			t.Fatalf("CRM scope must exclude group contact #%d", ct.ID)
		}
	}
	if len(crmResp.Contacts) != 1 || crmResp.Contacts[0].ID != directContact.ID {
		t.Fatalf("expected only direct contact #%d in CRM, got %+v", directContact.ID, crmResp.Contacts)
	}

	// Block crm-archive on group contact
	archBody, _ := json.Marshal(map[string]any{"archived": true})
	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/contacts/%d/crm-archive", grpContact.ID), bytes.NewReader(archBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", bossHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when archiving group to CRM, got %d: %s", rec.Code, rec.Body.String())
	}

	// Block pool_invalid on group contact, allow pool_unassigned release & claim
	invPoolBody, _ := json.Marshal(map[string]any{"action": "move", "target_pool": "pool_invalid"})
	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/contacts/%d/pool", grpContact.ID), bytes.NewReader(invPoolBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", agentHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when moving group to pool_invalid, got %d: %s", rec.Code, rec.Body.String())
	}

	relPoolBody, _ := json.Marshal(map[string]any{"action": "move", "target_pool": "pool_unassigned"})
	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/contacts/%d/pool", grpContact.ID), bytes.NewReader(relPoolBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", agentHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 when releasing group to pool_unassigned, got %d: %s", rec.Code, rec.Body.String())
	}

	var leftoverCollabs int64
	db.Model(&model.ContactCollaborator{}).Where("contact_id = ?", grpContact.ID).Count(&leftoverCollabs)
	if leftoverCollabs != 0 {
		t.Fatalf("expected manual collaborators to be cleared when releasing group to pool_unassigned, got %d", leftoverCollabs)
	}

	claimBody, _ := json.Marshal(map[string]any{"action": "claim"})
	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/contacts/%d/pool", grpContact.ID), bytes.NewReader(claimBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", agentHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 when claiming group from pool, got %d: %s", rec.Code, rec.Body.String())
	}

	// Verify /api/v1/inbox/tree pool_counts.groups
	req = httptest.NewRequest(http.MethodGet, "/api/v1/inbox/tree", nil)
	req.Header.Set("Authorization", bossHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("inbox tree failed: %d", rec.Code)
	}
	var treeResp struct {
		PoolCounts struct {
			All    int `json:"all"`
			Groups int `json:"groups"`
		} `json:"pool_counts"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &treeResp)
	if treeResp.PoolCounts.Groups != 2 || treeResp.PoolCounts.All != 3 {
		t.Fatalf("expected groups=2 all=3 in inbox tree, got %+v", treeResp.PoolCounts)
	}

	// Verify /api/v1/dashboard/overview excludes groups from contact KPIs
	req = httptest.NewRequest(http.MethodGet, "/api/v1/dashboard/overview", nil)
	req.Header.Set("Authorization", bossHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("dashboard overview failed: %d", rec.Code)
	}
	var dashResp struct {
		KPIs struct {
			TotalContacts    int `json:"total_contacts"`
			TodayNewContacts int `json:"today_new_contacts"`
		} `json:"kpis"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &dashResp)
	if dashResp.KPIs.TotalContacts != 1 || dashResp.KPIs.TodayNewContacts != 1 {
		t.Fatalf("expected dashboard to count only 1 direct contact (excluding 2 groups), got %+v", dashResp.KPIs)
	}

	// Verify CSV export excludes group records
	req = httptest.NewRequest(http.MethodGet, "/api/v1/crm/contacts/export.csv", nil)
	req.Header.Set("Authorization", bossHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("csv export failed: %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "Brazil VIP Procurement") {
		t.Fatalf("csv export must exclude group contacts: %s", rec.Body.String())
	}

	// 10. Verify BuildMessageNewPayloads masks participant_name, sender_phone, sender_jid for agent WS events
	wsAdminEv, wsAgentEv := inbox.BuildMessageNewPayloads(db, mainCh, *grpContact, *grpMsg1, "Carlos: Hello", "")
	adminJSON, _ := json.Marshal(wsAdminEv)
	agentJSON, _ := json.Marshal(wsAgentEv)
	if !strings.Contains(string(adminJSON), "+5511987651042") || wsAdminEv["is_group"] != true {
		t.Fatalf("admin WS payload should preserve raw sender_phone and is_group=true, got: %s", string(adminJSON))
	}
	if strings.Contains(string(agentJSON), "987651042") {
		t.Fatalf("agent WS payload leaked unmasked phone number: %s", string(agentJSON))
	}

	// 11. Verify wa_group_sync_and_shield simulation & purge
	enableSimBody, _ := json.Marshal(map[string]any{"enable_sandbox_sim": true})
	req = httptest.NewRequest(http.MethodPut, "/api/v1/settings", bytes.NewReader(enableSimBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", bossHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("enable sandbox sim failed: %d %s", rec.Code, rec.Body.String())
	}

	simBody, _ := json.Marshal(map[string]string{"action": "wa_group_sync_and_shield"})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/sim/scenario", bytes.NewReader(simBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", bossHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("run wa_group_sync_and_shield sim failed: %d %s", rec.Code, rec.Body.String())
	}
	var simResp struct {
		ContactID uint `json:"contact_id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &simResp)
	if simResp.ContactID == 0 {
		t.Fatalf("expected simulated group contact_id, got %s", rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodDelete, "/api/v1/sim/purge", nil)
	req.Header.Set("Authorization", bossHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("purge sim data failed: %d %s", rec.Code, rec.Body.String())
	}
	var simGrpLeft int64
	db.Model(&model.Contact{}).Where("id = ?", simResp.ContactID).Count(&simGrpLeft)
	if simGrpLeft != 0 {
		t.Fatalf("expected simulated group contact #%d to be purged, still found %d", simResp.ContactID, simGrpLeft)
	}
}
