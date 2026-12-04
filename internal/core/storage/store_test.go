package storage

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func countTempFiles(t *testing.T, dir string) int {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("readdir %s: %v", dir, err)
	}
	cnt := 0
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), localTempPrefix) {
			cnt++
		}
	}
	return cnt
}

func TestLocalMediaAtomicSaveOverwriteAndDirConflict(t *testing.T) {
	ctx := context.Background()
	localDir := filepath.Join(t.TempDir(), "media")
	store := NewMediaStore(localDir, nil)

	// 1. Save initial file
	orig := bytes.Repeat([]byte("A"), 80)
	u, err := store.Save(ctx, "quote.pdf", orig, "application/pdf")
	if err != nil || u != "/api/v1/media/quote.pdf" {
		t.Fatalf("initial save failed: url=%q err=%v", u, err)
	}
	gotOrig, err := store.ReadBytes(ctx, "quote.pdf")
	if err != nil || !bytes.Equal(gotOrig, orig) {
		t.Fatalf("initial readback mismatch: len=%d err=%v", len(gotOrig), err)
	}

	// 2. Overwrite same filename atomically
	newer := bytes.Repeat([]byte("B"), 95)
	if _, err := store.Save(ctx, "quote.pdf", newer, "application/pdf"); err != nil {
		t.Fatalf("same-name overwrite failed: %v", err)
	}
	got, err := store.ReadBytes(ctx, "quote.pdf")
	if err != nil || !bytes.Equal(got, newer) {
		t.Fatalf("expected overwritten content len=%d, got len=%d err=%v", len(newer), len(got), err)
	}
	if cnt := countTempFiles(t, localDir); cnt != 0 {
		t.Fatalf("expected 0 leftover temp files after overwrite, got %d", cnt)
	}

	// 3. Failed overwrite during commit preserves existing content and leaves zero temp files
	store.mu.Lock()
	store.testBeforeRename = func(tmpPath, _ string) error {
		st, statErr := os.Stat(tmpPath)
		if statErr != nil || st.Size() != 60 {
			return fmt.Errorf("unexpected temp file state: size=%v err=%v", st, statErr)
		}
		return errors.New("injected disk failure before rename")
	}
	store.mu.Unlock()

	replacement := bytes.Repeat([]byte("D"), 60)
	if _, err := store.Save(ctx, "quote.pdf", replacement, "application/pdf"); err == nil {
		t.Fatalf("expected save to fail on injected error")
	}
	store.mu.Lock()
	store.testBeforeRename = nil
	store.mu.Unlock()

	gotAfterFail, err := store.ReadBytes(ctx, "quote.pdf")
	if err != nil || !bytes.Equal(gotAfterFail, newer) {
		t.Fatalf("failed overwrite corrupted old content: got len=%d err=%v", len(gotAfterFail), err)
	}
	if cnt := countTempFiles(t, localDir); cnt != 0 {
		t.Fatalf("expected 0 leftover temp files, got %d", cnt)
	}

	// 4. Target being an existing directory fails cleanly without clobbering
	if err := os.MkdirAll(filepath.Join(localDir, "dir_conflict.bin"), 0o755); err != nil {
		t.Fatalf("mkdir conflict: %v", err)
	}
	if _, err := store.Save(ctx, "dir_conflict.bin", []byte("hi"), ""); err == nil {
		t.Fatalf("expected save over directory to fail")
	}
	if cnt := countTempFiles(t, localDir); cnt != 0 {
		t.Fatalf("expected 0 leftover temp files after conflict, got %d", cnt)
	}

	// 5. Internal temp prefix names are rejected and DeleteByPrefix never deletes temp files
	if _, err := store.Save(ctx, localTempPrefix+"fake.bin", []byte("bad"), ""); err == nil {
		t.Fatalf("expected save with internal temp prefix to be rejected")
	}
	if _, ok := ExtractFilename("/api/v1/media/" + localTempPrefix + "fake.bin"); ok {
		t.Fatalf("expected ExtractFilename to reject internal temp prefix")
	}
	sentinelTmp := filepath.Join(localDir, localTempPrefix+"active")
	if err := os.WriteFile(sentinelTmp, []byte("tmp"), 0o644); err != nil {
		t.Fatalf("write sentinel tmp: %v", err)
	}
	store.DeleteByPrefix(ctx, localTempPrefix, "")
	if _, err := os.Stat(sentinelTmp); err != nil {
		t.Fatalf("expected DeleteByPrefix not to delete internal temp file: %v", err)
	}
	_ = os.Remove(sentinelTmp)
}

