package server

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/wushuo894/open-panel/internal/auth"
	"github.com/wushuo894/open-panel/internal/config"
	"github.com/wushuo894/open-panel/internal/model"
	"github.com/wushuo894/open-panel/internal/service"
)

const (
	maxIconSize       = 2 * 1024 * 1024
	maxBackgroundSize = 20 * 1024 * 1024
	maxImportSize     = 205 * 1024 * 1024
)

var (
	uploadFilePattern   = regexp.MustCompile(`^[a-zA-Z0-9.-]+$`)
	safeNameNonAlnum    = regexp.MustCompile(`[^a-z0-9]+`)
	iconExtensions      = map[string]bool{"avif": true, "png": true, "webp": true, "jpg": true, "jpeg": true, "gif": true, "svg": true, "ico": true}
	backgroundExtension = map[string]bool{"avif": true, "png": true, "webp": true, "jpg": true, "jpeg": true, "gif": true}
)

type Server struct {
	repo            *config.Repository
	ipResolver      *auth.ClientIPResolver
	authSvc         *auth.Service
	authMiddleware  *auth.Middleware
	panelSvc        *service.PanelService
	backupSvc       *service.ConfigBackupService
	statusSvc       *service.StatusService
	webScanSvc      *service.WebScanService
	dockerUpdateSvc *service.DockerUpdateService
	updateSvc       *service.UpdateService
	uploadDir       string
	uiFS            fs.FS
}

func New(
	repo *config.Repository,
	ipResolver *auth.ClientIPResolver,
	authSvc *auth.Service,
	authMiddleware *auth.Middleware,
	panelSvc *service.PanelService,
	backupSvc *service.ConfigBackupService,
	statusSvc *service.StatusService,
	webScanSvc *service.WebScanService,
	dockerUpdateSvc *service.DockerUpdateService,
	updateSvc *service.UpdateService,
	uiFS fs.FS,
) (*Server, error) {
	uploadDir := filepath.Join(repo.ConfigDir(), "uploads")
	if err := os.MkdirAll(uploadDir, 0o755); err != nil {
		return nil, err
	}
	return &Server{
		repo:            repo,
		ipResolver:      ipResolver,
		authSvc:         authSvc,
		authMiddleware:  authMiddleware,
		panelSvc:        panelSvc,
		backupSvc:       backupSvc,
		statusSvc:       statusSvc,
		webScanSvc:      webScanSvc,
		dockerUpdateSvc: dockerUpdateSvc,
		updateSvc:       updateSvc,
		uploadDir:       uploadDir,
		uiFS:            uiFS,
	}, nil
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	// Public API
	mux.HandleFunc("GET /api/public/health", s.handleHealth)
	mux.HandleFunc("GET /api/public/panel", s.handlePublicPanel)
	mux.HandleFunc("GET /api/public/system-status", s.handleSystemStatus)
	mux.HandleFunc("GET /api/public/service-status", s.handleServiceStatus)
	mux.HandleFunc("GET /api/public/docker-status", s.handleDockerStatus)

	// Auth API
	mux.HandleFunc("GET /api/auth/status", s.handleAuthStatus)
	mux.HandleFunc("POST /api/auth/setup", s.handleAuthSetup)
	mux.HandleFunc("POST /api/auth/login", s.handleAuthLogin)
	mux.HandleFunc("POST /api/auth/logout", s.handleAuthLogout)

	// Admin API - Config & Account
	mux.HandleFunc("GET /api/admin/config", s.handleAdminGetConfig)
	mux.HandleFunc("PUT /api/admin/config", s.handleAdminSaveConfig)
	mux.HandleFunc("GET /api/admin/config/export", s.handleAdminExportConfig)
	mux.HandleFunc("POST /api/admin/config/import", s.handleAdminImportConfig)
	mux.HandleFunc("POST /api/admin/password", s.handleAdminPassword)
	mux.HandleFunc("POST /api/admin/username", s.handleAdminUsername)

	// Admin API - Assets
	mux.HandleFunc("POST /api/admin/assets/icon", s.handleUploadIcon)
	mux.HandleFunc("POST /api/admin/assets/background", s.handleUploadBackground)

	// Admin API - Docker
	mux.HandleFunc("GET /api/admin/docker/containers", s.handleDockerContainers)
	mux.HandleFunc("POST /api/admin/docker/containers/action", s.handleDockerContainerAction)
	mux.HandleFunc("GET /api/admin/docker/containers/{id}/compose", s.handleDockerCompose)
	mux.HandleFunc("GET /api/admin/docker/images/unused", s.handleDockerPreviewUnused)
	mux.HandleFunc("DELETE /api/admin/docker/images/unused", s.handleDockerCleanupUnused)
	mux.HandleFunc("GET /api/admin/docker", s.handleDockerOverview)
	mux.HandleFunc("POST /api/admin/docker/check", s.handleDockerCheck)
	mux.HandleFunc("POST /api/admin/docker/update", s.handleDockerUpdate)
	mux.HandleFunc("GET /api/admin/docker/jobs/{id}", s.handleDockerJob)
	mux.HandleFunc("DELETE /api/admin/docker/jobs/{id}", s.handleDockerCancelJob)

	// Admin API - Web Scan & Metadata
	mux.HandleFunc("POST /api/admin/scan", s.handleStartScan)
	mux.HandleFunc("POST /api/admin/link-metadata", s.handleLinkMetadata)
	mux.HandleFunc("GET /api/admin/scan/{id}", s.handleGetScan)
	mux.HandleFunc("DELETE /api/admin/scan/{id}", s.handleCancelScan)

	// Admin API - Self Update
	mux.HandleFunc("GET /api/admin/update", s.handleCheckUpdate)
	mux.HandleFunc("GET /api/admin/version", s.handleVersion)
	mux.HandleFunc("POST /api/admin/update/install", s.handleInstallUpdate)

	// Uploaded Assets & PWA Manifest
	mux.HandleFunc("GET /assets/uploads/{filename}", s.handleServeUpload)
	mux.HandleFunc("GET /manifest.webmanifest", s.handleManifest)

	// Frontend Static & SPA fallback
	mux.Handle("/", StaticHandler(s.uiFS))

	return s.authMiddleware.Wrap(mux)
}

