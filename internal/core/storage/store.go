package storage

import (
	"context"
	"errors"
	"log"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"
)

const (
	mediaRoutePrefix = "/api/v1/media/"
	maxKnownOSSCache = 10000
	localTempPrefix  = ".sealo-tmp-"
)

// MediaStore unifies local disk archival and Aliyun OSS storage with transparent fallback.
type MediaStore struct {
	mu               sync.RWMutex
	localMu          sync.RWMutex
	localDir         string
	db               *gorm.DB
	client           *OSSClient
	view             OSSConfigView
	knownOSS         map[string]struct{}
	testBeforeRename func(tmpPath, targetPath string) error
}

// NewMediaStore initializes a MediaStore backed by localDir and reloads any active OSS config from db/env.
func NewMediaStore(localDir string, db *gorm.DB) *MediaStore {
	cleanDir := strings.TrimSpace(localDir)
	if cleanDir != "" {
		_ = os.MkdirAll(cleanDir, 0o755)
	}
	s := &MediaStore{
		localDir: cleanDir,
		db:       db,
		knownOSS: make(map[string]struct{}),
	}
	s.Reload()
	return s
}

// Reload refreshes OSS configuration from DB (with SEALO_OSS_* env fallback) without restarting the server.
func (s *MediaStore) Reload() OSSConfigView {
	cfg, fromDB := LoadOSSConfig(s.db)
	_, hasEnv := loadOSSConfigFromEnv()

	source := "none"
	if fromDB {
		source = "database"
	} else if hasEnv {
		source = "env"
	}

	var nextClient *OSSClient
	active := false
	if cfg.Enabled && cfg.IsReady() {
		cli, err := NewOSSClient(cfg)
		if err != nil {
			log.Printf("[MediaStore] invalid Aliyun OSS config, using local disk fallback: %v", err)
		} else {
			nextClient = cli
			active = true
		}
	}

	view := cfg.View(active, source)

	s.mu.Lock()
	s.client = nextClient
	s.view = view
	s.knownOSS = make(map[string]struct{})
	s.mu.Unlock()

	return view
}

// CurrentView returns the sanitized current OSS configuration and runtime status.
func (s *MediaStore) CurrentView() OSSConfigView {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.view
}

// IsOSSActive reports whether Aliyun OSS is currently enabled and configured.
func (s *MediaStore) IsOSSActive() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.client != nil
}

// LocalDir returns the configured local media directory path.
func (s *MediaStore) LocalDir() string {
	return s.localDir
}

