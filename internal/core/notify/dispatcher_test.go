package notify

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/sindinyellow/sealo/internal/model"
)

func sampleEnvelope(isTest bool) AlertEnvelope {
	chID := uint(3)
	actorID := uint(2)
	contactID := uint(9)
	return AlertEnvelope{
		CompanyName:  "Sealo Test Corp <Dev>",
		IsTest:       isTest,
		IsSimulated:  false,
		SeverityText: "最高危 (Critical)",
		EventLabel:   "手机端私发收款告警",
		ChannelName:  "销售小王工作号",
		ChannelAddr:  "+8613900001111",
		ActorName:    "王小明 (@xiaoming)",
		ContactName:  "Carlos <VIP & Co>",
		ContactAddr:  "+5511987651042",
		TriggeredAt:  time.Unix(1731715200, 0),
		Alert: model.RiskAlert{
			ID:          42,
			Severity:    "critical",
			EventType:   "mobile_rogue_payment",
			ChannelID:   &chID,
			ActorUserID: &actorID,
			ContactID:   &contactID,
			Summary:     "🚨 手机App私发违规收款告警：命中 T9zAbc...",
		},
	}
}

func TestSeverityMatches(t *testing.T) {
	cases := []struct {
		min   string
		alert string
		want  bool
	}{
		{"critical", "critical", true},
		{"critical", "high", false},
		{"critical", "warn", false},
		{"high", "critical", true},
		{"high", "high", true},
		{"high", "warn", false},
		{"all", "critical", true},
		{"all", "high", true},
		{"all", "warn", true},
	}
	for _, tc := range cases {
		if got := SeverityMatches(tc.min, tc.alert); got != tc.want {
			t.Fatalf("SeverityMatches(%q, %q) = %v, want %v", tc.min, tc.alert, got, tc.want)
		}
	}
}

func TestSendWeComSuccessAndError(t *testing.T) {
	var gotBody map[string]any
	okSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok"}`))
	}))
	defer okSrv.Close()

	n := model.AlertNotifier{
		Name:       "WeCom",
		Provider:   model.NotifierWeCom,
		WebhookURL: okSrv.URL,
	}
	if err := SendOne(context.Background(), n, sampleEnvelope(false)); err != nil {
		t.Fatalf("SendOne wecom failed: %v", err)
	}
	if gotBody["msgtype"] != "markdown" {
		t.Fatalf("expected markdown msgtype, got %v", gotBody["msgtype"])
	}
	mdMap, _ := gotBody["markdown"].(map[string]any)
	content, _ := mdMap["content"].(string)
	if !strings.Contains(content, "+5511987651042") || !strings.Contains(content, "Sealo 风控警报") {
		t.Fatalf("unexpected wecom markdown content: %s", content)
	}

	errSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"errcode":93000,"errmsg":"invalid webhook url"}`))
	}))
	defer errSrv.Close()

	n.WebhookURL = errSrv.URL
	if err := SendOne(context.Background(), n, sampleEnvelope(false)); err == nil || !strings.Contains(err.Error(), "93000") {
		t.Fatalf("expected errcode 93000 error, got %v", err)
	}
}

func TestSendFeishuSignatureAndCard(t *testing.T) {
	const feishuSecret = "feishu-sec-12345"
	var gotBody map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		_, _ = w.Write([]byte(`{"StatusCode":0,"StatusMessage":"success","code":0,"msg":"success"}`))
	}))
	defer srv.Close()

	n := model.AlertNotifier{
		Name:       "Feishu",
		Provider:   model.NotifierFeishu,
		WebhookURL: srv.URL,
		Secret:     feishuSecret,
	}
	if err := SendOne(context.Background(), n, sampleEnvelope(false)); err != nil {
		t.Fatalf("SendOne feishu failed: %v", err)
	}

	if gotBody["msg_type"] != "interactive" {
		t.Fatalf("expected interactive msg_type, got %v", gotBody["msg_type"])
	}
	tsStr, _ := gotBody["timestamp"].(string)
	if len(tsStr) != 10 {
		t.Fatalf("expected 10-digit Unix seconds timestamp, got %q", tsStr)
	}
	if _, err := strconv.ParseInt(tsStr, 10, 64); err != nil {
		t.Fatalf("invalid feishu timestamp %q: %v", tsStr, err)
	}

	mac := hmac.New(sha256.New, []byte(tsStr+"\n"+feishuSecret))
	_, _ = mac.Write([]byte{})
	expectedSign := base64.StdEncoding.EncodeToString(mac.Sum(nil))
	if gotBody["sign"] != expectedSign {
		t.Fatalf("feishu sign mismatch: got %v, want %s", gotBody["sign"], expectedSign)
	}

	errSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":19021,"msg":"sign match fail"}`))
	}))
	defer errSrv.Close()
	n.WebhookURL = errSrv.URL
	if err := SendOne(context.Background(), n, sampleEnvelope(false)); err == nil || !strings.Contains(err.Error(), "19021") {
		t.Fatalf("expected feishu code 19021 error, got %v", err)
	}
}