// --- Public Handlers ---

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeOK(w, map[string]any{"status": "UP"})
}

func (s *Server) handlePublicPanel(w http.ResponseWriter, r *http.Request) {
	network := r.URL.Query().Get("network")
	if network == "" {
		network = "auto"
	}
	privateClient := s.ipResolver.IsPrivate(s.ipResolver.Resolve(r))
	writeOK(w, s.panelSvc.PublicConfig(network, privateClient))
}

func (s *Server) handleSystemStatus(w http.ResponseWriter, r *http.Request) {
	writeOK(w, s.statusSvc.SystemStatuses())
}

func (s *Server) handleServiceStatus(w http.ResponseWriter, r *http.Request) {
	writeOK(w, s.statusSvc.ServiceStatuses())
}

func (s *Server) handleDockerStatus(w http.ResponseWriter, r *http.Request) {
	writeOK(w, s.statusSvc.DockerStatuses())
}

// --- Auth Handlers ---

func (s *Server) handleAuthStatus(w http.ResponseWriter, r *http.Request) {
	writeOK(w, map[string]any{
		"initialized":     s.panelSvc.IsInitialized(),
		"anonymousAccess": s.panelSvc.IsAnonymousAccess(),
		"authenticated":   auth.ClaimsFromContext(r.Context()) != nil,
		"clientIp":        s.ipResolver.Resolve(r),
	})
}

func (s *Server) handleAuthSetup(w http.ResponseWriter, r *http.Request) {
	var req model.Credentials
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, model.BadRequest("请求体格式错误"))
		return
	}
	res, err := s.authSvc.Setup(req.Username, req.Password, s.ipResolver.Resolve(r))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, res)
}

