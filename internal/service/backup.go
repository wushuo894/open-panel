package service

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/wushuo894/open-panel/internal/config"
	"github.com/wushuo894/open-panel/internal/model"
)

const (
	backupConfigEntry     = "open-panel.json"
	backupAssetPrefix     = "assets/uploads/"
	backupMaxArchiveSize  = 200 * 1024 * 1024
	backupMaxConfigSize   = 5 * 1024 * 1024
	backupMaxAssetSize    = 20 * 1024 * 1024
	backupMaxExpandedSize = 256 * 1024 * 1024
	backupMaxEntries      = 2048
)

var (
	backupAssetNamePattern = regexp.MustCompile(`^[a-zA-Z0-9.-]+$`)
	backupAssetExtensions  = map[string]bool{
		"avif": true, "png": true, "webp": true, "jpg": true,
		"jpeg": true, "gif": true, "svg": true, "ico": true,
	}
)

type ConfigBackupService struct {
	repo      *config.Repository
	configDir string
	uploadDir string
}

func NewConfigBackupService(repo *config.Repository) (*ConfigBackupService, error) {
	uploadDir := filepath.Join(repo.ConfigDir(), "uploads")
	if err := os.MkdirAll(uploadDir, 0o755); err != nil {
		return nil, err
	}
	return &ConfigBackupService{
		repo:      repo,
		configDir: repo.ConfigDir(),
		uploadDir: uploadDir,
	}, nil
}

func (s *ConfigBackupService) ExportTo(w io.Writer) error {
	configJSON := s.repo.ExportJSON()
	snapshot, err := s.repo.Parse(configJSON)
	if err != nil {
		return model.Conflictf("导出配置备份失败: %v", err)
	}
	assets, err := referencedAssets(snapshot)
	if err != nil {
		return err
	}

	zw := zip.NewWriter(w)
	fw, err := zw.Create(backupConfigEntry)
	if err != nil {
		_ = zw.Close()
		return model.Conflictf("导出配置备份失败: %v", err)
	}
	if _, err := fw.Write([]byte(configJSON)); err != nil {
		_ = zw.Close()
		return model.Conflictf("导出配置备份失败: %v", err)
	}

	for _, filename := range assets {
		assetPath := filepath.Clean(filepath.Join(s.uploadDir, filename))
		if !isWithinDir(s.uploadDir, assetPath) {
			_ = zw.Close()
			return model.Conflictf("配置引用的资源不存在: %s", filename)
		}
		info, err := os.Stat(assetPath)
		if err != nil || !info.Mode().IsRegular() {
			_ = zw.Close()
			return model.Conflictf("配置引用的资源不存在: %s", filename)
		}
		f, err := os.Open(assetPath)
		if err != nil {
			_ = zw.Close()
			return model.Conflictf("导出配置备份失败: %v", err)
		}
		ew, err := zw.Create(backupAssetPrefix + filename)
		if err != nil {
			_ = f.Close()
			_ = zw.Close()
			return model.Conflictf("导出配置备份失败: %v", err)
		}
		_, copyErr := io.Copy(ew, f)
		_ = f.Close()
		if copyErr != nil {
			_ = zw.Close()
			return model.Conflictf("导出配置备份失败: %v", copyErr)
		}
	}

	if err := zw.Close(); err != nil {
		return model.Conflictf("导出配置备份失败: %v", err)
	}
	return nil
}

func (s *ConfigBackupService) ImportArchive(filename string, size int64, data []byte) (*model.PanelConfig, error) {
	if size <= 0 || int64(len(data)) == 0 || size > backupMaxArchiveSize || int64(len(data)) > backupMaxArchiveSize {
		return nil, model.BadRequest("ZIP 备份为空或超过 200 MB")
	}
	if !strings.HasSuffix(strings.ToLower(filename), ".zip") {
		return nil, model.BadRequest("仅支持导入 .zip 配置备份")
	}
	if !isZipSignature(data) {
		return nil, model.BadRequest("导入文件不是有效的 ZIP 压缩包")
	}

	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, model.BadRequest("导入文件不是有效的 ZIP 压缩包")
	}

	staging, err := os.MkdirTemp(s.configDir, "backup-import-*")
	if err != nil {
		return nil, model.Conflictf("导入配置备份失败: %v", err)
	}
	defer os.RemoveAll(staging)

	if len(zr.File) > backupMaxEntries {
		return nil, model.BadRequest("ZIP 文件条目过多")
	}

	var configJSON string
	hasConfig := false
	assets := make(map[string]string)
	var expandedSize int64

	for _, f := range zr.File {
		name := f.Name
		if f.FileInfo().IsDir() || strings.HasSuffix(name, "/") {
			if name != "assets/" && name != backupAssetPrefix {
				return nil, model.BadRequestf("ZIP 包含不支持的目录: %s", name)
			}
			continue
		}
		if name == backupConfigEntry {
			if hasConfig {
				return nil, model.BadRequest("ZIP 包含重复的 open-panel.json")
			}
			content, err := readZipEntry(f, backupMaxConfigSize, "配置文件超过 5 MB")
			if err != nil {
				return nil, err
			}
			expandedSize += int64(len(content))
			if expandedSize > backupMaxExpandedSize {
				return nil, model.BadRequest("ZIP 解压后的总大小超过 256 MB")
			}
			configJSON = string(content)
			hasConfig = true
		} else if strings.HasPrefix(name, backupAssetPrefix) {
			assetName := strings.TrimPrefix(name, backupAssetPrefix)
			if err := validateAssetFilename(assetName); err != nil {
				return nil, err
			}
			if _, dup := assets[assetName]; dup {
				return nil, model.BadRequestf("ZIP 包含重复资源: %s", assetName)
			}
			content, err := readZipEntry(f, backupMaxAssetSize, "ZIP 中的图片超过 20 MB")
			if err != nil {
				return nil, err
			}
			expandedSize += int64(len(content))
			if expandedSize > backupMaxExpandedSize {
				return nil, model.BadRequest("ZIP 解压后的总大小超过 256 MB")
			}
			if err := validateImageExtension(assetName); err != nil {
				return nil, err
			}
			target := filepath.Join(staging, assetName)
			if err := os.WriteFile(target, content, 0o644); err != nil {
				return nil, model.Conflictf("导入配置备份失败: %v", err)
			}
			assets[assetName] = target
		} else {
			return nil, model.BadRequestf("ZIP 包含不支持的文件: %s", name)
		}
	}

	if !hasConfig {
		return nil, model.BadRequest("ZIP 缺少 open-panel.json")
	}

	imported, err := s.repo.Parse(configJSON)
	if err != nil {
		return nil, model.BadRequest("ZIP 中的 open-panel.json 无效")
	}
	referenced, err := referencedAssets(imported)
	if err != nil {
		return nil, err
	}
	for _, ref := range referenced {
		if _, ok := assets[ref]; !ok {
			return nil, model.BadRequestf("ZIP 缺少配置引用的资源: %s", ref)
		}
	}

	if err := s.restoreAssets(assets); err != nil {
		return nil, err
	}
	if err := s.repo.Replace(imported); err != nil {
		return nil, err
	}
	return s.repo.Get(), nil
}