func sanitizeMediaFilename(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.ContainsAny(trimmed, `/\`) {
		return "", false
	}
	base := filepath.Base(trimmed)
	if base == "" || base == "." || base == ".." || base != trimmed || strings.HasPrefix(base, localTempPrefix) {
		return "", false
	}
	return base, true
}

// ExtractFilename extracts and validates the media filename from either a bare filename or "/api/v1/media/<name>".
func ExtractFilename(filenameOrURL string) (string, bool) {
	s := strings.TrimSpace(filenameOrURL)
	if idx := strings.IndexByte(s, '?'); idx >= 0 {
		s = s[:idx]
	}
	s = strings.TrimPrefix(s, mediaRoutePrefix)
	return sanitizeMediaFilename(s)
}

func resolveContentType(filename, hintCT string, data []byte) string {
	ct := strings.TrimSpace(hintCT)
	if ct != "" && ct != "application/octet-stream" {
		return ct
	}
	if ext := strings.ToLower(filepath.Ext(filename)); ext != "" {
		if byExt := mime.TypeByExtension(ext); byExt != "" {
			return byExt
		}
	}
	if len(data) > 0 {
		return http.DetectContentType(data)
	}
	return "application/octet-stream"
}

func (s *MediaStore) markKnownLocked(filename string) {
	if len(s.knownOSS) >= maxKnownOSSCache {
		s.knownOSS = make(map[string]struct{})
	}
	s.knownOSS[filename] = struct{}{}
}

// Save stores media bytes to Aliyun OSS when active, falling back to local disk on unconfigured/transient errors.
// It always returns the stable relative API path "/api/v1/media/<filename>".
func (s *MediaStore) Save(ctx context.Context, filename string, data []byte, contentType string) (string, error) {
	safeName, ok := sanitizeMediaFilename(filename)
	if !ok {
		return "", errors.New("无效的媒体文件名")
	}
	if len(data) == 0 {
		return "", errors.New("媒体文件内容为空")
	}
	ct := resolveContentType(safeName, contentType, data)

	s.mu.RLock()
	cli := s.client
	s.mu.RUnlock()

	if cli != nil {
		putCtx := ctx
		if putCtx == nil {
			putCtx = context.Background()
		}
		var cancel context.CancelFunc
		if _, hasDeadline := putCtx.Deadline(); !hasDeadline {
			putCtx, cancel = context.WithTimeout(putCtx, 180*time.Second)
		}
		err := cli.PutObject(putCtx, safeName, data, ct)
		if cancel != nil {
			cancel()
		}
		if err == nil {
			s.mu.Lock()
			if s.client == cli {
				s.markKnownLocked(safeName)
			}
			s.mu.Unlock()
			return mediaRoutePrefix + safeName, nil
		}
		log.Printf("[MediaStore] OSS upload failed for %s, falling back to local disk: %v", safeName, err)
	}

	if err := s.saveLocalAtomic(safeName, data); err != nil {
		return "", err
	}
	return mediaRoutePrefix + safeName, nil
}

func (s *MediaStore) saveLocalAtomic(safeName string, data []byte) error {
	if s.localDir == "" {
		return errors.New("本地媒体目录未配置")
	}

	s.localMu.Lock()
	defer s.localMu.Unlock()

	s.mu.RLock()
	renameHook := s.testBeforeRename
	s.mu.RUnlock()

	if err := os.MkdirAll(s.localDir, 0o755); err != nil {
		return err
	}

	targetPath := filepath.Join(s.localDir, safeName)
	if st, err := os.Stat(targetPath); err == nil {
		if st.IsDir() {
			return errors.New("目标媒体路径是一个目录")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}

	tmpFile, err := os.CreateTemp(s.localDir, localTempPrefix+"*")
	if err != nil {
		return err
	}
	tmpPath := tmpFile.Name()
	renamed := false
	defer func() {
		if !renamed {
			_ = tmpFile.Close()
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmpFile.Write(data); err != nil {
		return err
	}
	_ = tmpFile.Chmod(0o644)
	if err := tmpFile.Sync(); err != nil {
		return err
	}
	if err := tmpFile.Close(); err != nil {
		return err
	}
	if renameHook != nil {
		if err := renameHook(tmpPath, targetPath); err != nil {
			return err
		}
	}
	if err := atomicRenameFile(tmpPath, targetPath); err != nil {
		return err
	}
	renamed = true
	return nil
}

func atomicRenameFile(tmpPath, targetPath string) error {
	var err error
	attempts := 1
	if runtime.GOOS == "windows" {
		attempts = 6
	}
	for i := 0; i < attempts; i++ {
		err = os.Rename(tmpPath, targetPath)
		if err == nil {
			return nil
		}
		if runtime.GOOS != "windows" || !errors.Is(err, os.ErrPermission) || i == attempts-1 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	return err
}

// LocalFilePath returns the local disk file path if the non-empty media file exists locally.
func (s *MediaStore) LocalFilePath(filename string) (string, bool) {
	safeName, ok := sanitizeMediaFilename(filename)
	if !ok || s.localDir == "" {
		return "", false
	}
	fullPath := filepath.Join(s.localDir, safeName)
	st, err := os.Stat(fullPath)
	if err != nil || st.IsDir() || st.Size() <= 0 {
		return "", false
	}
	return fullPath, true
}

// PresignIfExists verifies object existence in OSS (using cache or HEAD) and returns a 302 redirect URL & cache TTL.
func (s *MediaStore) PresignIfExists(ctx context.Context, filename string) (signedURL string, maxAge int, ok bool) {
	safeName, valid := sanitizeMediaFilename(filename)
	if !valid {
		return "", 0, false
	}

	s.mu.RLock()
	cli := s.client
	_, known := s.knownOSS[safeName]
	s.mu.RUnlock()

	if cli == nil {
		return "", 0, false
	}

	if !known {
		headCtx := ctx
		if headCtx == nil {
			headCtx = context.Background()
		}
		headCtx, cancel := context.WithTimeout(headCtx, 5*time.Second)
		exists, err := cli.HeadObject(headCtx, safeName)
		cancel()
		if err != nil || !exists {
			return "", 0, false
		}
		s.mu.Lock()
		if s.client == cli {
			s.markKnownLocked(safeName)
		}
		s.mu.Unlock()
	}

	signedURL, ttl, err := cli.SignGetURL(safeName)
	if err != nil || signedURL == "" {
		return "", 0, false
	}
	maxAge = ttl - 60
	if maxAge > 300 {
		maxAge = 300
	}
	if maxAge < 0 {
		maxAge = 0
	}
	return signedURL, maxAge, true
}

// Exists checks whether the media file exists on local disk or in Aliyun OSS.
func (s *MediaStore) Exists(ctx context.Context, filenameOrURL string) bool {
	safeName, ok := ExtractFilename(filenameOrURL)
	if !ok {
		return false
	}
	if _, localOK := s.LocalFilePath(safeName); localOK {
		return true
	}

	s.mu.RLock()
	cli := s.client
	_, known := s.knownOSS[safeName]
	s.mu.RUnlock()

	if cli == nil {
		return false
	}
	if known {
		return true
	}

	headCtx := ctx
	if headCtx == nil {
		headCtx = context.Background()
	}
	headCtx, cancel := context.WithTimeout(headCtx, 5*time.Second)
	exists, err := cli.HeadObject(headCtx, safeName)
	cancel()
	if err == nil && exists {
		s.mu.Lock()
		if s.client == cli {
			s.markKnownLocked(safeName)
		}
		s.mu.Unlock()
		return true
	}
	return false
}

// ReadBytes reads media bytes from local disk first, then falls back to Aliyun OSS if active.
func (s *MediaStore) ReadBytes(ctx context.Context, filenameOrURL string) ([]byte, error) {
	safeName, ok := ExtractFilename(filenameOrURL)
	if !ok {
		return nil, errors.New("无效的媒体文件名")
	}
	if localPath, localOK := s.LocalFilePath(safeName); localOK {
		s.localMu.RLock()
		data, err := os.ReadFile(localPath)
		s.localMu.RUnlock()
		if err == nil || !errors.Is(err, os.ErrNotExist) {
			return data, err
		}
	}

	s.mu.RLock()
	cli := s.client
	s.mu.RUnlock()
	if cli == nil {
		return nil, os.ErrNotExist
	}

	getCtx := ctx
	if getCtx == nil {
		getCtx = context.Background()
	}
	getCtx, cancel := context.WithTimeout(getCtx, 120*time.Second)
	defer cancel()
	return cli.GetObject(getCtx, safeName)
}

// Delete removes the media file from local disk and (if active) from Aliyun OSS.
func (s *MediaStore) Delete(ctx context.Context, filenameOrURL string) {
	safeName, ok := ExtractFilename(filenameOrURL)
	if !ok {
		return
	}

	s.mu.Lock()
	delete(s.knownOSS, safeName)
	cli := s.client
	s.mu.Unlock()

	if s.localDir != "" {
		s.localMu.Lock()
		_ = os.Remove(filepath.Join(s.localDir, safeName))
		s.localMu.Unlock()
	}
	if cli != nil {
		delCtx := ctx
		if delCtx == nil {
			delCtx = context.Background()
		}
		delCtx, cancel := context.WithTimeout(delCtx, 8*time.Second)
		defer cancel()
		_ = cli.DeleteObject(delCtx, safeName)
	}
}

// DeleteByPrefix deletes matching files on local disk and in Aliyun OSS, preserving keepName if provided.
func (s *MediaStore) DeleteByPrefix(ctx context.Context, namePrefix, keepName string) {
	cleanPrefix := strings.TrimSpace(namePrefix)
	if cleanPrefix == "" || strings.ContainsAny(cleanPrefix, `/\`) {
		return
	}

	if s.localDir != "" {
		s.localMu.Lock()
		pattern := filepath.Join(s.localDir, cleanPrefix+"*")
		if matches, err := filepath.Glob(pattern); err == nil {
			for _, p := range matches {
				base := filepath.Base(p)
				if strings.HasPrefix(base, localTempPrefix) {
					continue
				}
				if keepName != "" && base == keepName {
					continue
				}
				_ = os.Remove(p)
			}
		}
		s.localMu.Unlock()
	}

	s.mu.RLock()
	cli := s.client
	s.mu.RUnlock()
	if cli == nil {
		return
	}

	listCtx := ctx
	if listCtx == nil {
		listCtx = context.Background()
	}
	listCtx, cancel := context.WithTimeout(listCtx, 10*time.Second)
	defer cancel()

	names, err := cli.ListObjectsByPrefix(listCtx, cleanPrefix)
	if err != nil {
		return
	}
	for _, name := range names {
		if keepName != "" && name == keepName {
			continue
		}
		if !strings.HasPrefix(name, cleanPrefix) {
			continue
		}
		s.mu.Lock()
		delete(s.knownOSS, name)
		s.mu.Unlock()
		_ = cli.DeleteObject(listCtx, name)
	}
}
