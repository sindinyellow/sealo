package storage

import (
	"bytes"
	"context"
	"encoding/xml"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

type mockOSSObject struct {
	data        []byte
	contentType string
}

type mockOSSServer struct {
	srv            *httptest.Server
	expectedBucket string
	accessKeyID    string
	accessSecret   string

	mu       sync.RWMutex
	objects  map[string]mockOSSObject
	failPuts bool
}

func newMockOSSServer(t *testing.T, bucket, akID, akSecret string) *mockOSSServer {
	t.Helper()
	m := &mockOSSServer{
		expectedBucket: bucket,
		accessKeyID:    akID,
		accessSecret:   akSecret,
		objects:        make(map[string]mockOSSObject),
	}
	m.srv = httptest.NewServer(http.HandlerFunc(m.handle))
	t.Cleanup(m.srv.Close)
	return m
}

func writeOSSError(w http.ResponseWriter, status int, code, msg string) {
	w.Header().Set("Content-Type", "application/xml")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, `<?xml version="1.0" encoding="UTF-8"?><Error><Code>`+code+`</Code><Message>`+msg+`</Message></Error>`)
}

func (m *mockOSSServer) verifyHeaderAuth(r *http.Request) (code, msg string, ok bool) {
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	if !strings.HasPrefix(auth, "OSS ") {
		return "AccessDenied", "Missing OSS Authorization header", false
	}
	parts := strings.SplitN(strings.TrimPrefix(auth, "OSS "), ":", 2)
	if len(parts) != 2 {
		return "InvalidAccessKeyId", "Malformed OSS Authorization header", false
	}
	ak, gotSig := parts[0], parts[1]
	if ak != m.accessKeyID {
		return "InvalidAccessKeyId", "The OSS Access Key Id you provided does not exist in our records.", false
	}

	var ossKeys []string
	ossMap := make(map[string]string)
	for k, vals := range r.Header {
		lk := strings.ToLower(k)
		if strings.HasPrefix(lk, "x-oss-") {
			ossKeys = append(ossKeys, lk)
			ossMap[lk] = strings.Join(vals, ",")
		}
	}
	sort.Strings(ossKeys)
	var ossHdrs strings.Builder
	for _, k := range ossKeys {
		ossHdrs.WriteString(k + ":" + ossMap[k] + "\n")
	}

	stringToSign := r.Method + "\n" +
		r.Header.Get("Content-MD5") + "\n" +
		r.Header.Get("Content-Type") + "\n" +
		r.Header.Get("Date") + "\n" +
		ossHdrs.String() +
		r.URL.Path

	expectedSig := signHMACSHA1(m.accessSecret, stringToSign)
	if gotSig != expectedSig {
		return "SignatureDoesNotMatch", "The request signature we calculated does not match.", false
	}
	return "", "", true
}

func (m *mockOSSServer) verifyPresignedQuery(r *http.Request) (code, msg string, ok bool) {
	q := r.URL.Query()
	ak := q.Get("OSSAccessKeyId")
	expStr := q.Get("Expires")
	gotSig := q.Get("Signature")

	if ak != m.accessKeyID {
		return "InvalidAccessKeyId", "Invalid AccessKeyId in query", false
	}
	exp, err := strconv.ParseInt(expStr, 10, 64)
	if err != nil || exp < time.Now().Unix() {
		return "AccessDenied", "Request has expired", false
	}
	stringToSign := "GET\n\n\n" + expStr + "\n" + r.URL.Path
	expectedSig := signHMACSHA1(m.accessSecret, stringToSign)
	if gotSig != expectedSig {
		return "SignatureDoesNotMatch", "Query signature mismatch", false
	}
	return "", "", true
}