func TestSendDingTalkSignatureAndError(t *testing.T) {
	const dingSecret = "SEC998877665544"
	var gotTS, gotSign string
	var gotBody map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotTS = r.URL.Query().Get("timestamp")
		gotSign = r.URL.Query().Get("sign")
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok"}`))
	}))
	defer srv.Close()

	n := model.AlertNotifier{
		Name:       "DingTalk",
		Provider:   model.NotifierDingTalk,
		WebhookURL: srv.URL + "/robot/send?access_token=tok123",
		Secret:     dingSecret,
	}
	if err := SendOne(context.Background(), n, sampleEnvelope(false)); err != nil {
		t.Fatalf("SendOne dingtalk failed: %v", err)
	}

	if len(gotTS) != 13 {
		t.Fatalf("expected 13-digit ms timestamp, got %q", gotTS)
	}
	mac := hmac.New(sha256.New, []byte(dingSecret))
	_, _ = mac.Write([]byte(gotTS + "\n" + dingSecret))
	expectedSign := base64.StdEncoding.EncodeToString(mac.Sum(nil))
	if gotSign != expectedSign {
		t.Fatalf("dingtalk sign mismatch: got %q, want %q", gotSign, expectedSign)
	}
	if gotBody["msgtype"] != "markdown" {
		t.Fatalf("expected markdown msgtype, got %v", gotBody["msgtype"])
	}

	errSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"errcode":310000,"errmsg":"sign not match"}`))
	}))
	defer errSrv.Close()
	n.WebhookURL = errSrv.URL
	if err := SendOne(context.Background(), n, sampleEnvelope(false)); err == nil || !strings.Contains(err.Error(), "310000") {
		t.Fatalf("expected dingtalk errcode 310000 error, got %v", err)
	}
}

func TestSendGenericWebhookHMACSignature(t *testing.T) {
	const hookSecret = "webhook-hmac-key"
	var gotEvent, gotSig string
	var gotRaw []byte

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotEvent = r.Header.Get("X-Sealo-Event")
		gotSig = r.Header.Get("X-Sealo-Signature-256")
		gotRaw, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"accepted":true}`))
	}))
	defer srv.Close()

	n := model.AlertNotifier{
		Name:       "Custom Hook",
		Provider:   model.NotifierWebhook,
		WebhookURL: srv.URL,
		Secret:     hookSecret,
	}
	if err := SendOne(context.Background(), n, sampleEnvelope(false)); err != nil {
		t.Fatalf("SendOne webhook failed: %v", err)
	}
	if gotEvent != "alert.created" {
		t.Fatalf("expected X-Sealo-Event alert.created, got %q", gotEvent)
	}
	mac := hmac.New(sha256.New, []byte(hookSecret))
	_, _ = mac.Write(gotRaw)
	wantSig := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	if gotSig != wantSig {
		t.Fatalf("webhook signature mismatch: got %q, want %q", gotSig, wantSig)
	}
}
