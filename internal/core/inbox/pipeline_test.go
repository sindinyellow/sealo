package inbox

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"gorm.io/gorm"

	"github.com/sindinyellow/sealo/internal/core/identity"
	"github.com/sindinyellow/sealo/internal/core/ws"
	"github.com/sindinyellow/sealo/internal/model"
)

func openInboxTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := model.OpenDB("sqlite", filepath.Join(t.TempDir(), "inbox_test.db"))
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	t.Cleanup(func() {
		_ = model.CloseDB(db)
	})
	return db
}

type wsRecorder struct {
	srv    *httptest.Server
	conn   *websocket.Conn
	mu     sync.Mutex
	events []ws.Event
	closed chan struct{}
}

func startWSRecorder(t *testing.T, hub *ws.Hub, user *model.User) *wsRecorder {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hub.ServeWS(w, r, user)
	}))
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		srv.Close()
		t.Fatalf("dial ws failed: %v", err)
	}
	rec := &wsRecorder{
		srv:    srv,
		conn:   conn,
		closed: make(chan struct{}),
	}
	// Read welcome frame synchronously
	var welcome ws.Event
	if err := conn.ReadJSON(&welcome); err != nil {
		_ = conn.Close()
		srv.Close()
		t.Fatalf("read ws welcome failed: %v", err)
	}
	go func() {
		defer close(rec.closed)
		for {
			var ev ws.Event
			if err := conn.ReadJSON(&ev); err != nil {
				return
			}
			rec.mu.Lock()
			rec.events = append(rec.events, ev)
			rec.mu.Unlock()
		}
	}()
	t.Cleanup(func() {
		_ = conn.Close()
		<-rec.closed
		srv.Close()
	})
	return rec
}

func (r *wsRecorder) drainByType(eventType string) []ws.Event {
	// Wait briefly for queued Hub writePump frames to flush to socket
	time.Sleep(40 * time.Millisecond)
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []ws.Event
	for _, ev := range r.events {
		if ev.Type == eventType {
			out = append(out, ev)
		}
	}
	return out
}

func TestHandleReceiptAtomicNoDowngradeAndOnlyBroadcastsChangedRows(t *testing.T) {
	t.Run("mixed_batch_excludes_already_read_from_db_and_broadcast", func(t *testing.T) {
		db := openInboxTestDB(t)
		hub := ws.NewHub()
		admin := model.User{Username: "boss", PasswordHash: "x", DisplayName: "Boss", Role: model.RoleAdmin, IsActive: true}
		db.Create(&admin)
		rec := startWSRecorder(t, hub, &admin)

		pipe := NewPipeline(db, hub)
		t.Cleanup(pipe.Close)

		ch := model.WAChannel{Name: "Main", ChannelType: model.ChannelTypePersonalQR, ShareMode: model.ShareModeMain, Status: model.ChannelStatusOnline, CircuitState: model.CircuitClosed}
		db.Create(&ch)
		ct := model.Contact{DisplayName: "Buyer", PrimaryPhone: "+14155550101", OwnerUserID: &admin.ID, Stage: "following"}
		db.Create(&ct)
		conv := model.Conversation{ContactID: ct.ID, ChannelID: ch.ID, AssignedUserID: &admin.ID, Status: "open"}
		db.Create(&conv)

		mRead := model.Message{ConversationID: conv.ID, ContactID: ct.ID, ChannelID: ch.ID, WAMsgID: "WA-ALREADY-READ", Direction: "out", Source: "workbench", SenderUserID: &admin.ID, Content: "msg1", AckStatus: "read", SentAt: time.Now()}
		mSent := model.Message{ConversationID: conv.ID, ContactID: ct.ID, ChannelID: ch.ID, WAMsgID: "WA-STILL-SENT", Direction: "out", Source: "workbench", SenderUserID: &admin.ID, Content: "msg2", AckStatus: "sent", SentAt: time.Now()}
		db.Create(&mRead)
		db.Create(&mSent)

		pipe.HandleReceipt(ch.ID, []string{"WA-ALREADY-READ", "WA-STILL-SENT", "WA-UNKNOWN"}, "delivered")

		var gotRead, gotSent model.Message
		db.First(&gotRead, mRead.ID)
		db.First(&gotSent, mSent.ID)
		if gotRead.AckStatus != "read" {
			t.Fatalf("already-read message regressed to %q", gotRead.AckStatus)
		}
		if gotSent.AckStatus != "delivered" {
			t.Fatalf("expected mSent to transition to 'delivered', got %q", gotSent.AckStatus)
		}

		acks := rec.drainByType("message.ack")
		if len(acks) != 1 {
			t.Fatalf("expected 1 message.ack event, got %d", len(acks))
		}
		raw, _ := json.Marshal(acks[0].Payload)
		var payload struct {
			WAMsgIDs   []string `json:"wa_msg_ids"`
			MessageIDs []uint   `json:"message_ids"`
			AckStatus  string   `json:"ack_status"`
		}
		_ = json.Unmarshal(raw, &payload)
		if payload.AckStatus != "delivered" || len(payload.WAMsgIDs) != 1 || payload.WAMsgIDs[0] != "WA-STILL-SENT" {
			t.Fatalf("expected only WA-STILL-SENT broadcast, got %+v", payload)
		}
	})

	t.Run("db_update_failure_never_broadcasts", func(t *testing.T) {
		db := openInboxTestDB(t)
		hub := ws.NewHub()
		admin := model.User{Username: "boss2", PasswordHash: "x", DisplayName: "Boss", Role: model.RoleAdmin, IsActive: true}
		db.Create(&admin)
		rec := startWSRecorder(t, hub, &admin)

		pipe := NewPipeline(db, hub)
		t.Cleanup(pipe.Close)

		ch := model.WAChannel{Name: "Main", ChannelType: model.ChannelTypePersonalQR, ShareMode: model.ShareModeMain, Status: model.ChannelStatusOnline, CircuitState: model.CircuitClosed}
		db.Create(&ch)
		ct := model.Contact{DisplayName: "Buyer2", PrimaryPhone: "+14155550102", OwnerUserID: &admin.ID, Stage: "following"}
		db.Create(&ct)
		conv := model.Conversation{ContactID: ct.ID, ChannelID: ch.ID, AssignedUserID: &admin.ID, Status: "open"}
		db.Create(&conv)
		msg := model.Message{ConversationID: conv.ID, ContactID: ct.ID, ChannelID: ch.ID, WAMsgID: "WA-FAIL-ACK", Direction: "out", Source: "workbench", SenderUserID: &admin.ID, Content: "hi", AckStatus: "sent", SentAt: time.Now()}
		db.Create(&msg)

		if err := db.Exec(`CREATE TRIGGER abort_ack_update BEFORE UPDATE ON messages BEGIN SELECT RAISE(ABORT, 'injected_ack_db_error'); END;`).Error; err != nil {
			t.Fatalf("create trigger: %v", err)
		}

		pipe.HandleReceipt(ch.ID, []string{"WA-FAIL-ACK"}, "read")

		var fresh model.Message
		db.First(&fresh, msg.ID)
		if fresh.AckStatus != "sent" {
			t.Fatalf("expected ack_status unchanged 'sent', got %q", fresh.AckStatus)
		}
		if acks := rec.drainByType("message.ack"); len(acks) != 0 {
			t.Fatalf("expected 0 message.ack broadcasts when DB update failed, got %d", len(acks))
		}
	})

	t.Run("concurrent_read_and_delivered_never_downgrades", func(t *testing.T) {
		db := openInboxTestDB(t)
		hub := ws.NewHub()
		admin := model.User{Username: "boss3", PasswordHash: "x", DisplayName: "Boss", Role: model.RoleAdmin, IsActive: true}
		db.Create(&admin)
		rec := startWSRecorder(t, hub, &admin)

		pipe := NewPipeline(db, hub)
		t.Cleanup(pipe.Close)

		ch := model.WAChannel{Name: "Main", ChannelType: model.ChannelTypePersonalQR, ShareMode: model.ShareModeMain, Status: model.ChannelStatusOnline, CircuitState: model.CircuitClosed}
		db.Create(&ch)
		ct := model.Contact{DisplayName: "Buyer3", PrimaryPhone: "+14155550103", OwnerUserID: &admin.ID, Stage: "following"}
		db.Create(&ct)
		conv := model.Conversation{ContactID: ct.ID, ChannelID: ch.ID, AssignedUserID: &admin.ID, Status: "open"}
		db.Create(&conv)

		const n = 25
		waIDs := make([]string, n)
		for i := 0; i < n; i++ {
			id := fmt.Sprintf("WA-RACE-%02d", i)
			waIDs[i] = id
			db.Create(&model.Message{
				ConversationID: conv.ID, ContactID: ct.ID, ChannelID: ch.ID,
				WAMsgID: id, Direction: "out", Source: "workbench",
				SenderUserID: &admin.ID, Content: id, AckStatus: "sent", SentAt: time.Now(),
			})
		}

		var wg sync.WaitGroup
		for i := 0; i < n; i++ {
			id := waIDs[i]
			wg.Add(2)
			go func() {
				defer wg.Done()
				pipe.HandleReceipt(ch.ID, []string{id}, "read")
			}()
			go func() {
				defer wg.Done()
				pipe.HandleReceipt(ch.ID, []string{id}, "delivered")
			}()
		}
		wg.Wait()

		var rows []model.Message
		db.Where("channel_id = ?", ch.ID).Find(&rows)
		for _, r := range rows {
			if r.AckStatus != "read" {
				t.Fatalf("expected all messages to converge to 'read', got %s=%q", r.WAMsgID, r.AckStatus)
			}
		}

		// Each message may be broadcast as 'read' at most once, and 'delivered' must never win after 'read'
		acks := rec.drainByType("message.ack")
		readCountByWA := make(map[string]int)
		deliveredCountByWA := make(map[string]int)
		for _, ev := range acks {
			raw, _ := json.Marshal(ev.Payload)
			var p struct {
				WAMsgIDs  []string `json:"wa_msg_ids"`
				AckStatus string   `json:"ack_status"`
			}
			_ = json.Unmarshal(raw, &p)
			for _, wid := range p.WAMsgIDs {
				if p.AckStatus == "read" {
					readCountByWA[wid]++
				} else if p.AckStatus == "delivered" {
					deliveredCountByWA[wid]++
				}
			}
		}
		for _, wid := range waIDs {
			if readCountByWA[wid] != 1 {
				t.Fatalf("expected exact 1 'read' broadcast for %s, got %d", wid, readCountByWA[wid])
			}
			if deliveredCountByWA[wid] > 1 {
				t.Fatalf("expected at most 1 'delivered' broadcast for %s, got %d", wid, deliveredCountByWA[wid])
			}
		}
	})
}

func TestOutOfOrderLiveInboundKeepsLatestSummaryAndIncrementsUnread(t *testing.T) {
	t.Run("sequential_out_of_order_live_inbound", func(t *testing.T) {
		db := openInboxTestDB(t)
		hub := ws.NewHub()
		admin := model.User{Username: "boss_oo", PasswordHash: "x", DisplayName: "Boss", Role: model.RoleAdmin, IsActive: true}
		db.Create(&admin)
		rec := startWSRecorder(t, hub, &admin)

		pipe := NewPipeline(db, hub)
		t.Cleanup(pipe.Close)

		ch := model.WAChannel{Name: "Main", ChannelType: model.ChannelTypePersonalQR, ShareMode: model.ShareModeMain, OwnerUserID: &admin.ID, Status: model.ChannelStatusOnline, CircuitState: model.CircuitClosed}
		db.Create(&ch)

		base := time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC)
		tMiddle := base.Add(5 * time.Minute)
		tOlder := base
		tNewest := base.Add(10 * time.Minute)

		// 1. Newer message arrives first (live, non-history)
		_, ct, err := pipe.IngestMessage(IngestMsgInput{
			ChannelID: ch.ID, WAMsgID: "IN-T5", PNJID: "14155550999@s.whatsapp.net",
			PushName: "OutOrderBuyer", Direction: "in", Source: "customer",
			Content: "newer T5 message", SentAt: tMiddle,
		})
		if err != nil {
			t.Fatalf("ingest T5 failed: %v", err)
		}

		// 2. Older real-time message (T0 < T5, IsHistorySync=false) arrives late -> summary stays T5, unread increments to 2
		if _, _, err := pipe.IngestMessage(IngestMsgInput{
			ChannelID: ch.ID, WAMsgID: "IN-T0", PNJID: "14155550999@s.whatsapp.net",
			Direction: "in", Source: "customer", Content: "older T0 message", SentAt: tOlder,
		}); err != nil {
			t.Fatalf("ingest T0 failed: %v", err)
		}

		var conv model.Conversation
		db.Where("contact_id = ? AND channel_id = ?", ct.ID, ch.ID).First(&conv)
		if conv.UnreadCount != 2 {
			t.Fatalf("expected unread_count=2 after out-of-order live inbound, got %d", conv.UnreadCount)
		}
		if conv.LastMsgPreview != "newer T5 message" {
			t.Fatalf("out-of-order older message regressed last_msg_preview to %q", conv.LastMsgPreview)
		}
		if conv.LastMsgAt == nil || !conv.LastMsgAt.Equal(tMiddle) {
			t.Fatalf("out-of-order older message regressed last_msg_at to %v (want %v)", conv.LastMsgAt, tMiddle)
		}

		// 3. Even newer T10 arrives -> summary advances to T10 and unread becomes 3
		if _, _, err := pipe.IngestMessage(IngestMsgInput{
			ChannelID: ch.ID, WAMsgID: "IN-T10", PNJID: "14155550999@s.whatsapp.net",
			Direction: "in", Source: "customer", Content: "newest T10 message", SentAt: tNewest,
		}); err != nil {
			t.Fatalf("ingest T10 failed: %v", err)
		}
		db.First(&conv, conv.ID)
		if conv.UnreadCount != 3 {
			t.Fatalf("expected unread_count=3, got %d", conv.UnreadCount)
		}
		if conv.LastMsgPreview != "newest T10 message" || conv.LastMsgAt == nil || !conv.LastMsgAt.Equal(tNewest) {
			t.Fatalf("expected summary advanced to T10, got preview=%q at=%v", conv.LastMsgPreview, conv.LastMsgAt)
		}

		// Confirm WS message.new for IN-T0 did NOT advertise "older T0 message" as last_msg_preview
		evs := rec.drainByType("message.new")
		for _, ev := range evs {
			raw, _ := json.Marshal(ev.Payload)
			var p struct {
				Message struct {
					WAMsgID string `json:"wa_msg_id"`
				} `json:"message"`
				LastMsgPreview string `json:"last_msg_preview"`
			}
			_ = json.Unmarshal(raw, &p)
			if p.Message.WAMsgID == "IN-T0" && p.LastMsgPreview != "newer T5 message" {
				t.Fatalf("expected WS payload for late IN-T0 to retain 'newer T5 message', got %q", p.LastMsgPreview)
			}
		}
	})

	t.Run("concurrent_out_of_order_inbound_preserves_max_timestamp_and_exact_unread", func(t *testing.T) {
		db := openInboxTestDB(t)
		pipe := NewPipeline(db, ws.NewHub())
		t.Cleanup(pipe.Close)

		ch := model.WAChannel{Name: "Main", ChannelType: model.ChannelTypePersonalQR, ShareMode: model.ShareModeMain, Status: model.ChannelStatusOnline, CircuitState: model.CircuitClosed}
		db.Create(&ch)

		// Pre-resolve contact & conversation once so concurrent goroutines test message ingestion race cleanly
		base := time.Date(2026, 6, 1, 8, 0, 0, 0, time.UTC)
		_, ct, err := pipe.IngestMessage(IngestMsgInput{
			ChannelID: ch.ID, WAMsgID: "IN-SEED", PNJID: "14155550777@s.whatsapp.net",
			PushName: "ConcBuyer", Direction: "in", Source: "customer",
			Content: "seed", SentAt: base,
		})
		if err != nil {
			t.Fatalf("seed ingest: %v", err)
		}

		const total = 20
		// Permute arrival order: newest first, interleaved odd/even
		order := make([]int, 0, total)
		for i := total; i >= 1; i -= 2 {
			order = append(order, i)
		}
		for i := 1; i <= total; i += 2 {
			order = append(order, i)
		}

		var wg sync.WaitGroup
		for _, n := range order {
			n := n
			wg.Add(1)
			go func() {
				defer wg.Done()
				ts := base.Add(time.Duration(n) * time.Minute)
				_, _, err := pipe.IngestMessage(IngestMsgInput{
					ChannelID: ch.ID,
					WAMsgID:   fmt.Sprintf("IN-CONC-%02d", n),
					PNJID:     "14155550777@s.whatsapp.net",
					Direction: "in",
					Source:    "customer",
					Content:   fmt.Sprintf("msg-%02d", n),
					SentAt:    ts,
				})
				if err != nil {
					t.Errorf("concurrent ingest %d failed: %v", n, err)
				}
			}()
		}
		wg.Wait()

		var conv model.Conversation
		db.Where("contact_id = ? AND channel_id = ?", ct.ID, ch.ID).First(&conv)
		if conv.UnreadCount != 1+total {
			t.Fatalf("expected unread_count=%d, got %d", 1+total, conv.UnreadCount)
		}
		maxTS := base.Add(total * time.Minute)
		if conv.LastMsgPreview != fmt.Sprintf("msg-%02d", total) || conv.LastMsgAt == nil || !conv.LastMsgAt.Equal(maxTS) {
			t.Fatalf("expected max summary msg-%02d @ %v, got preview=%q at=%v", total, maxTS, conv.LastMsgPreview, conv.LastMsgAt)
		}
	})
}