func (s *ConfigBackupService) restoreAssets(assets map[string]string) error {
	for name, stagedPath := range assets {
		target := filepath.Clean(filepath.Join(s.uploadDir, name))
		if !isWithinDir(s.uploadDir, target) {
			return model.BadRequest("资源路径无效")
		}
		tmpFile, err := os.CreateTemp(s.uploadDir, "backup-*.tmp")
		if err != nil {
			return model.Conflictf("导入配置备份失败: %v", err)
		}
		tmpName := tmpFile.Name()
		src, err := os.Open(stagedPath)
		if err != nil {
			_ = tmpFile.Close()
			_ = os.Remove(tmpName)
			return model.Conflictf("导入配置备份失败: %v", err)
		}
		_, copyErr := io.Copy(tmpFile, src)
		_ = src.Close()
		closeErr := tmpFile.Close()
		if copyErr != nil || closeErr != nil {
			_ = os.Remove(tmpName)
			return model.Conflictf("导入配置备份失败: %v", firstErr(copyErr, closeErr))
		}
		if err := os.Rename(tmpName, target); err != nil {
			_ = os.Remove(tmpName)
			return model.Conflictf("导入配置备份失败: %v", err)
		}
	}
	return nil
}

func referencedAssets(cfg *model.PanelConfig) ([]string, error) {
	seen := make(map[string]bool)
	var result []string
	add := func(val string) error {
		trimmed := strings.TrimSpace(val)
		if trimmed == "" {
			return nil
		}
		normalized := strings.TrimPrefix(strings.ReplaceAll(trimmed, "\\", "/"), "/")
		if !strings.HasPrefix(normalized, backupAssetPrefix) {
			return nil
		}
		name := strings.TrimPrefix(normalized, backupAssetPrefix)
		if err := validateAssetFilename(name); err != nil {
			return err
		}
		if !seen[name] {
			seen[name] = true
			result = append(result, name)
		}
		return nil
	}
	if cfg.Site != nil {
		if err := add(cfg.Site.Icon); err != nil {
			return nil, err
		}
		if err := add(cfg.Site.Background); err != nil {
			return nil, err
		}
	}
	if cfg.Page != nil && cfg.Page.Cover != nil {
		for _, w := range cfg.Page.Cover.Wallpapers {
			if err := add(w); err != nil {
				return nil, err
			}
		}
	}
	for _, c := range cfg.Cards {
		if err := add(c.IconUrl); err != nil {
			return nil, err
		}
	}
	return result, nil
}

func readZipEntry(f *zip.File, limit int64, overLimitMsg string) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, model.BadRequest("导入文件不是有效的 ZIP 压缩包")
	}
	defer rc.Close()

	limited := io.LimitReader(rc, limit+1)
	content, err := io.ReadAll(limited)
	if err != nil {
		return nil, model.BadRequest("导入文件不是有效的 ZIP 压缩包")
	}
	if int64(len(content)) > limit {
		return nil, model.BadRequest(overLimitMsg)
	}
	return content, nil
}

func validateAssetFilename(filename string) error {
	if strings.TrimSpace(filename) == "" || len(filename) > 255 ||
		strings.Contains(filename, "/") || strings.Contains(filename, "\\") ||
		strings.Contains(filename, "..") || !backupAssetNamePattern.MatchString(filename) {
		return model.BadRequest("ZIP 中的资源文件名无效")
	}
	return nil
}

func validateImageExtension(filename string) error {
	idx := strings.LastIndex(filename, ".")
	ext := ""
	if idx >= 0 && idx < len(filename)-1 {
		ext = strings.ToLower(filename[idx+1:])
	}
	if !backupAssetExtensions[ext] {
		return model.BadRequestf("ZIP 中包含不支持的图片格式: %s", filename)
	}
	return nil
}

func isZipSignature(b []byte) bool {
	return len(b) >= 4 && b[0] == 'P' && b[1] == 'K' &&
		((b[2] == 3 && b[3] == 4) || (b[2] == 5 && b[3] == 6) || (b[2] == 7 && b[3] == 8))
}

func isWithinDir(base, target string) bool {
	rel, err := filepath.Rel(base, target)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func firstErr(errs ...error) error {
	for _, e := range errs {
		if e != nil {
			return e
		}
	}
	return nil
}
