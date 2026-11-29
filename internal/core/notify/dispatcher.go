package notify

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/proxy"
	"gorm.io/gorm"

	"github.com/sindinyellow/sealo/internal/model"
)

// AlertEnvelope contains a RiskAlert enriched with company, channel, agent, and customer context.
type AlertEnvelope struct {
	CompanyName  string          `json:"company_name"`
	IsTest       bool            `json:"is_test"`
	IsSimulated  bool            `json:"is_simulated"`
	Alert        model.RiskAlert `json:"alert"`
	SeverityText string          `json:"severity_text"`
	EventLabel   string          `json:"event_label"`
	ChannelName  string          `json:"channel_name,omitempty"`
	ChannelAddr  string          `json:"channel_addr,omitempty"`
	ActorName    string          `json:"actor_name,omitempty"`
	ContactName  string          `json:"contact_name,omitempty"`
	ContactAddr  string          `json:"contact_addr,omitempty"`
	TriggeredAt  time.Time       `json:"triggered_at"`
}

type detailRow struct {
	Label string
	Value string
}

// NormalizeProvider validates and normalizes a notifier provider name.
func NormalizeProvider(raw string) (string, bool) {
	p := strings.ToLower(strings.TrimSpace(raw))
	switch p {
	case model.NotifierWeCom, model.NotifierFeishu, model.NotifierDingTalk, model.NotifierWebhook:
		return p, true
	default:
		return "", false
	}
}

// NormalizeMinSeverity normalizes a minimum alert severity threshold to critical / high / all.
func NormalizeMinSeverity(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "critical":
		return "critical"
	case "all", "warn":
		return "all"
	default:
		return "high"
	}
}

// SeverityRank returns numeric weight for alert severity comparison.
func SeverityRank(sev string) int {
	switch strings.ToLower(strings.TrimSpace(sev)) {
	case "critical":
		return 3
	case "high":
		return 2
	default:
		return 1
	}
}

// SeverityMatches reports whether an alert of alertSeverity satisfies the minSeverity threshold.
func SeverityMatches(minSeverity, alertSeverity string) bool {
	minRank := 2
	switch NormalizeMinSeverity(minSeverity) {
	case "critical":
		minRank = 3
	case "all":
		minRank = 1
	}
	return SeverityRank(alertSeverity) >= minRank
}

// ValidateWebhookURL validates an HTTP/HTTPS webhook or custom API base URL.
func ValidateWebhookURL(raw string) (*url.URL, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, errors.New("请填写 Webhook 地址")
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return nil, fmt.Errorf("Webhook 地址格式无效: %w", err)
	}
	scheme := strings.ToLower(u.Scheme)
	if (scheme != "http" && scheme != "https") || strings.TrimSpace(u.Host) == "" {
		return nil, errors.New("Webhook 地址必须以 http:// 或 https:// 开头并包含有效域名/IP")
	}
	return u, nil
}

// ValidateProxyURL checks that a non-empty proxy URL uses socks5 or http(s) with a host and port.
func ValidateProxyURL(raw string) (*url.URL, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return nil, fmt.Errorf("代理地址格式错误: %w", err)
	}
	switch strings.ToLower(u.Scheme) {
	case "socks5", "socks5h", "http", "https":
	default:
		return nil, fmt.Errorf("仅支持 socks5:// 或 http(s):// 代理协议，当前为: %s", u.Scheme)
	}
	if u.Host == "" || u.Port() == "" {
		return nil, errors.New("代理地址必须包含完整 IP/域名与端口号（例如 socks5://127.0.0.1:1080）")
	}
	return u, nil
}