func TestGroupDualChannelMobileUpgradeDecrementsOnlyOneUnreadAndIsIdempotent(t *testing.T) {
	db := openInboxTestDB(t)
	hub := ws.NewHub()
	admin := model.User{Username: "boss_grp", PasswordHash: "x", DisplayName: "Boss", Role: model.RoleAdmin, IsActive: true}
	agent := model.User{Username: "sales_grp", PasswordHash: "x", DisplayName: "Sales", Role: model.RoleAgent, IsActive: true}
	db.Create(&admin)
	db.Create(&agent)
	rec := startWSRecorder(t, hub, &admin)

	pipe := NewPipeline(db, hub)
	t.Cleanup(pipe.Close)

	mainCh := model.WAChannel{Name: "Main", ChannelType: model.ChannelTypePersonalQR, ShareMode: model.ShareModeMain, Status: model.ChannelStatusOnline, CircuitState: model.CircuitClosed}
	privCh := model.WAChannel{Name: "Sales Priv", ChannelType: model.ChannelTypePersonalQR, ShareMode: model.ShareModePrivate, OwnerUserID: &agent.ID, Status: model.ChannelStatusOnline, CircuitState: model.CircuitClosed}
	otherCh := model.WAChannel{Name: "Backup Main", ChannelType: model.ChannelTypePersonalQR, ShareMode: model.ShareModeMain, Status: model.ChannelStatusOnline, CircuitState: model.CircuitClosed}
	db.Create(&mainCh)
	db.Create(&privCh)
	db.Create(&otherCh)

	groupJID := "120363000111222@g.us"
	base := time.Date(2026, 6, 1, 9, 0, 0, 0, time.UTC)

	// 1. Two initial customer inbound messages in group -> unread_count = 2
	for i := 1; i <= 2; i++ {
		if _, _, err := pipe.IngestMessage(IngestMsgInput{
			ChannelID:       mainCh.ID,
			WAMsgID:         fmt.Sprintf("GRP-CUST-%d", i),
			GroupJID:        groupJID,
			GroupName:       "VIP Group",
			ParticipantName: "Buyer",
			Direction:       "in",
			Source:          "customer",
			Content:         fmt.Sprintf("cust q%d", i),
			SentAt:          base.Add(time.Duration(i) * time.Minute),
		}); err != nil {
			t.Fatalf("seed customer msg %d failed: %v", i, err)
		}
	}

	// 2. Employee sends from mobile_app -> arrives first on mainCh as "in" -> unread_count = 3
	upgradeMsg, ct, err := pipe.IngestMessage(IngestMsgInput{
		ChannelID:       mainCh.ID,
		WAMsgID:         "GRP-SELF-1",
		GroupJID:        groupJID,
		GroupName:       "VIP Group",
		ParticipantName: "Sales Phone",
		Direction:       "in",
		Source:          "customer",
		Content:         "self mobile reply",
		SentAt:          base.Add(3 * time.Minute),
	})
	if err != nil {
		t.Fatalf("ingest self-as-in failed: %v", err)
	}

	var mainConv model.Conversation
	db.Where("contact_id = ? AND channel_id = ?", ct.ID, mainCh.ID).First(&mainConv)
	if mainConv.UnreadCount != 3 {
		t.Fatalf("expected mainConv unread_count=3 before upgrade, got %d", mainConv.UnreadCount)
	}

	// 3. Same WAMsgID arrives on privCh as out/mobile_app -> upgrades same message.id, decrements unread to 2 (NOT 0)
	upgraded, _, err := pipe.IngestMessage(IngestMsgInput{
		ChannelID: privCh.ID,
		WAMsgID:   "GRP-SELF-1",
		GroupJID:  groupJID,
		GroupName: "VIP Group",
		Direction: "out",
		Source:    "mobile_app",
		Content:   "self mobile reply",
		SentAt:    base.Add(3 * time.Minute),
	})
	if err != nil {
		t.Fatalf("upgrade to out/mobile_app failed: %v", err)
	}
	if upgraded.ID != upgradeMsg.ID {
		t.Fatalf("expected upgraded message.id=%d, got %d", upgradeMsg.ID, upgraded.ID)
	}

	db.First(&mainConv, mainConv.ID)
	if mainConv.UnreadCount != 2 {
		t.Fatalf("expected mainConv unread_count=2 after single-message upgrade (preserving 2 other unreads), got %d", mainConv.UnreadCount)
	}

	// Check WS frame metadata on the upgraded message.new event
	evs := rec.drainByType("message.new")
	foundUpgradeWS := false
	for _, ev := range evs {
		raw, _ := json.Marshal(ev.Payload)
		var p struct {
			MessageID               uint   `json:"message_id"`
			ReclassifiedFromInbound bool   `json:"reclassified_from_inbound"`
			UnreadDelta             *int   `json:"unread_delta"`
			Message                 struct {
				ID        uint   `json:"id"`
				Direction string `json:"direction"`
				Source    string `json:"source"`
			} `json:"message"`
		}
		_ = json.Unmarshal(raw, &p)
		if p.MessageID == upgradeMsg.ID && p.Message.Direction == "out" && p.Message.Source == "mobile_app" {
			foundUpgradeWS = true
			if !p.ReclassifiedFromInbound || p.UnreadDelta == nil || *p.UnreadDelta != -1 {
				t.Fatalf("expected reclassified_from_inbound=true and unread_delta=-1, got %+v", string(raw))
			}
		}
	}
	if !foundUpgradeWS {
		t.Fatalf("expected WS message.new for upgraded message id=%d", upgradeMsg.ID)
	}

	// 4. Replaying same WAMsgID on privCh and another channel must be idempotent (unread remains 2, no extra WS frame)
	beforeReplayCount := len(rec.drainByType("message.new"))
	for _, replayIn := range []IngestMsgInput{
		{
			ChannelID: privCh.ID, WAMsgID: "GRP-SELF-1", GroupJID: groupJID, GroupName: "VIP Group",
			Direction: "out", Source: "mobile_app", Content: "self mobile reply", SentAt: base.Add(3 * time.Minute),
		},
		{
			ChannelID: mainCh.ID, WAMsgID: "GRP-SELF-1", GroupJID: groupJID, GroupName: "VIP Group",
			Direction: "in", Source: "customer", Content: "self mobile reply", SentAt: base.Add(3 * time.Minute),
		},
		{
			ChannelID: otherCh.ID, WAMsgID: "GRP-SELF-1", GroupJID: groupJID, GroupName: "VIP Group",
			Direction: "out", Source: "mobile_app", Content: "self mobile reply", SentAt: base.Add(3 * time.Minute),
		},
	} {
		if _, _, err := pipe.IngestMessage(replayIn); err != nil {
			t.Fatalf("replay ingest failed: %v", err)
		}
	}
	db.First(&mainConv, mainConv.ID)
	if mainConv.UnreadCount != 2 {
		t.Fatalf("expected unread_count to stay 2 after replays, got %d", mainConv.UnreadCount)
	}
	if afterReplayCount := len(rec.drainByType("message.new")); afterReplayCount != beforeReplayCount {
		t.Fatalf("expected no extra message.new events on replay, got %d -> %d", beforeReplayCount, afterReplayCount)
	}

	// 5. Older message upgraded after a newer customer message arrived -> decrements 1 unread while preserving newer summary
	if _, _, err := pipe.IngestMessage(IngestMsgInput{
		ChannelID: mainCh.ID, WAMsgID: "GRP-SELF-OLDER", GroupJID: groupJID, GroupName: "VIP Group",
		ParticipantName: "Sales Phone", Direction: "in", Source: "customer",
		Content: "older self msg", SentAt: base.Add(4 * time.Minute),
	}); err != nil {
		t.Fatalf("ingest older self msg failed: %v", err)
	}
	if _, _, err := pipe.IngestMessage(IngestMsgInput{
		ChannelID: mainCh.ID, WAMsgID: "GRP-CUST-NEWEST", GroupJID: groupJID, GroupName: "VIP Group",
		ParticipantName: "Buyer", Direction: "in", Source: "customer",
		Content: "newest customer msg", SentAt: base.Add(5 * time.Minute),
	}); err != nil {
		t.Fatalf("ingest newest customer msg failed: %v", err)
	}
	db.First(&mainConv, mainConv.ID)
	if mainConv.UnreadCount != 4 {
		t.Fatalf("expected unread_count=4 before older upgrade, got %d", mainConv.UnreadCount)
	}

	if _, _, err := pipe.IngestMessage(IngestMsgInput{
		ChannelID: privCh.ID, WAMsgID: "GRP-SELF-OLDER", GroupJID: groupJID, GroupName: "VIP Group",
		Direction: "out", Source: "mobile_app", Content: "older self msg", SentAt: base.Add(4 * time.Minute),
	}); err != nil {
		t.Fatalf("upgrade older self msg failed: %v", err)
	}
	db.First(&mainConv, mainConv.ID)
	if mainConv.UnreadCount != 3 {
		t.Fatalf("expected unread_count=3 after upgrading older msg, got %d", mainConv.UnreadCount)
	}
	if mainConv.LastMsgPreview != "Buyer: newest customer msg" {
		t.Fatalf("expected mainConv to keep newest customer summary, got %q", mainConv.LastMsgPreview)
	}
	var convs []model.Conversation
	db.Where("contact_id = ?", ct.ID).Find(&convs)
	totalUnread := 0
	for _, cv := range convs {
		totalUnread += cv.UnreadCount
	}
	if totalUnread != 3 {
		t.Fatalf("expected total group unread across conversations=3, got %d", totalUnread)
	}
}

