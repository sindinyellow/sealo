package server_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/sindinyellow/sealo/internal/config"
	"github.com/sindinyellow/sealo/internal/core/server"
	"github.com/sindinyellow/sealo/internal/model"
)

func TestM1BootstrapUnlimitedSeatsAndChannels(t *testing.T) {
	tmpDir := t.TempDir()
	cfg := &config.Config{
		HTTPAddr:   ":0",
		DataDir:    tmpDir,
		DBDriver:   "sqlite",
		DBDSN:      filepath.Join(tmpDir, "test_sealo.db"),
		WAStoreDSN: filepath.Join(tmpDir, "test_wa.db"),
		JWTSecret:  "unit-test-secret-key-at-least-32-bytes!!",
	}

	db, err := model.OpenDB(cfg.DBDriver, cfg.DBDSN)
	if err != nil {
		t.Fatalf("open db failed: %v", err)
	}
	t.Cleanup(func() { _ = model.CloseDB(db) })

	srv := server.New(cfg, db)
	t.Cleanup(func() { _ = srv.Close() })
	r := srv.Router()

	// 1. Check initial uninitialized bootstrap status
	req := httptest.NewRequest(http.MethodGet, "/api/v1/bootstrap/status", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var statusResp map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &statusResp)
	if statusResp["initialized"] != false {
		t.Fatalf("expected initialized=false, got %v", statusResp["initialized"])
	}

	// 2. Complete Setup Wizard (Admin #1)
	initBody, _ := json.Marshal(map[string]string{
		"company_name": "深圳星海精密外贸",
		"username":     "boss",
		"display_name": "王总",
		"password":     "sealo123456",
	})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/bootstrap/init", bytes.NewReader(initBody))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("bootstrap init failed: %d %s", rec.Code, rec.Body.String())
	}
	var initResp struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &initResp)
	if initResp.Token == "" {
		t.Fatal("expected non-empty JWT token")
	}

	authHeader := "Bearer " + initResp.Token

	// 3. Create 5 additional agent seats (total 6 active seats) -> all must succeed without quota cap
	for i, uname := range []string{"agent1", "agent2", "agent3", "agent4", "agent5"} {
		uBody, _ := json.Marshal(map[string]string{
			"username":     uname,
			"display_name": uname,
			"password":     "pass123456",
			"role":         "agent",
		})
		req = httptest.NewRequest(http.MethodPost, "/api/v1/users", bytes.NewReader(uBody))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", authHeader)
		rec = httptest.NewRecorder()
		r.ServeHTTP(rec, req)

		if rec.Code != http.StatusCreated {
			t.Fatalf("seat #%d should succeed without limit, got %d: %s", i+2, rec.Code, rec.Body.String())
		}
	}

	// 4. Create 4 WhatsApp channels -> all must succeed without quota cap
	for i, cname := range []string{"主号1", "私号2", "主号3", "私号4"} {
		cBody, _ := json.Marshal(map[string]string{
			"name":       cname,
			"share_mode": "shared_main",
			"proxy_url":  "socks5://127.0.0.1:1080",
		})
		req = httptest.NewRequest(http.MethodPost, "/api/v1/channels", bytes.NewReader(cBody))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", authHeader)
		rec = httptest.NewRecorder()
		r.ServeHTTP(rec, req)

		if rec.Code != http.StatusCreated {
			t.Fatalf("channel #%d should succeed without limit, got %d: %s", i+1, rec.Code, rec.Body.String())
		}
	}
}