func buildHTTPClient(rawProxyURL string, timeout time.Duration) (*http.Client, error) {
	u, err := ValidateProxyURL(rawProxyURL)
	if err != nil {
		return nil, err
	}
	if timeout <= 0 {
		timeout = 10 * time.Second
	}

	baseDialer := &net.Dialer{
		Timeout:   8 * time.Second,
		KeepAlive: 15 * time.Second,
	}
	tr := (http.DefaultTransport.(*http.Transport)).Clone()

	if u == nil {
		tr.DialContext = baseDialer.DialContext
		return &http.Client{Transport: tr, Timeout: timeout}, nil
	}

	// Strictly isolate from host environment proxy settings when an explicit proxy is configured.
	tr.Proxy = nil

	scheme := strings.ToLower(u.Scheme)
	if scheme == "socks5h" {
		clone := *u
		clone.Scheme = "socks5"
		u = &clone
		scheme = "socks5"
	}

	switch scheme {
	case "socks5":
		px, err := proxy.FromURL(u, baseDialer)
		if err != nil {
			return nil, fmt.Errorf("初始化 SOCKS5 代理失败: %w", err)
		}
		pxc, ok := px.(proxy.ContextDialer)
		if !ok {
			return nil, errors.New("SOCKS5 代理拨号器不支持 ContextDialer")
		}
		tr.DialContext = pxc.DialContext
	case "http", "https":
		tr.Proxy = http.ProxyURL(u)
		tr.DialContext = baseDialer.DialContext
	default:
		return nil, fmt.Errorf("不支持的代理协议: %s", scheme)
	}

	return &http.Client{Transport: tr, Timeout: timeout}, nil
}

// BuildAlertEnvelope synchronously enriches a RiskAlert with company, channel, actor, and contact details.
func BuildAlertEnvelope(db *gorm.DB, alert model.RiskAlert, isTest bool) AlertEnvelope {
	triggeredAt := alert.CreatedAt
	if triggeredAt.IsZero() {
		triggeredAt = time.Now()
	}

	env := AlertEnvelope{
		CompanyName:  "Sealo Workspace",
		IsTest:       isTest,
		Alert:        alert,
		SeverityText: severityLabel(alert.Severity),
		EventLabel:   eventTypeLabel(alert.EventType),
		TriggeredAt:  triggeredAt,
	}

	if db == nil {
		return env
	}

	var st model.SystemSetting
	if err := db.Where("key = ?", model.SettingCompanyName).Limit(1).Find(&st).Error; err == nil && strings.TrimSpace(st.ValueJSON) != "" {
		env.CompanyName = strings.TrimSpace(st.ValueJSON)
	}

	if alert.ChannelID != nil && *alert.ChannelID > 0 {
		var ch model.WAChannel
		if err := db.Select("id, name, phone, jid, device_note").First(&ch, *alert.ChannelID).Error; err == nil {
			env.ChannelName = strings.TrimSpace(ch.Name)
			env.IsSimulated = model.IsSandboxSimChannel(ch) || ch.DeviceNote == model.DeviceNoteSandboxLab
			switch {
			case strings.TrimSpace(ch.Phone) != "":
				env.ChannelAddr = strings.TrimSpace(ch.Phone)
			case strings.TrimSpace(ch.JID) != "":
				env.ChannelAddr = strings.TrimSpace(ch.JID)
			}
		}
	}

	if alert.ActorUserID != nil && *alert.ActorUserID > 0 {
		var u model.User
		if err := db.Select("id, username, display_name").First(&u, *alert.ActorUserID).Error; err == nil {
			name := strings.TrimSpace(u.DisplayName)
			uname := strings.TrimSpace(u.Username)
			switch {
			case name != "" && uname != "":
				env.ActorName = fmt.Sprintf("%s (@%s)", name, uname)
			case name != "":
				env.ActorName = name
			default:
				env.ActorName = uname
			}
		}
	}

	if alert.ContactID != nil && *alert.ContactID > 0 {
		var ct model.Contact
		if err := db.Select("id, display_name, primary_phone").First(&ct, *alert.ContactID).Error; err == nil {
			env.ContactName = strings.TrimSpace(ct.DisplayName)
			if phone := strings.TrimSpace(ct.PrimaryPhone); phone != "" {
				env.ContactAddr = phone
			}
		}
	}

	return env
}