func TestGroupMobileUpgradeUnreadAttributionAtomicityAndConcurrency(t *testing.T) {
	type upgradeWSPayload struct {
		MessageID               uint `json:"message_id"`
		ReclassifiedFromInbound bool `json:"reclassified_from_inbound"`
		UnreadDelta             *int `json:"unread_delta"`
		Message                 struct {
			ID        uint   `json:"id"`
			ChannelID uint   `json:"channel_id"`
			Direction string `json:"direction"`
			Source    string `json:"source"`
		} `json:"message"`
	}

	extractUpgradeEvents := func(evs []ws.Event, msgID uint) []upgradeWSPayload {
		var out []upgradeWSPayload
		for _, ev := range evs {
			raw, _ := json.Marshal(ev.Payload)
			var p upgradeWSPayload
			_ = json.Unmarshal(raw, &p)
			if p.MessageID == msgID && p.Message.Direction == "out" && p.Message.Source == "mobile_app" {
				out = append(out, p)
			}
		}
		return out
	}

	t.Run("already_read_A_then_live_customer_B_then_correct_A", func(t *testing.T) {
		db := openInboxTestDB(t)
		hub := ws.NewHub()
		admin := model.User{Username: "boss_read_a", PasswordHash: "x", DisplayName: "Boss", Role: model.RoleAdmin, IsActive: true}
		agent := model.User{Username: "sales_read_a", PasswordHash: "x", DisplayName: "Sales", Role: model.RoleAgent, IsActive: true}
		db.Create(&admin)
		db.Create(&agent)
		rec := startWSRecorder(t, hub, &admin)

		pipe := NewPipeline(db, hub)
		t.Cleanup(pipe.Close)

		mainCh := model.WAChannel{Name: "Main", ChannelType: model.ChannelTypePersonalQR, ShareMode: model.ShareModeMain, Status: model.ChannelStatusOnline, CircuitState: model.CircuitClosed}
		privCh := model.WAChannel{Name: "Priv", ChannelType: model.ChannelTypePersonalQR, ShareMode: model.ShareModePrivate, OwnerUserID: &agent.ID, Status: model.ChannelStatusOnline, CircuitState: model.CircuitClosed}
		db.Create(&mainCh)
		db.Create(&privCh)

		groupJID := "120363000111301@g.us"
		base := time.Date(2026, 6, 2, 10, 0, 0, 0, time.UTC)

		// 1. A arrives live as inbound -> unread_count = 1
		msgA, ct, err := pipe.IngestMessage(IngestMsgInput{
			ChannelID: mainCh.ID, WAMsgID: "GRP-READ-A", GroupJID: groupJID, GroupName: "Group Read A",
			ParticipantName: "SalesPhone", Direction: "in", Source: "customer",
			Content: "self msg A", SentAt: base.Add(1 * time.Minute),
		})
		if err != nil {
			t.Fatalf("ingest A failed: %v", err)
		}
		var mainConv model.Conversation
		db.Where("contact_id = ? AND channel_id = ?", ct.ID, mainCh.ID).First(&mainConv)
		if mainConv.UnreadCount != 1 {
			t.Fatalf("expected unread_count=1 after live A, got %d", mainConv.UnreadCount)
		}

		// 2. Operator opens group -> clears A's unread to 0
		if cleared := ClearContactUnread(db, hub, *ct, nil); !cleared {
			t.Fatalf("expected ClearContactUnread to clear unread=1")
		}
		db.First(&mainConv, mainConv.ID)
		if mainConv.UnreadCount != 0 {
			t.Fatalf("expected unread_count=0 after ClearContactUnread, got %d", mainConv.UnreadCount)
		}

		// 3. Real customer B arrives live on mainCh -> unread_count = 1
		if _, _, err := pipe.IngestMessage(IngestMsgInput{
			ChannelID: mainCh.ID, WAMsgID: "GRP-CUST-B", GroupJID: groupJID, GroupName: "Group Read A",
			ParticipantName: "CustomerB", Direction: "in", Source: "customer",
			Content: "customer question B", SentAt: base.Add(2 * time.Minute),
		}); err != nil {
			t.Fatalf("ingest B failed: %v", err)
		}
		db.First(&mainConv, mainConv.ID)
		if mainConv.UnreadCount != 1 {
			t.Fatalf("expected unread_count=1 after live B, got %d", mainConv.UnreadCount)
		}

		beforeWS := len(rec.drainByType("message.new"))

		// 4. Delayed out/mobile_app correction for already-read A arrives on privCh -> B's unread MUST stay 1 and delta=0
		upgradedA, _, err := pipe.IngestMessage(IngestMsgInput{
			ChannelID: privCh.ID, WAMsgID: "GRP-READ-A", GroupJID: groupJID, GroupName: "Group Read A",
			Direction: "out", Source: "mobile_app",
			Content: "self msg A", SentAt: base.Add(1 * time.Minute),
		})
		if err != nil {
			t.Fatalf("correct A failed: %v", err)
		}
		if upgradedA.ID != msgA.ID {
			t.Fatalf("expected upgraded message id=%d, got %d", msgA.ID, upgradedA.ID)
		}

		var freshA model.Message
		db.First(&freshA, msgA.ID)
		if freshA.Direction != "out" || freshA.Source != "mobile_app" || freshA.ChannelID != privCh.ID {
			t.Fatalf("expected A upgraded to out/mobile_app on privCh#%d, got dir=%q src=%q ch=%d",
				privCh.ID, freshA.Direction, freshA.Source, freshA.ChannelID)
		}

		db.First(&mainConv, mainConv.ID)
		if mainConv.UnreadCount != 1 {
			t.Fatalf("expected customer B unread_count=1 preserved after correcting already-read A, got %d", mainConv.UnreadCount)
		}

		evs := rec.drainByType("message.new")[beforeWS:]
		ups := extractUpgradeEvents(evs, msgA.ID)
		if len(ups) != 1 || !ups[0].ReclassifiedFromInbound || ups[0].UnreadDelta == nil || *ups[0].UnreadDelta != 0 {
			t.Fatalf("expected 1 WS upgrade event with reclassified_from_inbound=true and unread_delta=0, got %+v", ups)
		}
	})

	t.Run("history_sync_A_then_live_customer_B_then_correct_A", func(t *testing.T) {
		db := openInboxTestDB(t)
		hub := ws.NewHub()
		admin := model.User{Username: "boss_hist_a", PasswordHash: "x", DisplayName: "Boss", Role: model.RoleAdmin, IsActive: true}
		agent := model.User{Username: "sales_hist_a", PasswordHash: "x", DisplayName: "Sales", Role: model.RoleAgent, IsActive: true}
		db.Create(&admin)
		db.Create(&agent)
		rec := startWSRecorder(t, hub, &admin)

		pipe := NewPipeline(db, hub)
		t.Cleanup(pipe.Close)

		mainCh := model.WAChannel{Name: "Main", ChannelType: model.ChannelTypePersonalQR, ShareMode: model.ShareModeMain, Status: model.ChannelStatusOnline, CircuitState: model.CircuitClosed}
		privCh := model.WAChannel{Name: "Priv", ChannelType: model.ChannelTypePersonalQR, ShareMode: model.ShareModePrivate, OwnerUserID: &agent.ID, Status: model.ChannelStatusOnline, CircuitState: model.CircuitClosed}
		db.Create(&mainCh)
		db.Create(&privCh)

		groupJID := "120363000111302@g.us"
		base := time.Date(2026, 6, 2, 10, 0, 0, 0, time.UTC)

		// 1. Historical inbound A synced (never counted toward unread)
		msgA, ct, inserted, err := pipe.IngestHistoryMessage(IngestMsgInput{
			ChannelID: mainCh.ID, WAMsgID: "GRP-HIST-A", GroupJID: groupJID, GroupName: "Group Hist A",
			ParticipantName: "SalesPhone", Direction: "in", Source: "customer",
			Content: "history self A", SentAt: base.Add(-2 * time.Hour),
		})
		if err != nil || !inserted {
			t.Fatalf("ingest history A failed: inserted=%v err=%v", inserted, err)
		}
		var mainConv model.Conversation
		db.Where("contact_id = ? AND channel_id = ?", ct.ID, mainCh.ID).First(&mainConv)
		if mainConv.UnreadCount != 0 {
			t.Fatalf("expected unread_count=0 after history sync A, got %d", mainConv.UnreadCount)
		}

		// 2. Real customer B arrives live -> unread_count = 1
		if _, _, err := pipe.IngestMessage(IngestMsgInput{
			ChannelID: mainCh.ID, WAMsgID: "GRP-LIVE-B", GroupJID: groupJID, GroupName: "Group Hist A",
			ParticipantName: "CustomerB", Direction: "in", Source: "customer",
			Content: "live customer B", SentAt: base.Add(1 * time.Minute),
		}); err != nil {
			t.Fatalf("ingest live B failed: %v", err)
		}
		db.First(&mainConv, mainConv.ID)
		if mainConv.UnreadCount != 1 {
			t.Fatalf("expected unread_count=1 after live B, got %d", mainConv.UnreadCount)
		}

		beforeWS := len(rec.drainByType("message.new"))

		// 3. Another channel corrects historical A to out/mobile_app -> B's unread MUST stay 1 and delta=0
		if _, _, err := pipe.IngestMessage(IngestMsgInput{
			ChannelID: privCh.ID, WAMsgID: "GRP-HIST-A", GroupJID: groupJID, GroupName: "Group Hist A",
			Direction: "out", Source: "mobile_app",
			Content: "history self A", SentAt: base.Add(-2 * time.Hour),
		}); err != nil {
			t.Fatalf("correct history A failed: %v", err)
		}

		var freshA model.Message
		db.First(&freshA, msgA.ID)
		if freshA.Direction != "out" || freshA.Source != "mobile_app" || freshA.ChannelID != privCh.ID {
			t.Fatalf("expected history A upgraded to out/mobile_app on privCh#%d, got dir=%q src=%q ch=%d",
				privCh.ID, freshA.Direction, freshA.Source, freshA.ChannelID)
		}

		db.First(&mainConv, mainConv.ID)
		if mainConv.UnreadCount != 1 {
			t.Fatalf("expected customer B unread_count=1 preserved after correcting history A, got %d", mainConv.UnreadCount)
		}

		evs := rec.drainByType("message.new")[beforeWS:]
		ups := extractUpgradeEvents(evs, msgA.ID)
		if len(ups) != 1 || !ups[0].ReclassifiedFromInbound || ups[0].UnreadDelta == nil || *ups[0].UnreadDelta != 0 {
			t.Fatalf("expected 1 WS upgrade event with reclassified_from_inbound=true and unread_delta=0, got %+v", ups)
		}
	})

	t.Run("unread_A_decrements_once_and_broadcasts_to_authorized_audience_only", func(t *testing.T) {
		db := openInboxTestDB(t)
		hub := ws.NewHub()
		admin := model.User{Username: "boss_aud", PasswordHash: "x", DisplayName: "Boss", Role: model.RoleAdmin, IsActive: true}
		agentAuth := model.User{Username: "sales_auth", PasswordHash: "x", DisplayName: "SalesAuth", Role: model.RoleAgent, IsActive: true}
		agentUnrel := model.User{Username: "sales_unrel", PasswordHash: "x", DisplayName: "SalesUnrel", Role: model.RoleAgent, IsActive: true}
		db.Create(&admin)
		db.Create(&agentAuth)
		db.Create(&agentUnrel)

		recAdmin := startWSRecorder(t, hub, &admin)
		recAuth := startWSRecorder(t, hub, &agentAuth)
		recUnrel := startWSRecorder(t, hub, &agentUnrel)

		pipe := NewPipeline(db, hub)
		t.Cleanup(pipe.Close)

		mainCh := model.WAChannel{Name: "Main", ChannelType: model.ChannelTypePersonalQR, ShareMode: model.ShareModeMain, Status: model.ChannelStatusOnline, CircuitState: model.CircuitClosed}
		privCh := model.WAChannel{Name: "PrivAuth", ChannelType: model.ChannelTypePersonalQR, ShareMode: model.ShareModePrivate, OwnerUserID: &agentAuth.ID, Status: model.ChannelStatusOnline, CircuitState: model.CircuitClosed}
		db.Create(&mainCh)
		db.Create(&privCh)

		groupJID := "120363000111303@g.us"
		base := time.Date(2026, 6, 2, 10, 0, 0, 0, time.UTC)

		// Seed group owned by agentAuth so unrelated agents are excluded
		ct, _, err := pipe.SyncJoinedGroup(SyncGroupInput{
			ChannelID: privCh.ID, GroupJID: groupJID, GroupName: "Group Auth",
		})
		if err != nil {
			t.Fatalf("sync joined group failed: %v", err)
		}
		if ct.OwnerUserID == nil || *ct.OwnerUserID != agentAuth.ID {
			t.Fatalf("expected group owner=%d, got %v", agentAuth.ID, ct.OwnerUserID)
		}

		// Live customer B + live A on mainCh -> unread = 2
		if _, _, err := pipe.IngestMessage(IngestMsgInput{
			ChannelID: mainCh.ID, WAMsgID: "GRP-AUD-B", GroupJID: groupJID, GroupName: "Group Auth",
			ParticipantName: "Buyer", Direction: "in", Source: "customer",
			Content: "buyer msg", SentAt: base.Add(1 * time.Minute),
		}); err != nil {
			t.Fatalf("ingest B failed: %v", err)
		}
		msgA, _, err := pipe.IngestMessage(IngestMsgInput{
			ChannelID: mainCh.ID, WAMsgID: "GRP-AUD-A", GroupJID: groupJID, GroupName: "Group Auth",
			ParticipantName: "SalesAuth", Direction: "in", Source: "customer",
			Content: "self msg", SentAt: base.Add(2 * time.Minute),
		})
		if err != nil {
			t.Fatalf("ingest A failed: %v", err)
		}

		beforeAdmin := len(recAdmin.drainByType("message.new"))
		beforeAuth := len(recAuth.drainByType("message.new"))
		beforeUnrel := len(recUnrel.drainByType("message.new"))

		// Correct A on privCh -> unread = 1, authorized recipients see delta=-1, unrelated sees 0
		if _, _, err := pipe.IngestMessage(IngestMsgInput{
			ChannelID: privCh.ID, WAMsgID: "GRP-AUD-A", GroupJID: groupJID, GroupName: "Group Auth",
			Direction: "out", Source: "mobile_app",
			Content: "self msg", SentAt: base.Add(2 * time.Minute),
		}); err != nil {
			t.Fatalf("upgrade A failed: %v", err)
		}

		var mainConv model.Conversation
		db.Where("contact_id = ? AND channel_id = ?", ct.ID, mainCh.ID).First(&mainConv)
		if mainConv.UnreadCount != 1 {
			t.Fatalf("expected unread_count=1 after upgrading unread A, got %d", mainConv.UnreadCount)
		}

		adminUps := extractUpgradeEvents(recAdmin.drainByType("message.new")[beforeAdmin:], msgA.ID)
		authUps := extractUpgradeEvents(recAuth.drainByType("message.new")[beforeAuth:], msgA.ID)
		unrelEvs := recUnrel.drainByType("message.new")[beforeUnrel:]
		if len(adminUps) != 1 || adminUps[0].UnreadDelta == nil || *adminUps[0].UnreadDelta != -1 {
			t.Fatalf("expected admin to receive 1 upgrade with unread_delta=-1, got %+v", adminUps)
		}
		if len(authUps) != 1 || authUps[0].UnreadDelta == nil || *authUps[0].UnreadDelta != -1 {
			t.Fatalf("expected authorized agent to receive 1 upgrade with unread_delta=-1, got %+v", authUps)
		}
		if len(unrelEvs) != 0 {
			t.Fatalf("expected unrelated agent to receive 0 events, got %d", len(unrelEvs))
		}
	})

	t.Run("partial_write_failure_on_messages_update_and_retry", func(t *testing.T) {
		db := openInboxTestDB(t)
		hub := ws.NewHub()
		admin := model.User{Username: "boss_fail_msg", PasswordHash: "x", DisplayName: "Boss", Role: model.RoleAdmin, IsActive: true}
		agent := model.User{Username: "sales_fail_msg", PasswordHash: "x", DisplayName: "Sales", Role: model.RoleAgent, IsActive: true}
		db.Create(&admin)
		db.Create(&agent)
		rec := startWSRecorder(t, hub, &admin)

		pipe := NewPipeline(db, hub)
		t.Cleanup(pipe.Close)

		mainCh := model.WAChannel{Name: "Main", ChannelType: model.ChannelTypePersonalQR, ShareMode: model.ShareModeMain, Status: model.ChannelStatusOnline, CircuitState: model.CircuitClosed}
		privCh := model.WAChannel{Name: "Priv", ChannelType: model.ChannelTypePersonalQR, ShareMode: model.ShareModePrivate, OwnerUserID: &agent.ID, Status: model.ChannelStatusOnline, CircuitState: model.CircuitClosed}
		db.Create(&mainCh)
		db.Create(&privCh)

		groupJID := "120363000111304@g.us"
		base := time.Date(2026, 6, 2, 10, 0, 0, 0, time.UTC)

		_, ct, err := pipe.IngestMessage(IngestMsgInput{
			ChannelID: mainCh.ID, WAMsgID: "GRP-FM-B", GroupJID: groupJID, GroupName: "Group Fail Msg",
			ParticipantName: "Buyer", Direction: "in", Source: "customer",
			Content: "buyer msg", SentAt: base.Add(1 * time.Minute),
		})
		if err != nil {
			t.Fatalf("ingest B failed: %v", err)
		}
		msgA, _, err := pipe.IngestMessage(IngestMsgInput{
			ChannelID: mainCh.ID, WAMsgID: "GRP-FM-A", GroupJID: groupJID, GroupName: "Group Fail Msg",
			ParticipantName: "SalesPhone", Direction: "in", Source: "customer",
			Content: "self msg", SentAt: base.Add(2 * time.Minute),
		})
		if err != nil {
			t.Fatalf("ingest A failed: %v", err)
		}

		beforeFailWS := len(rec.drainByType("message.new"))
		if err := db.Exec(`CREATE TRIGGER abort_upgrade_msg BEFORE UPDATE ON messages BEGIN SELECT RAISE(ABORT, 'injected_msg_update_err'); END;`).Error; err != nil {
			t.Fatalf("create trigger failed: %v", err)
		}

		_, _, upgradeErr := pipe.IngestMessage(IngestMsgInput{
			ChannelID: privCh.ID, WAMsgID: "GRP-FM-A", GroupJID: groupJID, GroupName: "Group Fail Msg",
			Direction: "out", Source: "mobile_app",
			Content: "self msg", SentAt: base.Add(2 * time.Minute),
		})
		if upgradeErr == nil {
			t.Fatalf("expected error when messages update fails")
		}

		var mainConv model.Conversation
		db.Where("contact_id = ? AND channel_id = ?", ct.ID, mainCh.ID).First(&mainConv)
		if mainConv.UnreadCount != 2 {
			t.Fatalf("expected unread_count=2 preserved on message update error, got %d", mainConv.UnreadCount)
		}
		var freshA model.Message
		db.First(&freshA, msgA.ID)
		if freshA.Direction != "in" || freshA.ChannelID != mainCh.ID {
			t.Fatalf("expected A unchanged as in on mainCh#%d, got dir=%q ch=%d", mainCh.ID, freshA.Direction, freshA.ChannelID)
		}
		if len(rec.drainByType("message.new")) != beforeFailWS {
			t.Fatalf("expected 0 WS message.new events on failed upgrade")
		}

		// Drop trigger and retry -> succeeds cleanly once, subsequent retry is idempotent
		if err := db.Exec(`DROP TRIGGER abort_upgrade_msg;`).Error; err != nil {
			t.Fatalf("drop trigger failed: %v", err)
		}
		if _, _, err := pipe.IngestMessage(IngestMsgInput{
			ChannelID: privCh.ID, WAMsgID: "GRP-FM-A", GroupJID: groupJID, GroupName: "Group Fail Msg",
			Direction: "out", Source: "mobile_app",
			Content: "self msg", SentAt: base.Add(2 * time.Minute),
		}); err != nil {
			t.Fatalf("retry upgrade A failed: %v", err)
		}
		db.First(&mainConv, mainConv.ID)
		if mainConv.UnreadCount != 1 {
			t.Fatalf("expected unread_count=1 after successful retry, got %d", mainConv.UnreadCount)
		}
		db.First(&freshA, msgA.ID)
		if freshA.Direction != "out" || freshA.Source != "mobile_app" {
			t.Fatalf("expected A upgraded on retry, got dir=%q src=%q", freshA.Direction, freshA.Source)
		}
		ups := extractUpgradeEvents(rec.drainByType("message.new")[beforeFailWS:], msgA.ID)
		if len(ups) != 1 || ups[0].UnreadDelta == nil || *ups[0].UnreadDelta != -1 {
			t.Fatalf("expected 1 WS upgrade event with unread_delta=-1 after retry, got %+v", ups)
		}

		beforeSecondRetryWS := len(rec.drainByType("message.new"))
		if _, _, err := pipe.IngestMessage(IngestMsgInput{
			ChannelID: privCh.ID, WAMsgID: "GRP-FM-A", GroupJID: groupJID, GroupName: "Group Fail Msg",
			Direction: "out", Source: "mobile_app",
			Content: "self msg", SentAt: base.Add(2 * time.Minute),
		}); err != nil {
			t.Fatalf("second retry failed: %v", err)
		}
		db.First(&mainConv, mainConv.ID)
		if mainConv.UnreadCount != 1 {
			t.Fatalf("expected unread_count to stay 1 on second retry, got %d", mainConv.UnreadCount)
		}
		if len(rec.drainByType("message.new")) != beforeSecondRetryWS {
			t.Fatalf("expected 0 extra WS broadcasts on second retry")
		}
	})

	t.Run("partial_write_failure_on_conversations_update_rolls_back_and_retry", func(t *testing.T) {
		db := openInboxTestDB(t)
		hub := ws.NewHub()
		admin := model.User{Username: "boss_fail_conv", PasswordHash: "x", DisplayName: "Boss", Role: model.RoleAdmin, IsActive: true}
		agent := model.User{Username: "sales_fail_conv", PasswordHash: "x", DisplayName: "Sales", Role: model.RoleAgent, IsActive: true}
		db.Create(&admin)
		db.Create(&agent)
		rec := startWSRecorder(t, hub, &admin)

		pipe := NewPipeline(db, hub)
		t.Cleanup(pipe.Close)

		mainCh := model.WAChannel{Name: "Main", ChannelType: model.ChannelTypePersonalQR, ShareMode: model.ShareModeMain, Status: model.ChannelStatusOnline, CircuitState: model.CircuitClosed}
		privCh := model.WAChannel{Name: "Priv", ChannelType: model.ChannelTypePersonalQR, ShareMode: model.ShareModePrivate, OwnerUserID: &agent.ID, Status: model.ChannelStatusOnline, CircuitState: model.CircuitClosed}
		db.Create(&mainCh)
		db.Create(&privCh)

		groupJID := "120363000111305@g.us"
		base := time.Date(2026, 6, 2, 10, 0, 0, 0, time.UTC)

		if _, _, err := pipe.SyncJoinedGroup(SyncGroupInput{
			ChannelID: privCh.ID, GroupJID: groupJID, GroupName: "Group Fail Conv",
		}); err != nil {
			t.Fatalf("sync joined group failed: %v", err)
		}
		_, ct, err := pipe.IngestMessage(IngestMsgInput{
			ChannelID: mainCh.ID, WAMsgID: "GRP-FC-B", GroupJID: groupJID, GroupName: "Group Fail Conv",
			ParticipantName: "Buyer", Direction: "in", Source: "customer",
			Content: "buyer msg", SentAt: base.Add(1 * time.Minute),
		})
		if err != nil {
			t.Fatalf("ingest B failed: %v", err)
		}
		msgA, _, err := pipe.IngestMessage(IngestMsgInput{
			ChannelID: mainCh.ID, WAMsgID: "GRP-FC-A", GroupJID: groupJID, GroupName: "Group Fail Conv",
			ParticipantName: "SalesPhone", Direction: "in", Source: "customer",
			Content: "self msg", SentAt: base.Add(2 * time.Minute),
		})
		if err != nil {
			t.Fatalf("ingest A failed: %v", err)
		}

		beforeFailWS := len(rec.drainByType("message.new"))
		if err := db.Exec(`CREATE TRIGGER abort_upgrade_conv BEFORE UPDATE ON conversations BEGIN SELECT RAISE(ABORT, 'injected_conv_update_err'); END;`).Error; err != nil {
			t.Fatalf("create trigger failed: %v", err)
		}

		_, _, upgradeErr := pipe.IngestMessage(IngestMsgInput{
			ChannelID: privCh.ID, WAMsgID: "GRP-FC-A", GroupJID: groupJID, GroupName: "Group Fail Conv",
			Direction: "out", Source: "mobile_app",
			Content: "self msg", SentAt: base.Add(2 * time.Minute),
		})
		if upgradeErr == nil {
			t.Fatalf("expected error when conversations update fails")
		}

		// Both message upgrade and unread decrement must have rolled back cleanly!
		var freshA model.Message
		db.First(&freshA, msgA.ID)
		if freshA.Direction != "in" || freshA.ChannelID != mainCh.ID {
			t.Fatalf("expected A rolled back to in on mainCh#%d, got dir=%q ch=%d", mainCh.ID, freshA.Direction, freshA.ChannelID)
		}
		var mainConv model.Conversation
		db.Where("contact_id = ? AND channel_id = ?", ct.ID, mainCh.ID).First(&mainConv)
		if mainConv.UnreadCount != 2 {
			t.Fatalf("expected unread_count=2 preserved on rollback, got %d", mainConv.UnreadCount)
		}
		if len(rec.drainByType("message.new")) != beforeFailWS {
			t.Fatalf("expected 0 WS message.new events on rolled-back upgrade")
		}

		if err := db.Exec(`DROP TRIGGER abort_upgrade_conv;`).Error; err != nil {
			t.Fatalf("drop trigger failed: %v", err)
		}
		if _, _, err := pipe.IngestMessage(IngestMsgInput{
			ChannelID: privCh.ID, WAMsgID: "GRP-FC-A", GroupJID: groupJID, GroupName: "Group Fail Conv",
			Direction: "out", Source: "mobile_app",
			Content: "self msg", SentAt: base.Add(2 * time.Minute),
		}); err != nil {
			t.Fatalf("retry upgrade A failed: %v", err)
		}

		db.First(&mainConv, mainConv.ID)
		if mainConv.UnreadCount != 1 {
			t.Fatalf("expected unread_count=1 after successful retry, got %d", mainConv.UnreadCount)
		}
		db.First(&freshA, msgA.ID)
		if freshA.Direction != "out" || freshA.Source != "mobile_app" || freshA.ChannelID != privCh.ID {
			t.Fatalf("expected A upgraded after retry, got dir=%q src=%q ch=%d", freshA.Direction, freshA.Source, freshA.ChannelID)
		}
		ups := extractUpgradeEvents(rec.drainByType("message.new")[beforeFailWS:], msgA.ID)
		if len(ups) != 1 || ups[0].UnreadDelta == nil || *ups[0].UnreadDelta != -1 {
			t.Fatalf("expected 1 WS upgrade event with unread_delta=-1 after retry, got %+v", ups)
		}

		// Repeat retry must not double decrement or broadcast again
		beforeSecondRetryWS := len(rec.drainByType("message.new"))
		if _, _, err := pipe.IngestMessage(IngestMsgInput{
			ChannelID: privCh.ID, WAMsgID: "GRP-FC-A", GroupJID: groupJID, GroupName: "Group Fail Conv",
			Direction: "out", Source: "mobile_app",
			Content: "self msg", SentAt: base.Add(2 * time.Minute),
		}); err != nil {
			t.Fatalf("second retry failed: %v", err)
		}
		db.First(&mainConv, mainConv.ID)
		if mainConv.UnreadCount != 1 {
			t.Fatalf("expected unread_count=1 on second retry, got %d", mainConv.UnreadCount)
		}
		if len(rec.drainByType("message.new")) != beforeSecondRetryWS {
			t.Fatalf("expected 0 extra WS broadcasts on second retry")
		}
	})

	t.Run("concurrent_dual_corrections_consume_once_and_broadcast_once", func(t *testing.T) {
		db := openInboxTestDB(t)
		hub := ws.NewHub()
		admin := model.User{Username: "boss_conc_up", PasswordHash: "x", DisplayName: "Boss", Role: model.RoleAdmin, IsActive: true}
		agent1 := model.User{Username: "sales_conc_1", PasswordHash: "x", DisplayName: "Sales1", Role: model.RoleAgent, IsActive: true}
		agent2 := model.User{Username: "sales_conc_2", PasswordHash: "x", DisplayName: "Sales2", Role: model.RoleAgent, IsActive: true}
		db.Create(&admin)
		db.Create(&agent1)
		db.Create(&agent2)
		rec := startWSRecorder(t, hub, &admin)

		pipe1 := NewPipeline(db, hub)
		pipe2 := NewPipeline(db, hub)
		t.Cleanup(pipe1.Close)
		t.Cleanup(pipe2.Close)

		mainCh := model.WAChannel{Name: "Main", ChannelType: model.ChannelTypePersonalQR, ShareMode: model.ShareModeMain, Status: model.ChannelStatusOnline, CircuitState: model.CircuitClosed}
		privCh1 := model.WAChannel{Name: "Priv1", ChannelType: model.ChannelTypePersonalQR, ShareMode: model.ShareModePrivate, OwnerUserID: &agent1.ID, Status: model.ChannelStatusOnline, CircuitState: model.CircuitClosed}
		privCh2 := model.WAChannel{Name: "Priv2", ChannelType: model.ChannelTypePersonalQR, ShareMode: model.ShareModePrivate, OwnerUserID: &agent2.ID, Status: model.ChannelStatusOnline, CircuitState: model.CircuitClosed}
		db.Create(&mainCh)
		db.Create(&privCh1)
		db.Create(&privCh2)

		groupJID := "120363000111306@g.us"
		base := time.Date(2026, 6, 2, 10, 0, 0, 0, time.UTC)

		// Customer B, Customer C, and Self A arrive live on mainCh -> unread = 3
		for _, id := range []string{"GRP-CONC-B", "GRP-CONC-C"} {
			if _, _, err := pipe1.IngestMessage(IngestMsgInput{
				ChannelID: mainCh.ID, WAMsgID: id, GroupJID: groupJID, GroupName: "Group Conc",
				ParticipantName: "Buyer", Direction: "in", Source: "customer",
				Content: "buyer " + id, SentAt: base.Add(1 * time.Minute),
			}); err != nil {
				t.Fatalf("ingest %s failed: %v", id, err)
			}
		}
		msgA, ct, err := pipe1.IngestMessage(IngestMsgInput{
			ChannelID: mainCh.ID, WAMsgID: "GRP-CONC-A", GroupJID: groupJID, GroupName: "Group Conc",
			ParticipantName: "SalesPhone", Direction: "in", Source: "customer",
			Content: "self conc A", SentAt: base.Add(2 * time.Minute),
		})
		if err != nil {
			t.Fatalf("ingest A failed: %v", err)
		}

		// Pre-create conversations for privCh1 & privCh2 to isolate the concurrent upgrade race cleanly
		if _, _, err := pipe1.SyncJoinedGroup(SyncGroupInput{ChannelID: privCh1.ID, GroupJID: groupJID, GroupName: "Group Conc"}); err != nil {
			t.Fatalf("sync privCh1: %v", err)
		}
		if _, _, err := pipe2.SyncJoinedGroup(SyncGroupInput{ChannelID: privCh2.ID, GroupJID: groupJID, GroupName: "Group Conc"}); err != nil {
			t.Fatalf("sync privCh2: %v", err)
		}

		beforeWS := len(rec.drainByType("message.new"))

		start := make(chan struct{})
		errs := make(chan error, 2)
		var wg sync.WaitGroup
		runUpgrade := func(p *Pipeline, chID uint) {
			defer wg.Done()
			<-start
			_, _, err := p.IngestMessage(IngestMsgInput{
				ChannelID: chID, WAMsgID: "GRP-CONC-A", GroupJID: groupJID, GroupName: "Group Conc",
				Direction: "out", Source: "mobile_app",
				Content: "self conc A", SentAt: base.Add(2 * time.Minute),
			})
			errs <- err
		}
		wg.Add(2)
		go runUpgrade(pipe1, privCh1.ID)
		go runUpgrade(pipe2, privCh2.ID)
		close(start)
		wg.Wait()
		close(errs)
		for err := range errs {
			if err != nil {
				t.Fatalf("concurrent upgrade returned error: %v", err)
			}
		}

		var mainConv model.Conversation
		db.Where("contact_id = ? AND channel_id = ?", ct.ID, mainCh.ID).First(&mainConv)
		if mainConv.UnreadCount != 2 {
			t.Fatalf("expected unread_count=2 (decremented exactly once across 2 concurrent corrections), got %d", mainConv.UnreadCount)
		}
		var freshA model.Message
		db.First(&freshA, msgA.ID)
		if freshA.Direction != "out" || freshA.Source != "mobile_app" {
			t.Fatalf("expected A upgraded to out/mobile_app, got dir=%q src=%q", freshA.Direction, freshA.Source)
		}

		evs := rec.drainByType("message.new")[beforeWS:]
		ups := extractUpgradeEvents(evs, msgA.ID)
		if len(ups) != 1 || !ups[0].ReclassifiedFromInbound || ups[0].UnreadDelta == nil || *ups[0].UnreadDelta != -1 {
			t.Fatalf("expected exactly 1 WS upgrade broadcast with unread_delta=-1, got %+v", ups)
		}
	})

	t.Run("legacy_pre_migration_unread_predictable_compatibility", func(t *testing.T) {
		db := openInboxTestDB(t)
		hub := ws.NewHub()
		admin := model.User{Username: "boss_legacy", PasswordHash: "x", DisplayName: "Boss", Role: model.RoleAdmin, IsActive: true}
		agent := model.User{Username: "sales_legacy", PasswordHash: "x", DisplayName: "Sales", Role: model.RoleAgent, IsActive: true}
		db.Create(&admin)
		db.Create(&agent)
		rec := startWSRecorder(t, hub, &admin)

		pipe := NewPipeline(db, hub)
		t.Cleanup(pipe.Close)

		mainCh := model.WAChannel{Name: "Main", ChannelType: model.ChannelTypePersonalQR, ShareMode: model.ShareModeMain, Status: model.ChannelStatusOnline, CircuitState: model.CircuitClosed}
		privCh := model.WAChannel{Name: "Priv", ChannelType: model.ChannelTypePersonalQR, ShareMode: model.ShareModePrivate, OwnerUserID: &agent.ID, Status: model.ChannelStatusOnline, CircuitState: model.CircuitClosed}
		db.Create(&mainCh)
		db.Create(&privCh)

		groupJID := "120363000111307@g.us"
		base := time.Date(2026, 6, 2, 10, 0, 0, 0, time.UTC)

		ct := model.Contact{IsGroup: true, GroupJID: groupJID, DisplayName: "Legacy Group", Stage: "following"}
		db.Create(&ct)
		db.Create(&model.ContactIdentity{ContactID: ct.ID, IDType: identity.TypeWAGroup, IDValue: groupJID})
		mainConv := model.Conversation{
			ContactID: ct.ID, ChannelID: mainCh.ID, UnreadCount: 2,
			LastMsgPreview: "SalesPhone: legacy self", LastMsgAt: &base, Status: "open",
		}
		db.Create(&mainConv)
		legacyA := model.Message{
			ConversationID: mainConv.ID, ContactID: ct.ID, ChannelID: mainCh.ID,
			WAMsgID: "GRP-LEGACY-A", Direction: "in", Source: "customer",
			ParticipantName: "SalesPhone", Content: "legacy self", AckStatus: "read", SentAt: base,
		}
		db.Create(&legacyA)

		// New live customer B arrives -> unread_count = 3 (legacy 2 + new 1)
		if _, _, err := pipe.IngestMessage(IngestMsgInput{
			ChannelID: mainCh.ID, WAMsgID: "GRP-LEGACY-B", GroupJID: groupJID, GroupName: "Legacy Group",
			ParticipantName: "Buyer", Direction: "in", Source: "customer",
			Content: "buyer B", SentAt: base.Add(1 * time.Minute),
		}); err != nil {
			t.Fatalf("ingest B failed: %v", err)
		}

		beforeWS := len(rec.drainByType("message.new"))

		// Correct legacy A -> upgrades safely without guessing/stealing from unread_count
		if _, _, err := pipe.IngestMessage(IngestMsgInput{
			ChannelID: privCh.ID, WAMsgID: "GRP-LEGACY-A", GroupJID: groupJID, GroupName: "Legacy Group",
			Direction: "out", Source: "mobile_app", Content: "legacy self", SentAt: base,
		}); err != nil {
			t.Fatalf("upgrade legacy A failed: %v", err)
		}

		var freshA model.Message
		db.First(&freshA, legacyA.ID)
		if freshA.Direction != "out" || freshA.Source != "mobile_app" || freshA.ChannelID != privCh.ID {
			t.Fatalf("expected legacy A upgraded, got dir=%q src=%q ch=%d", freshA.Direction, freshA.Source, freshA.ChannelID)
		}
		db.First(&mainConv, mainConv.ID)
		if mainConv.UnreadCount != 3 {
			t.Fatalf("expected conservative legacy unread_count=3 preserved, got %d", mainConv.UnreadCount)
		}
		ups := extractUpgradeEvents(rec.drainByType("message.new")[beforeWS:], legacyA.ID)
		if len(ups) != 1 || ups[0].UnreadDelta == nil || *ups[0].UnreadDelta != 0 {
			t.Fatalf("expected legacy upgrade WS unread_delta=0, got %+v", ups)
		}

		// ClearContactUnread still clears legacy + new unreads to 0
		if cleared := ClearContactUnread(db, hub, ct, nil); !cleared {
			t.Fatalf("expected ClearContactUnread to succeed")
		}
		db.First(&mainConv, mainConv.ID)
		if mainConv.UnreadCount != 0 {
			t.Fatalf("expected unread_count=0 after ClearContactUnread, got %d", mainConv.UnreadCount)
		}
	})

	t.Run("identity_merge_preserves_unread_counted_and_clear_rolls_back_on_error", func(t *testing.T) {
		db := openInboxTestDB(t)
		hub := ws.NewHub()
		admin := model.User{Username: "boss_merge", PasswordHash: "x", DisplayName: "Boss", Role: model.RoleAdmin, IsActive: true}
		db.Create(&admin)
		rec := startWSRecorder(t, hub, &admin)

		pipe := NewPipeline(db, hub)
		t.Cleanup(pipe.Close)

		ch := model.WAChannel{Name: "Main", ChannelType: model.ChannelTypePersonalQR, ShareMode: model.ShareModeMain, OwnerUserID: &admin.ID, Status: model.ChannelStatusOnline, CircuitState: model.CircuitClosed}
		db.Create(&ch)

		base := time.Date(2026, 6, 2, 11, 0, 0, 0, time.UTC)

		// Separate contacts by PN and LID, each receiving a live inbound message
		msgPN, keepCt, err := pipe.IngestMessage(IngestMsgInput{
			ChannelID: ch.ID, WAMsgID: "DM-PN-1", PNJID: "14155551111@s.whatsapp.net",
			PushName: "MergeBuyer", Direction: "in", Source: "customer",
			Content: "from pn", SentAt: base,
		})
		if err != nil {
			t.Fatalf("ingest PN failed: %v", err)
		}
		msgLID, dropCt, err := pipe.IngestMessage(IngestMsgInput{
			ChannelID: ch.ID, WAMsgID: "DM-LID-1", LIDJID: "777888999@lid",
			Direction: "in", Source: "customer",
			Content: "from lid", SentAt: base.Add(1 * time.Minute),
		})
		if err != nil {
			t.Fatalf("ingest LID failed: %v", err)
		}
		if keepCt.ID == dropCt.ID {
			t.Fatalf("expected distinct contacts before merge")
		}

		// Trigger merge via a third message carrying both PN and LID
		_, mergedCt, err := pipe.IngestMessage(IngestMsgInput{
			ChannelID: ch.ID, WAMsgID: "DM-BOTH-2",
			PNJID: "14155551111@s.whatsapp.net", LIDJID: "777888999@lid",
			Direction: "in", Source: "customer",
			Content: "both ids", SentAt: base.Add(2 * time.Minute),
		})
		if err != nil {
			t.Fatalf("merge ingest failed: %v", err)
		}
		if mergedCt.ID != keepCt.ID {
			t.Fatalf("expected keepCt.ID=%d after merge, got %d", keepCt.ID, mergedCt.ID)
		}

		var conv model.Conversation
		db.Where("contact_id = ? AND channel_id = ?", mergedCt.ID, ch.ID).First(&conv)
		if conv.UnreadCount != 3 {
			t.Fatalf("expected merged unread_count=3, got %d", conv.UnreadCount)
		}
		var countedCnt int64
		db.Model(&model.Message{}).Where("contact_id = ? AND unread_counted = ?", mergedCt.ID, true).Count(&countedCnt)
		if countedCnt != 3 {
			t.Fatalf("expected 3 unread_counted messages after merge, got %d", countedCnt)
		}

		// Inject failure on messages update during ClearContactUnread -> conversation unread_count=3 must roll back and no contact.read broadcast
		beforeReadWS := len(rec.drainByType("contact.read"))
		if err := db.Exec(`CREATE TRIGGER abort_clear_msg BEFORE UPDATE ON messages BEGIN SELECT RAISE(ABORT, 'injected_clear_msg_err'); END;`).Error; err != nil {
			t.Fatalf("create trigger failed: %v", err)
		}
		if cleared := ClearContactUnread(db, hub, *mergedCt, nil); cleared {
			t.Fatalf("expected ClearContactUnread to return false when messages update fails")
		}
		db.First(&conv, conv.ID)
		if conv.UnreadCount != 3 {
			t.Fatalf("expected unread_count=3 rolled back on ClearContactUnread error, got %d", conv.UnreadCount)
		}
		if len(rec.drainByType("contact.read")) != beforeReadWS {
			t.Fatalf("expected 0 contact.read broadcasts on failed ClearContactUnread")
		}

		if err := db.Exec(`DROP TRIGGER abort_clear_msg;`).Error; err != nil {
			t.Fatalf("drop trigger failed: %v", err)
		}
		if cleared := ClearContactUnread(db, hub, *mergedCt, nil); !cleared {
			t.Fatalf("expected ClearContactUnread retry to succeed")
		}
		db.First(&conv, conv.ID)
		if conv.UnreadCount != 0 {
			t.Fatalf("expected unread_count=0 after ClearContactUnread, got %d", conv.UnreadCount)
		}
		db.Model(&model.Message{}).Where("contact_id = ? AND unread_counted = ?", mergedCt.ID, true).Count(&countedCnt)
		if countedCnt != 0 {
			t.Fatalf("expected 0 unread_counted messages after ClearContactUnread, got %d", countedCnt)
		}
		var m1, m2 model.Message
		db.First(&m1, msgPN.ID)
		db.First(&m2, msgLID.ID)
		if m1.UnreadCounted || m2.UnreadCounted {
			t.Fatalf("expected migrated messages unread_counted=false after ClearContactUnread")
		}
		if len(rec.drainByType("contact.read")) != beforeReadWS+1 {
			t.Fatalf("expected 1 contact.read broadcast on successful ClearContactUnread")
		}
	})
}

