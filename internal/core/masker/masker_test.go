package masker

import (
	"strings"
	"testing"
)

func TestMaskTextWithEnabledMasksEmailAndPhone(t *testing.T) {
	raw := "Email sales@company.com or WhatsApp +55 11 98765-1042"
	got := MaskTextWithEnabled(true, raw)

	if !strings.Contains(got, "sa***@company.com") {
		t.Fatalf("expected masked email sa***@company.com preserved, got %q", got)
	}
	for _, leaked := range []string{"sales@company.com", "98765-1042"} {
		if strings.Contains(got, leaked) {
			t.Fatalf("sensitive token %q leaked in %q", leaked, got)
		}
	}
	if !strings.Contains(got, "+5511*****042") {
		t.Fatalf("expected masked phone +5511*****042, got %q", got)
	}
}

func TestMaskGroupJIDAndParticipantName(t *testing.T) {
	legacyGroupJID := "5511987651042-1612345678@g.us"
	if got := MaskIdentityValueWithEnabled(false, "wa_group", legacyGroupJID); got != legacyGroupJID {
		t.Fatalf("expected unmasked group JID when disabled, got %q", got)
	}
	maskedGroup := MaskIdentityValueWithEnabled(true, "wa_group", legacyGroupJID)
	if !strings.HasSuffix(maskedGroup, "@g.us") || strings.Contains(maskedGroup, "987651042") {
		t.Fatalf("expected masked group JID without phone leak, got %q", maskedGroup)
	}

	if got := MaskParticipantNameWithEnabled(true, "Carlos Mendes"); got != "Carlos Mendes" {
		t.Fatalf("expected regular name preserved, got %q", got)
	}
	if got := MaskParticipantNameWithEnabled(true, "+5511987651042"); got != "+5511*****042" {
		t.Fatalf("expected masked phone participant name +5511*****042, got %q", got)
	}
	if got := MaskParticipantNameWithEnabled(true, "1234567"); got != "123*****67" {
		t.Fatalf("expected short numeric participant name masked, got %q", got)
	}
	if got := MaskParticipantNameWithEnabled(true, "Maria (maria@buyer.br)"); got != "Maria (ma***@buyer.br)" {
		t.Fatalf("expected email in participant name masked, got %q", got)
	}
}
