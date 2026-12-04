package identity

import (
	"path/filepath"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/sindinyellow/sealo/internal/model"
)

func openIdentityTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := model.OpenDB("sqlite", filepath.Join(t.TempDir(), "identity_test.db"))
	if err != nil {
		t.Fatalf("open test db failed: %v", err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil && sqlDB != nil {
			_ = sqlDB.Close()
		}
	})
	return db
}

func TestResolveOrMergeWhatsAppPNAndLID(t *testing.T) {
	db := openIdentityTestDB(t)

	// 1. WhatsApp contact created via LID first
	lidContact, err := ResolveOrMerge(db, ResolveInput{
		LIDJID:    "9918273645512@lid",
		ChannelID: 1,
	})
	if err != nil {
		t.Fatalf("resolve lid failed: %v", err)
	}
	if lidContact.DisplayName != "WA-9918273645512" {
		t.Fatalf("unexpected fallback display name: %q", lidContact.DisplayName)
	}

	// 2. WhatsApp contact created separately via PN JID
	pnContact, err := ResolveOrMerge(db, ResolveInput{
		PNJID:     "5511987651042@s.whatsapp.net",
		PushName:  "Carlos Brazil",
		ChannelID: 2,
	})
	if err != nil {
		t.Fatalf("resolve pn failed: %v", err)
	}
	if pnContact.PrimaryPhone != "+5511987651042" || pnContact.CountryCode != "BR" {
		t.Fatalf("unexpected pn contact enrichment: %+v", pnContact)
	}

	// 3. Cross-channel event linking same PN and LID automatically merges records into the canonical contact
	merged, err := ResolveOrMerge(db, ResolveInput{
		PNJID:     "5511987651042@s.whatsapp.net",
		LIDJID:    "9918273645512@lid",
		PushName:  "Carlos Brazil",
		ChannelID: 2,
	})
	if err != nil {
		t.Fatalf("resolve merge failed: %v", err)
	}
	if merged.ID != lidContact.ID {
		t.Fatalf("expected merge into earliest contact %d, got %d", lidContact.ID, merged.ID)
	}
	if merged.PrimaryPhone != "+5511987651042" || merged.DisplayName != "Carlos Brazil" {
		t.Fatalf("unexpected merged fields: %+v", merged)
	}

	var remaining int64
	db.Model(&model.Contact{}).Where("id IN ?", []uint{lidContact.ID, pnContact.ID}).Count(&remaining)
	if remaining != 1 {
		t.Fatalf("expected 1 contact after merge, got %d", remaining)
	}
	var idCount int64
	db.Model(&model.ContactIdentity{}).Where("contact_id = ?", merged.ID).Count(&idCount)
	if idCount != 2 {
		t.Fatalf("expected 2 identities (pn_jid + lid_jid) on merged contact, got %d", idCount)
	}
}

func TestResolveGroupContactIsolationAndReuse(t *testing.T) {
	db := openIdentityTestDB(t)

	// 1. Existing 1-on-1 contact with phone +5511987651042
	directContact, err := ResolveOrMerge(db, ResolveInput{
		PNJID:     "5511987651042@s.whatsapp.net",
		PushName:  "Carlos Brazil",
		ChannelID: 1,
	})
	if err != nil {
		t.Fatalf("resolve direct contact failed: %v", err)
	}

	// 2. Group chat where same phone member speaks (or legacy group JID containing creator phone) MUST NOT merge with 1-on-1 contact
	groupJID := "5511987651042-1612345678@g.us"
	grp1, err := ResolveOrMerge(db, ResolveInput{
		GroupJID:    groupJID,
		PNJID:       "5511987651042@s.whatsapp.net",
		RawPhone:    "+5511987651042",
		GroupName:   "",
		MemberCount: 5,
		ChannelID:   1,
	})
	if err != nil {
		t.Fatalf("resolve group contact failed: %v", err)
	}
	if grp1.ID == directContact.ID {
		t.Fatalf("group contact must stay isolated from 1-on-1 contact")
	}
	if !grp1.IsGroup || grp1.GroupJID != groupJID {
		t.Fatalf("unexpected group fields: is_group=%v group_jid=%q", grp1.IsGroup, grp1.GroupJID)
	}
	if grp1.DisplayName == "" || grp1.DisplayName == "Carlos Brazil" {
		t.Fatalf("expected fallback group display name, got %q", grp1.DisplayName)
	}

	// 3. Subsequent message in same group with real group name & topic enriches existing group contact idempotently
	grp2, err := ResolveOrMerge(db, ResolveInput{
		GroupJID:    groupJID,
		GroupName:   "Brazil Procurement Group",
		GroupTopic:  "2026 Q4 RFQ & Logistics",
		MemberCount: 8,
		ChannelID:   2,
	})
	if err != nil {
		t.Fatalf("resolve second group message failed: %v", err)
	}
	if grp2.ID != grp1.ID {
		t.Fatalf("expected same group contact %d, got %d", grp1.ID, grp2.ID)
	}
	if grp2.DisplayName != "Brazil Procurement Group" || grp2.GroupTopic != "2026 Q4 RFQ & Logistics" || grp2.MemberCount != 8 {
		t.Fatalf("unexpected enriched group metadata: %+v", grp2)
	}

	// Ensure 1-on-1 contact remained untouched
	var checkDirect model.Contact
	if err := db.First(&checkDirect, directContact.ID).Error; err != nil {
		t.Fatalf("load direct contact failed: %v", err)
	}
	if checkDirect.IsGroup {
		t.Fatalf("direct contact should remain non-group")
	}
}