type twoPartyBarrier struct {
	mu      sync.Mutex
	waiting int
	ch      chan struct{}
}

func newTwoPartyBarrier() *twoPartyBarrier {
	return &twoPartyBarrier{ch: make(chan struct{})}
}

func (b *twoPartyBarrier) arrive(timeout time.Duration) bool {
	if b == nil {
		return true
	}
	b.mu.Lock()
	b.waiting++
	if b.waiting == 2 {
		close(b.ch)
		b.mu.Unlock()
		return true
	}
	if b.waiting > 2 {
		b.mu.Unlock()
		return true
	}
	ch := b.ch
	b.mu.Unlock()

	select {
	case <-ch:
		return true
	case <-time.After(timeout):
		return false
	}
}

func installFirstArrivalRaceBarriers(t *testing.T, db *gorm.DB) (arm func() (*twoPartyBarrier, *twoPartyBarrier), disarm func()) {
	t.Helper()
	var armed atomic.Bool
	var mu sync.Mutex
	var convBarrier *twoPartyBarrier
	var preTxMsgBarrier *twoPartyBarrier

	cbName := fmt.Sprintf("test_first_arrival_barrier_%d", time.Now().UnixNano())
	if err := db.Callback().Query().After("gorm:query").Register(cbName, func(tx *gorm.DB) {
		if !armed.Load() || tx == nil || tx.Statement == nil {
			return
		}
		// Only intercept non-transactional queries so in-tx serialization is never deadlocked.
		if _, inTx := tx.Statement.ConnPool.(gorm.TxCommitter); inTx {
			return
		}
		sql := tx.Statement.SQL.String()
		mu.Lock()
		cb := convBarrier
		mb := preTxMsgBarrier
		mu.Unlock()

		if tx.Statement.Table == "conversations" &&
			strings.Contains(sql, "contact_id =") &&
			strings.Contains(sql, "channel_id =") {
			if cb != nil {
				cb.arrive(2 * time.Second)
			}
			return
		}
		if tx.Statement.Table == "messages" &&
			strings.Contains(sql, "contact_id") &&
			strings.Contains(sql, "wa_msg_id") {
			if mb != nil {
				mb.arrive(1500 * time.Millisecond)
			}
		}
	}); err != nil {
		t.Fatalf("register query barrier callback: %v", err)
	}
	t.Cleanup(func() {
		armed.Store(false)
		_ = db.Callback().Query().Remove(cbName)
	})

	arm = func() (*twoPartyBarrier, *twoPartyBarrier) {
		cb := newTwoPartyBarrier()
		mb := newTwoPartyBarrier()
		mu.Lock()
		convBarrier = cb
		preTxMsgBarrier = mb
		mu.Unlock()
		armed.Store(true)
		return cb, mb
	}
	disarm = func() {
		armed.Store(false)
		mu.Lock()
		convBarrier = nil
		preTxMsgBarrier = nil
		mu.Unlock()
	}
	return arm, disarm
}

