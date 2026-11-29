package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/sindinyellow/sealo/internal/config"
	"github.com/sindinyellow/sealo/internal/core/server"
	"github.com/sindinyellow/sealo/internal/model"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("[Sealo] load config failed: %v", err)
	}

	db, err := model.OpenDB(cfg.DBDriver, cfg.DBDSN)
	if err != nil {
		log.Fatalf("[Sealo] init database failed: %v", err)
	}
	defer func() { _ = model.CloseDB(db) }()

	srv := server.New(cfg, db)
	defer func() { _ = srv.Close() }()
	srv.AutoRestoreChannels()
	router := srv.Router()

	webURL := resolveLocalURL(cfg.HTTPAddr)

	fmt.Printf("====================================================================\n")
	fmt.Printf("  ✅ Sealo 防飞单 AI-SCRM 服务已启动！（使用期间请勿关闭此窗口）\n")
	fmt.Printf("  📦 当前版本 : Open Source (MIT) | 数据库: %s\n", cfg.DBDriver)
	fmt.Printf("  🌐 工作台网址: %s\n", webURL)
	fmt.Printf("  🛡️ 防护状态 : Sealo Shield 风控盾与号码脱敏已开启（不限通道 / 不限坐席）\n")
	fmt.Printf("====================================================================\n")

	if os.Getenv("SEALO_NO_BROWSER") == "" && runtime.GOOS == "windows" {
		go func() {
			time.Sleep(500 * time.Millisecond)
			_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", webURL).Start()
		}()
	}

	httpSrv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           router,
		ReadHeaderTimeout: 15 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		if err != nil {
			log.Fatalf("[Sealo] http server exited: %v", err)
		}
	case <-ctx.Done():
		log.Println("[Sealo] shutdown signal received, draining connections...")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := httpSrv.Shutdown(shutdownCtx); err != nil {
			log.Printf("[Sealo] http shutdown error: %v", err)
		}
	}
}

func resolveLocalURL(addr string) string {
	trimmed := strings.TrimSpace(addr)
	if strings.HasPrefix(trimmed, ":") {
		return "http://localhost" + trimmed
	}
	if strings.HasPrefix(trimmed, "0.0.0.0:") {
		return "http://localhost:" + strings.TrimPrefix(trimmed, "0.0.0.0:")
	}
	if !strings.HasPrefix(trimmed, "http") {
		return "http://" + trimmed
	}
	return trimmed
}
