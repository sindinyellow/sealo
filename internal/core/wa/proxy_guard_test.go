package wa

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go.mau.fi/whatsmeow/proto/waCompanionReg"
	"go.mau.fi/whatsmeow/proto/waWa6"
	"go.mau.fi/whatsmeow/store"
)

func TestBuildChannelHTTPClients_ForcesHTTP11AndIsolatesProxy(t *testing.T) {
	cases := []string{
		"",
		"socks5://127.0.0.1:10808",
		"socks5h://user:pass@127.0.0.1:10808",
		"http://127.0.0.1:10808",
	}

	for _, raw := range cases {
		wsCli, mediaCli, err := BuildChannelHTTPClients(raw)
		if err != nil {
			t.Fatalf("BuildChannelHTTPClients(%q) unexpected error: %v", raw, err)
		}
		wsTr := unwrapHTTPTransport(wsCli.Transport)
		if wsTr == nil {
			t.Fatalf("expected wrapped *http.Transport for wsCli, got %T", wsCli.Transport)
		}
		if wsTr.ForceAttemptHTTP2 {
			t.Fatalf("wsTr.ForceAttemptHTTP2 must be false for %q to allow RFC 6455 Upgrade", raw)
		}
		if wsTr.TLSClientConfig == nil || len(wsTr.TLSClientConfig.NextProtos) != 1 || wsTr.TLSClientConfig.NextProtos[0] != "http/1.1" {
			t.Fatalf("wsTr.TLSClientConfig.NextProtos must be [\"http/1.1\"], got %+v", wsTr.TLSClientConfig)
		}

		mediaTr := unwrapHTTPTransport(mediaCli.Transport)
		if mediaTr == nil {
			t.Fatalf("expected wrapped *http.Transport for mediaCli, got %T", mediaCli.Transport)
		}
		if raw != "" && strings.HasPrefix(raw, "socks5") {
			if wsTr.Proxy != nil || mediaTr.Proxy != nil {
				t.Fatalf("SOCKS5 transport must clear ProxyFromEnvironment to avoid env proxy collision")
			}
		}
		if strings.HasPrefix(raw, "http://") {
			if got := wsTr.ProxyConnectHeader.Get("User-Agent"); got != DefaultBrowserUserAgent {
				t.Fatalf("expected ProxyConnectHeader User-Agent %q, got %q", DefaultBrowserUserAgent, got)
			}
			if got := mediaTr.ProxyConnectHeader.Get("User-Agent"); got != DefaultBrowserUserAgent {
				t.Fatalf("expected media ProxyConnectHeader User-Agent %q, got %q", DefaultBrowserUserAgent, got)
			}
		}
	}
}

func TestBuildChannelHTTPClients_InjectsBrowserHeaders(t *testing.T) {
	var seenUA, seenLang string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenUA = r.Header.Get("User-Agent")
		seenLang = r.Header.Get("Accept-Language")
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	wsCli, mediaCli, err := BuildChannelHTTPClients("")
	if err != nil {
		t.Fatalf("BuildChannelHTTPClients failed: %v", err)
	}

	for name, cli := range map[string]*http.Client{"wsCli": wsCli, "mediaCli": mediaCli} {
		seenUA, seenLang = "", ""
		resp, err := cli.Get(srv.URL)
		if err != nil {
			t.Fatalf("%s GET failed: %v", name, err)
		}
		_ = resp.Body.Close()

		if seenUA != DefaultBrowserUserAgent {
			t.Fatalf("%s expected User-Agent %q, got %q", name, DefaultBrowserUserAgent, seenUA)
		}
		if strings.Contains(seenUA, "Go-http-client") {
			t.Fatalf("%s User-Agent leaked Go default string: %q", name, seenUA)
		}
		if seenLang != DefaultBrowserAcceptLang {
			t.Fatalf("%s expected Accept-Language %q, got %q", name, DefaultBrowserAcceptLang, seenLang)
		}
	}
}

func TestConfigureBrowserFingerprint(t *testing.T) {
	applyBrowserFingerprint()
	ConfigureBrowserFingerprint()

	if got := store.DeviceProps.GetOs(); got != "Windows" {
		t.Fatalf("expected DeviceProps.Os == \"Windows\", got %q", got)
	}
	if got := store.DeviceProps.GetPlatformType(); got != waCompanionReg.DeviceProps_CHROME {
		t.Fatalf("expected DeviceProps.PlatformType == CHROME, got %v", got)
	}
	if ver := store.DeviceProps.GetVersion(); ver == nil || ver.GetPrimary() != 10 || ver.GetSecondary() != 0 || ver.GetTertiary() != 0 {
		t.Fatalf("expected DeviceProps.Version == 10.0.0, got %+v", ver)
	}
	if got := store.BaseClientPayload.GetUserAgent().GetOsVersion(); got != "10.0.0" {
		t.Fatalf("expected UserAgent.OsVersion == \"10.0.0\", got %q", got)
	}
	if got := store.BaseClientPayload.GetUserAgent().GetOsBuildNumber(); got != "10.0.0" {
		t.Fatalf("expected UserAgent.OsBuildNumber == \"10.0.0\", got %q", got)
	}
	if got := store.BaseClientPayload.GetWebInfo().GetWebSubPlatform(); got != waWa6.ClientPayload_WebInfo_WEB_BROWSER {
		t.Fatalf("expected WebSubPlatform == WEB_BROWSER, got %v", got)
	}
}

func TestProbeProxy_TripsOnDeadPort(t *testing.T) {
	err := ProbeProxy(context.Background(), "socks5://127.0.0.1:59999", 300*time.Millisecond)
	if err == nil {
		t.Fatal("expected ProbeProxy to fail on closed loopback port")
	}
}