func TestGroupDualChannelConcurrentFirstArrivalAtomicity(t *testing.T) {
	type msgNewPayload struct {
		MessageID               uint   `json:"message_id"`
		ChannelID               uint   `json:"channel_id"`
		ShareMode               string `json:"share_mode"`
		LastMsgPreview          string `json:"last_msg_preview"`
		ReclassifiedFromInbound bool   `json:"reclassified_from_inbound"`
		UnreadDelta             *int   `json:"unread_delta"`
		Message                 struct {
			ID        uint   `json:"id"`
			ChannelID uint   `json:"channel_id"`
			Direction string `json:"direction"`
			Source    string `json:"source"`
			ShareMode string `json:"share_mode"`
		} `json:"message"`
	}

	filterEventsForMsg := func(evs []ws.Event, msgID uint) []msgNewPayload {
		var out []msgNewPayload
		for _, ev := range evs {
			raw, _ := json.Marshal(ev.Payload)
			var p msgNewPayload
			_ = json.Unmarshal(raw, &p)
			if p.MessageID == msgID || p.Message.ID == msgID {
				out = append(out, p)
			}
		}
		return out
	}

	t.Run("concurrent_in_and_out_first_arrival_dual_pipelines", func(t *testing.T) {
		db := openInboxTestDB(t)
		hub := ws.NewHub()
		admin := model.User{Username: "boss_first", PasswordHash: "x", DisplayName: "Boss", Role: model.RoleAdmin, IsActive: true}
		agent := model.User{Username: "sales_first", PasswordHash: "x", DisplayName: "Sales", Role: model.RoleAgent, IsActive: true}
		db.Create(&admin)
		db.Create(&agent)

		recAdmin := startWSRecorder(t, hub, &admin)
		recAgent := startWSRecorder(t, hub, &agent)

		pipe1 := NewPipeline(db, hub)
		pipe2 := NewPipeline(db, hub)
		t.Cleanup(pipe1.Close)
		t.Cleanup(pipe2.Close)

		mainCh := model.WAChannel{Name: "Main", ChannelType: model.ChannelTypePersonalQR, ShareMode: model.ShareModeMain, Status: model.ChannelStatusOnline, CircuitState: model.CircuitClosed}
		privCh := model.WAChannel{Name: "Priv", ChannelType: model.ChannelTypePersonalQR, ShareMode: model.ShareModePrivate, OwnerUserID: &agent.ID, Status: model.ChannelStatusOnline, CircuitState: model.CircuitClosed}
		db.Create(&mainCh)
		db.Create(&privCh)

		groupJID := "120363000999001@g.us"
		base := time.Date(2026, 6, 3, 10, 0, 0, 0, time.UTC)

		ct, _, err := pipe1.SyncJoinedGroup(SyncGroupInput{
			ChannelID: privCh.ID, GroupJID: groupJID, GroupName: "Concurrent First Group",
		})
		if err != nil {
			t.Fatalf("sync joined group failed: %v", err)
		}

		// Seed 1 customer inbound message B -> mainConv.UnreadCount = 1, privConv.UnreadCount = 0.
		if _, _, err := pipe1.IngestMessage(IngestMsgInput{
			ChannelID: mainCh.ID, WAMsgID: "GRP-CUST-B", GroupJID: groupJID, GroupName: "Concurrent First Group",
			ParticipantName: "BuyerB", Direction: "in", Source: "customer",
			Content: "buyer question B", SentAt: base.Add(1 * time.Minute),
		}); err != nil {
			t.Fatalf("seed customer B failed: %v", err)
		}

		var mainConv, privConv model.Conversation
		db.Where("contact_id = ? AND channel_id = ?", ct.ID, mainCh.ID).First(&mainConv)
		db.Where("contact_id = ? AND channel_id = ?", ct.ID, privCh.ID).First(&privConv)
		if mainConv.UnreadCount != 1 || privConv.UnreadCount != 0 {
			t.Fatalf("unexpected initial unread counts: main=%d priv=%d", mainConv.UnreadCount, privConv.UnreadCount)
		}

		beforeAdminWS := len(recAdmin.drainByType("message.new"))
		beforeAgentWS := len(recAgent.drainByType("message.new"))

		arm, disarm := installFirstArrivalRaceBarriers(t, db)
		arm()

		type ingestRes struct {
			msg *model.Message
			err error
		}
		resCh := make(chan ingestRes, 2)
		start := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			m, _, e := pipe1.IngestMessage(IngestMsgInput{
				ChannelID: mainCh.ID, WAMsgID: "GRP-FIRST-RACE", GroupJID: groupJID, GroupName: "Concurrent First Group",
				ParticipantName: "SalesPhone", Direction: "in", Source: "customer",
				Content: "self first arrival", SentAt: base.Add(2 * time.Minute),
			})
			resCh <- ingestRes{msg: m, err: e}
		}()
		go func() {
			defer wg.Done()
			<-start
			m, _, e := pipe2.IngestMessage(IngestMsgInput{
				ChannelID: privCh.ID, WAMsgID: "GRP-FIRST-RACE", GroupJID: groupJID, GroupName: "Concurrent First Group",
				Direction: "out", Source: "mobile_app",
				Content: "self first arrival", SentAt: base.Add(2 * time.Minute),
			})
			resCh <- ingestRes{msg: m, err: e}
		}()
		close(start)
		wg.Wait()
		disarm()
		close(resCh)

		var results []ingestRes
		for r := range resCh {
			if r.err != nil {
				t.Fatalf("concurrent IngestMessage failed: %v", r.err)
			}
			if r.msg == nil || r.msg.ID == 0 {
				t.Fatalf("expected non-zero persisted message")
			}
			results = append(results, r)
		}

		var rows []model.Message
		db.Where("contact_id = ? AND wa_msg_id = ?", ct.ID, "GRP-FIRST-RACE").Order("id asc").Find(&rows)
		if len(rows) != 1 {
			t.Fatalf("expected exactly 1 persisted row for GRP-FIRST-RACE, got %d", len(rows))
		}
		persistID := rows[0].ID
		for i, r := range results {
			if r.msg.ID != persistID {
				t.Fatalf("caller %d returned msg.ID=%d, want single persistent ID=%d", i, r.msg.ID, persistID)
			}
		}
		if rows[0].Direction != "out" || rows[0].Source != "mobile_app" || rows[0].ChannelID != privCh.ID {
			t.Fatalf("expected out/mobile_app on privCh#%d, got dir=%q src=%q ch=%d",
				privCh.ID, rows[0].Direction, rows[0].Source, rows[0].ChannelID)
		}
		if rows[0].SenderUserID == nil || *rows[0].SenderUserID != agent.ID {
			t.Fatalf("expected SenderUserID=%d, got %v", agent.ID, rows[0].SenderUserID)
		}
		if rows[0].UnreadCounted {
			t.Fatalf("expected UnreadCounted=false on out/mobile_app row")
		}

		db.First(&mainConv, mainConv.ID)
		db.First(&privConv, privConv.ID)
		if mainConv.UnreadCount != 1 || privConv.UnreadCount != 0 {
			t.Fatalf("expected mainConv unread=1 (customer B preserved) and privConv unread=0, got main=%d priv=%d",
				mainConv.UnreadCount, privConv.UnreadCount)
		}

		adminEvs := filterEventsForMsg(recAdmin.drainByType("message.new")[beforeAdminWS:], persistID)
		agentEvs := filterEventsForMsg(recAgent.drainByType("message.new")[beforeAgentWS:], persistID)
		for name, evs := range map[string][]msgNewPayload{"admin": adminEvs, "agent": agentEvs} {
			switch len(evs) {
			case 1:
				if evs[0].Message.Direction != "out" || evs[0].Message.Source != "mobile_app" ||
					evs[0].ChannelID != privCh.ID || evs[0].ReclassifiedFromInbound {
					t.Fatalf("[%s] expected single out/mobile_app event on privCh without reclassification, got %+v", name, evs[0])
				}
			case 2:
				if evs[0].Message.Direction != "in" || evs[0].ChannelID != mainCh.ID {
					t.Fatalf("[%s] expected events[0] to be in on mainCh, got %+v", name, evs[0])
				}
				if evs[1].Message.Direction != "out" || evs[1].Message.Source != "mobile_app" ||
					evs[1].ChannelID != privCh.ID || !evs[1].ReclassifiedFromInbound ||
					evs[1].UnreadDelta == nil || *evs[1].UnreadDelta != -1 {
					t.Fatalf("[%s] expected events[1] to be out/mobile_app upgrade with unread_delta=-1, got %+v", name, evs[1])
				}
			default:
				t.Fatalf("[%s] expected 1 or 2 WS events for msgID=%d, got %d (%+v)", name, persistID, len(evs), evs)
			}
		}

		// Retrying both inbound and outbound must be strictly idempotent.
		beforeRetryWS := len(recAdmin.drainByType("message.new"))
		for _, retryIn := range []IngestMsgInput{
			{
				ChannelID: mainCh.ID, WAMsgID: "GRP-FIRST-RACE", GroupJID: groupJID, GroupName: "Concurrent First Group",
				ParticipantName: "SalesPhone", Direction: "in", Source: "customer",
				Content: "self first arrival", SentAt: base.Add(2 * time.Minute),
			},
			{
				ChannelID: privCh.ID, WAMsgID: "GRP-FIRST-RACE", GroupJID: groupJID, GroupName: "Concurrent First Group",
				Direction: "out", Source: "mobile_app",
				Content: "self first arrival", SentAt: base.Add(2 * time.Minute),
			},
		} {
			m, _, err := pipe2.IngestMessage(retryIn)
			if err != nil {
				t.Fatalf("retry ingest failed: %v", err)
			}
			if m.ID != persistID {
				t.Fatalf("retry returned msg.ID=%d, want %d", m.ID, persistID)
			}
		}
		var afterRetryRows []model.Message
		db.Where("contact_id = ? AND wa_msg_id = ?", ct.ID, "GRP-FIRST-RACE").Find(&afterRetryRows)
		if len(afterRetryRows) != 1 {
			t.Fatalf("expected 1 row after retries, got %d", len(afterRetryRows))
		}
		db.First(&mainConv, mainConv.ID)
		if mainConv.UnreadCount != 1 {
			t.Fatalf("expected customer B unread=1 preserved after retries, got %d", mainConv.UnreadCount)
		}
		if len(recAdmin.drainByType("message.new")) != beforeRetryWS {
			t.Fatalf("expected 0 extra WS broadcasts on retries")
		}
	})

	t.Run("concurrent_in_wins_first_ws_publishes_in_before_out", func(t *testing.T) {
		db := openInboxTestDB(t)
		hub := ws.NewHub()
		admin := model.User{Username: "boss_causal", PasswordHash: "x", DisplayName: "Boss", Role: model.RoleAdmin, IsActive: true}
		agent := model.User{Username: "sales_causal", PasswordHash: "x", DisplayName: "Sales", Role: model.RoleAgent, IsActive: true}
		db.Create(&admin)
		db.Create(&agent)
		rec := startWSRecorder(t, hub, &admin)

		pipe1 := NewPipeline(db, hub)
		pipe2 := NewPipeline(db, hub)
		t.Cleanup(pipe1.Close)
		t.Cleanup(pipe2.Close)

		mainCh := model.WAChannel{Name: "Main", ChannelType: model.ChannelTypePersonalQR, ShareMode: model.ShareModeMain, Status: model.ChannelStatusOnline, CircuitState: model.CircuitClosed}
		privCh := model.WAChannel{Name: "Priv", ChannelType: model.ChannelTypePersonalQR, ShareMode: model.ShareModePrivate, OwnerUserID: &agent.ID, Status: model.ChannelStatusOnline, CircuitState: model.CircuitClosed}
		db.Create(&mainCh)
		db.Create(&privCh)

		groupJID := "120363000999002@g.us"
		base := time.Date(2026, 6, 3, 10, 0, 0, 0, time.UTC)

		ct, _, err := pipe1.SyncJoinedGroup(SyncGroupInput{
			ChannelID: privCh.ID, GroupJID: groupJID, GroupName: "Causal WS Group",
		})
		if err != nil {
			t.Fatalf("sync joined group failed: %v", err)
		}
		if _, _, err := pipe1.IngestMessage(IngestMsgInput{
			ChannelID: mainCh.ID, WAMsgID: "GRP-CAUSAL-B", GroupJID: groupJID, GroupName: "Causal WS Group",
			ParticipantName: "BuyerB", Direction: "in", Source: "customer",
			Content: "buyer B", SentAt: base.Add(1 * time.Minute),
		}); err != nil {
			t.Fatalf("seed buyer B failed: %v", err)
		}

		beforeWS := len(rec.drainByType("message.new"))

		createdCh := make(chan struct{})
		var signaledCreated atomic.Bool
		var g2Upgraded atomic.Bool
		var g1Stalled atomic.Bool

		createCb := fmt.Sprintf("test_causal_create_%d", time.Now().UnixNano())
		updateCb := fmt.Sprintf("test_causal_update_%d", time.Now().UnixNano())
		queryCb := fmt.Sprintf("test_causal_query_%d", time.Now().UnixNano())

		if err := db.Callback().Create().After("gorm:create").Register(createCb, func(tx *gorm.DB) {
			if tx == nil || tx.Statement == nil || tx.Statement.Table != "messages" {
				return
			}
			if m, ok := tx.Statement.Dest.(*model.Message); ok && m != nil && m.WAMsgID == "GRP-CAUSAL-WS" {
				if signaledCreated.CompareAndSwap(false, true) {
					close(createdCh)
				}
			}
		}); err != nil {
			t.Fatalf("register create callback: %v", err)
		}
		if err := db.Callback().Update().After("gorm:update").Register(updateCb, func(tx *gorm.DB) {
			if tx == nil || tx.Statement == nil || tx.Statement.Table != "messages" {
				return
			}
			if strings.Contains(tx.Statement.SQL.String(), "mobile_app") {
				g2Upgraded.Store(true)
			}
		}); err != nil {
			t.Fatalf("register update callback: %v", err)
		}
		if err := db.Callback().Query().After("gorm:query").Register(queryCb, func(tx *gorm.DB) {
			if !signaledCreated.Load() || tx == nil || tx.Statement == nil || tx.Statement.Table != "system_settings" {
				return
			}
			hasMaskKey := false
			for _, v := range tx.Statement.Vars {
				if s, ok := v.(string); ok && s == model.SettingMaskContactAgent {
					hasMaskKey = true
					break
				}
			}
			if hasMaskKey && !g2Upgraded.Load() && g1Stalled.CompareAndSwap(false, true) {
				time.Sleep(25 * time.Millisecond)
			}
		}); err != nil {
			t.Fatalf("register query callback: %v", err)
		}
		t.Cleanup(func() {
			_ = db.Callback().Create().Remove(createCb)
			_ = db.Callback().Update().Remove(updateCb)
			_ = db.Callback().Query().Remove(queryCb)
		})

		errCh := make(chan error, 2)
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, _, e := pipe1.IngestMessage(IngestMsgInput{
				ChannelID: mainCh.ID, WAMsgID: "GRP-CAUSAL-WS", GroupJID: groupJID, GroupName: "Causal WS Group",
				ParticipantName: "SalesPhone", Direction: "in", Source: "customer",
				Content: "causal ws msg", SentAt: base.Add(2 * time.Minute),
			})
			errCh <- e
		}()
		go func() {
			defer wg.Done()
			<-createdCh
			_, _, e := pipe2.IngestMessage(IngestMsgInput{
				ChannelID: privCh.ID, WAMsgID: "GRP-CAUSAL-WS", GroupJID: groupJID, GroupName: "Causal WS Group",
				Direction: "out", Source: "mobile_app",
				Content: "causal ws msg", SentAt: base.Add(2 * time.Minute),
			})
			errCh <- e
		}()
		wg.Wait()
		close(errCh)
		for e := range errCh {
			if e != nil {
				t.Fatalf("concurrent causal ingest failed: %v", e)
			}
		}

		var rows []model.Message
		db.Where("contact_id = ? AND wa_msg_id = ?", ct.ID, "GRP-CAUSAL-WS").Find(&rows)
		if len(rows) != 1 {
			t.Fatalf("expected 1 DB row for GRP-CAUSAL-WS, got %d", len(rows))
		}
		if rows[0].Direction != "out" || rows[0].Source != "mobile_app" || rows[0].ChannelID != privCh.ID {
			t.Fatalf("expected upgraded out/mobile_app on privCh, got dir=%q src=%q ch=%d", rows[0].Direction, rows[0].Source, rows[0].ChannelID)
		}
		var mainConv model.Conversation
		db.Where("contact_id = ? AND channel_id = ?", ct.ID, mainCh.ID).First(&mainConv)
		if mainConv.UnreadCount != 1 {
			t.Fatalf("expected customer B unread=1 preserved, got %d", mainConv.UnreadCount)
		}

		evs := filterEventsForMsg(rec.drainByType("message.new")[beforeWS:], rows[0].ID)
		if len(evs) != 2 {
			t.Fatalf("expected 2 causal WS events [in, out], got %d (%+v)", len(evs), evs)
		}
		if evs[0].Message.Direction != "in" || evs[0].ChannelID != mainCh.ID {
			t.Fatalf("expected evs[0] to be inbound on mainCh, got %+v", evs[0])
		}
		if evs[1].Message.Direction != "out" || evs[1].Message.Source != "mobile_app" ||
			evs[1].ChannelID != privCh.ID || !evs[1].ReclassifiedFromInbound ||
			evs[1].UnreadDelta == nil || *evs[1].UnreadDelta != -1 {
			t.Fatalf("expected evs[1] to be out/mobile_app upgrade with unread_delta=-1, got %+v", evs[1])
		}
	})

	t.Run("deterministic_out_first_then_in_and_in_first_then_out", func(t *testing.T) {
		db := openInboxTestDB(t)
		hub := ws.NewHub()
		admin := model.User{Username: "boss_det", PasswordHash: "x", DisplayName: "Boss", Role: model.RoleAdmin, IsActive: true}
		agent := model.User{Username: "sales_det", PasswordHash: "x", DisplayName: "Sales", Role: model.RoleAgent, IsActive: true}
		db.Create(&admin)
		db.Create(&agent)
		rec := startWSRecorder(t, hub, &admin)

		pipe := NewPipeline(db, hub)
		t.Cleanup(pipe.Close)

		mainCh := model.WAChannel{Name: "Main", ChannelType: model.ChannelTypePersonalQR, ShareMode: model.ShareModeMain, Status: model.ChannelStatusOnline, CircuitState: model.CircuitClosed}
		privCh := model.WAChannel{Name: "Priv", ChannelType: model.ChannelTypePersonalQR, ShareMode: model.ShareModePrivate, OwnerUserID: &agent.ID, Status: model.ChannelStatusOnline, CircuitState: model.CircuitClosed}
		db.Create(&mainCh)
		db.Create(&privCh)

		groupJID := "120363000999003@g.us"
		base := time.Date(2026, 6, 3, 10, 0, 0, 0, time.UTC)

		ct, _, err := pipe.SyncJoinedGroup(SyncGroupInput{ChannelID: privCh.ID, GroupJID: groupJID, GroupName: "Det Group"})
		if err != nil {
			t.Fatalf("sync joined group: %v", err)
		}
		if _, _, err := pipe.IngestMessage(IngestMsgInput{
			ChannelID: mainCh.ID, WAMsgID: "GRP-DET-B", GroupJID: groupJID, GroupName: "Det Group",
			ParticipantName: "BuyerB", Direction: "in", Source: "customer",
			Content: "buyer B", SentAt: base,
		}); err != nil {
			t.Fatalf("seed buyer B: %v", err)
		}

		// Case 1: unseeded out/mobile_app arrives FIRST, then delayed in/customer arrives SECOND
		beforeOutFirst := len(rec.drainByType("message.new"))
		mOut, _, err := pipe.IngestMessage(IngestMsgInput{
			ChannelID: privCh.ID, WAMsgID: "GRP-OUT-FIRST", GroupJID: groupJID, GroupName: "Det Group",
			Direction: "out", Source: "mobile_app", Content: "out first msg", SentAt: base.Add(1 * time.Minute),
		})
		if err != nil {
			t.Fatalf("out first failed: %v", err)
		}
		mInLate, _, err := pipe.IngestMessage(IngestMsgInput{
			ChannelID: mainCh.ID, WAMsgID: "GRP-OUT-FIRST", GroupJID: groupJID, GroupName: "Det Group",
			ParticipantName: "SalesPhone", Direction: "in", Source: "customer",
			Content: "out first msg", SentAt: base.Add(1 * time.Minute),
		})
		if err != nil {
			t.Fatalf("late in after out failed: %v", err)
		}
		if mInLate.ID != mOut.ID {
			t.Fatalf("expected same msg.ID=%d, got %d", mOut.ID, mInLate.ID)
		}
		var outFirstRows []model.Message
		db.Where("contact_id = ? AND wa_msg_id = ?", ct.ID, "GRP-OUT-FIRST").Find(&outFirstRows)
		if len(outFirstRows) != 1 || outFirstRows[0].Direction != "out" || outFirstRows[0].ChannelID != privCh.ID {
			t.Fatalf("expected 1 out/mobile_app row on privCh, got %+v", outFirstRows)
		}
		var mainConv model.Conversation
		db.Where("contact_id = ? AND channel_id = ?", ct.ID, mainCh.ID).First(&mainConv)
		if mainConv.UnreadCount != 1 {
			t.Fatalf("expected unread=1 after out-first then in, got %d", mainConv.UnreadCount)
		}
		outFirstEvs := filterEventsForMsg(rec.drainByType("message.new")[beforeOutFirst:], mOut.ID)
		if len(outFirstEvs) != 1 || outFirstEvs[0].Message.Direction != "out" || outFirstEvs[0].ReclassifiedFromInbound {
			t.Fatalf("expected single out WS event without reclassified flag, got %+v", outFirstEvs)
		}

		// Case 2: unseeded in/customer arrives FIRST, then out/mobile_app arrives SECOND
		beforeInFirst := len(rec.drainByType("message.new"))
		mIn, _, err := pipe.IngestMessage(IngestMsgInput{
			ChannelID: mainCh.ID, WAMsgID: "GRP-IN-FIRST", GroupJID: groupJID, GroupName: "Det Group",
			ParticipantName: "SalesPhone", Direction: "in", Source: "customer",
			Content: "in first msg", SentAt: base.Add(2 * time.Minute),
		})
		if err != nil {
			t.Fatalf("in first failed: %v", err)
		}
		mOutUp, _, err := pipe.IngestMessage(IngestMsgInput{
			ChannelID: privCh.ID, WAMsgID: "GRP-IN-FIRST", GroupJID: groupJID, GroupName: "Det Group",
			Direction: "out", Source: "mobile_app", Content: "in first msg", SentAt: base.Add(2 * time.Minute),
		})
		if err != nil {
			t.Fatalf("out upgrade failed: %v", err)
		}
		if mOutUp.ID != mIn.ID {
			t.Fatalf("expected same msg.ID=%d, got %d", mIn.ID, mOutUp.ID)
		}
		var inFirstRows []model.Message
		db.Where("contact_id = ? AND wa_msg_id = ?", ct.ID, "GRP-IN-FIRST").Find(&inFirstRows)
		if len(inFirstRows) != 1 || inFirstRows[0].Direction != "out" || inFirstRows[0].ChannelID != privCh.ID {
			t.Fatalf("expected 1 upgraded out row on privCh, got %+v", inFirstRows)
		}
		db.First(&mainConv, mainConv.ID)
		if mainConv.UnreadCount != 1 {
			t.Fatalf("expected unread=1 after in-first then out, got %d", mainConv.UnreadCount)
		}
		inFirstEvs := filterEventsForMsg(rec.drainByType("message.new")[beforeInFirst:], mIn.ID)
		if len(inFirstEvs) != 2 || inFirstEvs[0].Message.Direction != "in" ||
			inFirstEvs[1].Message.Direction != "out" || !inFirstEvs[1].ReclassifiedFromInbound ||
			inFirstEvs[1].UnreadDelta == nil || *inFirstEvs[1].UnreadDelta != -1 {
			t.Fatalf("expected [in, out(reclassified, -1)] WS events, got %+v", inFirstEvs)
		}
	})

	t.Run("concurrent_dual_inbound_same_group_counts_once", func(t *testing.T) {
		db := openInboxTestDB(t)
		hub := ws.NewHub()
		admin := model.User{Username: "boss_dual_in", PasswordHash: "x", DisplayName: "Boss", Role: model.RoleAdmin, IsActive: true}
		db.Create(&admin)
		rec := startWSRecorder(t, hub, &admin)

		pipe1 := NewPipeline(db, hub)
		pipe2 := NewPipeline(db, hub)
		t.Cleanup(pipe1.Close)
		t.Cleanup(pipe2.Close)

		mainCh1 := model.WAChannel{Name: "Main1", ChannelType: model.ChannelTypePersonalQR, ShareMode: model.ShareModeMain, Status: model.ChannelStatusOnline, CircuitState: model.CircuitClosed}
		mainCh2 := model.WAChannel{Name: "Main2", ChannelType: model.ChannelTypePersonalQR, ShareMode: model.ShareModeMain, Status: model.ChannelStatusOnline, CircuitState: model.CircuitClosed}
		db.Create(&mainCh1)
		db.Create(&mainCh2)

		groupJID := "120363000999004@g.us"
		base := time.Date(2026, 6, 3, 10, 0, 0, 0, time.UTC)

		ct, _, err := pipe1.SyncJoinedGroup(SyncGroupInput{ChannelID: mainCh2.ID, GroupJID: groupJID, GroupName: "Dual In Group"})
		if err != nil {
			t.Fatalf("sync mainCh2: %v", err)
		}
		if _, _, err := pipe1.IngestMessage(IngestMsgInput{
			ChannelID: mainCh1.ID, WAMsgID: "GRP-DUAL-SEED", GroupJID: groupJID, GroupName: "Dual In Group",
			ParticipantName: "BuyerB", Direction: "in", Source: "customer",
			Content: "seed unread", SentAt: base,
		}); err != nil {
			t.Fatalf("seed buyer: %v", err)
		}

		beforeWS := len(rec.drainByType("message.new"))
		arm, disarm := installFirstArrivalRaceBarriers(t, db)
		arm()

		type resItem struct {
			msg *model.Message
			err error
		}
		resCh := make(chan resItem, 2)
		start := make(chan struct{})
		var wg sync.WaitGroup
		for _, chID := range []uint{mainCh1.ID, mainCh2.ID} {
			chID := chID
			p := pipe1
			if chID == mainCh2.ID {
				p = pipe2
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				m, _, e := p.IngestMessage(IngestMsgInput{
					ChannelID: chID, WAMsgID: "GRP-DUAL-IN", GroupJID: groupJID, GroupName: "Dual In Group",
					ParticipantName: "Customer", Direction: "in", Source: "customer",
					Content: "dual inbound hello", SentAt: base.Add(1 * time.Minute),
				})
				resCh <- resItem{msg: m, err: e}
			}()
		}
		close(start)
		wg.Wait()
		disarm()
		close(resCh)

		var ids []uint
		for r := range resCh {
			if r.err != nil {
				t.Fatalf("concurrent dual inbound failed: %v", r.err)
			}
			ids = append(ids, r.msg.ID)
		}
		if len(ids) != 2 || ids[0] == 0 || ids[0] != ids[1] {
			t.Fatalf("expected both callers to return identical msg.ID, got %v", ids)
		}
		var rows []model.Message
		db.Where("contact_id = ? AND wa_msg_id = ?", ct.ID, "GRP-DUAL-IN").Find(&rows)
		if len(rows) != 1 {
			t.Fatalf("expected 1 DB row for GRP-DUAL-IN, got %d", len(rows))
		}
		var convs []model.Conversation
		db.Where("contact_id = ?", ct.ID).Find(&convs)
		totalUnread := 0
		for _, cv := range convs {
			totalUnread += cv.UnreadCount
		}
		if totalUnread != 2 {
			t.Fatalf("expected total unread=2 (1 seed + 1 dual inbound), got %d", totalUnread)
		}
		evs := filterEventsForMsg(rec.drainByType("message.new")[beforeWS:], ids[0])
		if len(evs) != 1 {
			t.Fatalf("expected exactly 1 WS message.new for dual inbound, got %d", len(evs))
		}
	})

	t.Run("non_empty_wa_id_scope_different_groups_and_empty_wa_id_independent", func(t *testing.T) {
		db := openInboxTestDB(t)
		pipe := NewPipeline(db, ws.NewHub())
		t.Cleanup(pipe.Close)

		mainCh := model.WAChannel{Name: "Main", ChannelType: model.ChannelTypePersonalQR, ShareMode: model.ShareModeMain, Status: model.ChannelStatusOnline, CircuitState: model.CircuitClosed}
		privCh := model.WAChannel{Name: "Priv", ChannelType: model.ChannelTypePersonalQR, ShareMode: model.ShareModeMain, Status: model.ChannelStatusOnline, CircuitState: model.CircuitClosed}
		db.Create(&mainCh)
		db.Create(&privCh)

		base := time.Date(2026, 6, 3, 10, 0, 0, 0, time.UTC)

		// Same non-empty WAMsgID across two DIFFERENT groups -> 2 independent rows
		mG1, g1, err := pipe.IngestMessage(IngestMsgInput{
			ChannelID: mainCh.ID, WAMsgID: "GRP-SAME-ID-DIFF-GROUP", GroupJID: "120363000999101@g.us", GroupName: "Group 1",
			ParticipantName: "Buyer1", Direction: "in", Source: "customer", Content: "msg g1", SentAt: base,
		})
		if err != nil {
			t.Fatalf("ingest group 1 failed: %v", err)
		}
		mG2, g2, err := pipe.IngestMessage(IngestMsgInput{
			ChannelID: privCh.ID, WAMsgID: "GRP-SAME-ID-DIFF-GROUP", GroupJID: "120363000999102@g.us", GroupName: "Group 2",
			ParticipantName: "Buyer2", Direction: "in", Source: "customer", Content: "msg g2", SentAt: base.Add(1 * time.Second),
		})
		if err != nil {
			t.Fatalf("ingest group 2 failed: %v", err)
		}
		if g1.ID == g2.ID || mG1.ID == mG2.ID {
			t.Fatalf("expected distinct contacts and messages across different groups, got g=(%d,%d) m=(%d,%d)", g1.ID, g2.ID, mG1.ID, mG2.ID)
		}
		var c1, c2 model.Conversation
		db.Where("contact_id = ? AND channel_id = ?", g1.ID, mainCh.ID).First(&c1)
		db.Where("contact_id = ? AND channel_id = ?", g2.ID, privCh.ID).First(&c2)
		if c1.UnreadCount != 1 || c2.UnreadCount != 1 {
			t.Fatalf("expected unread=1 in each distinct group, got c1=%d c2=%d", c1.UnreadCount, c2.UnreadCount)
		}

		// Empty WAMsgID messages in the SAME group (both cross-channel and same-channel) -> remain independent rows
		mEmpty1, _, err := pipe.IngestMessage(IngestMsgInput{
			ChannelID: mainCh.ID, WAMsgID: "", GroupJID: "120363000999101@g.us", GroupName: "Group 1",
			ParticipantName: "Buyer1", Direction: "in", Source: "customer", Content: "empty id 1", SentAt: base.Add(2 * time.Second),
		})
		if err != nil {
			t.Fatalf("empty wa_msg_id 1 failed: %v", err)
		}
		mEmpty2, _, err := pipe.IngestMessage(IngestMsgInput{
			ChannelID: privCh.ID, WAMsgID: "", GroupJID: "120363000999101@g.us", GroupName: "Group 1",
			Direction: "out", Source: "mobile_app", Content: "empty id 2", SentAt: base.Add(3 * time.Second),
		})
		if err != nil {
			t.Fatalf("empty wa_msg_id 2 failed: %v", err)
		}
		mEmpty3, _, err := pipe.IngestMessage(IngestMsgInput{
			ChannelID: mainCh.ID, WAMsgID: "   ", GroupJID: "120363000999101@g.us", GroupName: "Group 1",
			ParticipantName: "Buyer1", Direction: "in", Source: "customer", Content: "empty id 3", SentAt: base.Add(4 * time.Second),
		})
		if err != nil {
			t.Fatalf("empty wa_msg_id 3 failed: %v", err)
		}
		if mEmpty1.ID == mEmpty2.ID || mEmpty1.ID == mEmpty3.ID || mEmpty2.ID == mEmpty3.ID {
			t.Fatalf("expected empty wa_msg_id messages to remain independent, got IDs=(%d,%d,%d)", mEmpty1.ID, mEmpty2.ID, mEmpty3.ID)
		}
		var emptyRows []model.Message
		db.Where("contact_id = ? AND TRIM(wa_msg_id) = ?", g1.ID, "").Find(&emptyRows)
		if len(emptyRows) != 3 {
			t.Fatalf("expected 3 independent empty wa_msg_id rows, got %d", len(emptyRows))
		}
	})
}