func (m *mockOSSServer) handle(w http.ResponseWriter, r *http.Request) {
	// Path style from httptest URL: /<bucket>/<key> or /<bucket>/
	trimmed := strings.TrimPrefix(r.URL.Path, "/")
	slashIdx := strings.IndexByte(trimmed, '/')
	bucket := trimmed
	key := ""
	if slashIdx >= 0 {
		bucket = trimmed[:slashIdx]
		key = trimmed[slashIdx+1:]
	}
	if bucket != m.expectedBucket {
		writeOSSError(w, http.StatusNotFound, "NoSuchBucket", "The specified bucket does not exist.")
		return
	}

	if r.Method == http.MethodGet && r.URL.Query().Get("OSSAccessKeyId") != "" {
		if code, msg, ok := m.verifyPresignedQuery(r); !ok {
			writeOSSError(w, http.StatusForbidden, code, msg)
			return
		}
	} else {
		if code, msg, ok := m.verifyHeaderAuth(r); !ok {
			writeOSSError(w, http.StatusForbidden, code, msg)
			return
		}
	}

	// ListObjectsV1: GET /<bucket>/?prefix=...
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

		type contentItem struct {
			Key string `xml:"Key"`
		}
		var out struct {
			XMLName     xml.Name      `xml:"ListBucketResult"`
			IsTruncated bool          `xml:"IsTruncated"`
			Contents    []contentItem `xml:"Contents"`
		}
		for _, k := range keys {
			out.Contents = append(out.Contents, contentItem{Key: k})
		}
		w.Header().Set("Content-Type", "application/xml")
		_ = xml.NewEncoder(w).Encode(out)
		return
	}

	switch r.Method {
	case http.MethodPut:
		m.mu.RLock()
		fail := m.failPuts
		m.mu.RUnlock()
		if fail {
			writeOSSError(w, http.StatusInternalServerError, "InternalError", "simulated outage")
			return
		}
		data, _ := io.ReadAll(r.Body)
		m.mu.Lock()
		m.objects[key] = mockOSSObject{
			data:        data,
			contentType: r.Header.Get("Content-Type"),
		}
		m.mu.Unlock()
		w.WriteHeader(http.StatusOK)

	case http.MethodHead:
		m.mu.RLock()
		obj, exists := m.objects[key]
		m.mu.RUnlock()
		if !exists {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if obj.contentType != "" {
			w.Header().Set("Content-Type", obj.contentType)
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(obj.data)))
		w.WriteHeader(http.StatusOK)

	case http.MethodGet:
		m.mu.RLock()
		obj, exists := m.objects[key]
		m.mu.RUnlock()
		if !exists {
			writeOSSError(w, http.StatusNotFound, "NoSuchKey", "Not found")
			return
		}
		if obj.contentType != "" {
			w.Header().Set("Content-Type", obj.contentType)
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(obj.data)

	case http.MethodDelete:
		m.mu.Lock()
		delete(m.objects, key)
		m.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)

	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func TestOSSClientSignatureAndCRUD(t *testing.T) {
	mock := newMockOSSServer(t, "sealo-test-bucket", "LTAI5tTestKeyID", "TestSecretKeyValue123456")

	cli, err := NewOSSClient(OSSConfig{
		Enabled:         true,
		Endpoint:        mock.srv.URL,
		Bucket:          "sealo-test-bucket",
		AccessKeyID:     "LTAI5tTestKeyID",
		AccessKeySecret: "TestSecretKeyValue123456",
		Prefix:          "/sealo/media/",
		SignTTLSeconds:  900,
	})
	if err != nil {
		t.Fatalf("NewOSSClient failed: %v", err)
	}

	ctx := context.Background()
	probeMsg, err := cli.TestConnection(ctx)
	if err != nil {
		t.Fatalf("TestConnection failed: %v", err)
	}
	if !strings.Contains(probeMsg, "sealo-test-bucket") {
		t.Fatalf("unexpected TestConnection message: %s", probeMsg)
	}

	// Put + Head + Get + Presign
	imgData := []byte("\x89PNG\r\n\x1a\nmock-png-content")
	if err := cli.PutObject(ctx, "wa_20261116_img1.png", imgData, "image/png"); err != nil {
		t.Fatalf("PutObject failed: %v", err)
	}
	if err := cli.PutObject(ctx, "wa_20261116_img2.jpg", []byte("jpg-bytes"), "image/jpeg"); err != nil {
		t.Fatalf("PutObject 2 failed: %v", err)
	}

	exists, err := cli.HeadObject(ctx, "wa_20261116_img1.png")
	if err != nil || !exists {
		t.Fatalf("expected HeadObject true, got exists=%v err=%v", exists, err)
	}

	gotBytes, err := cli.GetObject(ctx, "wa_20261116_img1.png")
	if err != nil || !bytes.Equal(gotBytes, imgData) {
		t.Fatalf("GetObject mismatch: err=%v len=%d", err, len(gotBytes))
	}

	signedURL, ttl, err := cli.SignGetURL("wa_20261116_img1.png")
	if err != nil || ttl != 900 {
		t.Fatalf("SignGetURL failed: err=%v ttl=%d", err, ttl)
	}
	resp, err := http.Get(signedURL)
	if err != nil {
		t.Fatalf("HTTP GET presigned URL failed: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !bytes.Equal(body, imgData) {
		t.Fatalf("presigned GET failed: status=%d body=%q", resp.StatusCode, string(body))
	}

	// List by prefix
	names, err := cli.ListObjectsByPrefix(ctx, "wa_20261116_")
	if err != nil || len(names) != 2 {
		t.Fatalf("ListObjectsByPrefix expected 2 items, got %v err=%v", names, err)
	}

	// Delete and confirm 404 on Head
	if err := cli.DeleteObject(ctx, "wa_20261116_img1.png"); err != nil {
		t.Fatalf("DeleteObject failed: %v", err)
	}
	existsAfter, err := cli.HeadObject(ctx, "wa_20261116_img1.png")
	if err != nil || existsAfter {
		t.Fatalf("expected object deleted, got exists=%v err=%v", existsAfter, err)
	}
}

func TestOSSClientEndpointNormalizationAndCNAME(t *testing.T) {
	// 1. User mistakenly includes <bucket>. in Endpoint, and uses -internal endpoint
	cli, err := NewOSSClient(OSSConfig{
		Enabled:         true,
		Endpoint:        "my-prod-bucket.oss-cn-shenzhen-internal.aliyuncs.com",
		Bucket:          "my-prod-bucket",
		AccessKeyID:     "LTAI5tKey",
		AccessKeySecret: "Secret123456",
		Prefix:          "media",
	})
	if err != nil {
		t.Fatalf("NewOSSClient failed: %v", err)
	}
	if cli.apiEP.host != "oss-cn-shenzhen-internal.aliyuncs.com" {
		t.Fatalf("expected stripped bucket prefix in apiEP host, got %q", cli.apiEP.host)
	}
	signedURL, _, err := cli.SignGetURL("photo.jpg")
	if err != nil {
		t.Fatalf("SignGetURL failed: %v", err)
	}
	u, err := url.Parse(signedURL)
	if err != nil {
		t.Fatalf("parse signedURL: %v", err)
	}
	if u.Host != "my-prod-bucket.oss-cn-shenzhen.aliyuncs.com" {
		t.Fatalf("expected public host without -internal or duplicate bucket, got %q", u.Host)
	}

	// 2. CNAME custom domain omits bucket prefix from URL host/path while keeping /<bucket>/<key> in signature
	cnameCli, err := NewOSSClient(OSSConfig{
		Enabled:         true,
		Endpoint:        "oss-cn-hangzhou.aliyuncs.com",
		Bucket:          "my-prod-bucket",
		AccessKeyID:     "LTAI5tKey",
		AccessKeySecret: "Secret123456",
		Prefix:          "sealo/media",
		CustomDomain:    "https://cdn.example.com/",
	})
	if err != nil {
		t.Fatalf("NewOSSClient CNAME failed: %v", err)
	}
	cnameSigned, _, err := cnameCli.SignGetURL("quote.pdf")
	if err != nil {
		t.Fatalf("CNAME SignGetURL failed: %v", err)
	}
	cu, _ := url.Parse(cnameSigned)
	if cu.Scheme != "https" || cu.Host != "cdn.example.com" || cu.Path != "/sealo/media/quote.pdf" {
		t.Fatalf("unexpected CNAME URL structure: %s", cnameSigned)
	}
	exp := cu.Query().Get("Expires")
	expectedSig := signHMACSHA1("Secret123456", "GET\n\n\n"+exp+"\n/my-prod-bucket/sealo/media/quote.pdf")
	if cu.Query().Get("Signature") != expectedSig {
		t.Fatalf("CNAME signature mismatch: got %q want %q", cu.Query().Get("Signature"), expectedSig)
	}
}

func TestOSSClientErrorParsing(t *testing.T) {
	mock := newMockOSSServer(t, "real-bucket", "LTAI5tValidKey", "ValidSecretKey")
	ctx := context.Background()

	// Wrong secret -> SignatureDoesNotMatch
	badSecretCli, _ := NewOSSClient(OSSConfig{
		Enabled:         true,
		Endpoint:        mock.srv.URL,
		Bucket:          "real-bucket",
		AccessKeyID:     "LTAI5tValidKey",
		AccessKeySecret: "WrongSecret",
	})
	if _, err := badSecretCli.TestConnection(ctx); err == nil || !strings.Contains(err.Error(), "SignatureDoesNotMatch") {
		t.Fatalf("expected SignatureDoesNotMatch error, got %v", err)
	}

	// Wrong AccessKey ID -> InvalidAccessKeyId
	badKeyCli, _ := NewOSSClient(OSSConfig{
		Enabled:         true,
		Endpoint:        mock.srv.URL,
		Bucket:          "real-bucket",
		AccessKeyID:     "LTAI5tInvalidKey",
		AccessKeySecret: "ValidSecretKey",
	})
	if _, err := badKeyCli.TestConnection(ctx); err == nil || !strings.Contains(err.Error(), "InvalidAccessKeyId") {
		t.Fatalf("expected InvalidAccessKeyId error, got %v", err)
	}

	// Wrong Bucket -> NoSuchBucket
	badBucketCli, _ := NewOSSClient(OSSConfig{
		Enabled:         true,
		Endpoint:        mock.srv.URL,
		Bucket:          "missing-bucket",
		AccessKeyID:     "LTAI5tValidKey",
		AccessKeySecret: "ValidSecretKey",
	})
	if _, err := badBucketCli.TestConnection(ctx); err == nil || !strings.Contains(err.Error(), "NoSuchBucket") {
		t.Fatalf("expected NoSuchBucket error, got %v", err)
	}
}

func TestMediaStoreEnvAndFallback(t *testing.T) {
	mock := newMockOSSServer(t, "store-bucket", "LTAI5tStore", "StoreSecret123")
	localDir := filepath.Join(t.TempDir(), "media")

	t.Setenv("SEALO_OSS_ENDPOINT", mock.srv.URL)
	t.Setenv("SEALO_OSS_BUCKET", "store-bucket")
	t.Setenv("SEALO_OSS_ACCESS_KEY_ID", "LTAI5tStore")
	t.Setenv("SEALO_OSS_ACCESS_KEY_SECRET", "StoreSecret123")
	t.Setenv("SEALO_OSS_PREFIX", "sealo/test")

	store := NewMediaStore(localDir, nil)
	if !store.IsOSSActive() {
		t.Fatalf("expected MediaStore OSS active from env")
	}

	ctx := context.Background()
	avatarOld, err := store.Save(ctx, "user_avatar_7_100_old.png", []byte("old-avatar"), "")
	if err != nil || avatarOld != "/api/v1/media/user_avatar_7_100_old.png" {
		t.Fatalf("unexpected Save old avatar: url=%q err=%v", avatarOld, err)
	}
	if _, localOK := store.LocalFilePath("user_avatar_7_100_old.png"); localOK {
		t.Fatalf("expected OSS-saved file NOT written to local disk")
	}

	avatarNew, err := store.Save(ctx, "user_avatar_7_200_new.png", []byte("new-avatar"), "")
	if err != nil {
		t.Fatalf("Save new avatar failed: %v", err)
	}
	store.DeleteByPrefix(ctx, "user_avatar_7_", "user_avatar_7_200_new.png")

	if store.Exists(ctx, avatarOld) {
		t.Fatalf("expected old avatar removed from OSS by DeleteByPrefix")
	}
	if !store.Exists(ctx, avatarNew) {
		t.Fatalf("expected new avatar preserved by DeleteByPrefix")
	}

	gotNew, err := store.ReadBytes(ctx, avatarNew)
	if err != nil || string(gotNew) != "new-avatar" {
		t.Fatalf("ReadBytes from OSS failed: err=%v val=%q", err, string(gotNew))
	}

	// Simulate OSS outage -> automatic local disk fallback
	mock.mu.Lock()
	mock.failPuts = true
	mock.mu.Unlock()

	fallbackURL, err := store.Save(ctx, "wa_20261116_fallback.jpg", []byte("fallback-img"), "image/jpeg")
	if err != nil || fallbackURL != "/api/v1/media/wa_20261116_fallback.jpg" {
		t.Fatalf("expected local fallback Save to succeed, got url=%q err=%v", fallbackURL, err)
	}
	localPath, localOK := store.LocalFilePath("wa_20261116_fallback.jpg")
	if !localOK {
		t.Fatalf("expected fallback file written to local disk")
	}
	diskBytes, err := os.ReadFile(localPath)
	if err != nil || string(diskBytes) != "fallback-img" {
		t.Fatalf("local fallback content mismatch: err=%v data=%q", err, string(diskBytes))
	}

	// Disabling OSS via env + Reload cleanly switches off OSS mode
	t.Setenv("SEALO_OSS_ENABLED", "false")
	view := store.Reload()
	if view.Active || store.IsOSSActive() {
		t.Fatalf("expected OSS inactive after reload with SEALO_OSS_ENABLED=false")
	}
}