func TestUserAdminEditAndSelfProfileUpdate(t *testing.T) {
	tmpDir := t.TempDir()
	cfg := &config.Config{
		HTTPAddr:   ":0",
		DataDir:    tmpDir,
		DBDriver:   "sqlite",
		DBDSN:      filepath.Join(tmpDir, "test_sealo.db"),
		WAStoreDSN: filepath.Join(tmpDir, "test_wa.db"),
		JWTSecret:  "unit-test-secret-key-at-least-32-bytes!!",
	}

	db, err := model.OpenDB(cfg.DBDriver, cfg.DBDSN)
	if err != nil {
		t.Fatalf("open db failed: %v", err)
	}
	t.Cleanup(func() { _ = model.CloseDB(db) })

	srv := server.New(cfg, db)
	t.Cleanup(func() { _ = srv.Close() })
	r := srv.Router()

	doReq := func(method, path, token string, body any) *httptest.ResponseRecorder {
		var reader *bytes.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			reader = bytes.NewReader(b)
		} else {
			reader = bytes.NewReader(nil)
		}
		req := httptest.NewRequest(method, path, reader)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec
	}

	// 1. Bootstrap admin "boss" and create two agents "agent1" and "agent2"
	rec := doReq(http.MethodPost, "/api/v1/bootstrap/init", "", map[string]string{
		"company_name": "Test Corp",
		"username":     "boss",
		"display_name": "Boss",
		"password":     "boss123456",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("bootstrap init failed: %d %s", rec.Code, rec.Body.String())
	}
	var initResp struct {
		Token string     `json:"token"`
		User  model.User `json:"user"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &initResp)
	bossToken := initResp.Token
	bossID := initResp.User.ID

	rec = doReq(http.MethodPost, "/api/v1/users", bossToken, map[string]string{
		"username":     "agent1",
		"display_name": "Agent One",
		"password":     "pass123456",
		"role":         "agent",
		"group_name":   "Group A",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create agent1 failed: %d %s", rec.Code, rec.Body.String())
	}
	var u1Resp struct {
		User model.User `json:"user"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &u1Resp)
	agent1ID := u1Resp.User.ID

	rec = doReq(http.MethodPost, "/api/v1/users", bossToken, map[string]string{
		"username":     "agent2",
		"display_name": "Agent Two",
		"password":     "pass123456",
		"role":         "agent",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create agent2 failed: %d %s", rec.Code, rec.Body.String())
	}
	var u2Resp struct {
		User model.User `json:"user"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &u2Resp)
	agent2ID := u2Resp.User.ID

	// 2. Admin edits agent1: username, display_name, group_name, role, password
	rec = doReq(http.MethodPatch, fmt.Sprintf("/api/v1/users/%d", agent1ID), bossToken, map[string]any{
		"username":     "agent1_new",
		"display_name": "Agent One Renamed",
		"group_name":   "VIP Group",
		"role":         "admin",
		"password":     "newpass123",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("admin update agent1 failed: %d %s", rec.Code, rec.Body.String())
	}
	var updatedU1 struct {
		User model.User `json:"user"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &updatedU1)
	if updatedU1.User.Username != "agent1_new" || updatedU1.User.DisplayName != "Agent One Renamed" || updatedU1.User.GroupName != "VIP Group" || updatedU1.User.Role != model.RoleAdmin {
		t.Fatalf("unexpected updated user fields: %+v", updatedU1.User)
	}

	// Verify new username + new password login succeeds, old username / old password fail
	rec = doReq(http.MethodPost, "/api/v1/auth/login", "", map[string]string{
		"username": "agent1_new",
		"password": "newpass123",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("login with new credentials failed: %d %s", rec.Code, rec.Body.String())
	}
	rec = doReq(http.MethodPost, "/api/v1/auth/login", "", map[string]string{
		"username": "agent1",
		"password": "newpass123",
	})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("login with old username should fail with 401, got %d", rec.Code)
	}
	rec = doReq(http.MethodPost, "/api/v1/auth/login", "", map[string]string{
		"username": "agent1_new",
		"password": "pass123456",
	})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("login with old password should fail with 401, got %d", rec.Code)
	}

	// 3. Duplicate username conflict check
	rec = doReq(http.MethodPatch, fmt.Sprintf("/api/v1/users/%d", agent2ID), bossToken, map[string]string{
		"username": "boss",
	})
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 conflict renaming to boss, got %d: %s", rec.Code, rec.Body.String())
	}
	rec = doReq(http.MethodPatch, fmt.Sprintf("/api/v1/users/%d", agent2ID), bossToken, map[string]string{
		"username": "agent1_new",
	})
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 conflict renaming to agent1_new, got %d: %s", rec.Code, rec.Body.String())
	}

	// 4. Admin self-protection checks
	rec = doReq(http.MethodPatch, fmt.Sprintf("/api/v1/users/%d", bossID), bossToken, map[string]string{
		"role": "agent",
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when boss downgrades self, got %d: %s", rec.Code, rec.Body.String())
	}
	rec = doReq(http.MethodPatch, fmt.Sprintf("/api/v1/users/%d", bossID), bossToken, map[string]any{
		"is_active": false,
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when boss deactivates self, got %d: %s", rec.Code, rec.Body.String())
	}

	// 5. Regular agent permission isolation and self profile update
	rec = doReq(http.MethodPost, "/api/v1/auth/login", "", map[string]string{
		"username": "agent2",
		"password": "pass123456",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("agent2 login failed: %d %s", rec.Code, rec.Body.String())
	}
	var a2Login struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &a2Login)
	agent2Token := a2Login.Token

	// Forbidden to call admin endpoint
	rec = doReq(http.MethodPatch, fmt.Sprintf("/api/v1/users/%d", bossID), agent2Token, map[string]string{
		"display_name": "Hacked",
	})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for agent calling /users/:id, got %d: %s", rec.Code, rec.Body.String())
	}

	// Self display_name update succeeds
	rec = doReq(http.MethodPatch, "/api/v1/me", agent2Token, map[string]string{
		"display_name": "Agent Two Self Edited",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for self display_name update, got %d: %s", rec.Code, rec.Body.String())
	}
	var meResp struct {
		User model.User `json:"user"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &meResp)
	if meResp.User.DisplayName != "Agent Two Self Edited" {
		t.Fatalf("expected updated display_name, got %q", meResp.User.DisplayName)
	}

	// Wrong current_password rejected
	rec = doReq(http.MethodPatch, "/api/v1/me", agent2Token, map[string]string{
		"current_password": "wrongpassword",
		"new_password":     "agent2newpass",
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for wrong current_password, got %d: %s", rec.Code, rec.Body.String())
	}

	// Valid current_password + new_password succeeds and allows login
	rec = doReq(http.MethodPatch, "/api/v1/me", agent2Token, map[string]string{
		"current_password": "pass123456",
		"new_password":     "agent2newpass",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid password change, got %d: %s", rec.Code, rec.Body.String())
	}
	rec = doReq(http.MethodPost, "/api/v1/auth/login", "", map[string]string{
		"username": "agent2",
		"password": "agent2newpass",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("expected login with updated self password to succeed, got %d: %s", rec.Code, rec.Body.String())
	}
}