func TestMergeContactsPreservesUnreadLatestPreviewAIRefsAndRollsBackOnError(t *testing.T) {
	// Subcase 1: drop conversation has newer LastMsgAt & unread counts on both sides + AI refs
	t.Run("drop_newer_and_ai_migration", func(t *testing.T) {
		db := openIdentityTestDB(t)

		tKeep := time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC)
		tDrop := time.Date(2026, 5, 1, 12, 30, 0, 0, time.UTC)
		assignee := uint(7)

		keepCt := model.Contact{DisplayName: "Alice Canonical", PrimaryPhone: "+14155550101", Stage: "following"}
		dropCt := model.Contact{DisplayName: "WA-888111", Stage: "following"}
		if err := db.Create(&keepCt).Error; err != nil {
			t.Fatalf("create keepCt: %v", err)
		}
		if err := db.Create(&dropCt).Error; err != nil {
			t.Fatalf("create dropCt: %v", err)
		}
		db.Create(&model.ContactIdentity{ContactID: keepCt.ID, IDType: TypePNJID, IDValue: "14155550101@s.whatsapp.net", RawPhone: "+14155550101"})
		db.Create(&model.ContactIdentity{ContactID: dropCt.ID, IDType: TypeLIDJID, IDValue: "888111@lid"})

		keepConv := model.Conversation{
			ContactID:      keepCt.ID,
			ChannelID:      1,
			UnreadCount:    3,
			LastMsgPreview: "keep older preview",
			LastMsgAt:      &tKeep,
			Status:         "open",
		}
		dropConv := model.Conversation{
			ContactID:      dropCt.ID,
			ChannelID:      1,
			AssignedUserID: &assignee,
			UnreadCount:    4,
			LastMsgPreview: "drop newer preview",
			LastMsgAt:      &tDrop,
			Status:         "open",
		}
		db.Create(&keepConv)
		db.Create(&dropConv)

		db.Create(&model.Message{ConversationID: keepConv.ID, ContactID: keepCt.ID, ChannelID: 1, WAMsgID: "M-KEEP", Direction: "in", Source: "customer", Content: "keep older preview", SentAt: tKeep})
		db.Create(&model.Message{ConversationID: dropConv.ID, ContactID: dropCt.ID, ChannelID: 1, WAMsgID: "M-DROP", Direction: "in", Source: "customer", Content: "drop newer preview", SentAt: tDrop})

		draft := model.AIPendingDraft{
			SessionKey:   "copilot:web:7",
			UserID:       7,
			ContactID:    dropCt.ID,
			ContactName:  dropCt.DisplayName,
			ChannelID:    1,
			ChannelName:  "Main",
			TargetLang:   "English",
			ChineseDraft: "报价单请查收",
			FinalText:    "Please find attached the quotation.",
			Status:       model.DraftStatusPending,
			ExpiresAt:    time.Now().Add(30 * time.Minute),
		}
		db.Create(&draft)
		runLog := model.AIRunLog{
			SessionKey:    "autoreply:contact:drop",
			Profile:       model.AIProfileCustomerAutoReply,
			EntryChannel:  model.AIEntryWhatsApp,
			ContactID:     &dropCt.ID,
			ModelName:     "deepseek-chat",
			InputSummary:  "hello",
			OutputSummary: "hi",
			Status:        "ok",
		}
		db.Create(&runLog)

		merged, err := ResolveOrMerge(db, ResolveInput{
			PNJID:     "14155550101@s.whatsapp.net",
			LIDJID:    "888111@lid",
			ChannelID: 1,
		})
		if err != nil {
			t.Fatalf("ResolveOrMerge failed: %v", err)
		}
		if merged.ID != keepCt.ID {
			t.Fatalf("expected canonical keepID=%d, got %d", keepCt.ID, merged.ID)
		}

		// Drop contact should be deleted
		var dropCnt int64
		db.Model(&model.Contact{}).Where("id = ?", dropCt.ID).Count(&dropCnt)
		if dropCnt != 0 {
			t.Fatalf("expected drop contact deleted, got count=%d", dropCnt)
		}

		// Conversation merged cleanly on channel 1
		var convs []model.Conversation
		db.Where("channel_id = ?", 1).Find(&convs)
		if len(convs) != 1 || convs[0].ID != keepConv.ID {
			t.Fatalf("expected single kept conversation %d, got %+v", keepConv.ID, convs)
		}
		if convs[0].UnreadCount != 7 {
			t.Fatalf("expected merged unread_count=7 (3+4), got %d", convs[0].UnreadCount)
		}
		if convs[0].LastMsgPreview != "drop newer preview" {
			t.Fatalf("expected newer preview 'drop newer preview', got %q", convs[0].LastMsgPreview)
		}
		if convs[0].LastMsgAt == nil || !convs[0].LastMsgAt.Equal(tDrop) {
			t.Fatalf("expected newer last_msg_at=%v, got %v", tDrop, convs[0].LastMsgAt)
		}
		if convs[0].AssignedUserID == nil || *convs[0].AssignedUserID != assignee {
			t.Fatalf("expected inherited assigned_user_id=%d, got %v", assignee, convs[0].AssignedUserID)
		}

		// Messages reassigned to keepConv & keepCt
		var msgCnt int64
		db.Model(&model.Message{}).Where("contact_id = ? AND conversation_id = ?", keepCt.ID, keepConv.ID).Count(&msgCnt)
		if msgCnt != 2 {
			t.Fatalf("expected 2 messages on keep conversation, got %d", msgCnt)
		}

		// AIPendingDraft & AIRunLog migrated to keepCt
		var freshDraft model.AIPendingDraft
		db.First(&freshDraft, draft.ID)
		if freshDraft.ContactID != keepCt.ID || freshDraft.ContactName != "Alice Canonical" {
			t.Fatalf("expected migrated AIPendingDraft contact_id=%d name=%q, got id=%d name=%q", keepCt.ID, "Alice Canonical", freshDraft.ContactID, freshDraft.ContactName)
		}
		var freshRun model.AIRunLog
		db.First(&freshRun, runLog.ID)
		if freshRun.ContactID == nil || *freshRun.ContactID != keepCt.ID {
			t.Fatalf("expected migrated AIRunLog contact_id=%d, got %v", keepCt.ID, freshRun.ContactID)
		}
	})

	// Subcase 2: keep conversation has newer LastMsgAt than drop (keep stays latest, unread sums) + nil timestamp tie
	t.Run("keep_newer_and_nil_last_msg_at", func(t *testing.T) {
		db := openIdentityTestDB(t)

		tOlder := time.Date(2026, 5, 1, 9, 0, 0, 0, time.UTC)
		tNewer := time.Date(2026, 5, 1, 15, 0, 0, 0, time.UTC)

		keepCt := model.Contact{DisplayName: "Bob", PrimaryPhone: "+4915123456789", Stage: "following"}
		dropCt := model.Contact{DisplayName: "WA-777222", Stage: "following"}
		db.Create(&keepCt)
		db.Create(&dropCt)
		db.Create(&model.ContactIdentity{ContactID: keepCt.ID, IDType: TypePNJID, IDValue: "4915123456789@s.whatsapp.net", RawPhone: "+4915123456789"})
		db.Create(&model.ContactIdentity{ContactID: dropCt.ID, IDType: TypeLIDJID, IDValue: "777222@lid"})

		// Channel 1: keep newer (tNewer) vs drop older (tOlder)
		db.Create(&model.Conversation{ContactID: keepCt.ID, ChannelID: 1, UnreadCount: 2, LastMsgPreview: "latest from keep", LastMsgAt: &tNewer, Status: "open"})
		db.Create(&model.Conversation{ContactID: dropCt.ID, ChannelID: 1, UnreadCount: 5, LastMsgPreview: "stale from drop", LastMsgAt: &tOlder, Status: "open"})
		// Channel 2: keep has nil LastMsgAt, drop has tOlder
		db.Create(&model.Conversation{ContactID: keepCt.ID, ChannelID: 2, UnreadCount: 1, LastMsgPreview: "", LastMsgAt: nil, Status: "open"})
		db.Create(&model.Conversation{ContactID: dropCt.ID, ChannelID: 2, UnreadCount: 2, LastMsgPreview: "from drop ch2", LastMsgAt: &tOlder, Status: "open"})

		_, err := ResolveOrMerge(db, ResolveInput{
			PNJID:  "4915123456789@s.whatsapp.net",
			LIDJID: "777222@lid",
		})
		if err != nil {
			t.Fatalf("ResolveOrMerge failed: %v", err)
		}

		var conv1, conv2 model.Conversation
		db.Where("contact_id = ? AND channel_id = ?", keepCt.ID, 1).First(&conv1)
		if conv1.UnreadCount != 7 || conv1.LastMsgPreview != "latest from keep" || conv1.LastMsgAt == nil || !conv1.LastMsgAt.Equal(tNewer) {
			t.Fatalf("unexpected ch1 merge result: %+v", conv1)
		}
		db.Where("contact_id = ? AND channel_id = ?", keepCt.ID, 2).First(&conv2)
		if conv2.UnreadCount != 3 || conv2.LastMsgPreview != "from drop ch2" || conv2.LastMsgAt == nil || !conv2.LastMsgAt.Equal(tOlder) {
			t.Fatalf("unexpected ch2 merge result: %+v", conv2)
		}
	})

	// Subcase 3: DB failure mid-merge rolls back entire transaction cleanly
	t.Run("failure_injection_rolls_back_atomically", func(t *testing.T) {
		for _, failTarget := range []string{"ai_pending_drafts", "conversations"} {
			t.Run(failTarget, func(t *testing.T) {
				db := openIdentityTestDB(t)

				keepCt := model.Contact{DisplayName: "Keep Co", PrimaryPhone: "+14155559999", Stage: "following"}
				dropCt := model.Contact{DisplayName: "Drop Co", Stage: "following"}
				db.Create(&keepCt)
				db.Create(&dropCt)
				db.Create(&model.ContactIdentity{ContactID: keepCt.ID, IDType: TypePNJID, IDValue: "14155559999@s.whatsapp.net", RawPhone: "+14155559999"})
				db.Create(&model.ContactIdentity{ContactID: dropCt.ID, IDType: TypeLIDJID, IDValue: "999111@lid"})

				now := time.Now()
				keepConv := model.Conversation{ContactID: keepCt.ID, ChannelID: 1, UnreadCount: 1, LastMsgPreview: "k", LastMsgAt: &now, Status: "open"}
				dropConv := model.Conversation{ContactID: dropCt.ID, ChannelID: 1, UnreadCount: 2, LastMsgPreview: "d", LastMsgAt: &now, Status: "open"}
				db.Create(&keepConv)
				db.Create(&dropConv)
				db.Create(&model.AIPendingDraft{
					SessionKey: "s1", UserID: 1, ContactID: dropCt.ID, ContactName: dropCt.DisplayName,
					ChannelID: 1, ChannelName: "Main", TargetLang: "English", ChineseDraft: "c", FinalText: "f",
					Status: model.DraftStatusPending, ExpiresAt: now.Add(time.Hour),
				})

				if failTarget == "ai_pending_drafts" {
					stmt := &gorm.Statement{DB: db}
					if err := stmt.Parse(&model.AIPendingDraft{}); err != nil {
						t.Fatalf("parse draft schema: %v", err)
					}
					if err := db.Exec(`CREATE TRIGGER abort_draft_update BEFORE UPDATE ON ` + stmt.Schema.Table + ` BEGIN SELECT RAISE(ABORT, 'injected_draft_failure'); END;`).Error; err != nil {
						t.Fatalf("create trigger failed: %v", err)
					}
				} else {
					if err := db.Exec(`CREATE TRIGGER abort_conv_delete BEFORE DELETE ON conversations BEGIN SELECT RAISE(ABORT, 'injected_conv_failure'); END;`).Error; err != nil {
						t.Fatalf("create trigger failed: %v", err)
					}
				}

				_, err := ResolveOrMerge(db, ResolveInput{
					PNJID:  "14155559999@s.whatsapp.net",
					LIDJID: "999111@lid",
				})
				if err == nil {
					t.Fatalf("expected ResolveOrMerge to fail due to injected trigger on %s", failTarget)
				}

				// Both contacts, both conversations, and original draft contact_id must remain untouched!
				var contactCnt int64
				db.Model(&model.Contact{}).Where("id IN ?", []uint{keepCt.ID, dropCt.ID}).Count(&contactCnt)
				if contactCnt != 2 {
					t.Fatalf("expected rollback preserving 2 contacts, got %d", contactCnt)
				}
				var convCnt int64
				db.Model(&model.Conversation{}).Where("id IN ?", []uint{keepConv.ID, dropConv.ID}).Count(&convCnt)
				if convCnt != 2 {
					t.Fatalf("expected rollback preserving 2 conversations, got %d", convCnt)
				}
				var draft model.AIPendingDraft
				db.First(&draft)
				if draft.ContactID != dropCt.ID {
					t.Fatalf("expected rollback preserving draft.ContactID=%d, got %d", dropCt.ID, draft.ContactID)
				}
			})
		}
	})
}
