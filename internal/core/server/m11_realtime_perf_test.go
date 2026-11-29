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

	"github.com/gorilla/websocket"

	"github.com/sindinyellow/sealo/internal/config"
	"github.com/sindinyellow/sealo/internal/core/inbox"
	"github.com/sindinyellow/sealo/internal/core/masker"
	"github.com/sindinyellow/sealo/internal/core/server"
	"github.com/sindinyellow/sealo/internal/core/ws"
	"github.com/sindinyellow/sealo/internal/model"
)

type wsTestFrame struct {
	Type      string         `json:"type"`
	Timestamp int64          `json:"timestamp"`
	Payload   map[string]any `json:"payload"`
}

func dialTestWS(t *testing.T, tsURL string, token string) (*websocket.Conn, <-chan wsTestFrame) {
	t.Helper()
	wsURL := "ws" + strings.TrimPrefix(tsURL, "http") + "/api/v1/ws?token=" + token
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial ws failed: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	ch := make(chan wsTestFrame, 32)
	go func() {
		defer close(ch)
		for {
			_, raw, readErr := conn.ReadMessage()
			if readErr != nil {
				return
			}
			var f wsTestFrame
			if json.Unmarshal(raw, &f) == nil {
				ch <- f
			}
		}
	}()
	return conn, ch
}

func waitForWSFrame(t *testing.T, ch <-chan wsTestFrame, timeout time.Duration, pred func(wsTestFrame) bool) (wsTestFrame, bool) {
	t.Helper()
	deadline := time.After(timeout)
	for {
		select {
		case f, ok := <-ch:
			if !ok {
				return wsTestFrame{}, false
			}
			if pred(f) {
				return f, true
			}
		case <-deadline:
			return wsTestFrame{}, false
		}
	}
}

