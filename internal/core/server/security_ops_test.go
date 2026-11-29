package server_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gorilla/websocket"

	"github.com/sindinyellow/sealo/internal/config"
	"github.com/sindinyellow/sealo/internal/core/server"
	"github.com/sindinyellow/sealo/internal/model"
)

func setupSecurityTestServer(t *testing.T, allowedOrigins []string) (*server.Server, http.Handler, string) {
	t.Helper()
	tmpDir := t.TempDir()
	cfg := &config.Config{
		HTTPAddr:       ":0",
		DataDir:        tmpDir,
		DBDriver:       "sqlite",
		DBDSN:          filepath.Join(tmpDir, "sec_sealo.db"),
		WAStoreDSN:     filepath.Join(tmpDir, "sec_wa.db"),
		JWTSecret:      "security-test-secret-key-at-least-32-bytes!!",
		AllowedOrigins: allowedOrigins,
	}
	db, err := model.OpenDB(cfg.DBDriver, cfg.DBDSN)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = model.CloseDB(db) })

	srv := server.New(cfg, db)
	t.Cleanup(func() { _ = srv.Close() })
	r := srv.Router()

	initBody, _ := json.Marshal(map[string]string{
		"company_name": "Sealo Security Test",
		"username":     "boss",
		"display_name": "Boss",
		"password":     "CorrectPass123!",
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/bootstrap/init", bytes.NewReader(initBody))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("bootstrap failed: %d %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	return srv, r, resp.Token
}

func TestHealthEndpoints(t *testing.T) {
	_, r, _ := setupSecurityTestServer(t, nil)

	for _, path := range []string{"/healthz", "/api/v1/health"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 on %s, got %d: %s", path, rec.Code, rec.Body.String())
		}
		var body map[string]string
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		if body["status"] != "ok" || body["db"] != "ok" {
			t.Fatalf("unexpected health response on %s: %+v", path, body)
		}
	}
}

func TestCORSPolicyAndWSOrigin(t *testing.T) {
	_, r, token := setupSecurityTestServer(t, nil)

	// 1. Default allows loopback Vite dev server
	req := httptest.NewRequest(http.MethodOptions, "/api/v1/me", nil)
	req.Header.Set("Origin", "http://localhost:5173")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("expected 204 for localhost origin, got %d", rec.Code)
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "http://localhost:5173" {
		t.Fatalf("expected Access-Control-Allow-Origin=http://localhost:5173, got %q", got)
	}

	// 2. Default allows same-host origin
	req = httptest.NewRequest(http.MethodGet, "/api/v1/bootstrap/status", nil)
	req.Host = "crm.example.com"
	req.Header.Set("Origin", "https://crm.example.com")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "https://crm.example.com" {
		t.Fatalf("expected same-host CORS header, got %q", got)
	}

	// 3. Default rejects unknown third-party origin
	req = httptest.NewRequest(http.MethodOptions, "/api/v1/me", nil)
	req.Host = "crm.example.com"
	req.Header.Set("Origin", "https://evil.example.com")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for untrusted preflight origin, got %d", rec.Code)
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("expected empty Access-Control-Allow-Origin for untrusted origin, got %q", got)
	}

	// 4. WebSocket origin check rejects evil origin and allows configured origin
	_, rAllowlist, tokenAllow := setupSecurityTestServer(t, []string{"https://app.sealo.io"})
	ts := httptest.NewServer(rAllowlist)
	defer ts.Close()
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/api/v1/ws?token=" + tokenAllow

	evilHdr := http.Header{"Origin": []string{"https://evil.example.com"}}
	if conn, resp, err := websocket.DefaultDialer.Dial(wsURL, evilHdr); err == nil {
		_ = conn.Close()
		t.Fatalf("expected WebSocket dial from untrusted origin to fail")
	} else if resp != nil && resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 on untrusted WS origin, got %d", resp.StatusCode)
	}

	okHdr := http.Header{"Origin": []string{"https://app.sealo.io"}}
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, okHdr)
	if err != nil {
		t.Fatalf("expected WebSocket dial from allowlisted origin to succeed: %v", err)
	}
	_ = conn.Close()

	// Verify explicit allowlist blocks even localhost if not listed
	req = httptest.NewRequest(http.MethodOptions, "/api/v1/me", nil)
	req.Header.Set("Origin", "http://localhost:5173")
	rec = httptest.NewRecorder()
	rAllowlist.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when explicit allowlist excludes localhost, got %d", rec.Code)
	}
	_ = token
}

func TestQueryTokenPathRestriction(t *testing.T) {
	_, r, token := setupSecurityTestServer(t, nil)

	// 1. /api/v1/me must reject ?token= query param
	req := httptest.NewRequest(http.MethodGet, "/api/v1/me?token="+token, nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 when passing ?token= to /api/v1/me, got %d", rec.Code)
	}

	// 2. /api/v1/me with Authorization Bearer succeeds
	req = httptest.NewRequest(http.MethodGet, "/api/v1/me", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 with Bearer header, got %d", rec.Code)
	}

	// 3. /api/v1/media/* accepts ?token= (reaches handler -> 404 for nonexistent file, not 401)
	req = httptest.NewRequest(http.MethodGet, "/api/v1/media/nonexistent.png?token="+token, nil)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 (authenticated) on /api/v1/media with ?token=, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestLoginRateLimiter(t *testing.T) {
	_, r, _ := setupSecurityTestServer(t, nil)

	doLogin := func(username, password string) *httptest.ResponseRecorder {
		body, _ := json.Marshal(map[string]string{
			"username": username,
			"password": password,
		})
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.RemoteAddr = "203.0.113.10:12345"
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec
	}

	// First 10 wrong attempts return 401
	for i := 0; i < 10; i++ {
		rec := doLogin("boss", "wrong-pass")
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: expected 401, got %d", i+1, rec.Code)
		}
	}

	// 11th attempt is rate-limited with 429 + Retry-After
	rec := doLogin("boss", "CorrectPass123!")
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 on 11th attempt, got %d: %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Retry-After") == "" {
		t.Fatal("expected Retry-After header on 429 response")
	}

	// Different username from same IP still allowed until per-IP cap
	recOther := doLogin("otheruser", "wrong-pass")
	if recOther.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for different user below IP limit, got %d", recOther.Code)
	}
}
