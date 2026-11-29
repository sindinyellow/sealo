package shield

import (
	"net/url"
	"regexp"
	"strings"
	"unicode"

	"gorm.io/gorm"

	"github.com/sindinyellow/sealo/internal/model"
)

// InterceptDecision represents the result of Sealo Shield content inspection.
type InterceptDecision struct {
	Blocked      bool   `json:"blocked"`
	Category     string `json:"category,omitempty"`
	MatchedToken string `json:"matched_token,omitempty"`
	Reason       string `json:"reason,omitempty"`
}

var (
	emailRegex     = regexp.MustCompile(`[a-zA-Z0-9._%+\-]+@[a-zA-Z0-9.\-]+\.[a-zA-Z]{2,}`)
	trc20Regex     = regexp.MustCompile(`\bT[1-9A-HJ-NP-Za-km-z]{33}\b`)
	evmWalletRegex = regexp.MustCompile(`\b0x[a-fA-F0-9]{40}\b`)
	btcWalletRegex = regexp.MustCompile(`\b(?:bc1[a-zA-HJ-NP-Z0-9]{25,59}|[13][a-km-zA-HJ-NP-Z1-9]{25,34})\b`)
	urlRegex       = regexp.MustCompile(`(?i)\b(?:https?://[^\s<>"']+|(?:paypal\.me|revolut\.me|wise\.com/pay|buy\.stripe\.com)/[^\s<>"']+)`)
	ibanRegex      = regexp.MustCompile(`\b[A-Z]{2}[0-9]{2}[A-Z0-9]{11,30}\b`)
	bankNumRegex   = regexp.MustCompile(`\b\d(?:[\d\s\-]{10,24}\d)\b`)
)

// Safe international logistics & tracking domains exempt from payment URL blocking.
var safeLogisticsDomains = []string{
	"17track.net",
	"dhl.com",
	"fedex.com",
	"ups.com",
	"usps.com",
	"sf-express.com",
	"cainiao.com",
	"maersk.com",
	"msc.com",
	"coscoshipping.com",
	"aftership.com",
	"track718.us",
	"wa.me",
	"whatsapp.com",
}

// High-risk third-party payment & remittance platforms.
var paymentPlatformDomains = []string{
	"paypal.com",
	"paypal.me",
	"wise.com",
	"stripe.com",
	"payoneer.com",
	"revolut.me",
	"revolut.com",
	"westernunion.com",
	"moneygram.com",
	"airwallex.com",
	"pingpongx.com",
	"xttransfer.com",
	"alipay.com",
	"venmo.com",
	"cash.app",
}

var bankContextKeywords = []string{
	"bank", "account", "iban", "swift", "bic", "beneficiary", "wire", "transfer",
	"routing", "acct", "remit", "payment", "pay to",
	"账号", "账户", "卡号", "开户行", "汇款", "打款", "转账", "私账", "收款",
}

// Inspect scans outbound workbench or mobile-synced messages against corporate payment whitelists.
func Inspect(db *gorm.DB, content string) *InterceptDecision {
	trimmed := strings.TrimSpace(content)
	if trimmed == "" {
		return &InterceptDecision{Blocked: false}
	}

	var rules []model.PaymentWhitelist
	db.Where("enabled = ?", true).Find(&rules)

	// 1. Check Crypto Wallet Addresses (USDT-TRC20 / ERC20 / BTC)
	for _, token := range findAllCryptoAddresses(trimmed) {
		if !isCryptoWhitelisted(token, rules) {
			return &InterceptDecision{
				Blocked:      true,
				Category:     "rogue_crypto",
				MatchedToken: token,
				Reason:       "检测到非公司官方白名单的加密货币收款钱包地址",
			}
		}
	}

	// 2. Check Emails (PayPal / Private Email accounts)
	for _, email := range emailRegex.FindAllString(trimmed, -1) {
		if !isEmailWhitelisted(email, rules) {
			return &InterceptDecision{
				Blocked:      true,
				Category:     "rogue_email",
				MatchedToken: email,
				Reason:       "检测到非公司官方白名单邮箱 / PayPal 收款账号",
			}
		}
	}

	// 3. Check Payment Links & Checkout Domains (while allowing DHL/FedEx logistics links)
	for _, rawLink := range urlRegex.FindAllString(trimmed, -1) {
		if blocked, reason := inspectLink(rawLink, rules); blocked {
			return &InterceptDecision{
				Blocked:      true,
				Category:     "rogue_payment_link",
				MatchedToken: rawLink,
				Reason:       reason,
			}
		}
	}

	// 4. Check IBAN numbers
	for _, iban := range ibanRegex.FindAllString(trimmed, -1) {
		if hasDigits(iban, 6) && !isBankWhitelisted(iban, rules) {
			return &InterceptDecision{
				Blocked:      true,
				Category:     "rogue_bank_account",
				MatchedToken: iban,
				Reason:       "检测到非对公白名单的国际银行 IBAN 收款账号",
			}
		}
	}

	// 5. Check Bank Card / Wire Account Numbers
	lowerText := strings.ToLower(trimmed)
	hasBankCtx := false
	for _, kw := range bankContextKeywords {
		if strings.Contains(lowerText, kw) {
			hasBankCtx = true
			break
		}
	}
	for _, candidate := range bankNumRegex.FindAllString(trimmed, -1) {
		digitsOnly := stripNonDigits(candidate)
		// 16~19 digits is standard bank card length; 12~22 digits triggers when banking keywords are present
		if (len(digitsOnly) >= 16 && len(digitsOnly) <= 19) || (hasBankCtx && len(digitsOnly) >= 12 && len(digitsOnly) <= 22) {
			if !isBankWhitelisted(digitsOnly, rules) {
				return &InterceptDecision{
					Blocked:      true,
					Category:     "rogue_bank_account",
					MatchedToken: candidate,
					Reason:       "检测到非对公白名单的银行卡号 / 汇款账户",
				}
			}
		}
	}

	return &InterceptDecision{Blocked: false}
}