// SendOne delivers an AlertEnvelope to a single configured AlertNotifier destination.
func SendOne(ctx context.Context, n model.AlertNotifier, env AlertEnvelope) error {
	provider, ok := NormalizeProvider(n.Provider)
	if !ok {
		return fmt.Errorf("不支持的告警推送渠道: %s", n.Provider)
	}

	client, err := buildHTTPClient(n.ProxyURL, 10*time.Second)
	if err != nil {
		return err
	}

	switch provider {
	case model.NotifierWeCom:
		return sendWeCom(ctx, client, n, env)
	case model.NotifierFeishu:
		return sendFeishu(ctx, client, n, env)
	case model.NotifierDingTalk:
		return sendDingTalk(ctx, client, n, env)
	case model.NotifierWebhook:
		return sendGenericWebhook(ctx, client, n, env)
	default:
		return fmt.Errorf("不支持的告警推送渠道: %s", n.Provider)
	}
}

func sendWeCom(ctx context.Context, client *http.Client, n model.AlertNotifier, env AlertEnvelope) error {
	if _, err := ValidateWebhookURL(n.WebhookURL); err != nil {
		return err
	}
	payload := map[string]any{
		"msgtype": "markdown",
		"markdown": map[string]string{
			"content": formatMarkdownBody(env, true),
		},
	}
	status, respBody, err := postJSON(ctx, client, strings.TrimSpace(n.WebhookURL), payload, nil)
	if err != nil {
		return err
	}
	var parsed struct {
		ErrCode int    `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
	}
	if status < 200 || status >= 300 {
		return formatHTTPError("企业微信", status, respBody)
	}
	if err := json.Unmarshal(respBody, &parsed); err == nil && parsed.ErrCode != 0 {
		return fmt.Errorf("企业微信返回错误 (%d): %s", parsed.ErrCode, parsed.ErrMsg)
	}
	return nil
}

func sendFeishu(ctx context.Context, client *http.Client, n model.AlertNotifier, env AlertEnvelope) error {
	if _, err := ValidateWebhookURL(n.WebhookURL); err != nil {
		return err
	}

	headerColor := "blue"
	if !env.IsTest {
		switch strings.ToLower(strings.TrimSpace(env.Alert.Severity)) {
		case "critical":
			headerColor = "red"
		case "high":
			headerColor = "orange"
		}
	}

	payload := map[string]any{
		"msg_type": "interactive",
		"card": map[string]any{
			"header": map[string]any{
				"template": headerColor,
				"title": map[string]any{
					"tag":     "plain_text",
					"content": buildAlertTitle(env),
				},
			},
			"elements": []map[string]any{
				{
					"tag": "div",
					"text": map[string]any{
						"tag":     "lark_md",
						"content": formatDetailLines(env, "**%s：** %s"),
					},
				},
			},
		},
	}

	if secret := strings.TrimSpace(n.Secret); secret != "" {
		// Feishu custom bot signature uses a 10-digit Unix timestamp (seconds) and signs an empty payload with HMAC key (timestamp + "\n" + secret).
		ts := strconv.FormatInt(time.Now().Unix(), 10)
		stringToSign := ts + "\n" + secret
		mac := hmac.New(sha256.New, []byte(stringToSign))
		_, _ = mac.Write([]byte{})
		payload["timestamp"] = ts
		payload["sign"] = base64.StdEncoding.EncodeToString(mac.Sum(nil))
	}

	status, respBody, err := postJSON(ctx, client, strings.TrimSpace(n.WebhookURL), payload, nil)
	if err != nil {
		return err
	}
	if status < 200 || status >= 300 {
		return formatHTTPError("飞书", status, respBody)
	}
	var parsed struct {
		Code          int    `json:"code"`
		Msg           string `json:"msg"`
		StatusCode    int    `json:"StatusCode"`
		StatusMessage string `json:"StatusMessage"`
	}
	if err := json.Unmarshal(respBody, &parsed); err == nil {
		if parsed.Code != 0 {
			return fmt.Errorf("飞书返回错误 (%d): %s", parsed.Code, parsed.Msg)
		}
		if parsed.StatusCode != 0 {
			return fmt.Errorf("飞书返回错误 (%d): %s", parsed.StatusCode, parsed.StatusMessage)
		}
	}
	return nil
}

func sendDingTalk(ctx context.Context, client *http.Client, n model.AlertNotifier, env AlertEnvelope) error {
	if _, err := ValidateWebhookURL(n.WebhookURL); err != nil {
		return err
	}

	targetURL := strings.TrimSpace(n.WebhookURL)
	if secret := strings.TrimSpace(n.Secret); secret != "" {
		// DingTalk custom bot signature uses millisecond timestamp and HMAC-SHA256(secret, timestamp + "\n" + secret).
		tsMs := strconv.FormatInt(time.Now().UnixMilli(), 10)
		stringToSign := tsMs + "\n" + secret
		mac := hmac.New(sha256.New, []byte(secret))
		_, _ = mac.Write([]byte(stringToSign))
		sign := base64.StdEncoding.EncodeToString(mac.Sum(nil))
		sep := "?"
		if strings.Contains(targetURL, "?") {
			sep = "&"
		}
		targetURL = fmt.Sprintf("%s%stimestamp=%s&sign=%s", targetURL, sep, tsMs, url.QueryEscape(sign))
	}

	title := buildAlertTitle(env)
	payload := map[string]any{
		"msgtype": "markdown",
		"markdown": map[string]string{
			"title": title,
			"text":  formatMarkdownBody(env, false),
		},
	}

	status, respBody, err := postJSON(ctx, client, targetURL, payload, nil)
	if err != nil {
		return err
	}
	if status < 200 || status >= 300 {
		return formatHTTPError("钉钉", status, respBody)
	}
	var parsed struct {
		ErrCode int    `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
	}
	if err := json.Unmarshal(respBody, &parsed); err == nil && parsed.ErrCode != 0 {
		return fmt.Errorf("钉钉返回错误 (%d): %s", parsed.ErrCode, parsed.ErrMsg)
	}
	return nil
}