func (s *Server) handleAuthLogin(w http.ResponseWriter, r *http.Request) {
	var req model.Credentials
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, model.BadRequest("请求体格式错误"))
		return
	}
	res, err := s.authSvc.Login(req.Username, req.Password, s.ipResolver.Resolve(r))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, res)
}

func (s *Server) handleAuthLogout(w http.ResponseWriter, r *http.Request) {
	if err := s.authSvc.Logout(auth.ClaimsFromContext(r.Context())); err != nil {
		writeErr(w, err)
		return
	}
	writeOKEmpty(w)
}

// --- Admin Config & Account Handlers ---

func (s *Server) handleAdminGetConfig(w http.ResponseWriter, r *http.Request) {
	writeOK(w, s.panelSvc.AdminConfig())
}

func (s *Server) handleAdminSaveConfig(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 10*1024*1024))
	if err != nil {
		writeErr(w, model.BadRequest("读取配置失败"))
		return
	}
	parsed, err := s.repo.Parse(string(raw))
	if err != nil {
		writeErr(w, model.BadRequest("配置格式无效"))
		return
	}
	saved, err := s.panelSvc.SaveAdminConfig(parsed)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, saved)
}

func (s *Server) handleAdminExportConfig(w http.ResponseWriter, r *http.Request) {
	filename := "open-panel-" + time.Now().Format("20060102-150405") + ".zip"
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	if err := s.backupSvc.ExportTo(w); err != nil {
		writeErr(w, err)
	}
}

func (s *Server) handleAdminImportConfig(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxImportSize)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeErr(w, model.BadRequest("ZIP 备份为空或超过 200 MB"))
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeErr(w, model.BadRequest("请上传配置文件"))
		return
	}
	defer file.Close()
	data, err := io.ReadAll(file)
	if err != nil {
		writeErr(w, model.BadRequest("读取上传文件失败"))
		return
	}
	if _, err := s.backupSvc.ImportArchive(header.Filename, header.Size, data); err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, s.panelSvc.AdminConfig())
}

func (s *Server) handleAdminPassword(w http.ResponseWriter, r *http.Request) {
	var req model.PasswordChange
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, model.BadRequest("请求体格式错误"))
		return
	}
	if err := s.authSvc.ChangePassword(req.CurrentPassword, req.NewPassword); err != nil {
		writeErr(w, err)
		return
	}
	writeOKEmpty(w)
}

func (s *Server) handleAdminUsername(w http.ResponseWriter, r *http.Request) {
	var req model.UsernameChange
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, model.BadRequest("请求体格式错误"))
		return
	}
	if err := s.authSvc.ChangeUsername(req.CurrentPassword, req.NewUsername); err != nil {
		writeErr(w, err)
		return
	}
	writeOKEmpty(w)
}

// --- Asset Handlers ---

func (s *Server) handleUploadIcon(w http.ResponseWriter, r *http.Request) {
	s.handleUploadAsset(w, r, "icon", maxIconSize, iconExtensions,
		"图标文件为空或超过 2 MB",
		"图标仅支持 AVIF、PNG、WebP、JPG、JPEG、GIF、SVG 和 ICO")
}

func (s *Server) handleUploadBackground(w http.ResponseWriter, r *http.Request) {
	s.handleUploadAsset(w, r, "background", maxBackgroundSize, backgroundExtension,
		"背景图片为空或超过 20 MB",
		"背景图片仅支持 AVIF、PNG、WebP、JPG、JPEG 和 GIF")
}

