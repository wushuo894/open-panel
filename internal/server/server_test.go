package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"

	"github.com/wushuo894/open-panel/internal/auth"
	"github.com/wushuo894/open-panel/internal/config"
	"github.com/wushuo894/open-panel/internal/service"
)

func newTestHandler(t *testing.T) http.Handler {
	t.Helper()
	repo, err := config.NewRepository(t.TempDir())
	if err != nil {
		t.Fatalf("NewRepository: %v", err)
	}
	ipResolver := auth.NewClientIPResolver(repo)
	jwtSvc := auth.NewJWTService()
	authSvc := auth.NewService(repo, jwtSvc)
	authMid := auth.NewMiddleware(repo, ipResolver, authSvc)

	panelSvc := service.NewPanelService(repo)
	backupSvc, err := service.NewConfigBackupService(repo)
	if err != nil {
		t.Fatalf("NewConfigBackupService: %v", err)
	}
	softwareSvc := service.NewSoftwareServiceStatusService()
	statusSvc := service.NewStatusService(repo, softwareSvc)
	webScanSvc := service.NewWebScanService()
	dockerUpdateSvc := service.NewDockerUpdateService(repo)
	updateSvc := service.NewUpdateService(repo, "1.0.14")

	uiFS := fstest.MapFS{
		"index.html":    {Data: []byte("<html><body>Open Panel</body></html>")},
		"index.html.gz": {Data: []byte("fake-gzip-bytes")},
	}

	srv, err := New(repo, ipResolver, authSvc, authMid, panelSvc, backupSvc, statusSvc, webScanSvc, dockerUpdateSvc, updateSvc, uiFS)
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	return srv.Handler()
}

func TestEndToEndHTTPFlow(t *testing.T) {
	h := newTestHandler(t)

	// 1. Health check
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/public/health", nil)
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || rec.Header().Get("X-Open-Panel") != "true" {
		t.Fatalf("health failed: code=%d headers=%v", rec.Code, rec.Header())
	}

	// 2. Admin endpoint requires login
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/admin/config", nil)
	h.ServeHTTP(rec, req)
	if rec.Code != 401 {
		t.Fatalf("expected 401 for unauthenticated admin request, got %d", rec.Code)
	}

	// 3. Setup admin account
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/auth/setup", bytes.NewBufferString(`{"username":"admin","password":"password123"}`))
	req.RemoteAddr = "127.0.0.1:12345"
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("setup failed: code=%d body=%s", rec.Code, rec.Body.String())
	}
	var setupResp struct {
		Code int `json:"code"`
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &setupResp); err != nil || setupResp.Data.Token == "" {
		t.Fatalf("expected token from setup, got %s", rec.Body.String())
	}

	// 4. Authenticated admin version & config
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/admin/version", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	req.Header.Set("Authorization", "Bearer "+setupResp.Data.Token)
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || !bytes.Contains(rec.Body.Bytes(), []byte("1.0.14")) {
		t.Fatalf("version failed: code=%d body=%s", rec.Code, rec.Body.String())
	}

	// 5. PWA Manifest
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/manifest.webmanifest", nil)
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || !bytes.Contains(rec.Body.Bytes(), []byte("Open Panel")) {
		t.Fatalf("manifest failed: code=%d body=%s", rec.Code, rec.Body.String())
	}

	// 6. Static UI precompressed gzip & SPA fallback
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/settings", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || rec.Header().Get("Content-Encoding") != "gzip" || rec.Header().Get("Cache-Control") != "no-cache, no-store, must-revalidate" {
		t.Fatalf("expected gzip SPA fallback with no-store, got code=%d enc=%q cc=%q", rec.Code, rec.Header().Get("Content-Encoding"), rec.Header().Get("Cache-Control"))
	}
}