func TestSameChannelDifferentGroupsSameWAMsgIDAndScopedReceiptRevoke(t *testing.T) {
	t.Run("same_channel_different_groups_same_wa_msg_id_isolated", func(t *testing.T) {
		db := openInboxTestDB(t)
		pipe := NewPipeline(db, ws.NewHub())
		t.Cleanup(pipe.Close)

		mainCh := model.WAChannel{Name: "Main", ChannelType: model.ChannelTypePersonalQR, ShareMode: model.ShareModeMain, Status: model.ChannelStatusOnline, CircuitState: model.CircuitClosed}
		privCh := model.WAChannel{Name: "Priv", ChannelType: model.ChannelTypePersonalQR, ShareMode: model.ShareModePrivate, Status: model.ChannelStatusOnline, CircuitState: model.CircuitClosed}
		db.Create(&mainCh)
		db.Create(&privCh)

		base := time.Date(2026, 6, 4, 10, 0, 0, 0, time.UTC)
		g1JID := "120363000777101@g.us"
		g2JID := "120363000777102@g.us"
		sharedWA := "SAME-CH-DUP-WA-1"

		mG1, g1, err := pipe.IngestMessage(IngestMsgInput{
			ChannelID: mainCh.ID, WAMsgID: sharedWA, GroupJID: g1JID, GroupName: "Group One",
			ParticipantName: "AliceG1", Direction: "in", Source: "customer",
			Content: "hello from g1", SentAt: base,
		})
		if err != nil {
			t.Fatalf("ingest g1 failed: %v", err)
		}
		mG2, g2, err := pipe.IngestMessage(IngestMsgInput{
			ChannelID: mainCh.ID, WAMsgID: sharedWA, GroupJID: g2JID, GroupName: "Group Two",
			ParticipantName: "BobG2", Direction: "in", Source: "customer",
			Content: "hello from g2", SentAt: base.Add(2 * time.Second),
		})
		if err != nil {
			t.Fatalf("ingest g2 failed: %v", err)
		}
		if g1.ID == g2.ID || mG1.ID == mG2.ID || mG1.ContactID != g1.ID || mG2.ContactID != g2.ID {
			t.Fatalf("expected distinct contacts/messages for G1 and G2 on same channel, got g=(%d,%d) m=(%d->c%d, %d->c%d)",
				g1.ID, g2.ID, mG1.ID, mG1.ContactID, mG2.ID, mG2.ContactID)
		}
		if mG1.Content != "hello from g1" || mG2.Content != "hello from g2" {
			t.Fatalf("unexpected contents g1=%q g2=%q", mG1.Content, mG2.Content)
		}

		var conv1, conv2 model.Conversation
		db.Where("contact_id = ? AND channel_id = ?", g1.ID, mainCh.ID).First(&conv1)
		db.Where("contact_id = ? AND channel_id = ?", g2.ID, mainCh.ID).First(&conv2)
		if conv1.UnreadCount != 1 || conv2.UnreadCount != 1 {
			t.Fatalf("expected unread=1 in both G1 and G2 on same channel, got c1=%d c2=%d", conv1.UnreadCount, conv2.UnreadCount)
		}

		// Same channel + same group replay deduplicates to mG1 without incrementing unread.
		mG1Dup, _, err := pipe.IngestMessage(IngestMsgInput{
			ChannelID: mainCh.ID, WAMsgID: sharedWA, GroupJID: g1JID, GroupName: "Group One",
			ParticipantName: "AliceG1", Direction: "in", Source: "customer",
			Content: "hello from g1", SentAt: base,
		})
		if err != nil || mG1Dup.ID != mG1.ID {
			t.Fatalf("expected same-channel same-group dedup to %d, got id=%d err=%v", mG1.ID, mG1Dup.ID, err)
		}
		db.First(&conv1, conv1.ID)
		if conv1.UnreadCount != 1 {
			t.Fatalf("expected G1 unread to stay 1 after dedup, got %d", conv1.UnreadCount)
		}

		// Cross-channel same-group arrival still upgrades/deduplicates G1 without affecting G2.
		mG1Upgraded, _, err := pipe.IngestMessage(IngestMsgInput{
			ChannelID: privCh.ID, WAMsgID: sharedWA, GroupJID: g1JID, GroupName: "Group One",
			Direction: "out", Source: "mobile_app",
			Content: "hello from g1", SentAt: base,
		})
		if err != nil || mG1Upgraded.ID != mG1.ID {
			t.Fatalf("expected cross-channel same-group upgrade to reuse id=%d, got id=%d err=%v", mG1.ID, mG1Upgraded.ID, err)
		}
		var freshG2 model.Message
		db.First(&freshG2, mG2.ID)
		if freshG2.Direction != "in" || freshG2.ChannelID != mainCh.ID {
			t.Fatalf("expected G2 message untouched, got dir=%q ch=%d", freshG2.Direction, freshG2.ChannelID)
		}

		// Direct message on same channel with same WAMsgID remains isolated from group messages, and empty IDs stay independent.
		mDM, dmCt, err := pipe.IngestMessage(IngestMsgInput{
			ChannelID: mainCh.ID, WAMsgID: sharedWA, PNJID: "5511988887777@s.whatsapp.net", PushName: "DM Buyer",
			Direction: "in", Source: "customer", Content: "dm hello", SentAt: base.Add(3 * time.Second),
		})
		if err != nil {
			t.Fatalf("ingest DM failed: %v", err)
		}
		if dmCt.ID == g1.ID || dmCt.ID == g2.ID || mDM.ID == mG1.ID || mDM.ID == mG2.ID {
			t.Fatalf("expected DM to remain separate from groups, got dm=(%d,%d)", dmCt.ID, mDM.ID)
		}
		mDMDup, _, err := pipe.IngestMessage(IngestMsgInput{
			ChannelID: mainCh.ID, WAMsgID: sharedWA, PNJID: "5511988887777@s.whatsapp.net", PushName: "DM Buyer",
			Direction: "in", Source: "customer", Content: "dm hello", SentAt: base.Add(3 * time.Second),
		})
		if err != nil || mDMDup.ID != mDM.ID {
			t.Fatalf("expected same-channel DM dedup to %d, got %d err=%v", mDM.ID, mDMDup.ID, err)
		}
		mEmptyA, _, err := pipe.IngestMessage(IngestMsgInput{
			ChannelID: mainCh.ID, WAMsgID: "", GroupJID: g2JID, GroupName: "Group Two",
			ParticipantName: "BobG2", Direction: "in", Source: "customer", Content: "empty a", SentAt: base.Add(4 * time.Second),
		})
		if err != nil {
			t.Fatalf("empty a failed: %v", err)
		}
		mEmptyB, _, err := pipe.IngestMessage(IngestMsgInput{
			ChannelID: mainCh.ID, WAMsgID: "", GroupJID: g2JID, GroupName: "Group Two",
			ParticipantName: "BobG2", Direction: "in", Source: "customer", Content: "empty b", SentAt: base.Add(5 * time.Second),
		})
		if err != nil || mEmptyA.ID == mEmptyB.ID {
			t.Fatalf("expected empty wa_msg_id rows independent, got (%d,%d) err=%v", mEmptyA.ID, mEmptyB.ID, err)
		}
	})

	t.Run("unscoped_receipt_and_revoke_refuse_same_channel_ambiguity", func(t *testing.T) {
		db := openInboxTestDB(t)
		hub := ws.NewHub()
		admin := model.User{Username: "boss_ambig", PasswordHash: "x", DisplayName: "Boss", Role: model.RoleAdmin, IsActive: true}
		db.Create(&admin)
		rec := startWSRecorder(t, hub, &admin)

		pipe := NewPipeline(db, hub)
		t.Cleanup(pipe.Close)

		ch := model.WAChannel{Name: "Main", ChannelType: model.ChannelTypePersonalQR, ShareMode: model.ShareModeMain, Status: model.ChannelStatusOnline, CircuitState: model.CircuitClosed}
		db.Create(&ch)

		base := time.Date(2026, 6, 4, 11, 0, 0, 0, time.UTC)
		m1, _, err := pipe.IngestMessage(IngestMsgInput{
			ChannelID: ch.ID, WAMsgID: "DUP-OUT-ID", GroupJID: "120363000777201@g.us", GroupName: "Ambig G1",
			Direction: "out", Source: "mobile_app", Content: "g1 out", SentAt: base,
		})
		if err != nil {
			t.Fatalf("ingest g1 out failed: %v", err)
		}
		m2, _, err := pipe.IngestMessage(IngestMsgInput{
			ChannelID: ch.ID, WAMsgID: "DUP-OUT-ID", GroupJID: "120363000777202@g.us", GroupName: "Ambig G2",
			Direction: "out", Source: "mobile_app", Content: "g2 out", SentAt: base.Add(time.Second),
		})
		if err != nil {
			t.Fatalf("ingest g2 out failed: %v", err)
		}
		mUniq, _, err := pipe.IngestMessage(IngestMsgInput{
			ChannelID: ch.ID, WAMsgID: "UNIQ-OUT-ID", GroupJID: "120363000777201@g.us", GroupName: "Ambig G1",
			Direction: "out", Source: "mobile_app", Content: "g1 uniq", SentAt: base.Add(2 * time.Second),
		})
		if err != nil {
			t.Fatalf("ingest uniq out failed: %v", err)
		}
		if m1.ID == m2.ID {
			t.Fatalf("prerequisite failed: m1 and m2 collided to id=%d", m1.ID)
		}

		// Clear prior message.new frames before receipt check.
		_ = rec.drainByType("message.ack")

		// Unscoped HandleReceipt must skip ambiguous DUP-OUT-ID (both stay sent) while still updating UNIQ-OUT-ID.
		pipe.HandleReceipt(ch.ID, []string{"DUP-OUT-ID", "UNIQ-OUT-ID"}, "read")
		var got1, got2, gotUniq model.Message
		db.First(&got1, m1.ID)
		db.First(&got2, m2.ID)
		db.First(&gotUniq, mUniq.ID)
		if got1.AckStatus != "sent" || got2.AckStatus != "sent" {
			t.Fatalf("expected ambiguous DUP-OUT-ID rows untouched ('sent'), got g1=%q g2=%q", got1.AckStatus, got2.AckStatus)
		}
		if gotUniq.AckStatus != "read" {
			t.Fatalf("expected unambiguous UNIQ-OUT-ID updated to 'read', got %q", gotUniq.AckStatus)
		}
		acks := rec.drainByType("message.ack")
		if len(acks) != 1 {
			t.Fatalf("expected 1 message.ack event for UNIQ-OUT-ID only, got %d", len(acks))
		}
		raw, _ := json.Marshal(acks[0].Payload)
		var ackPayload struct {
			MessageIDs []uint `json:"message_ids"`
		}
		_ = json.Unmarshal(raw, &ackPayload)
		if len(ackPayload.MessageIDs) != 1 || ackPayload.MessageIDs[0] != mUniq.ID {
			t.Fatalf("expected message.ack only for [%d], got %+v", mUniq.ID, ackPayload.MessageIDs)
		}

		// Unscoped HandleRevoke must fail with ambiguity error and revoke neither row.
		if _, revErr := pipe.HandleRevoke(ch.ID, "DUP-OUT-ID"); revErr == nil {
			t.Fatalf("expected ambiguous unscoped HandleRevoke to return an error, got nil")
		}
		db.First(&got1, m1.ID)
		db.First(&got2, m2.ID)
		if got1.IsRevoked || got2.IsRevoked {
			t.Fatalf("expected neither ambiguous row revoked, got g1=%v g2=%v", got1.IsRevoked, got2.IsRevoked)
		}

		// Unknown group scope must be a no-op for both receipt and revoke.
		pipe.HandleReceiptWithScope(ch.ID, []string{"DUP-OUT-ID"}, "read", ChatScope{GroupJID: "120363000777999@g.us"})
		if _, revErr := pipe.HandleRevokeWithScope(ch.ID, "DUP-OUT-ID", ChatScope{GroupJID: "120363000777999@g.us"}); revErr == nil {
			t.Fatalf("expected unknown group scope revoke to return error")
		}
		db.First(&got1, m1.ID)
		db.First(&got2, m2.ID)
		if got1.AckStatus != "sent" || got2.AckStatus != "sent" || got1.IsRevoked || got2.IsRevoked {
			t.Fatalf("expected unknown group scope to leave both messages untouched")
		}

		// Known G1 group scope updates ONLY G1, leaving G2 untouched.
		pipe.HandleReceiptWithScope(ch.ID, []string{"DUP-OUT-ID"}, "read", ChatScope{GroupJID: "120363000777201@g.us"})
		revokedG1, revErr := pipe.HandleRevokeWithScope(ch.ID, "DUP-OUT-ID", ChatScope{GroupJID: "120363000777201@g.us"})
		if revErr != nil || revokedG1 == nil || revokedG1.ID != m1.ID {
			t.Fatalf("expected G1 scoped revoke to target m1=%d, got revoked=%+v err=%v", m1.ID, revokedG1, revErr)
		}
		db.First(&got1, m1.ID)
		db.First(&got2, m2.ID)
		if got1.AckStatus != "read" || !got1.IsRevoked {
			t.Fatalf("expected G1 message read and revoked, got ack=%q revoked=%v", got1.AckStatus, got1.IsRevoked)
		}
		if got2.AckStatus != "sent" || got2.IsRevoked {
			t.Fatalf("expected G2 message untouched (sent, not revoked), got ack=%q revoked=%v", got2.AckStatus, got2.IsRevoked)
		}
	})
}

