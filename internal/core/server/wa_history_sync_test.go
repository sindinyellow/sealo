package server_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"go.mau.fi/whatsmeow/proto/waCommon"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/proto/waHistorySync"
	"go.mau.fi/whatsmeow/proto/waWeb"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"

	"github.com/sindinyellow/sealo/internal/config"
	"github.com/sindinyellow/sealo/internal/core/inbox"
	"github.com/sindinyellow/sealo/internal/core/server"
	"github.com/sindinyellow/sealo/internal/core/wa"
	"github.com/sindinyellow/sealo/internal/core/ws"
	"github.com/sindinyellow/sealo/internal/model"
)

func TestWhatsAppHistorySyncAndJoinedGroups(t *testing.T) {
	tmpDir := t.TempDir()
	cfg := &config.Config{
		HTTPAddr:   ":0",
		DataDir:    tmpDir,
		DBDriver:   "sqlite",
		DBDSN:      filepath.Join(tmpDir, "wa_hist_sealo.db"),
		WAStoreDSN: filepath.Join(tmpDir, "wa_hist_wa.db"),
		JWTSecret:  "wa-hist-test-secret-key-32-bytes!!",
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
		"company_name": "海风贸易",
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

	// Create and login an agent seat (alice)
	agentBody, _ := json.Marshal(map[string]string{
		"username":     "alice",
		"display_name": "李娜",
		"password":     "agent123456",
		"role":         "agent",
	})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/users", bytes.NewReader(agentBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", bossHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create agent failed: %d %s", rec.Code, rec.Body.String())
	}
	loginBody, _ := json.Marshal(map[string]string{
		"username": "alice",
		"password": "agent123456",
	})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(loginBody))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	var loginResp struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &loginResp)
	agentHeader := "Bearer " + loginResp.Token

	// Enable AI auto-reply + auto_enable_new_leads to verify history sync never activates AI takeover
	aiBody, _ := json.Marshal(map[string]any{
		"enabled":               true,
		"auto_reply_enabled":    true,
		"auto_enable_new_leads": true,
	})
	req = httptest.NewRequest(http.MethodPut, "/api/v1/ai/config", bytes.NewReader(aiBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", bossHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("update ai config failed: %d %s", rec.Code, rec.Body.String())
	}

	// Create a personal_qr channel (offline for HTTP sync checks)
	mainCh := model.WAChannel{
		Name:         "主号扫码通道",
		ChannelType:  model.ChannelTypePersonalQR,
		ShareMode:    model.ShareModeMain,
		Status:       model.ChannelStatusOffline,
		CircuitState: model.CircuitClosed,
	}
	if err := db.Create(&mainCh).Error; err != nil {
		t.Fatalf("create mainCh: %v", err)
	}

	hub := ws.NewHub()
	pipe := inbox.NewPipeline(db, hub)
	t.Cleanup(func() { pipe.Close() })

	waMgr, err := wa.NewManager(db, filepath.Join(tmpDir, "wa_hist_mgr.db"), pipe, hub)
	if err != nil {
		t.Fatalf("new wa manager: %v", err)
	}
	t.Cleanup(func() { _ = waMgr.Close() })

	// 2. Process synthetic HistorySync event with out-of-order group messages + 1-on-1 chat from 15 days ago
	now := time.Now().Truncate(time.Second)
	ts10d := uint64(now.Add(-10 * 24 * time.Hour).Unix())
	ts9d := uint64(now.Add(-9 * 24 * time.Hour).Unix())
	ts15d := uint64(now.Add(-15 * 24 * time.Hour).Unix())

	groupJID := "120363011122233344@g.us"
	directJID := "491701234567@s.whatsapp.net"

	histEvt := &events.HistorySync{
		Data: &waHistorySync.HistorySync{
			SyncType: waHistorySync.HistorySync_RECENT.Enum(),
			Pushnames: []*waHistorySync.Pushname{
				{
					ID:       proto.String("5511987651042@s.whatsapp.net"),
					Pushname: proto.String("Carlos VIP"),
				},
				{
					ID:       proto.String(directJID),
					Pushname: proto.String("Elena EU"),
				},
			},
			PhoneNumberToLidMappings: []*waHistorySync.PhoneNumberToLIDMapping{
				{
					PnJID:  proto.String("5511987651042@s.whatsapp.net"),
					LidJID: proto.String("12345678901234@lid"),
				},
			},
			Conversations: []*waHistorySync.Conversation{
				{
					ID:          proto.String(groupJID),
					Name:        proto.String("Global VIP Group"),
					Description: proto.String("Quotes & Logistics"),
					Participant: []*waHistorySync.GroupParticipant{
						{UserJID: proto.String("5511987651042@s.whatsapp.net")},
						{UserJID: proto.String("8613800000001@s.whatsapp.net")},
					},
					Messages: []*waHistorySync.HistorySyncMsg{
						{
							// Newer message intentionally placed first in slice
							MsgOrderID: proto.Uint64(2),
							Message: &waWeb.WebMessageInfo{
								Key: &waCommon.MessageKey{
									RemoteJID: proto.String(groupJID),
									FromMe:    proto.Bool(true),
									ID:        proto.String("HIST-GRP-OUT-2"),
								},
								MessageTimestamp: proto.Uint64(ts9d),
								Message: &waE2E.Message{
									Conversation: proto.String("Pay to my PayPal: rogue_hist@gmail.com"),
								},
							},
						},
						{
							MsgOrderID: proto.Uint64(1),
							Message: &waWeb.WebMessageInfo{
								Key: &waCommon.MessageKey{
									RemoteJID:   proto.String(groupJID),
									FromMe:      proto.Bool(false),
									ID:          proto.String("HIST-GRP-IN-1"),
									Participant: proto.String("12345678901234@lid"),
								},
								MessageTimestamp: proto.Uint64(ts10d),
								Message: &waE2E.Message{
									Conversation: proto.String("Hi team, historical RFQ from 10 days ago"),
								},
							},
						},
					},
				},
				{
					ID: proto.String(directJID),
					Messages: []*waHistorySync.HistorySyncMsg{
						{
							MsgOrderID: proto.Uint64(1),
							Message: &waWeb.WebMessageInfo{
								Key: &waCommon.MessageKey{
									RemoteJID: proto.String(directJID),
									FromMe:    proto.Bool(false),
									ID:        proto.String("HIST-DIR-IN-1"),
								},
								MessageTimestamp: proto.Uint64(ts15d),
								Message: &waE2E.Message{
									Conversation: proto.String("Historical 1-on-1 message from 15 days ago"),
								},
							},
						},
					},
				},
			},
		},
	}

	inserted, affected := waMgr.HandleHistorySyncData(mainCh.ID, histEvt)
	if inserted != 3 || len(affected) != 2 {
		t.Fatalf("expected 3 inserted messages across 2 contacts, got inserted=%d affected=%d", inserted, len(affected))
	}

	// Re-processing exact same chunk must deduplicate cleanly
	inserted2, _ := waMgr.HandleHistorySyncData(mainCh.ID, histEvt)
	if inserted2 != 0 {
		t.Fatalf("expected 0 inserted on duplicate HistorySync chunk, got %d", inserted2)
	}

	// Verify group contact & messages
	var grpContact model.Contact
	if err := db.Where("is_group = ? AND group_jid = ?", true, groupJID).First(&grpContact).Error; err != nil {
		t.Fatalf("expected group contact created: %v", err)
	}
	if grpContact.DisplayName != "Global VIP Group" || grpContact.GroupTopic != "Quotes & Logistics" || grpContact.MemberCount != 2 {
		t.Fatalf("unexpected group metadata: %+v", grpContact)
	}
	if grpContact.AITakeover {
		t.Fatalf("history sync must not enable AITakeover")
	}

	var grpMsgs []model.Message
	db.Where("contact_id = ?", grpContact.ID).Order("sent_at asc, id asc").Find(&grpMsgs)
	if len(grpMsgs) != 2 {
		t.Fatalf("expected 2 group messages, got %d", len(grpMsgs))
	}
	if grpMsgs[0].WAMsgID != "HIST-GRP-IN-1" || grpMsgs[0].SenderPhone != "+5511987651042" || grpMsgs[0].ParticipantName != "Carlos VIP" {
		t.Fatalf("unexpected first group msg: %+v", grpMsgs[0])
	}
	if grpMsgs[0].SentAt.Unix() != int64(ts10d) || grpMsgs[0].TranslatedText != "" {
		t.Fatalf("expected original 10d timestamp and empty translation, got sentAt=%v trans=%q", grpMsgs[0].SentAt, grpMsgs[0].TranslatedText)
	}
	if grpMsgs[1].WAMsgID != "HIST-GRP-OUT-2" || grpMsgs[1].Direction != "out" || grpMsgs[1].Source != "mobile_app" || grpMsgs[1].SentAt.Unix() != int64(ts9d) {
		t.Fatalf("unexpected second group msg: %+v", grpMsgs[1])
	}

	// Verify direct contact & messages
	var dirContact model.Contact
	if err := db.Where("is_group = ? AND primary_phone = ?", false, "+491701234567").First(&dirContact).Error; err != nil {
		t.Fatalf("expected direct contact created: %v", err)
	}
	if dirContact.DisplayName != "Elena EU" || dirContact.AITakeover {
		t.Fatalf("unexpected direct contact: %+v", dirContact)
	}
	if dirContact.CreatedAt.Unix() != int64(ts15d) || dirContact.UpdatedAt.Unix() != int64(ts15d) {
		t.Fatalf("expected direct contact timestamps aligned to 15d ago (%d), got created=%d updated=%d",
			ts15d, dirContact.CreatedAt.Unix(), dirContact.UpdatedAt.Unix())
	}

	// Verify unread counts and risk alerts remain 0
	var convs []model.Conversation
	db.Where("channel_id = ?", mainCh.ID).Find(&convs)
	for _, cv := range convs {
		if cv.UnreadCount != 0 {
			t.Fatalf("expected unread_count=0 after history sync, got %d on conv#%d", cv.UnreadCount, cv.ID)
		}
	}
	var alertCnt int64
	db.Model(&model.RiskAlert{}).Count(&alertCnt)
	if alertCnt != 0 {
		t.Fatalf("expected 0 risk alerts during historical sync, got %d", alertCnt)
	}

	// Verify dashboard TodayNewContacts ignores 9d/15d historical contacts
	req = httptest.NewRequest(http.MethodGet, "/api/v1/dashboard/overview", nil)
	req.Header.Set("Authorization", bossHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("dashboard overview failed: %d %s", rec.Code, rec.Body.String())
	}
	var dashResp struct {
		KPIs struct {
			TodayNewContacts int `json:"today_new_contacts"`
		} `json:"kpis"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &dashResp)
	if dashResp.KPIs.TodayNewContacts != 0 {
		t.Fatalf("expected TodayNewContacts=0 for historical contacts, got %d", dashResp.KPIs.TodayNewContacts)
	}

	// 3. Verify SyncJoinedGroup creates group & conversation reachability without messages
	joinedJID := "120363099911122233@g.us"
	joinedCt, isNew, err := pipe.SyncJoinedGroup(inbox.SyncGroupInput{
		ChannelID:   mainCh.ID,
		GroupJID:    joinedJID,
		GroupName:   "Joined Legacy Group",
		GroupTopic:  "Empty Group",
		MemberCount: 12,
		CreatedAt:   now.Add(-30 * 24 * time.Hour),
	})
	if err != nil || !isNew || joinedCt == nil {
		t.Fatalf("SyncJoinedGroup failed: err=%v isNew=%v", err, isNew)
	}
	_, isNew2, err := pipe.SyncJoinedGroup(inbox.SyncGroupInput{
		ChannelID:   mainCh.ID,
		GroupJID:    joinedJID,
		GroupName:   "Joined Legacy Group",
		MemberCount: 12,
	})
	if err != nil || isNew2 {
		t.Fatalf("expected second SyncJoinedGroup to report isNew=false, got err=%v isNew=%v", err, isNew2)
	}

	// 4. Verify timeline history_sync metadata and /history-sync endpoint guards
	req = httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/contacts/%d/timeline", grpContact.ID), nil)
	req.Header.Set("Authorization", bossHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("timeline failed: %d %s", rec.Code, rec.Body.String())
	}
	var tlResp struct {
		HistorySync struct {
			Supported bool   `json:"supported"`
			HasAnchor bool   `json:"has_anchor"`
			Reason    string `json:"reason"`
		} `json:"history_sync"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &tlResp)
	if tlResp.HistorySync.Supported || tlResp.HistorySync.Reason == "" {
		t.Fatalf("expected supported=false with offline reason for offline QR channel, got %+v", tlResp.HistorySync)
	}

	// Claim grpContact as boss (or verify unauthorized agent gets 403)
	claimBody, _ := json.Marshal(map[string]string{"action": "claim"})
	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/contacts/%d/pool", grpContact.ID), bytes.NewReader(claimBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", bossHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("boss claim group failed: %d %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/contacts/%d/history-sync", grpContact.ID), bytes.NewReader([]byte(`{"count":50}`)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", agentHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for unauthorized agent history-sync, got %d %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/contacts/%d/history-sync", grpContact.ID), bytes.NewReader([]byte(`{"count":50}`)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", bossHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when no QR channel is online, got %d %s", rec.Code, rec.Body.String())
	}
}
