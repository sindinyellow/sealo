package server_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sindinyellow/sealo/internal/config"
	"github.com/sindinyellow/sealo/internal/core/server"
	"github.com/sindinyellow/sealo/internal/model"
)

func TestM5TagsMediaUploadAndDashboard(t *testing.T) {
	tmpDir := t.TempDir()
	cfg := &config.Config{
		HTTPAddr:   ":0",
		DataDir:    tmpDir,
		DBDriver:   "sqlite",
		DBDSN:      filepath.Join(tmpDir, "m5_sealo.db"),
		WAStoreDSN: filepath.Join(tmpDir, "m5_wa.db"),
		JWTSecret:  "m5-test-secret-key-at-least-32-bytes!!",
	}

	db, err := model.OpenDB(cfg.DBDriver, cfg.DBDSN)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = model.CloseDB(db) })

	srv := server.New(cfg, db)
	t.Cleanup(func() { _ = srv.Close() })
	r := srv.Router()

	// 1. Bootstrap workspace
	initBody, _ := json.Marshal(map[string]string{
		"company_name": "远航外贸集团",
		"username":     "boss",
		"display_name": "林总",
		"password":     "boss123456",
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/bootstrap/init", bytes.NewReader(initBody))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("bootstrap failed: %d %s", rec.Code, rec.Body.String())
	}
	var initResp struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &initResp)
	authHeader := "Bearer " + initResp.Token

	// 2. Enable opt-in Sandbox Simulation Mode, then trigger inbound simulation
	enableSimBody, _ := json.Marshal(map[string]bool{"enable_sandbox_sim": true})
	req = httptest.NewRequest(http.MethodPut, "/api/v1/settings", bytes.NewReader(enableSimBody))
	req.Header.Set("Authorization", authHeader)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("enable sandbox sim failed: %d %s", rec.Code, rec.Body.String())
	}

	simBody, _ := json.Marshal(map[string]string{"action": "inbound_main_pn"})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/sim/scenario", bytes.NewReader(simBody))
	req.Header.Set("Authorization", authHeader)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("sim inbound failed: %d %s", rec.Code, rec.Body.String())
	}

	var contact model.Contact
	if err := db.First(&contact).Error; err != nil {
		t.Fatalf("find contact: %v", err)
	}
	var ch model.WAChannel
	if err := db.Where("device_note = ?", "SIMULATED").First(&ch).Error; err != nil {
		t.Fatalf("find sim channel: %v", err)
	}

	// 3. Patch contact tags (pure dictionary mode), notes, and alias display_name
	invalidTagBody, _ := json.Marshal(map[string]any{
		"tags": []string{"未入库野生标签"},
	})
	req = httptest.NewRequest(http.MethodPatch, fmt.Sprintf("/api/v1/contacts/%d", contact.ID), bytes.NewReader(invalidTagBody))
	req.Header.Set("Authorization", authHeader)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for non-dictionary tag, got %d %s", rec.Code, rec.Body.String())
	}

	patchBody, _ := json.Marshal(map[string]any{
		"display_name": "Carlos · 圣保罗批发商",
		"notes":        "主营建材五金，月采购预算 $35,000，周五跟进 PI",
		"tags":         []string{"重点客户", "老客复购", "重点客户", " 高意向 "},
	})
	req = httptest.NewRequest(http.MethodPatch, fmt.Sprintf("/api/v1/contacts/%d", contact.ID), bytes.NewReader(patchBody))
	req.Header.Set("Authorization", authHeader)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("patch contact tags failed: %d %s", rec.Code, rec.Body.String())
	}

	// Verify GET /api/v1/contacts returns deduplicated tags & updated notes
	req = httptest.NewRequest(http.MethodGet, "/api/v1/contacts", nil)
	req.Header.Set("Authorization", authHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("list contacts failed: %d", rec.Code)
	}
	var listResp struct {
		Contacts []struct {
			DisplayName string   `json:"display_name"`
			Notes       string   `json:"notes"`
			Tags        []string `json:"tags"`
		} `json:"contacts"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &listResp)
	if len(listResp.Contacts) != 1 || len(listResp.Contacts[0].Tags) != 3 {
		t.Fatalf("unexpected tags after dedup: %+v", listResp.Contacts)
	}
	if listResp.Contacts[0].DisplayName != "Carlos · 圣保罗批发商" {
		t.Fatalf("unexpected display name: %s", listResp.Contacts[0].DisplayName)
	}

	// 4. Upload a PNG image attachment + caption via POST /api/v1/contacts/:id/media
	var mpBuf bytes.Buffer
	mw := multipart.NewWriter(&mpBuf)
	_ = mw.WriteField("channel_id", fmt.Sprintf("%d", ch.ID))
	_ = mw.WriteField("caption", "這是 X200 样品实拍图")
	_ = mw.WriteField("auto_translate", "true")
	_ = mw.WriteField("target_lang", "Portuguese")
	fw, _ := mw.CreateFormFile("file", "sample_x200.png")
	_, _ = fw.Write([]byte("\x89PNG\r\n\x1a\nfake-png-payload"))
	_ = mw.Close()

	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/contacts/%d/media", contact.ID), &mpBuf)
	req.Header.Set("Authorization", authHeader)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload image failed: %d %s", rec.Code, rec.Body.String())
	}
	var mediaResp struct {
		Message model.Message `json:"message"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &mediaResp)
	if mediaResp.Message.MsgType != "image" || mediaResp.Message.MediaURL == "" {
		t.Fatalf("unexpected uploaded message: %+v", mediaResp.Message)
	}

	// 5. Fetch media via ?token= query parameter (as browser <img> / <a> does)
	req = httptest.NewRequest(http.MethodGet, mediaResp.Message.MediaURL+"?token="+initResp.Token, nil)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte("fake-png-payload")) {
		t.Fatalf("serve media failed: %d", rec.Code)
	}

	// 6. Verify Boss Operations & Risk Dashboard isolates unarchived visitors vs archived CRM customers
	req = httptest.NewRequest(http.MethodGet, "/api/v1/dashboard/overview", nil)
	req.Header.Set("Authorization", authHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("dashboard overview (before archive) failed: %d %s", rec.Code, rec.Body.String())
	}
	var dashBefore struct {
		KPIs struct {
			TotalContacts    int64 `json:"total_contacts"`
			TodayNewContacts int64 `json:"today_new_contacts"`
		} `json:"kpis"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &dashBefore)
	if dashBefore.KPIs.TotalContacts != 0 || dashBefore.KPIs.TodayNewContacts < 1 {
		t.Fatalf("expected unarchived visitor to NOT inflate total_contacts (got total=%d today_in=%d)", dashBefore.KPIs.TotalContacts, dashBefore.KPIs.TodayNewContacts)
	}

	// Formally enroll the simulated buyer into CRM archive, then verify Dashboard counts it
	enrollBody, _ := json.Marshal(map[string]any{"archived": true})
	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/contacts/%d/crm-archive", contact.ID), bytes.NewReader(enrollBody))
	req.Header.Set("Authorization", authHeader)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("enroll contact into CRM failed: %d %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/dashboard/overview", nil)
	req.Header.Set("Authorization", authHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("dashboard overview failed: %d %s", rec.Code, rec.Body.String())
	}
	var dashResp struct {
		KPIs struct {
			TotalContacts int64 `json:"total_contacts"`
		} `json:"kpis"`
		Trend7d        []any `json:"trend_7d"`
		StageBreakdown []any `json:"stage_breakdown"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &dashResp)
	if dashResp.KPIs.TotalContacts < 1 || len(dashResp.Trend7d) != 7 || len(dashResp.StageBreakdown) != 6 {
		t.Fatalf("unexpected dashboard payload: %+v", dashResp)
	}

	// 7. Verify Customizable Stage & Tag Dictionaries + Orphan Stage Auto-Migration
	req = httptest.NewRequest(http.MethodGet, "/api/v1/dictionaries", nil)
	req.Header.Set("Authorization", authHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("get dictionaries failed: %d %s", rec.Code, rec.Body.String())
	}
	var dictResp struct {
		Stages []model.StageDictItem `json:"stages"`
		Tags   []model.TagDictItem   `json:"tags"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &dictResp)
	if len(dictResp.Stages) != 6 || len(dictResp.Tags) != 8 {
		t.Fatalf("unexpected default dictionaries: %+v", dictResp)
	}

	// Update custom stages including a custom "deposit_paid" stage categorized as "won"
	customStagesBody, _ := json.Marshal(map[string]any{
		"stages": []map[string]any{
			{"key": "new_lead", "label": "首响破冰", "color": "blue", "category": "active", "is_default": true},
			{"key": "", "label": "寄样确认中", "color": "amber", "category": "active", "is_default": false},
			{"key": "deposit_paid", "label": "已收定金排产", "color": "emerald", "category": "won", "is_default": false},
			{"key": "lost", "label": "无效归档", "color": "slate", "category": "lost", "is_default": false},
		},
	})
	req = httptest.NewRequest(http.MethodPut, "/api/v1/dictionaries/stages", bytes.NewReader(customStagesBody))
	req.Header.Set("Authorization", authHeader)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("update stage dictionary failed: %d %s", rec.Code, rec.Body.String())
	}
	// Contact previously had stage "following", which was removed -> must auto-migrate to "new_lead"
	var migratedContact model.Contact
	_ = db.First(&migratedContact, contact.ID).Error
	if migratedContact.Stage != "new_lead" {
		t.Fatalf("expected orphaned contact stage to migrate to new_lead, got %s", migratedContact.Stage)
	}

	// Move contact to custom won-category stage "deposit_paid" and verify Dashboard KPI counts it as Won!
	stagePatch, _ := json.Marshal(map[string]any{"stage": "deposit_paid"})
	req = httptest.NewRequest(http.MethodPatch, fmt.Sprintf("/api/v1/contacts/%d", contact.ID), bytes.NewReader(stagePatch))
	req.Header.Set("Authorization", authHeader)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("patch custom stage failed: %d %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/dashboard/overview", nil)
	req.Header.Set("Authorization", authHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	var customDash struct {
		KPIs struct {
			WonContacts int64 `json:"won_contacts"`
		} `json:"kpis"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &customDash)
	if customDash.KPIs.WonContacts != 1 {
		t.Fatalf("expected won_contacts=1 for custom won stage deposit_paid, got %+v", customDash)
	}

	// Update custom quick tags dictionary
	customTagsBody, _ := json.Marshal(map[string]any{
		"tags": []map[string]any{
			{"label": "KA连锁商超", "color": "indigo"},
			{"label": "OEM贴牌大客", "color": "emerald"},
			{"label": "KA连锁商超", "color": "rose"},
		},
	})
	req = httptest.NewRequest(http.MethodPut, "/api/v1/dictionaries/tags", bytes.NewReader(customTagsBody))
	req.Header.Set("Authorization", authHeader)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("update tag dictionary failed: %d %s", rec.Code, rec.Body.String())
	}
	var updatedTagsResp struct {
		Tags []model.TagDictItem `json:"tags"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &updatedTagsResp)
	if len(updatedTagsResp.Tags) != 2 {
		t.Fatalf("expected 2 deduplicated custom tags, got %+v", updatedTagsResp.Tags)
	}

	// 8. Verify cached WhatsApp customer avatar serving + Agent row-level RBAC
	avatarFile := filepath.Join(tmpDir, "media", fmt.Sprintf("avatar_%d_pic99.jpg", contact.ID))
	_ = os.MkdirAll(filepath.Dir(avatarFile), 0o755)
	_ = os.WriteFile(avatarFile, []byte("\xff\xd8\xff\xe0fake-wa-avatar"), 0o644)
	avatarRelURL := fmt.Sprintf("/api/v1/media/avatar_%d_pic99.jpg", contact.ID)
	_ = db.Model(&model.Contact{}).Where("id = ?", contact.ID).Update("avatar_url", avatarRelURL).Error

	// Admin can fetch customer avatar
	req = httptest.NewRequest(http.MethodGet, avatarRelURL+"?token="+initResp.Token, nil)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte("fake-wa-avatar")) {
		t.Fatalf("admin fetch avatar failed: %d", rec.Code)
	}

	// Create two agents: agent1 owns contact, agent2 does not
	for _, ag := range []string{"agent1", "agent2"} {
		uBody, _ := json.Marshal(map[string]string{
			"username":     ag,
			"display_name": ag,
			"password":     "agent123456",
			"role":         "agent",
		})
		uReq := httptest.NewRequest(http.MethodPost, "/api/v1/users", bytes.NewReader(uBody))
		uReq.Header.Set("Authorization", authHeader)
		uReq.Header.Set("Content-Type", "application/json")
		uRec := httptest.NewRecorder()
		r.ServeHTTP(uRec, uReq)
	}
	var agent1, agent2 model.User
	_ = db.Where("username = ?", "agent1").First(&agent1).Error
	_ = db.Where("username = ?", "agent2").First(&agent2).Error
	_ = db.Model(&model.Contact{}).Where("id = ?", contact.ID).Update("owner_user_id", agent1.ID).Error

	loginToken := func(uname string) string {
		lb, _ := json.Marshal(map[string]string{"username": uname, "password": "agent123456"})
		lr := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(lb))
		lr.Header.Set("Content-Type", "application/json")
		lw := httptest.NewRecorder()
		r.ServeHTTP(lw, lr)
		var out struct {
			Token string `json:"token"`
		}
		_ = json.Unmarshal(lw.Body.Bytes(), &out)
		return out.Token
	}

	tok1 := loginToken("agent1")
	tok2 := loginToken("agent2")

	// Owner agent1 gets 200 OK
	req = httptest.NewRequest(http.MethodGet, avatarRelURL+"?token="+tok1, nil)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected owner agent1 to access customer avatar, got %d", rec.Code)
	}

	// Non-owner agent2 gets 403 Forbidden
	req = httptest.NewRequest(http.MethodGet, avatarRelURL+"?token="+tok2, nil)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected non-owner agent2 to get 403 on colleague customer avatar, got %d", rec.Code)
	}
}

func TestM5AnyFileTypeVideoAudioAndMediaSecurity(t *testing.T) {
	tmpDir := t.TempDir()
	cfg := &config.Config{
		HTTPAddr:   ":0",
		DataDir:    tmpDir,
		DBDriver:   "sqlite",
		DBDSN:      filepath.Join(tmpDir, "m5_media_sealo.db"),
		WAStoreDSN: filepath.Join(tmpDir, "m5_media_wa.db"),
		JWTSecret:  "m5-media-test-secret-at-least-32-bytes!",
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
		"company_name": "全格式媒体测试集团",
		"username":     "boss",
		"display_name": "测试老板",
		"password":     "boss123456",
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/bootstrap/init", bytes.NewReader(initBody))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("bootstrap failed: %d %s", rec.Code, rec.Body.String())
	}
	var initResp struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &initResp)
	authHeader := "Bearer " + initResp.Token

	enableSimBody, _ := json.Marshal(map[string]bool{"enable_sandbox_sim": true})
	req = httptest.NewRequest(http.MethodPut, "/api/v1/settings", bytes.NewReader(enableSimBody))
	req.Header.Set("Authorization", authHeader)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("enable sandbox sim failed: %d %s", rec.Code, rec.Body.String())
	}

	simBody, _ := json.Marshal(map[string]string{"action": "inbound_main_pn"})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/sim/scenario", bytes.NewReader(simBody))
	req.Header.Set("Authorization", authHeader)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("sim inbound failed: %d %s", rec.Code, rec.Body.String())
	}

	var contact model.Contact
	if err := db.First(&contact).Error; err != nil {
		t.Fatalf("find contact: %v", err)
	}
	var ch model.WAChannel
	if err := db.Where("device_note = ?", "SIMULATED").First(&ch).Error; err != nil {
		t.Fatalf("find sim channel: %v", err)
	}

	uploadContactMedia := func(filename string, payload []byte) model.Message {
		t.Helper()
		var mpBuf bytes.Buffer
		mw := multipart.NewWriter(&mpBuf)
		_ = mw.WriteField("channel_id", fmt.Sprintf("%d", ch.ID))
		fw, _ := mw.CreateFormFile("file", filename)
		_, _ = fw.Write(payload)
		_ = mw.Close()

		uReq := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/contacts/%d/media", contact.ID), &mpBuf)
		uReq.Header.Set("Authorization", authHeader)
		uReq.Header.Set("Content-Type", mw.FormDataContentType())
		uRec := httptest.NewRecorder()
		r.ServeHTTP(uRec, uReq)
		if uRec.Code != http.StatusCreated {
			t.Fatalf("upload %s failed: %d %s", filename, uRec.Code, uRec.Body.String())
		}
		var out struct {
			Message model.Message `json:"message"`
		}
		_ = json.Unmarshal(uRec.Body.Bytes(), &out)
		return out.Message
	}

	// 1. Arbitrary document extensions (including rare/custom/extensionless) must succeed as document
	for _, fname := range []string{"catalog.rar", "bracket_v2.dwg", "firmware.custom", "README"} {
		msg := uploadContactMedia(fname, []byte("arbitrary-binary-payload-"+fname))
		if msg.MsgType != "document" || msg.MediaURL == "" {
			t.Fatalf("expected %s to be stored as document, got msg_type=%q url=%q", fname, msg.MsgType, msg.MediaURL)
		}
	}

	// 2. MP4 video -> msg_type=video and serves inline with video/mp4
	vidMsg := uploadContactMedia("sample_demo.mp4", []byte("\x00\x00\x00\x18ftypmp42fake-video"))
	if vidMsg.MsgType != "video" || vidMsg.MediaURL == "" {
		t.Fatalf("expected mp4 to be msg_type=video, got %+v", vidMsg)
	}
	req = httptest.NewRequest(http.MethodGet, vidMsg.MediaURL+"?token="+initResp.Token, nil)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("serve mp4 failed: %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "video/mp4") {
		t.Fatalf("expected video/mp4 Content-Type, got %q", ct)
	}
	if cd := rec.Header().Get("Content-Disposition"); cd != "" {
		t.Fatalf("expected mp4 inline serving without attachment Content-Disposition, got %q", cd)
	}

	// 3. MP3 audio -> msg_type=audio
	audMsg := uploadContactMedia("voice_intro.mp3", []byte("ID3fake-mp3-payload"))
	if audMsg.MsgType != "audio" || audMsg.MediaURL == "" {
		t.Fatalf("expected mp3 to be msg_type=audio, got %+v", audMsg)
	}

	// 4. Active web script files (.html / .svg) upload as document, but serve safely as attachment octet-stream
	for _, tc := range []struct {
		name string
		body string
	}{
		{name: "xss.html", body: "<html><script>alert(1)</script></html>"},
		{name: "icon.svg", body: `<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"/>`},
	} {
		msg := uploadContactMedia(tc.name, []byte(tc.body))
		if msg.MsgType != "document" {
			t.Fatalf("expected %s to classify as document, got %q", tc.name, msg.MsgType)
		}
		gReq := httptest.NewRequest(http.MethodGet, msg.MediaURL+"?token="+initResp.Token, nil)
		gRec := httptest.NewRecorder()
		r.ServeHTTP(gRec, gReq)
		if gRec.Code != http.StatusOK {
			t.Fatalf("serve %s failed: %d", tc.name, gRec.Code)
		}
		if ct := gRec.Header().Get("Content-Type"); ct != "application/octet-stream" {
			t.Fatalf("expected %s to serve as application/octet-stream, got %q", tc.name, ct)
		}
		if cd := gRec.Header().Get("Content-Disposition"); !strings.Contains(cd, "attachment") {
			t.Fatalf("expected %s to include attachment Content-Disposition, got %q", tc.name, cd)
		}
		if nosniff := gRec.Header().Get("X-Content-Type-Options"); nosniff != "nosniff" {
			t.Fatalf("expected X-Content-Type-Options=nosniff, got %q", nosniff)
		}
	}

	// 5. User avatar upload must STILL reject non-image formats (.mp4 / .html)
	for _, badAvatar := range []string{"clip.mp4", "page.html"} {
		var avBuf bytes.Buffer
		aw := multipart.NewWriter(&avBuf)
		afw, _ := aw.CreateFormFile("file", badAvatar)
		_, _ = afw.Write([]byte("not-an-image"))
		_ = aw.Close()

		aReq := httptest.NewRequest(http.MethodPost, "/api/v1/me/avatar", &avBuf)
		aReq.Header.Set("Authorization", authHeader)
		aReq.Header.Set("Content-Type", aw.FormDataContentType())
		aRec := httptest.NewRecorder()
		r.ServeHTTP(aRec, aReq)
		if aRec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 when uploading %s as avatar, got %d %s", badAvatar, aRec.Code, aRec.Body.String())
		}
	}
}