func TestM11RoleAwareWSMaskingReceiptsReadAndBatchedContacts(t *testing.T) {
	tmpDir := t.TempDir()
	cfg := &config.Config{
		HTTPAddr:   ":0",
		DataDir:    tmpDir,
		DBDriver:   "sqlite",
		DBDSN:      filepath.Join(tmpDir, "m11_sealo.db"),
		WAStoreDSN: filepath.Join(tmpDir, "m11_wa.db"),
		JWTSecret:  "m11-realtime-secret-key-at-least-32b",
	}

	db, err := model.OpenDB(cfg.DBDriver, cfg.DBDSN)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = model.CloseDB(db) })

	srv := server.New(cfg, db)
	t.Cleanup(func() { _ = srv.Close() })
	ts := httptest.NewServer(srv.Router())
	t.Cleanup(ts.Close)

	doJSON := func(method, path, auth string, body any) (int, []byte) {
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		req, _ := http.NewRequest(method, ts.URL+path, &buf)
		req.Header.Set("Content-Type", "application/json")
		if auth != "" {
			req.Header.Set("Authorization", "Bearer "+auth)
		}
		resp, reqErr := ts.Client().Do(req)
		if reqErr != nil {
			t.Fatalf("%s %s failed: %v", method, path, reqErr)
		}
		defer resp.Body.Close()
		var out bytes.Buffer
		_, _ = out.ReadFrom(resp.Body)
		return resp.StatusCode, out.Bytes()
	}

	// 1. Bootstrap Admin & create 2 Agent seats
	code, raw := doJSON(http.MethodPost, "/api/v1/bootstrap/init", "", map[string]string{
		"company_name": "极速实时测试公司",
		"username":     "boss",
		"display_name": "Boss Lin",
		"password":     "boss123456",
	})
	if code != http.StatusOK && code != http.StatusCreated {
		t.Fatalf("bootstrap failed: %d %s", code, string(raw))
	}
	var bossInit struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(raw, &bossInit)

	createAndLogin := func(uname, dname string) (uint, string) {
		cStatus, uRaw := doJSON(http.MethodPost, "/api/v1/users", bossInit.Token, map[string]string{
			"username":     uname,
			"display_name": dname,
			"password":     "agent123456",
			"role":         model.RoleAgent,
		})
		if cStatus != http.StatusCreated {
			t.Fatalf("create user %s failed: %d %s", uname, cStatus, string(uRaw))
		}
		var uResp struct {
			User model.User `json:"user"`
		}
		_ = json.Unmarshal(uRaw, &uResp)

		lStatus, lRaw := doJSON(http.MethodPost, "/api/v1/auth/login", "", map[string]string{
			"username": uname,
			"password": "agent123456",
		})
		if lStatus != http.StatusOK {
			t.Fatalf("login %s failed: %d %s", uname, lStatus, string(lRaw))
		}
		var lResp struct {
			Token string `json:"token"`
		}
		_ = json.Unmarshal(lRaw, &lResp)
		return uResp.User.ID, lResp.Token
	}

	agent1ID, agent1Token := createAndLogin("agent1", "坐席一号")
	agent2ID, agent2Token := createAndLogin("agent2", "坐席二号")

	// 2. Connect real WebSocket clients for Boss, Agent 1, and Agent 2
	_, bossCh := dialTestWS(t, ts.URL, bossInit.Token)
	_, agent1Ch := dialTestWS(t, ts.URL, agent1Token)
	_, agent2Ch := dialTestWS(t, ts.URL, agent2Token)

	// 3. Create WABA channel & route strictly to Agent 1 via round-robin rule + SIMULATED main channel
	wabaCh := model.WAChannel{
		Name:              "WABA官方总机",
		ChannelType:       model.ChannelTypeWABAAPI,
		ShareMode:         model.ShareModeMain,
		Status:            model.ChannelStatusOnline,
		CircuitState:      model.CircuitClosed,
		WABAPhoneNumberID: "PN_M11_001",
		WABABusinessID:    "BIZ_M11_001",
	}
	if err := db.Create(&wabaCh).Error; err != nil {
		t.Fatal(err)
	}
	simCh := model.WAChannel{
		Name:         "模拟快发总机",
		ChannelType:  model.ChannelTypePersonalQR,
		ShareMode:    model.ShareModeMain,
		Status:       model.ChannelStatusOnline,
		CircuitState: model.CircuitClosed,
		DeviceNote:   "SIMULATED",
	}
	if err := db.Create(&simCh).Error; err != nil {
		t.Fatal(err)
	}
	db.Create(&model.RoutingRule{
		ChannelID:         wabaCh.ID,
		Enabled:           true,
		MemberUserIDsJSON: fmt.Sprintf("[%d]", agent1ID),
	})

	// 4. Send inbound WABA webhook containing raw phone & email -> triggers Pipeline.IngestMessage on srv's live Hub
	webhookPayload := map[string]any{
		"entry": []map[string]any{
			{
				"id": "BIZ_M11_001",
				"changes": []map[string]any{
					{
						"field": "messages",
						"value": map[string]any{
							"messaging_product": "whatsapp",
							"metadata": map[string]any{
								"phone_number_id": "PN_M11_001",
							},
							"contacts": []map[string]any{
								{
									"wa_id":   "5511987651042",
									"profile": map[string]any{"name": "Marco Silva"},
								},
							},
							"messages": []map[string]any{
								{
									"from":      "5511987651042",
									"id":        "WABA-IN-M11-1",
									"timestamp": fmt.Sprintf("%d", time.Now().Unix()),
									"type":      "text",
									"text":      map[string]any{"body": "Call +55 11 98765-1042 or buyer@import.br"},
								},
							},
						},
					},
				},
			},
		},
	}
	whCode, whRaw := doJSON(http.MethodPost, "/api/v1/webhooks/whatsapp", "", webhookPayload)
	if whCode != http.StatusOK {
		t.Fatalf("webhook failed: %d %s", whCode, string(whRaw))
	}

	bossFrame, ok := waitForWSFrame(t, bossCh, 2*time.Second, func(f wsTestFrame) bool {
		return f.Type == "message.new"
	})
	if !ok {
		t.Fatal("expected Boss WS to receive message.new")
	}
	bossBytes, _ := json.Marshal(bossFrame.Payload)
	if !strings.Contains(string(bossBytes), "buyer@import.br") || !strings.Contains(string(bossBytes), "98765-1042") {
		t.Fatalf("expected Boss WS payload unmasked, got: %s", string(bossBytes))
	}

	agent1Frame, ok := waitForWSFrame(t, agent1Ch, 2*time.Second, func(f wsTestFrame) bool {
		return f.Type == "message.new"
	})
	if !ok {
		t.Fatal("expected Agent 1 WS to receive message.new")
	}
	agent1Bytes, _ := json.Marshal(agent1Frame.Payload)
	agent1Str := string(agent1Bytes)
	if strings.Contains(agent1Str, "buyer@import.br") || strings.Contains(agent1Str, "98765-1042") || strings.Contains(agent1Str, "987651042") {
		t.Fatalf("SECURITY: unmasked contact info leaked into Agent WS frame: %s", agent1Str)
	}
	if !strings.Contains(agent1Str, "bu***@import.br") {
		t.Fatalf("expected masked email in Agent WS frame, got: %s", agent1Str)
	}

	// Agent 2 must NOT receive Agent 1's assigned customer WS frame
	if leakedFrame, leaked := waitForWSFrame(t, agent2Ch, 180*time.Millisecond, func(f wsTestFrame) bool {
		return f.Type == "message.new"
	}); leaked {
		t.Fatalf("RBAC leak: uninvolved Agent 2 received message.new: %+v", leakedFrame)
	}

	// 5. Verify POST /api/v1/contacts/:id/read RBAC & unread clearing + batched GET /api/v1/contacts
	contactIDFloat, _ := bossFrame.Payload["contact_id"].(float64)
	contactID := uint(contactIDFloat)
	if contactID == 0 {
		t.Fatalf("expected positive contact_id in WS payload, got %+v", bossFrame.Payload)
	}

	// Agent 2 tries to mark Agent 1's contact read -> 403 Forbidden
	rCode, _ := doJSON(http.MethodPost, fmt.Sprintf("/api/v1/contacts/%d/read", contactID), agent2Token, nil)
	if rCode != http.StatusForbidden {
		t.Fatalf("expected 403 for Agent 2 mark-read, got %d", rCode)
	}

	// Confirm unread_count == 1 initially via Agent 1 GET /contacts
	listCode, listRaw := doJSON(http.MethodGet, "/api/v1/contacts", agent1Token, nil)
	if listCode != http.StatusOK {
		t.Fatalf("list contacts failed: %d %s", listCode, string(listRaw))
	}
	var listResp struct {
		Contacts []struct {
			ID               uint   `json:"id"`
			UnreadCount      int64  `json:"unread_count"`
			LastMsgDirection string `json:"last_msg_direction"`
			LastChannelMode  string `json:"last_channel_mode"`
			LastChannelType  string `json:"last_channel_type"`
			OwnerName        string `json:"owner_name"`
			PrimaryPhone     string `json:"primary_phone"`
		} `json:"contacts"`
	}
	_ = json.Unmarshal(listRaw, &listResp)
	if len(listResp.Contacts) != 1 || listResp.Contacts[0].UnreadCount != 1 || listResp.Contacts[0].LastMsgDirection != "in" {
		t.Fatalf("unexpected initial batched contact summary: %+v", listResp.Contacts)
	}
	if listResp.Contacts[0].LastChannelType != model.ChannelTypeWABAAPI || listResp.Contacts[0].OwnerName != "坐席一号" {
		t.Fatalf("expected waba_api + 坐席一号 metadata, got %+v", listResp.Contacts[0])
	}

	// Agent 1 marks contact read -> unread_count clears to 0 and contact.read WS frame is pushed to Agent 1 & Boss
	rCode, _ = doJSON(http.MethodPost, fmt.Sprintf("/api/v1/contacts/%d/read", contactID), agent1Token, nil)
	if rCode != http.StatusOK {
		t.Fatalf("expected 200 for Agent 1 mark-read, got %d", rCode)
	}
	_, listRaw2 := doJSON(http.MethodGet, "/api/v1/contacts", agent1Token, nil)
	_ = json.Unmarshal(listRaw2, &listResp)
	if listResp.Contacts[0].UnreadCount != 0 {
		t.Fatalf("expected unread_count=0 after POST /read, got %d", listResp.Contacts[0].UnreadCount)
	}
	if _, okAgent1Read := waitForWSFrame(t, agent1Ch, 2*time.Second, func(f wsTestFrame) bool {
		cid, _ := f.Payload["contact_id"].(float64)
		return f.Type == "contact.read" && uint(cid) == contactID
	}); !okAgent1Read {
		t.Fatal("expected Agent 1 WS to receive contact.read after POST /read")
	}
	if _, okBossContactRead := waitForWSFrame(t, bossCh, 2*time.Second, func(f wsTestFrame) bool {
		cid, _ := f.Payload["contact_id"].(float64)
		return f.Type == "contact.read" && uint(cid) == contactID
	}); !okBossContactRead {
		t.Fatal("expected Boss WS to receive contact.read after POST /read")
	}
	if leakedRead, leaked := waitForWSFrame(t, agent2Ch, 150*time.Millisecond, func(f wsTestFrame) bool {
		cid, _ := f.Payload["contact_id"].(float64)
		return f.Type == "contact.read" && uint(cid) == contactID
	}); leaked {
		t.Fatalf("RBAC leak: uninvolved Agent 2 received contact.read: %+v", leakedRead)
	}

	// 6. Agent 1 replies on SIMULATED channel -> verify message.new + message.ack delivered/read reach BOTH Boss & Agent 1!
	sendCode, sendRaw := doJSON(http.MethodPost, fmt.Sprintf("/api/v1/contacts/%d/messages", contactID), agent1Token, map[string]any{
		"channel_id":  simCh.ID,
		"content":     "Hello Marco, quote attached.",
		"target_lang": "原文发送",
	})
	if sendCode != http.StatusCreated {
		t.Fatalf("send outbound failed: %d %s", sendCode, string(sendRaw))
	}
	var sendResp struct {
		Message model.Message `json:"message"`
	}
	_ = json.Unmarshal(sendRaw, &sendResp)

	// Confirm Agent 1 receives message.new and both delivered + read ack frames
	outFrame, ok := waitForWSFrame(t, agent1Ch, 2*time.Second, func(f wsTestFrame) bool {
		if f.Type != "message.new" {
			return false
		}
		mid, _ := f.Payload["message_id"].(float64)
		return uint(mid) == sendResp.Message.ID
	})
	if !ok {
		t.Fatalf("expected Agent 1 WS to receive outbound message.new for id=%d", sendResp.Message.ID)
	}
	if outFrame.Payload["sender_name"] != "坐席一号" || outFrame.Payload["channel_name"] != "模拟快发总机" {
		t.Fatalf("expected enriched sender_name & channel_name on WS payload, got: %+v", outFrame.Payload)
	}

	_, okRead := waitForWSFrame(t, agent1Ch, 4*time.Second, func(f wsTestFrame) bool {
		return f.Type == "message.ack" && f.Payload["ack_status"] == "read"
	})
	if !okRead {
		t.Fatal("expected Agent 1 WS to receive message.ack read status (was previously Admins-only!)")
	}
	_, okBossRead := waitForWSFrame(t, bossCh, 4*time.Second, func(f wsTestFrame) bool {
		return f.Type == "message.ack" && f.Payload["ack_status"] == "read"
	})
	if !okBossRead {
		t.Fatal("expected Boss WS to receive message.ack read status")
	}

	// 7. Insert a newer blocked outbound message in DB and confirm batched GET /contacts ignores blocked messages in LastMsgDirection
	db.Create(&model.Message{
		ConversationID: sendResp.Message.ConversationID,
		ContactID:      contactID,
		ChannelID:      wabaCh.ID,
		Direction:      "out",
		Source:         "workbench",
		SenderUserID:   &agent1ID,
		MsgType:        "text",
		Content:        "rogue@gmail.com",
		AckStatus:      "blocked",
		SentAt:         time.Now().Add(5 * time.Second),
	})
	_, listRaw3 := doJSON(http.MethodGet, "/api/v1/contacts", bossInit.Token, nil)
	_ = json.Unmarshal(listRaw3, &listResp)
	// Latest non-blocked message was outbound on simCh (personal_qr), NOT the newer blocked message on wabaCh!
	if listResp.Contacts[0].LastChannelType != model.ChannelTypePersonalQR {
		t.Fatalf("expected blocked message to be ignored in latest non-blocked summary, got channel_type=%q", listResp.Contacts[0].LastChannelType)
	}

	// 8. Private-channel contact transferred from Agent 1 to Agent 2 -> Agent 2 opening timeline clears historical unread_count
	privCh := model.WAChannel{
		Name:         "坐席一号私号",
		ChannelType:  model.ChannelTypePersonalQR,
		ShareMode:    model.ShareModePrivate,
		OwnerUserID:  &agent1ID,
		Status:       model.ChannelStatusOnline,
		CircuitState: model.CircuitClosed,
	}
	if err := db.Create(&privCh).Error; err != nil {
		t.Fatal(err)
	}
	privContact := model.Contact{
		DisplayName:          "Transferred Lead",
		PrimaryPhone:         "+5511999990001",
		OwnerUserID:          &agent1ID,
		FirstSourceChannelID: &privCh.ID,
		Stage:                "following",
		QualStatus:           model.QualUnprocessed,
	}
	if err := db.Create(&privContact).Error; err != nil {
		t.Fatal(err)
	}
	privConv := model.Conversation{
		ContactID:      privContact.ID,
		ChannelID:      privCh.ID,
		AssignedUserID: &agent1ID,
		UnreadCount:    2,
		LastMsgPreview: "Need quotation",
		Status:         "open",
	}
	if err := db.Create(&privConv).Error; err != nil {
		t.Fatal(err)
	}
	db.Create(&model.Message{
		ConversationID: privConv.ID,
		ContactID:      privContact.ID,
		ChannelID:      privCh.ID,
		Direction:      "in",
		Source:         "customer",
		MsgType:        "text",
		Content:        "Need quotation",
		AckStatus:      "delivered",
		SentAt:         time.Now(),
	})

	trCode, trRaw := doJSON(http.MethodPost, fmt.Sprintf("/api/v1/contacts/%d/transfer", privContact.ID), bossInit.Token, map[string]any{
		"target_user_id": agent2ID,
	})
	if trCode != http.StatusOK {
		t.Fatalf("transfer contact failed: %d %s", trCode, string(trRaw))
	}

	tlCode, tlRaw := doJSON(http.MethodGet, fmt.Sprintf("/api/v1/contacts/%d/timeline", privContact.ID), agent2Token, nil)
	if tlCode != http.StatusOK {
		t.Fatalf("agent2 timeline failed: %d %s", tlCode, string(tlRaw))
	}

	var reloadedPrivConv model.Conversation
	if err := db.First(&reloadedPrivConv, privConv.ID).Error; err != nil {
		t.Fatal(err)
	}
	if reloadedPrivConv.UnreadCount != 0 {
		t.Fatalf("expected transferred private conversation unread_count=0 after Agent 2 timeline view, got %d", reloadedPrivConv.UnreadCount)
	}
	_, a2ListRaw := doJSON(http.MethodGet, "/api/v1/contacts", agent2Token, nil)
	_ = json.Unmarshal(a2ListRaw, &listResp)
	foundTransferred := false
	for _, ct := range listResp.Contacts {
		if ct.ID == privContact.ID {
			foundTransferred = true
			if ct.UnreadCount != 0 {
				t.Fatalf("expected transferred contact unread_count=0 in Agent 2 list, got %d", ct.UnreadCount)
			}
		}
	}
	if !foundTransferred {
		t.Fatalf("expected transferred contact %d in Agent 2 GET /contacts", privContact.ID)
	}
}

