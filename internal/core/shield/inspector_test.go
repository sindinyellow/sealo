package shield

import (
	"path/filepath"
	"testing"

	"gorm.io/gorm"

	"github.com/sindinyellow/sealo/internal/model"
)

func openShieldTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := model.OpenDB("sqlite", filepath.Join(t.TempDir(), "shield_test.db"))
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

func TestInspectCryptoEmailAndDomain(t *testing.T) {
	db := openShieldTestDB(t)

	trcOfficial := "TQn9Y2khEsLJW1ChVWFMSMeRDow5KcbLSE"
	if err := db.Create(&model.PaymentWhitelist{
		Category: "crypto_addr",
		Pattern:  trcOfficial,
		Label:    "Official TRC20",
		Enabled:  true,
	}).Error; err != nil {
		t.Fatalf("seed crypto whitelist failed: %v", err)
	}
	if err := db.Create(&model.PaymentWhitelist{
		Category: "domain",
		Pattern:  "company.com",
		Label:    "Corp Email",
		Enabled:  true,
	}).Error; err != nil {
		t.Fatalf("seed domain whitelist failed: %v", err)
	}

	// 1. Rogue TRC20 wallet blocked
	rogueTRC := "TXYZopYRdj2D9XRtbG411XZZ3kM5VkAeBf"
	dec := Inspect(db, "Pay USDT TRC20 to "+rogueTRC)
	if !dec.Blocked || dec.Category != "rogue_crypto" || dec.MatchedToken != rogueTRC {
		t.Fatalf("expected rogue TRC20 block, got %+v", dec)
	}

	// 2. Whitelisted TRC20 wallet allowed
	dec = Inspect(db, "Official TRC20 address: "+trcOfficial)
	if dec.Blocked {
		t.Fatalf("expected official TRC20 allowed, got %+v", dec)
	}

	// 3. Rogue email blocked
	dec = Inspect(db, "Send payment to rogue_sales@gmail.com")
	if !dec.Blocked || dec.Category != "rogue_email" {
		t.Fatalf("expected rogue_email block, got %+v", dec)
	}

	// 4. Corporate email & logistics tracking URL allowed
	dec = Inspect(db, "Contact sales@company.com or track at https://www.dhl.com/en/express/tracking.html?AWB=998811")
	if dec.Blocked {
		t.Fatalf("expected corporate email and DHL link allowed, got %+v", dec)
	}
}
