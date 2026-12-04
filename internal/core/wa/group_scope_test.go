package wa

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"go.mau.fi/whatsmeow/proto/waCommon"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"

	"github.com/sindinyellow/sealo/internal/core/inbox"
	"github.com/sindinyellow/sealo/internal/core/ws"
	"github.com/sindinyellow/sealo/internal/model"
)

type waWSRecorder struct {
	srv    *httptest.Server
	conn   *websocket.Conn
	mu     sync.Mutex
	events []ws.Event
	closed chan struct{}
}

func startWAWSRecorder(t *testing.T, hub *ws.Hub, user *model.User) *waWSRecorder {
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
	rec := &waWSRecorder{
		srv:    srv,
		conn:   conn,
		closed: make(chan struct{}),
	}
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

func (r *waWSRecorder) drainByType(eventType string) []ws.Event {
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

func TestSameChannelDifferentGroupsRealWAEntrypoints(t *testing.T) {
	tmpDir := t.TempDir()
	db, err := model.OpenDB("sqlite", filepath.Join(tmpDir, "sealo.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = model.CloseDB(db) })

	hub := ws.NewHub()
	admin := model.User{Username: "wa_admin", PasswordHash: "x", DisplayName: "Admin", Role: model.RoleAdmin, IsActive: true}
	if err := db.Create(&admin).Error; err != nil {
		t.Fatalf("create admin: %v", err)
	}
	rec := startWAWSRecorder(t, hub, &admin)

	pipe := inbox.NewPipeline(db, hub)
	t.Cleanup(pipe.Close)

	mgr, err := NewManager(db, filepath.Join(tmpDir, "wa_store.db"), pipe, hub)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	t.Cleanup(func() { _ = mgr.Close() })

	ch := model.WAChannel{
		Name:         "Main QR",
		ChannelType:  model.ChannelTypePersonalQR,
		ShareMode:    model.ShareModeMain,
		Status:       model.ChannelStatusOnline,
		CircuitState: model.CircuitClosed,
	}
	if err := db.Create(&ch).Error; err != nil {
		t.Fatalf("create channel: %v", err)
	}
	inst := &channelInstance{channelID: ch.ID}

	g1JID := types.NewJID("120363000888001", types.GroupServer)
	g2JID := types.NewJID("120363000888002", types.GroupServer)
	sender1 := types.NewJID("5511911110001", types.DefaultUserServer)
	sender2 := types.NewJID("5511911110002", types.DefaultUserServer)
	selfSender := types.NewJID("8613800009999", types.DefaultUserServer)
	base := time.Date(2026, 6, 4, 14, 0, 0, 0, time.UTC)

	// 1. Two inbound messages on the SAME channel in G1 and G2 with the SAME non-empty WAMsgID
	mgr.handleEvent(inst, &events.Message{
		Info: types.MessageInfo{
			MessageSource: types.MessageSource{Chat: g1JID, Sender: sender1, IsGroup: true},
			ID:            "SHARED-IN-WA-01",
			PushName:      "BuyerOne",
			Timestamp:     base,
		},
		Message: &waE2E.Message{Conversation: proto.String("G1 inbound hello")},
	})
	mgr.handleEvent(inst, &events.Message{
		Info: types.MessageInfo{
			MessageSource: types.MessageSource{Chat: g2JID, Sender: sender2, IsGroup: true},
			ID:            "SHARED-IN-WA-01",
			PushName:      "BuyerTwo",
			Timestamp:     base.Add(time.Second),
		},
		Message: &waE2E.Message{Conversation: proto.String("G2 inbound hello")},
	})

	var g1, g2 model.Contact
	if err := db.Where("is_group = ? AND group_jid = ?", true, g1JID.String()).First(&g1).Error; err != nil {
		t.Fatalf("expected G1 contact created: %v", err)
	}
	if err := db.Where("is_group = ? AND group_jid = ?", true, g2JID.String()).First(&g2).Error; err != nil {
		t.Fatalf("expected G2 contact created: %v", err)
	}
	if g1.ID == g2.ID {
		t.Fatalf("expected distinct contacts for G1 and G2, got id=%d", g1.ID)
	}

	var in1, in2 model.Message
	if err := db.Where("contact_id = ? AND wa_msg_id = ?", g1.ID, "SHARED-IN-WA-01").First(&in1).Error; err != nil {
		t.Fatalf("expected inbound message for G1: %v", err)
	}
	if err := db.Where("contact_id = ? AND wa_msg_id = ?", g2.ID, "SHARED-IN-WA-01").First(&in2).Error; err != nil {
		t.Fatalf("expected inbound message for G2: %v", err)
	}
	if in1.ID == in2.ID || in1.Content != "G1 inbound hello" || in2.Content != "G2 inbound hello" {
		t.Fatalf("unexpected inbound rows: g1=%+v g2=%+v", in1, in2)
	}

	var conv1, conv2 model.Conversation
	db.Where("contact_id = ? AND channel_id = ?", g1.ID, ch.ID).First(&conv1)
	db.Where("contact_id = ? AND channel_id = ?", g2.ID, ch.ID).First(&conv2)
	if conv1.UnreadCount != 1 || conv2.UnreadCount != 1 {
		t.Fatalf("expected unread=1 for both G1 and G2, got c1=%d c2=%d", conv1.UnreadCount, conv2.UnreadCount)
	}

	// 2. Two outbound (mobile_app) messages on the SAME channel in G1 and G2 with the SAME non-empty WAMsgID
	mgr.handleEvent(inst, &events.Message{
		Info: types.MessageInfo{
			MessageSource: types.MessageSource{Chat: g1JID, Sender: selfSender, IsGroup: true, IsFromMe: true},
			ID:            "SHARED-OUT-WA-02",
			Timestamp:     base.Add(2 * time.Second),
		},
		Message: &waE2E.Message{Conversation: proto.String("G1 outbound")},
	})
	mgr.handleEvent(inst, &events.Message{
		Info: types.MessageInfo{
			MessageSource: types.MessageSource{Chat: g2JID, Sender: selfSender, IsGroup: true, IsFromMe: true},
			ID:            "SHARED-OUT-WA-02",
			Timestamp:     base.Add(3 * time.Second),
		},
		Message: &waE2E.Message{Conversation: proto.String("G2 outbound")},
	})

	var out1, out2 model.Message
	if err := db.Where("contact_id = ? AND wa_msg_id = ?", g1.ID, "SHARED-OUT-WA-02").First(&out1).Error; err != nil {
		t.Fatalf("expected outbound message for G1: %v", err)
	}
	if err := db.Where("contact_id = ? AND wa_msg_id = ?", g2.ID, "SHARED-OUT-WA-02").First(&out2).Error; err != nil {
		t.Fatalf("expected outbound message for G2: %v", err)
	}
	if out1.ID == out2.ID {
		t.Fatalf("expected distinct outbound IDs for G1 and G2")
	}

	_ = rec.drainByType("message.ack")

	// 3. Read receipt strictly for G1 must ONLY mark G1's message read, leaving G2's message 'sent'
	mgr.handleEvent(inst, &events.Receipt{
		MessageSource: types.MessageSource{Chat: g1JID, Sender: sender1, IsGroup: true},
		MessageIDs:    []types.MessageID{"SHARED-OUT-WA-02"},
		Timestamp:     base.Add(4 * time.Second),
		Type:          types.ReceiptTypeRead,
	})

	db.First(&out1, out1.ID)
	db.First(&out2, out2.ID)
	if out1.AckStatus != "read" {
		t.Fatalf("expected G1 outbound ack_status='read', got %q", out1.AckStatus)
	}
	if out2.AckStatus != "sent" {
		t.Fatalf("expected G2 outbound ack_status untouched ('sent'), got %q", out2.AckStatus)
	}

	acks := rec.drainByType("message.ack")
	if len(acks) != 1 {
		t.Fatalf("expected 1 message.ack event, got %d", len(acks))
	}
	rawAck, _ := json.Marshal(acks[0].Payload)
	var ackPayload struct {
		MessageIDs []uint `json:"message_ids"`
		ContactIDs []uint `json:"contact_ids"`
	}
	_ = json.Unmarshal(rawAck, &ackPayload)
	if len(ackPayload.MessageIDs) != 1 || ackPayload.MessageIDs[0] != out1.ID ||
		len(ackPayload.ContactIDs) != 1 || ackPayload.ContactIDs[0] != g1.ID {
		t.Fatalf("expected message.ack scoped to msg=%d contact=%d, got %+v", out1.ID, g1.ID, ackPayload)
	}

	// 4. Revoke strictly for G1 must ONLY revoke G1's message, leaving G2's message intact
	mgr.handleEvent(inst, &events.Message{
		Info: types.MessageInfo{
			MessageSource: types.MessageSource{Chat: g1JID, Sender: selfSender, IsGroup: true, IsFromMe: true},
			ID:            "REVOKE-EVT-01",
			Timestamp:     base.Add(5 * time.Second),
		},
		Message: &waE2E.Message{
			ProtocolMessage: &waE2E.ProtocolMessage{
				Type: waE2E.ProtocolMessage_REVOKE.Enum(),
				Key: &waCommon.MessageKey{
					RemoteJID: proto.String(g1JID.String()),
					FromMe:    proto.Bool(true),
					ID:        proto.String("SHARED-OUT-WA-02"),
				},
			},
		},
	})

	db.First(&out1, out1.ID)
	db.First(&out2, out2.ID)
	if !out1.IsRevoked {
		t.Fatalf("expected G1 message to be revoked")
	}
	if out2.IsRevoked {
		t.Fatalf("expected G2 message NOT to be revoked when G1 revoked")
	}

	// 5. Reaction strictly for G1 must ONLY update G1's inbound message, leaving G2's untouched
	mgr.handleEvent(inst, &events.Message{
		Info: types.MessageInfo{
			MessageSource: types.MessageSource{Chat: g1JID, Sender: sender1, IsGroup: true},
			ID:            "REACT-EVT-01",
			PushName:      "BuyerOne",
			Timestamp:     base.Add(6 * time.Second),
		},
		Message: &waE2E.Message{
			ReactionMessage: &waE2E.ReactionMessage{
				Key: &waCommon.MessageKey{
					RemoteJID: proto.String(g1JID.String()),
					FromMe:    proto.Bool(false),
					ID:        proto.String("SHARED-IN-WA-01"),
				},
				Text:              proto.String("👍"),
				SenderTimestampMS: proto.Int64(base.Add(6 * time.Second).UnixMilli()),
			},
		},
	})

	db.First(&in1, in1.ID)
	db.First(&in2, in2.ID)
	if len(in1.Reactions) != 1 || in1.Reactions[0].Emoji != "👍" {
		t.Fatalf("expected G1 message reaction '👍', got %+v", in1.Reactions)
	}
	if len(in2.Reactions) != 0 {
		t.Fatalf("expected G2 message reactions untouched, got %+v", in2.Reactions)
	}
}