func TestRegisterLiveMsgPublishOwnershipAndNoDoubleClosePanic(t *testing.T) {
	t.Run("replace_waiter_and_old_release_no_panic_preserves_new_registration", func(t *testing.T) {
		hub := ws.NewHub()
		const msgID uint = 990042

		rel1 := registerLiveMsgPublish(hub, msgID)
		w1Started := make(chan struct{})
		w1Done := make(chan struct{})
		go func() {
			close(w1Started)
			waitLiveMsgPublish(hub, msgID)
			close(w1Done)
		}()
		<-w1Started
		time.Sleep(15 * time.Millisecond)

		rel2 := registerLiveMsgPublish(hub, msgID)

		select {
		case <-w1Done:
		case <-time.After(1 * time.Second):
			rel2()
			t.Fatal("waiter1 did not unblock after registration replacement")
		}

		func() {
			defer func() {
				if r := recover(); r != nil {
					rel2()
					t.Fatalf("calling old release after replacement panicked: %v", r)
				}
			}()
			rel1()
			rel1()
		}()

		w2Done := make(chan struct{})
		go func() {
			waitLiveMsgPublish(hub, msgID)
			close(w2Done)
		}()
		select {
		case <-w2Done:
			t.Fatal("old release cleared new registration; waiter2 should still be waiting for rel2")
		case <-time.After(45 * time.Millisecond):
		}

		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("calling rel2 twice panicked: %v", r)
				}
			}()
			rel2()
			rel2()
		}()

		select {
		case <-w2Done:
		case <-time.After(1 * time.Second):
			t.Fatal("waiter2 did not unblock after rel2()")
		}

		wsCreateOrderMu.Lock()
		_, leftover := wsCreatePending[wsMsgOrderKey{hub: hub, msgID: msgID}]
		wsCreateOrderMu.Unlock()
		if leftover {
			t.Fatal("expected wsCreatePending entry cleaned up after rel2()")
		}
	})

	t.Run("sqlite_tx_rollback_reused_id_and_normal_publish_order", func(t *testing.T) {
		db := openInboxTestDB(t)
		hub := ws.NewHub()
		admin := model.User{Username: "boss_tx_rb", PasswordHash: "x", DisplayName: "Boss", Role: model.RoleAdmin, IsActive: true}
		db.Create(&admin)
		rec := startWSRecorder(t, hub, &admin)

		pipe := NewPipeline(db, hub)
		t.Cleanup(pipe.Close)

		ch := model.WAChannel{Name: "Main", ChannelType: model.ChannelTypePersonalQR, ShareMode: model.ShareModeMain, Status: model.ChannelStatusOnline, CircuitState: model.CircuitClosed}
		privCh := model.WAChannel{Name: "Priv", ChannelType: model.ChannelTypePersonalQR, ShareMode: model.ShareModePrivate, OwnerUserID: &admin.ID, Status: model.ChannelStatusOnline, CircuitState: model.CircuitClosed}
		db.Create(&ch)
		db.Create(&privCh)

		groupJID := "120363000777301@g.us"
		if _, _, err := pipe.SyncJoinedGroup(SyncGroupInput{ChannelID: ch.ID, GroupJID: groupJID, GroupName: "Rollback Group"}); err != nil {
			t.Fatalf("sync group failed: %v", err)
		}

		// Force rollback AFTER tx.Create(&msg) and registerLiveMsgPublish ran inside tx.
		if err := db.Exec(`CREATE TRIGGER abort_conv_summary_once BEFORE UPDATE ON conversations BEGIN SELECT RAISE(ABORT, 'injected_rollback'); END;`).Error; err != nil {
			t.Fatalf("create trigger failed: %v", err)
		}
		base := time.Date(2026, 6, 4, 12, 0, 0, 0, time.UTC)
		_, _, err := pipe.IngestMessage(IngestMsgInput{
			ChannelID: ch.ID, WAMsgID: "RB-MSG-1", GroupJID: groupJID, GroupName: "Rollback Group",
			ParticipantName: "Buyer", Direction: "in", Source: "customer", Content: "will rollback", SentAt: base,
		})
		if err == nil {
			t.Fatal("expected rollback error from injected trigger")
		}
		if err := db.Exec(`DROP TRIGGER abort_conv_summary_once`).Error; err != nil {
			t.Fatalf("drop trigger failed: %v", err)
		}

		// Next insert reuses rolled-back SQLite rowid without panic or hang, and normal dual-channel order works.
		m, _, err := pipe.IngestMessage(IngestMsgInput{
			ChannelID: ch.ID, WAMsgID: "RB-MSG-2", GroupJID: groupJID, GroupName: "Rollback Group",
			ParticipantName: "SalesPhone", Direction: "in", Source: "customer", Content: "ok after rollback", SentAt: base.Add(time.Second),
		})
		if err != nil {
			t.Fatalf("post-rollback ingest failed: %v", err)
		}
		mUp, _, err := pipe.IngestMessage(IngestMsgInput{
			ChannelID: privCh.ID, WAMsgID: "RB-MSG-2", GroupJID: groupJID, GroupName: "Rollback Group",
			Direction: "out", Source: "mobile_app", Content: "ok after rollback", SentAt: base.Add(time.Second),
		})
		if err != nil || mUp.ID != m.ID {
			t.Fatalf("expected normal upgrade on reused id=%d, got id=%d err=%v", m.ID, mUp.ID, err)
		}
		wsCreateOrderMu.Lock()
		_, leftover := wsCreatePending[wsMsgOrderKey{hub: hub, msgID: m.ID}]
		wsCreateOrderMu.Unlock()
		if leftover {
			t.Fatalf("expected no leftover wsCreatePending entry for msgID=%d", m.ID)
		}
		var dirSeq []string
		for _, ev := range rec.drainByType("message.new") {
			raw, _ := json.Marshal(ev.Payload)
			var p struct {
				MessageID uint `json:"message_id"`
				Message   struct {
					ID        uint   `json:"id"`
					Direction string `json:"direction"`
				} `json:"message"`
			}
			_ = json.Unmarshal(raw, &p)
			if p.MessageID == m.ID || p.Message.ID == m.ID {
				dirSeq = append(dirSeq, p.Message.Direction)
			}
		}
		if len(dirSeq) != 2 || dirSeq[0] != "in" || dirSeq[1] != "out" {
			t.Fatalf("expected normal [in, out] publish order after rollback recovery, got %v", dirSeq)
		}
	})
}