func sendGenericWebhook(ctx context.Context, client *http.Client, n model.AlertNotifier, env AlertEnvelope) error {
	if _, err := ValidateWebhookURL(n.WebhookURL); err != nil {
		return err
	}

	evName := "alert.created"
	if env.IsTest {
		evName = "alert.test"
	}

	payload := map[string]any{
		"event":        evName,
		"timestamp":    env.TriggeredAt.Unix(),
		"company_name": env.CompanyName,
		"is_test":      env.IsTest,
		"is_simulated": env.IsSimulated,
		"text":         buildAlertTitle(env) + "\n" + formatDetailLines(env, "%s：%s"),
		"alert": map[string]any{
			"id":           env.Alert.ID,
			"severity":     env.Alert.Severity,
			"severity_lbl": env.SeverityText,
			"event_type":   env.Alert.EventType,
			"event_label":  env.EventLabel,
			"summary":      env.Alert.Summary,
			"channel_id":   env.Alert.ChannelID,
			"channel_name": env.ChannelName,
			"channel_addr": env.ChannelAddr,
			"actor_uid":    env.Alert.ActorUserID,
			"actor_name":   env.ActorName,
			"contact_id":   env.Alert.ContactID,
			"contact_name": env.ContactName,
			"contact_addr": env.ContactAddr,
			"created_at":   env.TriggeredAt.Format(time.RFC3339),
		},
	}

	rawBody, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	headers := map[string]string{
		"X-Sealo-Event":     evName,
		"X-Sealo-Timestamp": strconv.FormatInt(env.TriggeredAt.Unix(), 10),
	}
	if secret := strings.TrimSpace(n.Secret); secret != "" {
		mac := hmac.New(sha256.New, []byte(secret))
		_, _ = mac.Write(rawBody)
		headers["X-Sealo-Signature-256"] = "sha256=" + hex.EncodeToString(mac.Sum(nil))
	}

	status, respBody, err := postRawJSON(ctx, client, strings.TrimSpace(n.WebhookURL), rawBody, headers)
	if err != nil {
		return err
	}
	if status < 200 || status >= 300 {
		return formatHTTPError("自定义 Webhook", status, respBody)
	}
	return nil
}

func postJSON(ctx context.Context, client *http.Client, endpoint string, payload any, headers map[string]string) (int, []byte, error) {
	rawBody, err := json.Marshal(payload)
	if err != nil {
		return 0, nil, err
	}
	return postRawJSON(ctx, client, endpoint, rawBody, headers)
}