func (s *Server) handleUploadAsset(w http.ResponseWriter, r *http.Request, prefix string, maxSize int64,
	allowed map[string]bool, sizeErrMsg, extErrMsg string) {
	r.Body = http.MaxBytesReader(w, r.Body, maxSize+1024*1024)
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		writeErr(w, model.BadRequest(sizeErrMsg))
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeErr(w, model.BadRequest(sizeErrMsg))
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxSize+1))
	if err != nil || len(data) == 0 || int64(len(data)) > maxSize {
		writeErr(w, model.BadRequest(sizeErrMsg))
		return
	}
	ext := extractFileExt(header.Filename)
	if !allowed[ext] {
		writeErr(w, model.BadRequest(extErrMsg))
		return
	}
	filename := buildAssetFilename(header.Filename, prefix, ext, data)
	tmp, err := os.CreateTemp(s.uploadDir, prefix+"-*.tmp")
	if err != nil {
		writeErr(w, err)
		return
	}
	tmpName := tmp.Name()
	_, wErr := tmp.Write(data)
	cErr := tmp.Close()
	if wErr != nil || cErr != nil {
		_ = os.Remove(tmpName)
		writeErr(w, fmt.Errorf("保存文件失败"))
		return
	}
	if err := os.Rename(tmpName, filepath.Join(s.uploadDir, filename)); err != nil {
		_ = os.Remove(tmpName)
		writeErr(w, err)
		return
	}
	writeOK(w, map[string]string{"url": "assets/uploads/" + filename})
}

func (s *Server) handleServeUpload(w http.ResponseWriter, r *http.Request) {
	filename := r.PathValue("filename")
	if !uploadFilePattern.MatchString(filename) || strings.Contains(filename, "..") {
		http.NotFound(w, r)
		return
	}
	target := filepath.Clean(filepath.Join(s.uploadDir, filename))
	rel, err := filepath.Rel(s.uploadDir, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		http.NotFound(w, r)
		return
	}
	info, err := os.Stat(target)
	if err != nil || !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=2592000, immutable")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Type", detectMimeType(filename))
	http.ServeFile(w, r, target)
}

// --- Docker Handlers ---

func (s *Server) handleDockerContainers(w http.ResponseWriter, r *http.Request) {
	res, err := s.statusSvc.Containers()
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, res)
}

func (s *Server) handleDockerContainerAction(w http.ResponseWriter, r *http.Request) {
	var req map[string]string
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, model.BadRequest("请求体格式错误"))
		return
	}
	res, err := s.statusSvc.ContainerAction(req["containerId"], req["action"])
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, res)
}

func (s *Server) handleDockerCompose(w http.ResponseWriter, r *http.Request) {
	res, err := s.dockerUpdateSvc.Compose(r.PathValue("id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, res)
}

func (s *Server) handleDockerPreviewUnused(w http.ResponseWriter, r *http.Request) {
	res, err := s.dockerUpdateSvc.PreviewUnusedImages()
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, res)
}

func (s *Server) handleDockerCleanupUnused(w http.ResponseWriter, r *http.Request) {
	var req model.ImageCleanupRequest
	raw, _ := io.ReadAll(io.LimitReader(r.Body, 2*1024*1024))
	var imageIDs []string
	if len(strings.TrimSpace(string(raw))) > 0 {
		if err := json.Unmarshal(raw, &req); err != nil {
			writeErr(w, model.BadRequest("请求体格式错误"))
			return
		}
		imageIDs = req.ImageIds
	}
	res, err := s.dockerUpdateSvc.CleanupUnusedImages(imageIDs)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, res)
}

func (s *Server) handleDockerOverview(w http.ResponseWriter, r *http.Request) {
	writeOK(w, s.dockerUpdateSvc.Overview())
}

func (s *Server) handleDockerCheck(w http.ResponseWriter, r *http.Request) {
	res, err := s.dockerUpdateSvc.StartCheck()
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, res)
}

func (s *Server) handleDockerUpdate(w http.ResponseWriter, r *http.Request) {
	var req model.UpdateRequest
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, model.BadRequest("请求体格式错误"))
		return
	}
	res, err := s.dockerUpdateSvc.StartUpdate(req.ContainerId)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, res)
}

func (s *Server) handleDockerJob(w http.ResponseWriter, r *http.Request) {
	res, err := s.dockerUpdateSvc.Job(r.PathValue("id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, res)
}

func (s *Server) handleDockerCancelJob(w http.ResponseWriter, r *http.Request) {
	if err := s.dockerUpdateSvc.Cancel(r.PathValue("id")); err != nil {
		writeErr(w, err)
		return
	}
	writeOKEmpty(w)
}

// --- Web Scan Handlers ---

func (s *Server) handleStartScan(w http.ResponseWriter, r *http.Request) {
	req := model.ScanRequest{StartPort: 80, EndPort: 65535}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, model.BadRequest("请求体格式错误"))
		return
	}
	res, err := s.webScanSvc.Start(&req)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, res)
}