func TestM11PipelineReceiptNonRegressionMediaAttachAndMaskerWithEnabled(t *testing.T) {
	tmpDir := t.TempDir()
	db, err := model.OpenDB("sqlite", filepath.Join(tmpDir, "m11_unit.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = model.CloseDB(db) })

	// Verify masker WithEnabled parity
	if got := masker.MaskTextWithEnabled(true, "Email john@acme.com phone +55 11 98765-1042"); strings.Contains(got, "john@acme.com") || strings.Contains(got, "98765") {
		t.Fatalf("expected MaskTextWithEnabled(true) to mask PII, got %q", got)
	}
	if got := masker.MaskTextWithEnabled(false, "john@acme.com"); got != "john@acme.com" {
		t.Fatalf("expected MaskTextWithEnabled(false) to return raw, got %q", got)
	}

	hub := ws.NewHub()
	pipe := inbox.NewPipeline(db, hub)

	agent := model.User{Username: "u_ag", DisplayName: "AG", PasswordHash: "x", Role: model.RoleAgent, IsActive: true}
	db.Create(&agent)
	ch := model.WAChannel{Name: "Main", ChannelType: model.ChannelTypePersonalQR, ShareMode: model.ShareModeMain, Status: model.ChannelStatusOnline}
	db.Create(&ch)

	inMsg, contact, err := pipe.IngestMessage(inbox.IngestMsgInput{
		ChannelID: ch.ID,
		WAMsgID:   "WA-IMG-1",
		PNJID:     "14155551234@s.whatsapp.net",
		PushName:  "Alice",
		Direction: "in",
		Source:    "customer",
		MsgType:   "image",
		Content:   "[图片消息]",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Attach asynchronous inbound media URL
	pipe.AttachInboundMedia(inMsg.ID, "/api/v1/media/wa_async_test.jpg")
	var reloadedIn model.Message
	db.First(&reloadedIn, inMsg.ID)
	if reloadedIn.MediaURL != "/api/v1/media/wa_async_test.jpg" {
		t.Fatalf("expected async media_url attached, got %q", reloadedIn.MediaURL)
	}

	// Outbound ack progression + non-regression (read must NOT regress back to delivered)
	outMsg := model.Message{
		ConversationID: inMsg.ConversationID,
		ContactID:      contact.ID,
		ChannelID:      ch.ID,
		WAMsgID:        "WA-OUT-ACK-1",
		Direction:      "out",
		Source:         "workbench",
		SenderUserID:   &agent.ID,
		MsgType:        "text",
		Content:        "hi",
		AckStatus:      "sent",
		SentAt:         time.Now(),
	}
	db.Create(&outMsg)

	pipe.HandleReceipt(ch.ID, []string{"WA-OUT-ACK-1"}, "read")
	pipe.HandleReceipt(ch.ID, []string{"WA-OUT-ACK-1"}, "delivered")

	var reloadedOut model.Message
	db.First(&reloadedOut, outMsg.ID)
	if reloadedOut.AckStatus != "read" {
		t.Fatalf("expected ack_status to stay 'read' and not regress to 'delivered', got %q", reloadedOut.AckStatus)
	}
}