func TestHandleRevokeAtomicIdempotentAndAuditSafety(t *testing.T) {
	t.Run("sequential_double_revoke_preserves_first_timestamp_and_emits_once", func(t *testing.T) {
		db := openInboxTestDB(t)
		hub := ws.NewHub()
		admin := model.User{Username: "boss_rev_seq", PasswordHash: "x", DisplayName: "Boss", Role: model.RoleAdmin, IsActive: true}
		db.Create(&admin)
		rec := startWSRecorder(t, hub, &admin)

		pipe := NewPipeline(db, hub)
		t.Cleanup(pipe.Close)

		ch := model.WAChannel{Name: "Main", ChannelType: model.ChannelTypePersonalQR, ShareMode: model.ShareModeMain, Status: model.ChannelStatusOnline, CircuitState: model.CircuitClosed}
		db.Create(&ch)

		base := time.Date(2026, 6, 4, 13, 0, 0, 0, time.UTC)
		m1, _, err := pipe.IngestMessage(IngestMsgInput{
			ChannelID: ch.ID, WAMsgID: "REV-SEQ-1", PNJID: "551199990001@s.whatsapp.net", PushName: "Buyer Seq",
			Direction: "in", Source: "customer", Content: "secret original", SentAt: base,
		})
		if err != nil {
			t.Fatalf("ingest m1: %v", err)
		}
		m2, _, err := pipe.IngestMessage(IngestMsgInput{
			ChannelID: ch.ID, WAMsgID: "REV-SEQ-2", PNJID: "551199990001@s.whatsapp.net", PushName: "Buyer Seq",
			Direction: "in", Source: "customer", Content: "sibling stays intact", SentAt: base.Add(time.Second),
		})
		if err != nil {
			t.Fatalf("ingest m2: %v", err)
		}
		_ = rec.drainByType("alert.new")
		_ = rec.drainByType("message.revoked")

		scope := ChatScope{ChatJID: "551199990001@s.whatsapp.net"}
		firstRes, err := pipe.HandleRevokeWithScope(ch.ID, "REV-SEQ-1", scope)
		if err != nil || firstRes == nil || !firstRes.IsRevoked || firstRes.RevokedAt == nil {
			t.Fatalf("first revoke failed: res=%+v err=%v", firstRes, err)
		}
		firstRevokedAt := *firstRes.RevokedAt

		time.Sleep(25 * time.Millisecond)

		secondRes, err := pipe.HandleRevokeWithScope(ch.ID, "REV-SEQ-1", scope)
		if err != nil || secondRes == nil || !secondRes.IsRevoked || secondRes.RevokedAt == nil {
			t.Fatalf("second revoke failed: res=%+v err=%v", secondRes, err)
		}

		var fresh1, fresh2 model.Message
		db.First(&fresh1, m1.ID)
		db.First(&fresh2, m2.ID)
		if !fresh1.IsRevoked || fresh1.RevokedAt == nil || !fresh1.RevokedAt.Equal(firstRevokedAt) {
			t.Fatalf("expected revoked_at preserved (%v), got %+v", firstRevokedAt, fresh1.RevokedAt)
		}
		if !secondRes.RevokedAt.Equal(firstRevokedAt) {
			t.Fatalf("expected second return revoked_at=%v, got %v", firstRevokedAt, secondRes.RevokedAt)
		}
		if fresh1.Content != "secret original" {
			t.Fatalf("expected original content preserved, got %q", fresh1.Content)
		}
		if fresh2.IsRevoked || fresh2.RevokedAt != nil || fresh2.Content != "sibling stays intact" {
			t.Fatalf("expected sibling message untouched, got %+v", fresh2)
		}

		var alertCount int64
		db.Model(&model.RiskAlert{}).Where("event_type = ? AND message_id = ?", "msg_revoked", m1.ID).Count(&alertCount)
		if alertCount != 1 {
			t.Fatalf("expected exactly 1 msg_revoked RiskAlert on double revoke, got %d", alertCount)
		}
		if alerts := rec.drainByType("alert.new"); len(alerts) != 1 {
			t.Fatalf("expected exactly 1 alert.new WS event, got %d", len(alerts))
		}
		if revEvs := rec.drainByType("message.revoked"); len(revEvs) != 1 {
			t.Fatalf("expected exactly 1 message.revoked WS event, got %d", len(revEvs))
		}
	})

	t.Run("concurrent_revoke_race_creates_single_alert_and_event", func(t *testing.T) {
		db := openInboxTestDB(t)
		hub := ws.NewHub()
		admin := model.User{Username: "boss_rev_race", PasswordHash: "x", DisplayName: "Boss", Role: model.RoleAdmin, IsActive: true}
		db.Create(&admin)
		rec := startWSRecorder(t, hub, &admin)

		pipe := NewPipeline(db, hub)
		t.Cleanup(pipe.Close)

		ch := model.WAChannel{Name: "Main", ChannelType: model.ChannelTypePersonalQR, ShareMode: model.ShareModeMain, Status: model.ChannelStatusOnline, CircuitState: model.CircuitClosed}
		db.Create(&ch)

		m1, _, err := pipe.IngestMessage(IngestMsgInput{
			ChannelID: ch.ID, WAMsgID: "REV-RACE-1", PNJID: "551199990002@s.whatsapp.net", PushName: "Buyer Race",
			Direction: "in", Source: "customer", Content: "race payload", SentAt: time.Now(),
		})
		if err != nil {
			t.Fatalf("ingest: %v", err)
		}
		_ = rec.drainByType("alert.new")
		_ = rec.drainByType("message.revoked")

		const workers = 8
		startCh := make(chan struct{})
		results := make([]*model.Message, workers)
		errs := make([]error, workers)
		var wg sync.WaitGroup
		scope := ChatScope{ChatJID: "551199990002@s.whatsapp.net"}
		for i := 0; i < workers; i++ {
			idx := i
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-startCh
				results[idx], errs[idx] = pipe.HandleRevokeWithScope(ch.ID, "REV-RACE-1", scope)
			}()
		}
		close(startCh)
		wg.Wait()

		var fresh model.Message
		db.First(&fresh, m1.ID)
		if !fresh.IsRevoked || fresh.RevokedAt == nil {
			t.Fatalf("expected message revoked, got %+v", fresh)
		}
		for i := 0; i < workers; i++ {
			if errs[i] != nil || results[i] == nil || !results[i].IsRevoked || results[i].RevokedAt == nil {
				t.Fatalf("worker %d failed: res=%+v err=%v", i, results[i], errs[i])
			}
			if !results[i].RevokedAt.Equal(*fresh.RevokedAt) {
				t.Fatalf("worker %d saw mismatched revoked_at %v vs %v", i, results[i].RevokedAt, fresh.RevokedAt)
			}
		}

		var alertCount int64
		db.Model(&model.RiskAlert{}).Where("event_type = ? AND message_id = ?", "msg_revoked", m1.ID).Count(&alertCount)
		if alertCount != 1 {
			t.Fatalf("expected exactly 1 RiskAlert across %d concurrent revokes, got %d", workers, alertCount)
		}
		if alerts := rec.drainByType("alert.new"); len(alerts) != 1 {
			t.Fatalf("expected 1 alert.new WS event, got %d", len(alerts))
		}
		if revEvs := rec.drainByType("message.revoked"); len(revEvs) != 1 {
			t.Fatalf("expected 1 message.revoked WS event, got %d", len(revEvs))
		}
	})

	t.Run("revoke_parallel_with_receipt_preserves_committed_ack_status", func(t *testing.T) {
		db := openInboxTestDB(t)
		hub := ws.NewHub()
		admin := model.User{Username: "boss_rev_ack", PasswordHash: "x", DisplayName: "Boss", Role: model.RoleAdmin, IsActive: true}
		db.Create(&admin)
		rec := startWSRecorder(t, hub, &admin)

		pipe := NewPipeline(db, hub)
		t.Cleanup(pipe.Close)

		ch := model.WAChannel{Name: "Main", ChannelType: model.ChannelTypePersonalQR, ShareMode: model.ShareModeMain, OwnerUserID: &admin.ID, Status: model.ChannelStatusOnline, CircuitState: model.CircuitClosed}
		db.Create(&ch)

		base := time.Date(2026, 6, 4, 13, 10, 0, 0, time.UTC)
		m1, _, err := pipe.IngestMessage(IngestMsgInput{
			ChannelID: ch.ID, WAMsgID: "REV-ACK-1", PNJID: "551199990003@s.whatsapp.net", PushName: "Buyer Ack",
			Direction: "out", Source: "workbench", SenderUserID: &admin.ID, Content: "quote v1", SentAt: base,
		})
		if err != nil {
			t.Fatalf("ingest m1: %v", err)
		}
		m2, _, err := pipe.IngestMessage(IngestMsgInput{
			ChannelID: ch.ID, WAMsgID: "REV-ACK-2", PNJID: "551199990003@s.whatsapp.net", PushName: "Buyer Ack",
			Direction: "out", Source: "workbench", SenderUserID: &admin.ID, Content: "quote v2", SentAt: base.Add(time.Second),
		})
		if err != nil {
			t.Fatalf("ingest m2: %v", err)
		}
		// Persist a reaction directly to ensure partial update does not clobber reactions_json either.
		db.Model(&model.Message{}).Where("id = ?", m1.ID).Update("reactions_json", `[{"actor_key":"customer","from_me":false,"emoji":"👍","updated_at":1700000000}]`)
		_ = rec.drainByType("alert.new")
		_ = rec.drainByType("message.revoked")

		scope := ChatScope{ChatJID: "551199990003@s.whatsapp.net"}
		var fired atomic.Bool
		cbName := fmt.Sprintf("test_revoke_vs_ack_%d", time.Now().UnixNano())
		if err := db.Callback().Query().After("gorm:query").Register(cbName, func(tx *gorm.DB) {
			if tx.Statement != nil && tx.Statement.Table == "messages" && tx.Error == nil && tx.RowsAffected > 0 {
				if fired.CompareAndSwap(false, true) {
					pipe.HandleReceiptWithScope(ch.ID, []string{"REV-ACK-1"}, "read", scope)
				}
			}
		}); err != nil {
			t.Fatalf("register query callback: %v", err)
		}
		defer func() { _ = db.Callback().Query().Remove(cbName) }()

		res, err := pipe.HandleRevokeWithScope(ch.ID, "REV-ACK-1", scope)
		if err != nil {
			t.Fatalf("revoke failed: %v", err)
		}
		if !fired.Load() {
			t.Fatal("expected controlled query callback to fire during revoke")
		}

		var fresh1, fresh2 model.Message
		db.First(&fresh1, m1.ID)
		db.First(&fresh2, m2.ID)
		if !fresh1.IsRevoked || fresh1.AckStatus != "read" || res.AckStatus != "read" {
			t.Fatalf("expected m1 revoked with committed ack_status='read', got db=%q ret=%q revoked=%v", fresh1.AckStatus, res.AckStatus, fresh1.IsRevoked)
		}
		if fresh1.Content != "quote v1" || len(fresh1.Reactions) != 1 || fresh1.Reactions[0].Emoji != "👍" {
			t.Fatalf("expected content and reactions preserved, got content=%q reactions=%+v", fresh1.Content, fresh1.Reactions)
		}
		if fresh2.IsRevoked || fresh2.AckStatus != "sent" {
			t.Fatalf("expected m2 untouched, got revoked=%v ack=%q", fresh2.IsRevoked, fresh2.AckStatus)
		}
		var alertCount int64
		db.Model(&model.RiskAlert{}).Where("event_type = ? AND message_id = ?", "msg_revoked", m1.ID).Count(&alertCount)
		if alertCount != 1 {
			t.Fatalf("expected 1 msg_revoked alert, got %d", alertCount)
		}
	})

	t.Run("revoke_parallel_with_mobile_outbound_correction_and_cross_channel_lookup", func(t *testing.T) {
		db := openInboxTestDB(t)
		hub := ws.NewHub()
		admin := model.User{Username: "boss_rev_upg", PasswordHash: "x", DisplayName: "Boss", Role: model.RoleAdmin, IsActive: true}
		sales := model.User{Username: "sales_rev_upg", PasswordHash: "x", DisplayName: "Sales", Role: model.RoleAgent, IsActive: true}
		db.Create(&admin)
		db.Create(&sales)
		rec := startWSRecorder(t, hub, &admin)

		pipe := NewPipeline(db, hub)
		t.Cleanup(pipe.Close)

		mainCh := model.WAChannel{Name: "Main", ChannelType: model.ChannelTypePersonalQR, ShareMode: model.ShareModeMain, Status: model.ChannelStatusOnline, CircuitState: model.CircuitClosed}
		privCh := model.WAChannel{Name: "Priv", ChannelType: model.ChannelTypePersonalQR, ShareMode: model.ShareModePrivate, OwnerUserID: &sales.ID, Status: model.ChannelStatusOnline, CircuitState: model.CircuitClosed}
		db.Create(&mainCh)
		db.Create(&privCh)

		groupJID := "120363000888101@g.us"
		base := time.Date(2026, 6, 4, 13, 20, 0, 0, time.UTC)
		m1, ct, err := pipe.IngestMessage(IngestMsgInput{
			ChannelID: mainCh.ID, WAMsgID: "WA-RACE-UPG", GroupJID: groupJID, GroupName: "Revoke Race Group",
			ParticipantName: "SalesPhone", Direction: "in", Source: "customer", Content: "private price", SentAt: base,
		})
		if err != nil {
			t.Fatalf("ingest m1: %v", err)
		}
		m2, _, err := pipe.IngestMessage(IngestMsgInput{
			ChannelID: mainCh.ID, WAMsgID: "WA-SIBLING", GroupJID: groupJID, GroupName: "Revoke Race Group",
			ParticipantName: "Customer", Direction: "in", Source: "customer", Content: "customer question", SentAt: base.Add(time.Second),
		})
		if err != nil {
			t.Fatalf("ingest m2: %v", err)
		}
		// Cross-channel only message on privCh (verifies scoped lookup from mainCh still works)
		mCross, _, err := pipe.IngestMessage(IngestMsgInput{
			ChannelID: privCh.ID, WAMsgID: "WA-CROSS-ONLY", GroupJID: groupJID, GroupName: "Revoke Race Group",
			Direction: "out", Source: "mobile_app", SenderUserID: &sales.ID, Content: "cross channel msg", SentAt: base.Add(2 * time.Second),
		})
		if err != nil {
			t.Fatalf("ingest cross: %v", err)
		}
		_ = rec.drainByType("alert.new")
		_ = rec.drainByType("message.revoked")

		scope := ChatScope{GroupJID: groupJID}
		var fired atomic.Bool
		cbName := fmt.Sprintf("test_revoke_vs_upgrade_%d", time.Now().UnixNano())
		if err := db.Callback().Query().After("gorm:query").Register(cbName, func(tx *gorm.DB) {
			if tx.Statement != nil && tx.Statement.Table == "messages" && tx.Error == nil && tx.RowsAffected > 0 {
				if fired.CompareAndSwap(false, true) {
					_, _, _ = pipe.IngestMessage(IngestMsgInput{
						ChannelID: privCh.ID, WAMsgID: "WA-RACE-UPG", GroupJID: groupJID, GroupName: "Revoke Race Group",
						Direction: "out", Source: "mobile_app", SenderUserID: &sales.ID, Content: "private price", SentAt: base,
					})
				}
			}
		}); err != nil {
			t.Fatalf("register query callback: %v", err)
		}
		defer func() { _ = db.Callback().Query().Remove(cbName) }()

		revoked, err := pipe.HandleRevokeWithScope(mainCh.ID, "WA-RACE-UPG", scope)
		if err != nil {
			t.Fatalf("revoke failed: %v", err)
		}
		if !fired.Load() {
			t.Fatal("expected controlled query callback to fire during revoke")
		}

		var fresh1, fresh2 model.Message
		db.First(&fresh1, m1.ID)
		db.First(&fresh2, m2.ID)
		if !fresh1.IsRevoked || fresh1.Direction != "out" || fresh1.Source != "mobile_app" || fresh1.ChannelID != privCh.ID ||
			fresh1.SenderUserID == nil || *fresh1.SenderUserID != sales.ID || fresh1.AckStatus != "sent" || fresh1.UnreadCounted {
			t.Fatalf("expected m1 to keep upgraded out/mobile_app/privCh/sales/sent/unread_counted=false alongside revoke, got %+v", fresh1)
		}
		if revoked.Direction != "out" || revoked.ChannelID != privCh.ID || revoked.UnreadCounted {
			t.Fatalf("expected returned message to reflect fresh committed state, got %+v", revoked)
		}

		var mainConv model.Conversation
		db.Where("contact_id = ? AND channel_id = ?", ct.ID, mainCh.ID).First(&mainConv)
		if mainConv.UnreadCount != 1 {
			t.Fatalf("expected mainConv unread_count=1 after m1 upgrade decrement, got %d", mainConv.UnreadCount)
		}
		if fresh2.IsRevoked || fresh2.Direction != "in" || !fresh2.UnreadCounted {
			t.Fatalf("expected sibling m2 untouched, got %+v", fresh2)
		}

		var alert model.RiskAlert
		if err := db.Where("event_type = ? AND message_id = ?", "msg_revoked", m1.ID).First(&alert).Error; err != nil {
			t.Fatalf("expected msg_revoked alert: %v", err)
		}
		if alert.Severity != "high" || alert.ChannelID == nil || *alert.ChannelID != privCh.ID {
			t.Fatalf("expected high alert on privCh=%d after upgrade, got sev=%q ch=%v", privCh.ID, alert.Severity, alert.ChannelID)
		}

		// Also verify cross-channel scoped revoke from mainCh still finds & revokes privCh-only message
		crossRev, crossErr := pipe.HandleRevokeWithScope(mainCh.ID, "WA-CROSS-ONLY", scope)
		if crossErr != nil || crossRev == nil || crossRev.ID != mCross.ID || !crossRev.IsRevoked {
			t.Fatalf("expected cross-channel scoped revoke to succeed for mCross=%d, got res=%+v err=%v", mCross.ID, crossRev, crossErr)
		}
	})

	t.Run("revoke_parallel_with_clear_contact_unread_preserves_unread_counted_false", func(t *testing.T) {
		db := openInboxTestDB(t)
		hub := ws.NewHub()
		admin := model.User{Username: "boss_rev_clr", PasswordHash: "x", DisplayName: "Boss", Role: model.RoleAdmin, IsActive: true}
		db.Create(&admin)

		pipe := NewPipeline(db, hub)
		t.Cleanup(pipe.Close)

		ch := model.WAChannel{Name: "Main", ChannelType: model.ChannelTypePersonalQR, ShareMode: model.ShareModeMain, Status: model.ChannelStatusOnline, CircuitState: model.CircuitClosed}
		db.Create(&ch)

		m1, ct, err := pipe.IngestMessage(IngestMsgInput{
			ChannelID: ch.ID, WAMsgID: "REV-CLR-1", PNJID: "551199990004@s.whatsapp.net", PushName: "Buyer Clear",
			Direction: "in", Source: "customer", Content: "unread msg", SentAt: time.Now(),
		})
		if err != nil {
			t.Fatalf("ingest: %v", err)
		}

		scope := ChatScope{ChatJID: "551199990004@s.whatsapp.net"}
		var fired atomic.Bool
		cbName := fmt.Sprintf("test_revoke_vs_clear_%d", time.Now().UnixNano())
		if err := db.Callback().Query().After("gorm:query").Register(cbName, func(tx *gorm.DB) {
			if tx.Statement != nil && tx.Statement.Table == "messages" && tx.Error == nil && tx.RowsAffected > 0 {
				if fired.CompareAndSwap(false, true) {
					ClearContactUnread(db, hub, *ct, nil)
				}
			}
		}); err != nil {
			t.Fatalf("register query callback: %v", err)
		}
		defer func() { _ = db.Callback().Query().Remove(cbName) }()

		if _, err := pipe.HandleRevokeWithScope(ch.ID, "REV-CLR-1", scope); err != nil {
			t.Fatalf("revoke failed: %v", err)
		}
		if !fired.Load() {
			t.Fatal("expected controlled query callback to fire")
		}

		var fresh model.Message
		db.First(&fresh, m1.ID)
		if !fresh.IsRevoked || fresh.UnreadCounted {
			t.Fatalf("expected m1 revoked AND unread_counted=false preserved, got revoked=%v unread_counted=%v", fresh.IsRevoked, fresh.UnreadCounted)
		}
		var conv model.Conversation
		db.Where("contact_id = ? AND channel_id = ?", ct.ID, ch.ID).First(&conv)
		if conv.UnreadCount != 0 {
			t.Fatalf("expected conv unread_count=0, got %d", conv.UnreadCount)
		}
	})

	t.Run("write_and_audit_persistence_failure_rolls_back_and_allows_clean_retry", func(t *testing.T) {
		db := openInboxTestDB(t)
		hub := ws.NewHub()
		admin := model.User{Username: "boss_rev_fail", PasswordHash: "x", DisplayName: "Boss", Role: model.RoleAdmin, IsActive: true}
		db.Create(&admin)
		rec := startWSRecorder(t, hub, &admin)

		pipe := NewPipeline(db, hub)
		t.Cleanup(pipe.Close)

		ch := model.WAChannel{Name: "Main", ChannelType: model.ChannelTypePersonalQR, ShareMode: model.ShareModeMain, Status: model.ChannelStatusOnline, CircuitState: model.CircuitClosed}
		db.Create(&ch)

		m1, _, err := pipe.IngestMessage(IngestMsgInput{
			ChannelID: ch.ID, WAMsgID: "REV-FAIL-1", PNJID: "551199990005@s.whatsapp.net", PushName: "Buyer Fail",
			Direction: "in", Source: "customer", Content: "must stay atomic", SentAt: time.Now(),
		})
		if err != nil {
			t.Fatalf("ingest: %v", err)
		}
		_ = rec.drainByType("alert.new")
		_ = rec.drainByType("message.revoked")
		scope := ChatScope{ChatJID: "551199990005@s.whatsapp.net"}

		// Subcase A: message update failure -> returns error, no alert, no WS events
		if err := db.Exec(`CREATE TRIGGER abort_revoke_msg_upd BEFORE UPDATE ON messages BEGIN SELECT RAISE(ABORT, 'injected_msg_err'); END;`).Error; err != nil {
			t.Fatalf("create msg trigger: %v", err)
		}
		if _, err := pipe.HandleRevokeWithScope(ch.ID, "REV-FAIL-1", scope); err == nil {
			t.Fatal("expected error when message update fails")
		}
		_ = db.Exec(`DROP TRIGGER abort_revoke_msg_upd`).Error

		var fresh model.Message
		db.First(&fresh, m1.ID)
		if fresh.IsRevoked || fresh.RevokedAt != nil {
			t.Fatalf("expected message unrevoked after update failure, got %+v", fresh)
		}
		var alertCount int64
		db.Model(&model.RiskAlert{}).Where("event_type = ? AND message_id = ?", "msg_revoked", m1.ID).Count(&alertCount)
		if alertCount != 0 {
			t.Fatalf("expected 0 alerts after update failure, got %d", alertCount)
		}
		if len(rec.drainByType("alert.new")) != 0 || len(rec.drainByType("message.revoked")) != 0 {
			t.Fatal("expected 0 WS events after update failure")
		}

		// Subcase B: audit RiskAlert insert failure -> rolls back message revoke, emits 0 WS events, allows clean retry
		if err := db.Exec(`CREATE TRIGGER abort_revoke_alert_ins BEFORE INSERT ON risk_alerts BEGIN SELECT RAISE(ABORT, 'injected_alert_err'); END;`).Error; err != nil {
			t.Fatalf("create alert trigger: %v", err)
		}
		if _, err := pipe.HandleRevokeWithScope(ch.ID, "REV-FAIL-1", scope); err == nil {
			t.Fatal("expected error when RiskAlert persistence fails")
		}
		_ = db.Exec(`DROP TRIGGER abort_revoke_alert_ins`).Error

		db.First(&fresh, m1.ID)
		if fresh.IsRevoked || fresh.RevokedAt != nil {
			t.Fatalf("expected message revoke rolled back when RiskAlert insert failed, got %+v", fresh)
		}
		db.Model(&model.RiskAlert{}).Where("event_type = ? AND message_id = ?", "msg_revoked", m1.ID).Count(&alertCount)
		if alertCount != 0 {
			t.Fatalf("expected 0 alerts after rolled-back audit write, got %d", alertCount)
		}
		if len(rec.drainByType("alert.new")) != 0 || len(rec.drainByType("message.revoked")) != 0 {
			t.Fatal("expected 0 WS events after rolled-back audit write")
		}

		// Retry after transient DB error clears -> succeeds cleanly and emits once; subsequent replay is idempotent
		retryRes, err := pipe.HandleRevokeWithScope(ch.ID, "REV-FAIL-1", scope)
		if err != nil || retryRes == nil || !retryRes.IsRevoked || retryRes.RevokedAt == nil {
			t.Fatalf("expected retry revoke to succeed, got res=%+v err=%v", retryRes, err)
		}
		firstAt := *retryRes.RevokedAt
		replayRes, err := pipe.HandleRevokeWithScope(ch.ID, "REV-FAIL-1", scope)
		if err != nil || replayRes == nil || !replayRes.RevokedAt.Equal(firstAt) {
			t.Fatalf("expected idempotent replay after retry, got res=%+v err=%v", replayRes, err)
		}
		db.Model(&model.RiskAlert{}).Where("event_type = ? AND message_id = ?", "msg_revoked", m1.ID).Count(&alertCount)
		if alertCount != 1 {
			t.Fatalf("expected 1 RiskAlert after successful retry + replay, got %d", alertCount)
		}
		if alerts := rec.drainByType("alert.new"); len(alerts) != 1 {
			t.Fatalf("expected 1 alert.new WS event after retry + replay, got %d", len(alerts))
		}
		if revEvs := rec.drainByType("message.revoked"); len(revEvs) != 1 {
			t.Fatalf("expected 1 message.revoked WS event after retry + replay, got %d", len(revEvs))
		}
	})
}
