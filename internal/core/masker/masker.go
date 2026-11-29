package masker

import (
	"regexp"
	"strings"
	"unicode"

	"gorm.io/gorm"

	"github.com/sindinyellow/sealo/internal/model"
)

var (
	textEmailRegex = regexp.MustCompile(`[a-zA-Z0-9._%+\-]+@[a-zA-Z0-9.\-]+\.[a-zA-Z]{2,}`)
	textPhoneRegex = regexp.MustCompile(`\+?\d[\d\s\-()]{6,16}\d`)
)

// IsMaskingEnabled checks whether sensitive fields should be masked for the given role.
func IsMaskingEnabled(db *gorm.DB, viewerRole string) bool {
	if viewerRole == model.RoleAdmin {
		return false
	}
	var st model.SystemSetting
	if err := db.Where("key = ?", model.SettingMaskContactAgent).Limit(1).Find(&st).Error; err == nil && st.Key != "" {
		return st.ValueJSON == "true"
	}
	return true
}

// MaskPhone masks customer phone numbers or PN JIDs for non-admin seats (e.g. +5511*****1042).
func MaskPhone(db *gorm.DB, viewerRole string, raw string) string {
	if raw == "" || !IsMaskingEnabled(db, viewerRole) {
		return raw
	}
	return MaskPhoneWithEnabled(true, raw)
}

// MaskPhoneWithEnabled masks customer phone numbers or PN JIDs without hitting the database.
func MaskPhoneWithEnabled(enabled bool, raw string) string {
	if raw == "" || !enabled {
		return raw
	}

	suffix := ""
	userPart := raw
	if idx := strings.Index(raw, "@"); idx != -1 {
		userPart = raw[:idx]
		suffix = raw[idx:]
	}

	var digits []rune
	prefixPlus := strings.HasPrefix(strings.TrimSpace(userPart), "+")
	for _, r := range userPart {
		if unicode.IsDigit(r) {
			digits = append(digits, r)
		}
	}
	if len(digits) <= 4 {
		return "***" + suffix
	}

	var out strings.Builder
	if prefixPlus {
		out.WriteByte('+')
	}
	headLen := 3
	if len(digits) >= 10 {
		headLen = 4
	}
	tailLen := 2
	if len(digits) >= 9 {
		tailLen = 3
	}
	out.WriteString(string(digits[:headLen]))
	out.WriteString("*****")
	out.WriteString(string(digits[len(digits)-tailLen:]))
	out.WriteString(suffix)
	return out.String()
}

// MaskEmail hides local username part of customer email for non-admin seats (e.g. ca***@domain.com).
func MaskEmail(db *gorm.DB, viewerRole string, raw string) string {
	if raw == "" || !IsMaskingEnabled(db, viewerRole) {
		return raw
	}
	return MaskEmailWithEnabled(true, raw)
}

// MaskEmailWithEnabled hides local username part of customer email without hitting the database.
func MaskEmailWithEnabled(enabled bool, raw string) string {
	if raw == "" || !enabled {
		return raw
	}
	return maskSingleEmail(raw)
}

func maskSingleEmail(email string) string {
	parts := strings.SplitN(email, "@", 2)
	if len(parts) != 2 {
		return "***"
	}
	local := parts[0]
	if len(local) <= 2 {
		return local[:1] + "***@" + parts[1]
	}
	return local[:2] + "***@" + parts[1]
}

// MaskIdentityValueWithEnabled masks a stored ContactIdentity value according to id_type.
func MaskIdentityValueWithEnabled(enabled bool, idType, idValue string) string {
	if !enabled || idValue == "" {
		return idValue
	}
	if idType == "wa_group" || strings.HasSuffix(idValue, "@g.us") {
		return MaskPhoneWithEnabled(true, idValue)
	}
	return MaskPhoneWithEnabled(true, idValue)
}

// MaskParticipantNameWithEnabled scrubs phone numbers and emails from group participant names.
func MaskParticipantNameWithEnabled(enabled bool, raw string) string {
	if !enabled || strings.TrimSpace(raw) == "" {
		return raw
	}
	out := MaskTextWithEnabled(true, raw)
	trimmed := strings.TrimSpace(out)
	digitCnt := 0
	for _, r := range trimmed {
		if unicode.IsDigit(r) {
			digitCnt++
		}
	}
	if !strings.Contains(out, "***") && (strings.HasPrefix(trimmed, "+") || digitCnt >= 6) {
		return MaskPhoneWithEnabled(true, trimmed)
	}
	return out
}

// MaskText scrubs phone numbers and emails inside chat messages for non-admin agents.
func MaskText(db *gorm.DB, viewerRole string, raw string) string {
	if raw == "" || !IsMaskingEnabled(db, viewerRole) {
		return raw
	}
	return MaskTextWithEnabled(true, raw)
}

// MaskTextWithEnabled scrubs phone numbers and emails without hitting the database.
func MaskTextWithEnabled(enabled bool, raw string) string {
	if raw == "" || !enabled {
		return raw
	}

	out := textEmailRegex.ReplaceAllStringFunc(raw, maskSingleEmail)
	out = textPhoneRegex.ReplaceAllStringFunc(out, func(match string) string {
		digitCnt := 0
		for _, r := range match {
			if unicode.IsDigit(r) {
				digitCnt++
			}
		}
		if digitCnt < 8 {
			return match
		}
		return MaskPhoneWithEnabled(true, match)
	})
	return out
}
