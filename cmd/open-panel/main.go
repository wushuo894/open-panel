package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/wushuo894/open-panel/internal/auth"
	"github.com/wushuo894/open-panel/internal/config"
	"github.com/wushuo894/open-panel/internal/server"
	"github.com/wushuo894/open-panel/internal/service"
	"github.com/wushuo894/open-panel/web"
)

// Version 由构建时 -ldflags "-X main.Version=..." 注入。
var Version = "1.0.14"

func main() {
	configDir := envOrDefault("OPEN_PANEL_CONFIG_DIR", "./config")
	addr := envOrDefault("SERVER_ADDRESS", "0.0.0.0")
	port := envOrDefault("SERVER_PORT", "57788")

	logFile := setupLogger(configDir)
	if logFile != nil {
		defer logFile.Close()
	}

	slog.Info("Starting Open Panel", "version", Version, "address", addr+":"+port, "configDir", configDir)

	repo, err := config.NewRepository(configDir)
	if err != nil {
		slog.Error("初始化配置仓库失败", "err", err)
		os.Exit(1)
	}

	ipResolver := auth.NewClientIPResolver(repo)
	jwtSvc := auth.NewJWTService()
	authSvc := auth.NewService(repo, jwtSvc)
	authMiddleware := auth.NewMiddleware(repo, ipResolver, authSvc)

	panelSvc := service.NewPanelService(repo)
	backupSvc, err := service.NewConfigBackupService(repo)
	if err != nil {
		slog.Error("初始化备份服务失败", "err", err)
		os.Exit(1)
	}
	softwareSvc := service.NewSoftwareServiceStatusService()
	statusSvc := service.NewStatusService(repo, softwareSvc)
	webScanSvc := service.NewWebScanService()
	dockerUpdateSvc := service.NewDockerUpdateService(repo)
	updateSvc := service.NewUpdateService(repo, Version)

	srv, err := server.New(
		repo,
		ipResolver,
		authSvc,
		authMiddleware,
		panelSvc,
		backupSvc,
		statusSvc,
		webScanSvc,
		dockerUpdateSvc,
		updateSvc,
		web.DistFS(),
	)
	if err != nil {
		slog.Error("初始化 HTTP 服务失败", "err", err)
		os.Exit(1)
	}

	httpServer := &http.Server{
		Addr:              fmt.Sprintf("%s:%s", addr, port),
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 15 * time.Second,
	}

	dockerUpdateSvc.StartBackgroundScheduler()

	errCh := make(chan error, 1)
	go func() {
		slog.Info("Open Panel is listening", "url", fmt.Sprintf("http://%s:%s", addr, port))
		if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			errCh <- err
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	select {
	case sig := <-sigCh:
		slog.Info("收到退出信号，正在优雅关闭", "signal", sig.String())
	case err := <-errCh:
		slog.Error("HTTP 服务异常退出", "err", err)
		os.Exit(1)
	}

	webScanSvc.Shutdown()
	dockerUpdateSvc.Shutdown()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(ctx); err != nil {
		slog.Error("HTTP 服务关闭失败", "err", err)
	}
}

func setupLogger(configDir string) *os.File {
	logsDir := filepath.Join(configDir, "logs")
	var writers []io.Writer
	writers = append(writers, os.Stdout)
	var logFile *os.File
	if err := os.MkdirAll(logsDir, 0o755); err == nil {
		if f, err := os.OpenFile(filepath.Join(logsDir, "open-panel.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644); err == nil {
			logFile = f
			writers = append(writers, f)
		}
	}
	handler := slog.NewTextHandler(io.MultiWriter(writers...), &slog.HandlerOptions{
		Level: slog.LevelInfo,
	})
	slog.SetDefault(slog.New(handler))
	return logFile
}

func envOrDefault(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}
