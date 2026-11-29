package identity

import (
	"path/filepath"
	"testing"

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
