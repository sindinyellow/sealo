package wa

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sindinyellow/sealo/internal/model"
)

func TestComputeHumanTypingDelay_Bounds(t *testing.T) {
	texts := []string{
		"",
		"hi",
		"Hello! How can I help you today?",
		strings.Repeat("Please check our latest quotation PDF attached. ", 10),
	}
	mediaTypes := []string{"", "image", "document"}

	for _, media := range mediaTypes {
		for _, text := range texts {
			for i := 0; i < 20; i++ {
				warm := computeHumanTypingDelay(text, media, true)
				if warm < 800*time.Millisecond || warm > 1800*time.Millisecond {
					t.Fatalf("warm delay out of [800ms, 1800ms]: got %v (media=%q, len=%d)", warm, media, len(text))
				}

				cold := computeHumanTypingDelay(text, media, false)
				if cold < 2000*time.Millisecond || cold > 4000*time.Millisecond {
					t.Fatalf("cold delay out of [2000ms, 4000ms]: got %v (media=%q, len=%d)", cold, media, len(text))
				}
			}
		}
	}
}

func TestHasChannelHistoryWithJID_IsolatedPerChannel(t *testing.T) {
	tmpDir := t.TempDir()
	db, err := model.OpenDB("sqlite", filepath.Join(tmpDir, "sealo.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = model.CloseDB(db) })

	mgr, err := NewManager(db, filepath.Join(tmpDir, "wa_store.db"), nil, nil)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	t.Cleanup(func() { _ = mgr.Close() })

	ch1 := model.WAChannel{Name: "主号", ChannelType: model.ChannelTypePersonalQR, ShareMode: model.ShareModeMain, Status: model.ChannelStatusOnline}
	ch3 := model.WAChannel{Name: "美号", ChannelType: model.ChannelTypePersonalQR, ShareMode: model.ShareModePrivate, Status: model.ChannelStatusOnline}
	if err := db.Create(&ch1).Error; err != nil {
		t.Fatalf("create ch1: %v", err)
	}
	if err := db.Create(&ch3).Error; err != nil {
		t.Fatalf("create ch3: %v", err)
	}

	ct := model.Contact{DisplayName: "Alice", PrimaryPhone: "+8613800002002"}
	if err := db.Create(&ct).Error; err != nil {
		t.Fatalf("create contact: %v", err)
	}
	_ = db.Create(&model.ContactIdentity{ContactID: ct.ID, IDType: "pn_jid", IDValue: "8613800002002@s.whatsapp.net", RawPhone: "+8613800002002"}).Error
	_ = db.Create(&model.ContactIdentity{ContactID: ct.ID, IDType: "lid_jid", IDValue: "47705040646374@lid"}).Error

	conv1 := model.Conversation{ContactID: ct.ID, ChannelID: ch1.ID, Status: "open"}
	conv3 := model.Conversation{ContactID: ct.ID, ChannelID: ch3.ID, Status: "open"}
	_ = db.Create(&conv1).Error
	_ = db.Create(&conv3).Error

	// Channel 1 has real message history
	_ = db.Create(&model.Message{
		ConversationID: conv1.ID,
		ContactID:      ct.ID,
		ChannelID:      ch1.ID,
		Direction:      "in",
		Source:         "customer",
		Content:        "hello",
		AckStatus:      "read",
		SentAt:         time.Now(),
	}).Error

	// Channel 3 only has a shield-blocked message (never left Sealo) -> must still be treated as cold!
	_ = db.Create(&model.Message{
		ConversationID: conv3.ID,
		ContactID:      ct.ID,
		ChannelID:      ch3.ID,
		Direction:      "out",
		Source:         "workbench",
		Content:        "blocked test",
		AckStatus:      "blocked",
		SentAt:         time.Now(),
	}).Error

	if !mgr.hasChannelHistoryWithJID(ch1.ID, "8613800002002@s.whatsapp.net") {
		t.Fatal("expected channel 1 PN JID to be warm")
	}
	if !mgr.hasChannelHistoryWithJID(ch1.ID, "47705040646374@lid") {
		t.Fatal("expected channel 1 LID JID to be warm")
	}
	if mgr.hasChannelHistoryWithJID(ch3.ID, "8613800002002@s.whatsapp.net") {
		t.Fatal("expected channel 3 to be cold despite channel 1 history and blocked message")
	}
	if mgr.hasChannelHistoryWithJID(ch3.ID, "14155550199@s.whatsapp.net") {
		t.Fatal("expected unknown contact JID to be cold")
	}

	// Phone-only fallback test when ContactIdentity row is absent
	ctPhoneOnly := model.Contact{DisplayName: "US Lead", PrimaryPhone: "+14155551234"}
	_ = db.Create(&ctPhoneOnly).Error
	convPhoneOnly := model.Conversation{ContactID: ctPhoneOnly.ID, ChannelID: ch3.ID, Status: "open"}
	_ = db.Create(&convPhoneOnly).Error
	_ = db.Create(&model.Message{
		ConversationID: convPhoneOnly.ID,
		ContactID:      ctPhoneOnly.ID,
		ChannelID:      ch3.ID,
		Direction:      "out",
		Source:         "workbench",
		Content:        "hi",
		AckStatus:      "sent",
		SentAt:         time.Now(),
	}).Error

	if !mgr.hasChannelHistoryWithJID(ch3.ID, "14155551234@s.whatsapp.net") {
		t.Fatal("expected primary_phone fallback to detect warm channel history")
	}
}