func postRawJSON(ctx context.Context, client *http.Client, endpoint string, rawBody []byte, headers map[string]string) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(rawBody))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}

	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("网络请求失败: %w", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	return resp.StatusCode, body, nil
}

func formatHTTPError(label string, status int, body []byte) error {
	snippet := strings.TrimSpace(string(body))
	if len([]rune(snippet)) > 160 {
		snippet = string([]rune(snippet)[:160]) + "..."
	}
	if snippet == "" {
		snippet = http.StatusText(status)
	}
	return fmt.Errorf("%s请求失败 (HTTP %d): %s", label, status, snippet)
}

func severityLabel(sev string) string {
	switch strings.ToLower(strings.TrimSpace(sev)) {
	case "critical":
		return "最高危 (Critical)"
	case "high":
		return "高危 (High)"
	default:
		return "合规预警 (Warn)"
	}
}

func eventTypeLabel(eventType string) string {
	switch strings.TrimSpace(eventType) {
	case "rogue_payment_blocked":
		return "工作台违规收款拦截"
	case "mobile_rogue_payment":
		return "手机端私发收款告警"
	case "device_kicked":
		return "关联设备被踢下线脱管"
	case "proxy_tripped":
		return "代理断线硬熔断"
	case "msg_revoked":
		return "防撤回黑匣子固证"
	case "ai_handoff_requested":
		return "AI 托管请求人工介入"
	case "":
		return "风控安全事件"
	default:
		return strings.TrimSpace(eventType)
	}
}

func buildAlertTitle(env AlertEnvelope) string {
	var b strings.Builder
	if env.IsTest {
		b.WriteString("[连通性测试] ")
	}
	if env.IsSimulated {
		b.WriteString("[演练沙盘] ")
	}
	b.WriteString("Sealo 风控警报 · ")
	b.WriteString(env.EventLabel)
	return b.String()
}

func buildDetailRows(env AlertEnvelope) []detailRow {
	rows := []detailRow{
		{Label: "所属企业", Value: env.CompanyName},
		{Label: "风险级别", Value: env.SeverityText},
		{Label: "事件类型", Value: env.EventLabel},
	}
	if env.ActorName != "" {
		rows = append(rows, detailRow{Label: "涉事坐席", Value: env.ActorName})
	}
	if env.ChannelName != "" {
		val := env.ChannelName
		if env.ChannelAddr != "" {
			val += " (" + env.ChannelAddr + ")"
		}
		rows = append(rows, detailRow{Label: "关联通道", Value: val})
	}
	if env.ContactName != "" || env.ContactAddr != "" {
		val := env.ContactName
		switch {
		case val != "" && env.ContactAddr != "":
			val += " (" + env.ContactAddr + ")"
		case val == "":
			val = env.ContactAddr
		}
		rows = append(rows, detailRow{Label: "关联客户", Value: val})
	}
	rows = append(rows,
		detailRow{Label: "触发时间", Value: env.TriggeredAt.Local().Format("2006-01-02 15:04:05")},
		detailRow{Label: "警报详情", Value: strings.TrimSpace(env.Alert.Summary)},
	)
	return rows
}

func formatDetailLines(env AlertEnvelope, pattern string) string {
	rows := buildDetailRows(env)
	lines := make([]string, 0, len(rows))
	for _, r := range rows {
		lines = append(lines, fmt.Sprintf(pattern, r.Label, r.Value))
	}
	return strings.Join(lines, "\n")
}

func formatMarkdownBody(env AlertEnvelope, wecomColored bool) string {
	title := buildAlertTitle(env)
	heading := "### " + title
	if wecomColored {
		color := "info"
		switch strings.ToLower(strings.TrimSpace(env.Alert.Severity)) {
		case "critical":
			color = "warning"
		case "high":
			color = "warning"
		}
		heading = fmt.Sprintf(`### <font color="%s">%s</font>`, color, title)
	}
	return heading + "\n" + formatDetailLines(env, "- **%s**：%s")
}
