package wa

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"go.mau.fi/whatsmeow"
	"golang.org/x/net/proxy"
)

// ValidateProxyURL checks that a non-empty proxy URL uses a supported scheme and host:port.
func ValidateProxyURL(raw string) (*url.URL, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return nil, fmt.Errorf("代理地址格式错误: %w", err)
	}
	scheme := strings.ToLower(u.Scheme)
	switch scheme {
	case "socks5", "socks5h", "http", "https":
	default:
		return nil, fmt.Errorf("仅支持 socks5:// 或 http(s):// 代理协议，当前为: %s", u.Scheme)
	}
	if u.Host == "" || u.Port() == "" {
		return nil, errors.New("代理地址必须包含完整 IP/域名与端口号（例如 socks5://user:pass@1.2.3.4:1080）")
	}
	return u, nil
}

// ProbeProxy performs a TCP reachability check against the bound proxy endpoint before allowing any WhatsApp socket activity.
// If this fails, Sealo trips the Hard Circuit Breaker and NEVER falls back to direct server IP connection.
func ProbeProxy(ctx context.Context, rawProxyURL string, timeout time.Duration) error {
	u, err := ValidateProxyURL(rawProxyURL)
	if err != nil {
		return err
	}
	if u == nil {
		return nil // Direct connection allowed when proxy is intentionally left blank
	}

	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	dialer := net.Dialer{Timeout: timeout}
	conn, err := dialer.DialContext(ctx, "tcp", u.Host)
	if err != nil {
		return fmt.Errorf("专属代理节点 (%s) 无法连通，已触发断线硬熔断保护: %w", u.Host, err)
	}
	_ = conn.Close()
	return nil
}

// BuildChannelHTTPClients constructs isolated WebSocket (HTTP/1.1 Upgrade) and Media HTTP clients.
// Why this is critical:
//  1. whatsmeow's built-in SetSOCKSProxy leaves ForceAttemptHTTP2=true and Proxy=ProxyFromEnvironment on Cloned DefaultTransport,
//     causing TLS ALPN to negotiate h2 with web.whatsapp.com/ws/chat when using custom DialContext, which breaks RFC 6455 Upgrade with "unexpected EOF".
//  2. Explicitly pinning TLS NextProtos to ["http/1.1"] and disabling ProxyFromEnvironment guarantees zero IP/env leak and 100% reliable SOCKS5/HTTP WebSocket handshakes.
func BuildChannelHTTPClients(rawProxyURL string) (wsClient *http.Client, mediaClient *http.Client, err error) {
	u, err := ValidateProxyURL(rawProxyURL)
	if err != nil {
		return nil, nil, err
	}

	baseDialer := &net.Dialer{
		Timeout:   20 * time.Second,
		KeepAlive: 30 * time.Second,
	}

	wsTr := (http.DefaultTransport.(*http.Transport)).Clone()
	wsTr.ForceAttemptHTTP2 = false
	wsTr.TLSNextProto = make(map[string]func(authority string, c *tls.Conn) http.RoundTripper)
	wsTr.TLSClientConfig = &tls.Config{
		MinVersion: tls.VersionTLS12,
		NextProtos: []string{"http/1.1"},
	}

	mediaTr := (http.DefaultTransport.(*http.Transport)).Clone()

	if u == nil {
		// Direct mode (respects standard env proxy if user set one, while still enforcing HTTP/1.1 for WS Upgrade)
		wsTr.DialContext = baseDialer.DialContext
		mediaTr.DialContext = baseDialer.DialContext
		return &http.Client{Transport: wrapBrowserHeaders(wsTr)}, &http.Client{Transport: wrapBrowserHeaders(mediaTr), Timeout: 180 * time.Second}, nil
	}

	// Strictly isolate from host environment variables: NEVER fall back or double-proxy!
	wsTr.Proxy = nil
	mediaTr.Proxy = nil

	scheme := strings.ToLower(u.Scheme)
	if scheme == "socks5h" {
		clone := *u
		clone.Scheme = "socks5"
		u = &clone
		scheme = "socks5"
	}

	switch scheme {
	case "socks5":
		// golang.org/x/net/proxy SOCKS5 dialer automatically sends domain names remotely (ATYP=0x03), preventing local DNS poisoning.
		px, err := proxy.FromURL(u, baseDialer)
		if err != nil {
			return nil, nil, fmt.Errorf("初始化 SOCKS5 代理拨号器失败: %w", err)
		}
		pxc, ok := px.(proxy.ContextDialer)
		if !ok {
			return nil, nil, errors.New("SOCKS5 代理拨号器不支持 ContextDialer")
		}
		wsTr.DialContext = pxc.DialContext
		mediaTr.DialContext = pxc.DialContext

	case "http", "https":
		proxyFunc := http.ProxyURL(u)
		wsTr.Proxy = proxyFunc
		wsTr.DialContext = baseDialer.DialContext
		wsTr.ProxyConnectHeader = http.Header{"User-Agent": {DefaultBrowserUserAgent}}
		mediaTr.Proxy = proxyFunc
		mediaTr.DialContext = baseDialer.DialContext
		mediaTr.ProxyConnectHeader = http.Header{"User-Agent": {DefaultBrowserUserAgent}}

	default:
		return nil, nil, fmt.Errorf("不支持的代理协议: %s", scheme)
	}

	return &http.Client{Transport: wrapBrowserHeaders(wsTr)}, &http.Client{Transport: wrapBrowserHeaders(mediaTr), Timeout: 180 * time.Second}, nil
}

type browserHeaderRoundTripper struct {
	base *http.Transport
}

func wrapBrowserHeaders(tr *http.Transport) http.RoundTripper {
	if tr == nil {
		return nil
	}
	return &browserHeaderRoundTripper{base: tr}
}

func unwrapHTTPTransport(rt http.RoundTripper) *http.Transport {
	switch t := rt.(type) {
	case *http.Transport:
		return t
	case *browserHeaderRoundTripper:
		return t.base
	default:
		return nil
	}
}

func (b *browserHeaderRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	r2 := req.Clone(req.Context())
	if r2.Header == nil {
		r2.Header = make(http.Header)
	}
	if r2.Header.Get("User-Agent") == "" {
		r2.Header.Set("User-Agent", DefaultBrowserUserAgent)
	}
	if r2.Header.Get("Accept-Language") == "" {
		r2.Header.Set("Accept-Language", DefaultBrowserAcceptLang)
	}
	return b.base.RoundTrip(r2)
}

func (b *browserHeaderRoundTripper) CloseIdleConnections() {
	if b.base != nil {
		b.base.CloseIdleConnections()
	}
}

// ConfigureClientTransport wires isolated WebSocket & Media transports onto a whatsmeow.Client.
func ConfigureClientTransport(cli *whatsmeow.Client, rawProxyURL string) error {
	wsClient, mediaClient, err := BuildChannelHTTPClients(rawProxyURL)
	if err != nil {
		return err
	}
	cli.SetPreLoginHTTPClient(wsClient)
	cli.SetWebsocketHTTPClient(wsClient)
	cli.SetMediaHTTPClient(mediaClient)
	return nil
}
