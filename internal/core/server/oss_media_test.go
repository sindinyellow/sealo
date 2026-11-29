package server_test

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sindinyellow/sealo/internal/config"
	"github.com/sindinyellow/sealo/internal/core/server"
	"github.com/sindinyellow/sealo/internal/model"
)

type testOSSServer struct {
	srv      *httptest.Server
	bucket   string
	akID     string
	akSecret string
	mu       sync.RWMutex
	objects  map[string][]byte
}

func newTestOSSServer(t *testing.T, bucket, akID, akSecret string) *testOSSServer {
	t.Helper()
	m := &testOSSServer{
		bucket:   bucket,
		akID:     akID,
		akSecret: akSecret,
		objects:  make(map[string][]byte),
	}
	m.srv = httptest.NewServer(http.HandlerFunc(m.handle))
	t.Cleanup(m.srv.Close)
	return m
}

func hmacSHA1Base64(secret, data string) string {
	mac := hmac.New(sha1.New, []byte(secret))
	_, _ = mac.Write([]byte(data))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

func (m *testOSSServer) handle(w http.ResponseWriter, r *http.Request) {
	trimmed := strings.TrimPrefix(r.URL.Path, "/")
	slash := strings.IndexByte(trimmed, '/')
	bucket := trimmed
	key := ""
	if slash >= 0 {
		bucket = trimmed[:slash]
		key = trimmed[slash+1:]
	}
	if bucket != m.bucket {
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `<Error><Code>NoSuchBucket</Code><Message>No such bucket</Message></Error>`)
		return
	}

	if r.Method == http.MethodGet && r.URL.Query().Get("OSSAccessKeyId") != "" {
		q := r.URL.Query()
		expStr := q.Get("Expires")
		exp, err := strconv.ParseInt(expStr, 10, 64)
		if err != nil || exp < time.Now().Unix() || q.Get("OSSAccessKeyId") != m.akID {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		expected := hmacSHA1Base64(m.akSecret, "GET\n\n\n"+expStr+"\n"+r.URL.Path)
		if q.Get("Signature") != expected {
			w.WriteHeader(http.StatusForbidden)
			return
		}
	} else {
		authHdr := r.Header.Get("Authorization")
		if !strings.HasPrefix(authHdr, "OSS ") {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		parts := strings.SplitN(strings.TrimPrefix(authHdr, "OSS "), ":", 2)
		if len(parts) != 2 || parts[0] != m.akID {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		strToSign := r.Method + "\n" +
			r.Header.Get("Content-MD5") + "\n" +
			r.Header.Get("Content-Type") + "\n" +
			r.Header.Get("Date") + "\n" +
			r.URL.Path
		if parts[1] != hmacSHA1Base64(m.akSecret, strToSign) {
			w.WriteHeader(http.StatusForbidden)
			_, _ = io.WriteString(w, `<Error><Code>SignatureDoesNotMatch</Code><Message>Signature mismatch</Message></Error>`)
			return
		}
	}

	if r.Method == http.MethodGet && key == "" {
		prefix := r.URL.Query().Get("prefix")
		m.mu.RLock()
		var keys []string
		for k := range m.objects {
			if prefix == "" || strings.HasPrefix(k, prefix) {
				keys = append(keys, k)
			}
		}
		m.mu.RUnlock()
		sort.Strings(keys)
		type item struct {
			Key string `xml:"Key"`
		}
		var res struct {
			XMLName  xml.Name `xml:"ListBucketResult"`
			Contents []item   `xml:"Contents"`
		}
		for _, k := range keys {
			res.Contents = append(res.Contents, item{Key: k})
		}
		w.Header().Set("Content-Type", "application/xml")
		_ = xml.NewEncoder(w).Encode(res)
		return
	}

	switch r.Method {
	case http.MethodPut:
		data, _ := io.ReadAll(r.Body)
		m.mu.Lock()
		m.objects[key] = data
		m.mu.Unlock()
		w.WriteHeader(http.StatusOK)
	case http.MethodHead:
		m.mu.RLock()
		data, ok := m.objects[key]
		m.mu.RUnlock()
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		w.WriteHeader(http.StatusOK)
	case http.MethodGet:
		m.mu.RLock()
		data, ok := m.objects[key]
		m.mu.RUnlock()
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
	case http.MethodDelete:
		m.mu.Lock()
		delete(m.objects, key)
		m.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	}
}

func (m *testOSSServer) hasSuffixKey(suffix string) (string, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for k := range m.objects {
		if strings.HasSuffix(k, suffix) {
			return k, true
		}
	}
	return "", false
}

func (m *testOSSServer) countPrefix(prefix string) int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	n := 0
	for k := range m.objects {
		if strings.HasPrefix(k, prefix) {
			n++
		}
	}
	return n
}

func TestEndToEndAliyunOSSMediaLifecycle(t *testing.T) {
	ossMock := newTestOSSServer(t, "sealo-media-prod", "LTAI5tAdminKey", "SuperSecretOSSKey999")

	tmpDir := t.TempDir()
	cfg := &config.Config{
		HTTPAddr:   ":0",
		DataDir:    tmpDir,
		DBDriver:   "sqlite",
		DBDSN:      filepath.Join(tmpDir, "oss_sealo.db"),
		WAStoreDSN: filepath.Join(tmpDir, "oss_wa.db"),
		JWTSecret:  "oss-e2e-test-secret-key-32bytes!",
	}
	db, err := model.OpenDB(cfg.DBDriver, cfg.DBDSN)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = model.CloseDB(db) })

	srv := server.New(cfg, db)
	t.Cleanup(func() { _ = srv.Close() })
	r := srv.Router()

	// 1. Bootstrap admin + create 2 agents (agent1, agent2)
	initBody, _ := json.Marshal(map[string]string{
		"company_name": "Sealo OSS Lab",
		"username":     "boss",
		"display_name": "Boss",
		"password":     "boss123456",
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/bootstrap/init", bytes.NewReader(initBody))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("bootstrap failed: %d %s", rec.Code, rec.Body.String())
	}
	var bossInit struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &bossInit)
	bossHeader := "Bearer " + bossInit.Token

	agentTokens := make(map[string]string)
	agentUsers := make(map[string]model.User)
	for _, uname := range []string{"agent1", "agent2"} {
		uBody, _ := json.Marshal(map[string]string{
			"username":     uname,
			"display_name": uname,
			"password":     "agent123456",
			"role":         "agent",
		})
		uReq := httptest.NewRequest(http.MethodPost, "/api/v1/users", bytes.NewReader(uBody))
		uReq.Header.Set("Authorization", bossHeader)
		uReq.Header.Set("Content-Type", "application/json")
		uRec := httptest.NewRecorder()
		r.ServeHTTP(uRec, uReq)
		if uRec.Code != http.StatusCreated {
			t.Fatalf("create user %s failed: %d %s", uname, uRec.Code, uRec.Body.String())
		}
		var uResp struct {
			User model.User `json:"user"`
		}
		_ = json.Unmarshal(uRec.Body.Bytes(), &uResp)
		agentUsers[uname] = uResp.User

		lBody, _ := json.Marshal(map[string]string{"username": uname, "password": "agent123456"})
		lReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(lBody))
		lReq.Header.Set("Content-Type", "application/json")
		lRec := httptest.NewRecorder()
		r.ServeHTTP(lRec, lReq)
		var lResp struct {
			Token string `json:"token"`
		}
		_ = json.Unmarshal(lRec.Body.Bytes(), &lResp)
		agentTokens[uname] = lResp.Token
	}

	// 2. Verify initial OSS config is disabled and clean
	req = httptest.NewRequest(http.MethodGet, "/api/v1/oss/config", nil)
	req.Header.Set("Authorization", bossHeader)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /oss/config failed: %d", rec.Code)
	}
	var getCfgResp struct {
		OSSConfig struct {
			Enabled bool `json:"enabled"`
			Active  bool `json:"active"`
		} `json:"oss_config"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &getCfgResp)
	if getCfgResp.OSSConfig.Enabled || getCfgResp.OSSConfig.Active {
		t.Fatalf("expected OSS initially disabled, got %+v", getCfgResp.OSSConfig)
	}

	// 3. Enabling without required fields returns 400
	badSave, _ := json.Marshal(map[string]any{"enabled": true, "bucket": "only-bucket"})
	req = httptest.NewRequest(http.MethodPut, "/api/v1/oss/config", bytes.NewReader(badSave))
	req.Header.Set("Authorization", bossHeader)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for incomplete OSS config, got %d", rec.Code)
	}

	// 4. Test connection endpoint works before saving
	ossPayload, _ := json.Marshal(map[string]any{
		"enabled":           true,
		"endpoint":          ossMock.srv.URL,
		"bucket":            "sealo-media-prod",
		"access_key_id":     "LTAI5tAdminKey",
		"access_key_secret": "SuperSecretOSSKey999",
		"prefix":            "sealo/e2e",
		"sign_ttl_seconds":  1800,
	})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/oss/test", bytes.NewReader(ossPayload))
	req.Header.Set("Authorization", bossHeader)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /oss/test failed: %d %s", rec.Code, rec.Body.String())
	}

	// 5. Save OSS config -> hot reload activates OSS, response masks secret
	req = httptest.NewRequest(http.MethodPut, "/api/v1/oss/config", bytes.NewReader(ossPayload))
	req.Header.Set("Authorization", bossHeader)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /oss/config failed: %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "SuperSecretOSSKey999") {
		t.Fatalf("PUT /oss/config leaked raw secret: %s", rec.Body.String())
	}
	var saveResp struct {
		OSSConfig struct {
			Active                 bool   `json:"active"`
			HasAccessKeySecret     bool   `json:"has_access_key_secret"`
			AccessKeySecretPreview string `json:"access_key_secret_preview"`
			ConfigSource           string `json:"config_source"`
		} `json:"oss_config"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &saveResp)
	if !saveResp.OSSConfig.Active || !saveResp.OSSConfig.HasAccessKeySecret || saveResp.OSSConfig.ConfigSource != "database" {
		t.Fatalf("unexpected saved OSS config view: %+v", saveResp.OSSConfig)
	}

	// Updating prefix without re-sending secret preserves secret
	partialUpdate, _ := json.Marshal(map[string]any{
		"enabled": true,
		"prefix":  "sealo/prod",
	})
	req = httptest.NewRequest(http.MethodPut, "/api/v1/oss/config", bytes.NewReader(partialUpdate))
	req.Header.Set("Authorization", bossHeader)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"active":true`) {
		t.Fatalf("partial update should preserve secret and keep OSS active: %d %s", rec.Code, rec.Body.String())
	}

	// 6. Enable Sandbox Sim & upload outbound PNG image -> stored in OSS, NOT local disk
	simEnable, _ := json.Marshal(map[string]bool{"enable_sandbox_sim": true})
	req = httptest.NewRequest(http.MethodPut, "/api/v1/settings", bytes.NewReader(simEnable))
	req.Header.Set("Authorization", bossHeader)
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(httptest.NewRecorder(), req)

	simAction, _ := json.Marshal(map[string]string{"action": "inbound_main_pn"})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/sim/scenario", bytes.NewReader(simAction))
	req.Header.Set("Authorization", bossHeader)
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(httptest.NewRecorder(), req)

	var contact model.Contact
	if err := db.First(&contact).Error; err != nil {
		t.Fatalf("find contact: %v", err)
	}
	a1ID := agentUsers["agent1"].ID
	_ = db.Model(&model.Contact{}).Where("id = ?", contact.ID).Update("owner_user_id", a1ID).Error
	var simCh model.WAChannel
	if err := db.Where("device_note = ?", "SIMULATED").First(&simCh).Error; err != nil {
		t.Fatalf("find sim channel: %v", err)
	}

	outPNG := []byte("\x89PNG\r\n\x1a\noss-outbound-sample-image")
	var mpBuf bytes.Buffer
	mw := multipart.NewWriter(&mpBuf)
	_ = mw.WriteField("channel_id", fmt.Sprintf("%d", simCh.ID))
	_ = mw.WriteField("caption", "OSS sample photo")
	fw, _ := mw.CreateFormFile("file", "sample_oss.png")
	_, _ = fw.Write(outPNG)
	_ = mw.Close()

	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/contacts/%d/media", contact.ID), &mpBuf)
	req.Header.Set("Authorization", "Bearer "+agentTokens["agent1"])
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("outbound media upload failed: %d %s", rec.Code, rec.Body.String())
	}
	var outResp struct {
		Message model.Message `json:"message"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &outResp)
	outName := filepath.Base(outResp.Message.MediaURL)
	if _, err := os.Stat(filepath.Join(tmpDir, "media", outName)); !os.IsNotExist(err) {
		t.Fatalf("expected outbound media NOT stored on local disk when OSS active")
	}
	if _, ok := ossMock.hasSuffixKey("sealo/prod/" + outName); !ok {
		t.Fatalf("expected outbound media stored in mock OSS under sealo/prod/%s", outName)
	}

	// 7. RBAC + 302 Presign Redirect verification
	// agent2 (non-owner) must get 403
	req = httptest.NewRequest(http.MethodGet, outResp.Message.MediaURL+"?token="+agentTokens["agent2"], nil)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-owner agent2, got %d", rec.Code)
	}

	// agent1 (owner) must get 302 Found pointing to valid presigned OSS URL
	req = httptest.NewRequest(http.MethodGet, outResp.Message.MediaURL+"?token="+agentTokens["agent1"], nil)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusFound {
		t.Fatalf("expected 302 redirect for owner agent1, got %d %s", rec.Code, rec.Body.String())
	}
	loc := rec.Header().Get("Location")
	if !strings.Contains(loc, "OSSAccessKeyId=LTAI5tAdminKey") || !strings.Contains(loc, "Signature=") {
		t.Fatalf("unexpected presigned redirect Location: %q", loc)
	}
	ossFetch, err := http.Get(loc)
	if err != nil {
		t.Fatalf("fetch presigned Location failed: %v", err)
	}
	fetchedBytes, _ := io.ReadAll(ossFetch.Body)
	_ = ossFetch.Body.Close()
	if ossFetch.StatusCode != http.StatusOK || !bytes.Equal(fetchedBytes, outPNG) {
		t.Fatalf("presigned OSS fetch mismatch: status=%d bytes=%q", ossFetch.StatusCode, string(fetchedBytes))
	}

	// 8. Member avatar upload twice -> stored in OSS and old avatar pruned
	uploadAvatar := func(payload []byte) string {
		var avBuf bytes.Buffer
		aw := multipart.NewWriter(&avBuf)
		f, _ := aw.CreateFormFile("file", "avatar.png")
		_, _ = f.Write(payload)
		_ = aw.Close()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/me/avatar", &avBuf)
		req.Header.Set("Authorization", "Bearer "+agentTokens["agent1"])
		req.Header.Set("Content-Type", aw.FormDataContentType())
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("upload avatar failed: %d %s", rec.Code, rec.Body.String())
		}
		var uResp struct {
			User model.User `json:"user"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &uResp)
		return uResp.User.AvatarURL
	}
	_ = uploadAvatar([]byte("\x89PNG\r\n\x1a\navatar-v1"))
	time.Sleep(1100 * time.Millisecond) // ensure distinct timestamp filename if needed
	avatarV2 := uploadAvatar([]byte("\x89PNG\r\n\x1a\navatar-v2"))
	if cnt := ossMock.countPrefix(fmt.Sprintf("sealo/prod/user_avatar_%d_", a1ID)); cnt != 1 {
		t.Fatalf("expected exactly 1 avatar in OSS after overwrite cleanup, got %d", cnt)
	}
	// Team avatars are visible to other logged-in members via 302 redirect
	req = httptest.NewRequest(http.MethodGet, avatarV2+"?token="+agentTokens["agent2"], nil)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusFound {
		t.Fatalf("expected 302 for logged-in agent2 reading team avatar, got %d", rec.Code)
	}

	// 9. WABA inbound image webhook downloads and stores image into OSS
	inboundJPG := []byte("\xff\xd8\xff\xe0waba-inbound-jpeg-payload")
	var mockGraph *httptest.Server
	mockGraph = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, rq *http.Request) {
		switch rq.URL.Path {
		case "/waba_img_999":
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, fmt.Sprintf(`{"url":"%s/download/waba_img_999","mime_type":"image/jpeg"}`, mockGraph.URL))
		case "/download/waba_img_999":
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write(inboundJPG)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer mockGraph.Close()

	wabaCh := model.WAChannel{
		Name:              "WABA OSS Channel",
		ChannelType:       model.ChannelTypeWABAAPI,
		ShareMode:         model.ShareModeMain,
		WABAPhoneNumberID: "100200300",
		WABABusinessID:    "biz_oss_1",
		WABAAccessToken:   "meta_tok_abc",
		WABAVerifyToken:   "verify_oss",
		WABAAppSecret:     "app_sec_oss",
		WABABaseURL:       mockGraph.URL,
		Status:            model.ChannelStatusOnline,
		CircuitState:      model.CircuitClosed,
	}
	if err := db.Create(&wabaCh).Error; err != nil {
		t.Fatalf("create waba channel: %v", err)
	}

	whPayload, _ := json.Marshal(map[string]any{
		"object": "whatsapp_business_account",
		"entry": []any{
			map[string]any{
				"id": "biz_oss_1",
				"changes": []any{
					map[string]any{
						"field": "messages",
						"value": map[string]any{
							"messaging_product": "whatsapp",
							"metadata":          map[string]any{"phone_number_id": "100200300"},
							"contacts": []any{
								map[string]any{"wa_id": "5511999887766", "profile": map[string]any{"name": "Maria OSS"}},
							},
							"messages": []any{
								map[string]any{
									"from":      "5511999887766",
									"id":        "wamid.OSS_IN_1",
									"timestamp": strconv.FormatInt(time.Now().Unix(), 10),
									"type":      "image",
									"image":     map[string]any{"id": "waba_img_999", "caption": "Product inquiry"},
								},
							},
						},
					},
				},
			},
		},
	})
	mac := hmac.New(sha256.New, []byte("app_sec_oss"))
	_, _ = mac.Write(whPayload)
	sigHdr := "sha256=" + hex.EncodeToString(mac.Sum(nil))

	req = httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/whatsapp", bytes.NewReader(whPayload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Hub-Signature-256", sigHdr)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("WABA webhook failed: %d %s", rec.Code, rec.Body.String())
	}

	var inMsg model.Message
	if err := db.Where("wa_msg_id = ?", "wamid.OSS_IN_1").First(&inMsg).Error; err != nil {
		t.Fatalf("find inbound WABA message: %v", err)
	}
	if !strings.HasPrefix(inMsg.MediaURL, "/api/v1/media/in_waba_") {
		t.Fatalf("expected WABA inbound media_url, got %q", inMsg.MediaURL)
	}
	inBase := filepath.Base(inMsg.MediaURL)
	if _, err := os.Stat(filepath.Join(tmpDir, "media", inBase)); !os.IsNotExist(err) {
		t.Fatalf("expected WABA inbound image NOT on local disk when OSS active")
	}

	req = httptest.NewRequest(http.MethodGet, inMsg.MediaURL+"?token="+bossInit.Token, nil)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusFound {
		t.Fatalf("expected 302 for WABA inbound OSS image, got %d", rec.Code)
	}
	inFetch, err := http.Get(rec.Header().Get("Location"))
	if err != nil {
		t.Fatalf("fetch WABA OSS presigned image failed: %v", err)
	}
	inBytes, _ := io.ReadAll(inFetch.Body)
	_ = inFetch.Body.Close()
	if inFetch.StatusCode != http.StatusOK || !bytes.Equal(inBytes, inboundJPG) {
		t.Fatalf("WABA OSS image bytes mismatch: status=%d", inFetch.StatusCode)
	}

	// 10. Historical local disk file still serves 200 OK even while OSS is active
	legacyName := "wa_legacy_local.jpg"
	legacyBytes := []byte("legacy-local-disk-bytes")
	_ = os.MkdirAll(filepath.Join(tmpDir, "media"), 0o755)
	if err := os.WriteFile(filepath.Join(tmpDir, "media", legacyName), legacyBytes, 0o644); err != nil {
		t.Fatalf("write legacy file: %v", err)
	}
	req = httptest.NewRequest(http.MethodGet, "/api/v1/media/"+legacyName+"?token="+bossInit.Token, nil)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), legacyBytes) {
		t.Fatalf("expected legacy local file served with 200 OK, got %d", rec.Code)
	}

	// 11. Clear stored secret -> disables OSS and wipes secret flag
	clearBody, _ := json.Marshal(map[string]any{"access_key_secret": "__CLEAR__"})
	req = httptest.NewRequest(http.MethodPut, "/api/v1/oss/config", bytes.NewReader(clearBody))
	req.Header.Set("Authorization", bossHeader)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("clear OSS secret failed: %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), `"active":true`) || strings.Contains(rec.Body.String(), `"has_access_key_secret":true`) {
		t.Fatalf("expected OSS disabled and secret cleared, got %s", rec.Body.String())
	}
}