func (s *Server) handleLinkMetadata(w http.ResponseWriter, r *http.Request) {
	var req model.LinkMetadataRequest
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, model.BadRequest("请求体格式错误"))
		return
	}
	res, err := s.webScanSvc.Lookup(req.Url)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, res)
}

func (s *Server) handleGetScan(w http.ResponseWriter, r *http.Request) {
	res, err := s.webScanSvc.Get(r.PathValue("id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, res)
}

func (s *Server) handleCancelScan(w http.ResponseWriter, r *http.Request) {
	if err := s.webScanSvc.Cancel(r.PathValue("id")); err != nil {
		writeErr(w, err)
		return
	}
	writeOKEmpty(w)
}

// --- Update Handlers ---

func (s *Server) handleCheckUpdate(w http.ResponseWriter, r *http.Request) {
	res, err := s.updateSvc.Check()
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, res)
}

func (s *Server) handleVersion(w http.ResponseWriter, r *http.Request) {
	writeOK(w, s.updateSvc.Current())
}

func (s *Server) handleInstallUpdate(w http.ResponseWriter, r *http.Request) {
	res, err := s.updateSvc.Install()
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, res)
}

// --- PWA Manifest ---

func (s *Server) handleManifest(w http.ResponseWriter, r *http.Request) {
	title := s.repo.Get().Site.Title
	manifest := map[string]any{
		"name":             title,
		"short_name":       title,
		"start_url":        "./",
		"scope":            "./",
		"display":          "standalone",
		"background_color": "#101418",
		"theme_color":      "#e9ff70",
		"icons": []map[string]string{
			{"src": "icons/icon-192.png", "sizes": "192x192", "type": "image/png", "purpose": "any maskable"},
			{"src": "icons/icon-512.png", "sizes": "512x512", "type": "image/png", "purpose": "any maskable"},
			{"src": "icons/icon.svg", "sizes": "any", "type": "image/svg+xml", "purpose": "any maskable"},
		},
	}
	w.Header().Set("Content-Type", "application/manifest+json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(manifest)
}

// --- JSON Helpers ---

func decodeJSON(r *http.Request, dst any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, 4*1024*1024))
	return dec.Decode(dst)
}

func writeOK[T any](w http.ResponseWriter, data T) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(model.Ok(data))
}

func writeOKEmpty(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(model.OkEmpty())
}

func writeErr(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	msg := "服务内部错误: " + err.Error()
	var appErr *model.AppError
	if errors.As(err, &appErr) {
		status = appErr.Status
		msg = appErr.Message
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(model.Error(status, msg))
}

func extractFileExt(original string) string {
	leaf := strings.ReplaceAll(original, "\\", "/")
	if idx := strings.LastIndex(leaf, "/"); idx >= 0 {
		leaf = leaf[idx+1:]
	}
	dot := strings.LastIndex(leaf, ".")
	if dot < 0 || dot == len(leaf)-1 {
		return ""
	}
	return strings.ToLower(leaf[dot+1:])
}

func buildAssetFilename(original, prefix, ext string, data []byte) string {
	leaf := strings.ReplaceAll(original, "\\", "/")
	if idx := strings.LastIndex(leaf, "/"); idx >= 0 {
		leaf = leaf[idx+1:]
	}
	base := leaf
	if dot := strings.LastIndex(leaf, "."); dot > 0 {
		base = leaf[:dot]
	}
	safe := strings.Trim(safeNameNonAlnum.ReplaceAllString(strings.ToLower(base), "-"), "-")
	if safe == "" {
		safe = "image"
	}
	if len(safe) > 48 {
		safe = strings.TrimRight(safe[:48], "-")
	}
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:6])
	return fmt.Sprintf("%s-%s-%s.%s", prefix, safe, hash, ext)
}