func findAllCryptoAddresses(s string) []string {
	var out []string
	out = append(out, trc20Regex.FindAllString(s, -1)...)
	out = append(out, evmWalletRegex.FindAllString(s, -1)...)
	out = append(out, btcWalletRegex.FindAllString(s, -1)...)
	return out
}

func isCryptoWhitelisted(addr string, rules []model.PaymentWhitelist) bool {
	for _, r := range rules {
		if r.Category == "crypto_addr" && strings.EqualFold(strings.TrimSpace(r.Pattern), addr) {
			return true
		}
	}
	return false
}

func isEmailWhitelisted(email string, rules []model.PaymentWhitelist) bool {
	lowerEmail := strings.ToLower(strings.TrimSpace(email))
	parts := strings.SplitN(lowerEmail, "@", 2)
	domain := ""
	if len(parts) == 2 {
		domain = parts[1]
	}
	for _, r := range rules {
		pat := strings.ToLower(strings.TrimSpace(r.Pattern))
		if pat == "" {
			continue
		}
		if r.Category == "paypal_email" && lowerEmail == pat {
			return true
		}
		if r.Category == "domain" && domain != "" && (domain == pat || strings.HasSuffix(domain, "."+pat)) {
			return true
		}
	}
	return false
}

func inspectLink(rawLink string, rules []model.PaymentWhitelist) (bool, string) {
	normalized := rawLink
	if !strings.HasPrefix(strings.ToLower(normalized), "http") {
		normalized = "https://" + normalized
	}
	u, err := url.Parse(normalized)
	if err != nil || u.Hostname() == "" {
		return false, ""
	}
	host := strings.ToLower(u.Hostname())
	fullLower := strings.ToLower(rawLink)

	// Always allow common international shipping / tracking links
	for _, safe := range safeLogisticsDomains {
		if host == safe || strings.HasSuffix(host, "."+safe) {
			return false, ""
		}
	}

	// Check if explicitly whitelisted by corporate domain / payment link pattern
	for _, r := range rules {
		pat := strings.ToLower(strings.TrimSpace(r.Pattern))
		if pat == "" {
			continue
		}
		if r.Category == "domain" {
			if host == pat || strings.HasSuffix(host, "."+pat) || strings.Contains(fullLower, pat) {
				return false, ""
			}
		}
	}

	// Block known third-party payment platforms if not matched in whitelist
	for _, payDom := range paymentPlatformDomains {
		if host == payDom || strings.HasSuffix(host, "."+payDom) {
			return true, "检测到非公司授权的第三方收款链接 (" + host + ")"
		}
	}

	// Block suspicious checkout / payment invoice URLs on unapproved domains
	pathAndQuery := strings.ToLower(u.Path + "?" + u.RawQuery)
	for _, pkw := range []string{"/pay", "/checkout", "/invoice", "payment_link"} {
		if strings.Contains(pathAndQuery, pkw) {
			return true, "检测到未报备白名单的外部结账收款链接 (" + host + ")"
		}
	}

	return false, ""
}

func isBankWhitelisted(candidate string, rules []model.PaymentWhitelist) bool {
	cleanCandidate := strings.ToUpper(strings.ReplaceAll(strings.ReplaceAll(candidate, " ", ""), "-", ""))
	for _, r := range rules {
		if r.Category != "bank_account" {
			continue
		}
		pat := strings.ToUpper(strings.ReplaceAll(strings.ReplaceAll(strings.TrimSpace(r.Pattern), " ", ""), "-", ""))
		if pat == "" {
			continue
		}
		// Match either full account number or official corporate account tail (last >=4 chars)
		if cleanCandidate == pat || (len(pat) >= 4 && strings.HasSuffix(cleanCandidate, pat)) {
			return true
		}
	}
	return false
}

func stripNonDigits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func hasDigits(s string, minDigits int) bool {
	cnt := 0
	for _, r := range s {
		if unicode.IsDigit(r) {
			cnt++
			if cnt >= minDigits {
				return true
			}
		}
	}
	return false
}
