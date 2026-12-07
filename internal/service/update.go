package service

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/wushuo894/open-panel/internal/config"
	"github.com/wushuo894/open-panel/internal/model"
)

const githubReleaseAPI = "https://api.github.com/repos/wushuo894/open-panel/releases/latest"

var nonVersionChars = regexp.MustCompile(`[^0-9.]`)

type UpdateService struct {
	repo           *config.Repository
	currentVersion string
	client         *http.Client
}

func NewUpdateService(repo *config.Repository, currentVersion string) *UpdateService {
	if strings.TrimSpace(currentVersion) == "" {
		currentVersion = "dev"
	}
	return &UpdateService{
		repo:           repo,
		currentVersion: currentVersion,
		client: &http.Client{
			Timeout: 12 * time.Second,
		},
	}
}

func (s *UpdateService) Current() map[string]any {
	return map[string]any{
		"currentVersion": s.currentVersion,
	}
}

func (s *UpdateService) Check() (map[string]any, error) {
	release, err := s.fetchRelease()
	if err != nil {
		return nil, err
	}
	tagName, _ := release["tag_name"].(string)
	latest := strings.TrimLeft(tagName, "vV")
	htmlURL, _ := release["html_url"].(string)
	publishedAt, _ := release["published_at"].(string)
	notes, _ := release["body"].(string)

	return map[string]any{
		"currentVersion": s.currentVersion,
		"latestVersion":  latest,
		"available":      compareVersions(latest, s.currentVersion) > 0,
		"releaseUrl":     htmlURL,
		"publishedAt":    publishedAt,
		"notes":          notes,
	}, nil
}

func (s *UpdateService) Install() (map[string]any, error) {
	if runtime.GOOS == "windows" {
		return nil, model.Conflict("项目自更新不支持 Windows")
	}
	exePath, err := os.Executable()
	if err != nil {
		return nil, model.Conflictf("无法确定当前可执行文件路径: %v", err)
	}
	exePath, _ = filepath.EvalSymlinks(exePath)
	if strings.Contains(exePath, "go-build") || strings.Contains(exePath, os.TempDir()) {
		return nil, model.Conflict("开发环境不能执行自动更新")
	}

	release, err := s.fetchRelease()
	if err != nil {
		return nil, err
	}
	asset, err := matchReleaseAsset(release)
	if err != nil {
		return nil, err
	}
	digest, _ := asset["digest"].(string)
	if !strings.HasPrefix(digest, "sha256:") {
		return nil, model.Conflict("发行文件缺少 SHA-256 摘要，已拒绝更新")
	}
	downloadURL, _ := asset["browser_download_url"].(string)
	if downloadURL == "" {
		return nil, model.Conflict("发行文件缺少下载地址")
	}

	downloaded := exePath + ".new"
	if err := s.download(downloadURL, downloaded); err != nil {
		return nil, err
	}
	if err := verifySHA256(downloaded, strings.TrimPrefix(digest, "sha256:")); err != nil {
		_ = os.Remove(downloaded)
		return nil, err
	}
	if err := os.Chmod(downloaded, 0o755); err != nil {
		_ = os.Remove(downloaded)
		return nil, model.Conflictf("设置新程序权限失败: %v", err)
	}
	if err := os.Rename(downloaded, exePath); err != nil {
		_ = os.Remove(downloaded)
		return nil, model.Conflictf("替换容器内程序失败: %v", err)
	}

	go func() {
		time.Sleep(1 * time.Second)
		os.Exit(0)
	}()

	tagName, _ := release["tag_name"].(string)
	return map[string]any{
		"restarting": true,
		"version":    tagName,
	}, nil
}

func matchReleaseAsset(release map[string]any) (map[string]any, error) {
	rawAssets, _ := release["assets"].([]any)
	wantedExact := fmt.Sprintf("open-panel-%s-%s", runtime.GOOS, runtime.GOARCH)
	for _, item := range rawAssets {
		asset, ok := item.(map[string]any)
		if !ok {
			continue
		}
		name, _ := asset["name"].(string)
		if name == wantedExact {
			return asset, nil
		}
	}
	return nil, model.Conflictf("发行版没有匹配当前平台 (%s/%s) 的可执行文件", runtime.GOOS, runtime.GOARCH)
}

func (s *UpdateService) fetchRelease() (map[string]any, error) {
	req, err := http.NewRequest(http.MethodGet, githubReleaseAPI, nil)
	if err != nil {
		return nil, model.Conflictf("检查更新失败: %v", err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "Open-Panel/"+s.currentVersion)
	if token := strings.TrimSpace(s.repo.Get().Update.GithubToken); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, model.Conflictf("检查更新失败: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, model.Conflictf("GitHub 返回 HTTP %d", resp.StatusCode)
	}
	var out map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, model.Conflictf("检查更新失败: %v", err)
	}
	return out, nil
}

func (s *UpdateService) download(url, target string) error {
	dlClient := &http.Client{Timeout: 5 * time.Minute}
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return model.Conflictf("下载更新失败: %v", err)
	}
	req.Header.Set("User-Agent", "Open-Panel/"+s.currentVersion)
	resp, err := dlClient.Do(req)
	if err != nil {
		return model.Conflictf("下载更新失败: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return model.Conflictf("下载更新失败: HTTP %d", resp.StatusCode)
	}
	f, err := os.Create(target)
	if err != nil {
		return model.Conflictf("下载更新失败: %v", err)
	}
	_, copyErr := io.Copy(f, resp.Body)
	closeErr := f.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(target)
		return model.Conflictf("下载更新失败: %v", firstErr(copyErr, closeErr))
	}
	return nil
}

func verifySHA256(filePath, expected string) error {
	f, err := os.Open(filePath)
	if err != nil {
		return model.Conflict("更新文件校验失败")
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return model.Conflict("更新文件校验失败")
	}
	actual := hex.EncodeToString(h.Sum(nil))
	if !strings.EqualFold(actual, expected) {
		return model.Conflict("更新文件校验失败")
	}
	return nil
}

func compareVersions(left, right string) int {
	a := strings.Split(nonVersionChars.ReplaceAllString(left, ""), ".")
	b := strings.Split(nonVersionChars.ReplaceAllString(right, ""), ".")
	maxLen := len(a)
	if len(b) > maxLen {
		maxLen = len(b)
	}
	for i := 0; i < maxLen; i++ {
		av := 0
		if i < len(a) && a[i] != "" {
			av, _ = strconv.Atoi(a[i])
		}
		bv := 0
		if i < len(b) && b[i] != "" {
			bv, _ = strconv.Atoi(b[i])
		}
		if av != bv {
			if av > bv {
				return 1
			}
			return -1
		}
	}
	return 0
}