func TestLocalMediaConcurrentOverwritesNeverExposePartialFileToReader(t *testing.T) {
	ctx := context.Background()
	localDir := filepath.Join(t.TempDir(), "atomic_reader")
	store := NewMediaStore(localDir, nil)

	payloadA := bytes.Repeat([]byte("X"), 64*1024)
	payloadB := bytes.Repeat([]byte("Y"), 128*1024)
	if _, err := store.Save(ctx, "shared.bin", payloadA, "application/octet-stream"); err != nil {
		t.Fatalf("seed shared.bin: %v", err)
	}

	stopReading := make(chan struct{})
	readErrCh := make(chan error, 1)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stopReading:
				return
			default:
				data, err := store.ReadBytes(ctx, "shared.bin")
				if err != nil {
					select {
					case readErrCh <- fmt.Errorf("read failed: %w", err):
					default:
					}
					return
				}
				if !bytes.Equal(data, payloadA) && !bytes.Equal(data, payloadB) {
					select {
					case readErrCh <- fmt.Errorf("observed partial/torn file of length %d", len(data)):
					default:
					}
					return
				}
			}
		}
	}()

	for i := 0; i < 40; i++ {
		buf := payloadA
		if i%2 == 0 {
			buf = payloadB
		}
		if _, err := store.Save(ctx, "shared.bin", buf, "application/octet-stream"); err != nil {
			close(stopReading)
			wg.Wait()
			t.Fatalf("writer iteration %d failed: %v", i, err)
		}
	}
	close(stopReading)
	wg.Wait()

	select {
	case rErr := <-readErrCh:
		t.Fatal(rErr)
	default:
	}
	if cnt := countTempFiles(t, localDir); cnt != 0 {
		t.Fatalf("expected 0 temp files, got %d", cnt)
	}
}

func TestMediaStoreOSSAndLocalFallbackSemantics(t *testing.T) {
	mock := newMockOSSServer(t, "quota-bucket", "LTAI5tKey", "SecretKeyValue")
	localDir := filepath.Join(t.TempDir(), "media_oss")

	t.Setenv("SEALO_OSS_ENDPOINT", mock.srv.URL)
	t.Setenv("SEALO_OSS_BUCKET", "quota-bucket")
	t.Setenv("SEALO_OSS_ACCESS_KEY_ID", "LTAI5tKey")
	t.Setenv("SEALO_OSS_ACCESS_KEY_SECRET", "SecretKeyValue")

	store := NewMediaStore(localDir, nil)
	ctx := context.Background()

	// 1. OSS healthy -> saves remotely and does not leave local copy
	ossPayload := bytes.Repeat([]byte("O"), 100)
	if _, err := store.Save(ctx, "big_oss.bin", ossPayload, "application/octet-stream"); err != nil {
		t.Fatalf("OSS Save failed: %v", err)
	}
	if _, ok := store.LocalFilePath("big_oss.bin"); ok {
		t.Fatalf("expected big_oss.bin not stored locally when OSS upload succeeded")
	}
	gotOSS, err := store.ReadBytes(ctx, "big_oss.bin")
	if err != nil || !bytes.Equal(gotOSS, ossPayload) {
		t.Fatalf("OSS readback mismatch: err=%v len=%d", err, len(gotOSS))
	}

	// 2. OSS fails -> falls back to atomic local disk write
	mock.mu.Lock()
	mock.failPuts = true
	mock.mu.Unlock()

	fallbackPayload := bytes.Repeat([]byte("F"), 64)
	if _, err := store.Save(ctx, "fallback_ok.bin", fallbackPayload, "application/octet-stream"); err != nil {
		t.Fatalf("expected fallback to local disk to succeed, got %v", err)
	}
	if _, ok := store.LocalFilePath("fallback_ok.bin"); !ok {
		t.Fatalf("expected fallback_ok.bin to exist locally")
	}
	gotLocal, err := store.ReadBytes(ctx, "fallback_ok.bin")
	if err != nil || !bytes.Equal(gotLocal, fallbackPayload) {
		t.Fatalf("local fallback readback mismatch: err=%v len=%d", err, len(gotLocal))
	}
	if cnt := countTempFiles(t, localDir); cnt != 0 {
		t.Fatalf("expected 0 temp files after fallback save, got %d", cnt)
	}
}
