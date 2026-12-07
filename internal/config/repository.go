package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/wushuo894/open-panel/internal/model"
)

var hexColorPattern = regexp.MustCompile(`(?i)^#[0-9a-f]{6}$`)

type Repository struct {
	mu         sync.RWMutex
	configDir  string
	configFile string
	config     *model.PanelConfig
}

func NewRepository(configDir string) (*Repository, error) {
	absDir, err := filepath.Abs(configDir)
	if err != nil {
		return nil, err
	}
	r := &Repository{
		configDir:  absDir,
		configFile: filepath.Join(absDir, "open-panel.json"),
	}
	if err := r.initialize(); err != nil {
		return nil, err
	}
	return r, nil
}

func (r *Repository) ConfigDir() string {
	return r.configDir
}

func (r *Repository) initialize() error {
	if err := os.MkdirAll(r.configDir, 0o755); err != nil {
		return err
	}
	if data, err := os.ReadFile(r.configFile); err == nil {
		parsed, err := r.Parse(string(data))
		if err != nil {
			return fmt.Errorf("解析配置文件失败: %w", err)
		}
		r.config = parsed
	} else if !os.IsNotExist(err) {
		return err
	}
	if r.config == nil {
		r.config = CreateDefault()
		if err := r.persist(r.config); err != nil {
			return err
		}
	}
	r.normalize(r.config)
	return r.persist(r.config)
}

func (r *Repository) Get() *model.PanelConfig {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return cloneConfig(r.config)
}

func (r *Repository) Replace(next *model.PanelConfig) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	copied := cloneConfig(next)
	r.normalize(copied)
	if err := r.persist(copied); err != nil {
		return model.Conflictf("保存配置失败: %v", err)
	}
	r.config = copied
	return nil
}

func (r *Repository) Update(updater func(*model.PanelConfig)) (*model.PanelConfig, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	next := cloneConfig(r.config)
	updater(next)
	r.normalize(next)
	if err := r.persist(next); err != nil {
		return nil, model.Conflictf("保存配置失败: %v", err)
	}
	r.config = next
	return cloneConfig(r.config), nil
}

func (r *Repository) ExportJSON() string {
	return marshalPretty(r.Get())
}

func (r *Repository) Parse(raw string) (*model.PanelConfig, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "null" {
		return nil, model.BadRequest("配置文件为空")
	}
	// 先用默认结构初始化，确保反序列化缺失字段时与 Java 字段默认初值保持一致
	parsed := model.NewEmptyPanelConfig()
	// 清空默认数组，避免干扰 JSON 中的值，但 SchemaVersion 置 0 以支持旧版本升级
	parsed.SchemaVersion = 0
	if err := json.Unmarshal([]byte(trimmed), parsed); err != nil {
		return nil, err
	}
	return parsed, nil
}

func (r *Repository) persist(value *model.PanelConfig) error {
	data := []byte(marshalPretty(value))
	tmp := r.configFile + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, r.configFile)
}

func (r *Repository) normalize(value *model.PanelConfig) {
	defaults := CreateDefault()
	if value.Site == nil {
		value.Site = defaults.Site
	}
	if value.Page == nil {
		value.Page = defaults.Page
	}
	if value.Page.GroupLayout != "sections" && value.Page.GroupLayout != "tabs" {
		value.Page.GroupLayout = "sections"
	}
	if value.Page.SnowEffect != "auto" && value.Page.SnowEffect != "on" && value.Page.SnowEffect != "off" {
		value.Page.SnowEffect = "auto"
	}
	if value.Page.Banner == nil {
		value.Page.Banner = defaults.Page.Banner
	}
	if value.Page.Cover == nil {
		value.Page.Cover = defaults.Page.Cover
	}
	if value.Page.Cover.Wallpapers == nil {
		value.Page.Cover.Wallpapers = []string{}
	}
	if value.Page.Cover.GroupIds == nil {
		value.Page.Cover.GroupIds = []string{}
	} else if len(value.Page.Cover.GroupIds) > 1 {
		value.Page.Cover.GroupIds = []string{value.Page.Cover.GroupIds[0]}
	}
	if value.Page.Footer == nil {
		value.Page.Footer = defaults.Page.Footer
	}
	if value.Page.Footer.Lines == nil {
		value.Page.Footer.Lines = []string{}
	}
	if value.Security == nil {
		value.Security = defaults.Security
	}
	if value.Security.CorsOrigins == nil {
		value.Security.CorsOrigins = []string{}
	}
	if value.Security.IpAllowlist == nil {
		value.Security.IpAllowlist = []string{}
	}
	if value.Security.TrustedProxyIps == nil {
		value.Security.TrustedProxyIps = []string{}
	}
	if value.Security.RevokedTokens == nil {
		value.Security.RevokedTokens = []model.RevokedToken{}
	}
	if value.Update == nil {
		value.Update = defaults.Update
	}
	if value.Groups == nil {
		value.Groups = []model.Group{}
	}
	if value.Cards == nil {
		value.Cards = []model.Card{}
	}
	if value.SearchEngines == nil {
		value.SearchEngines = []model.SearchEngine{}
	}
	if strings.TrimSpace(value.Security.JwtSecret) == "" {
		value.Security.JwtSecret = defaults.Security.JwtSecret
	}

	if value.SchemaVersion < 2 {
		migrateDefaultWallpaper(value)
	}
	if value.SchemaVersion < 3 {
		hasSystemCard := false
		for _, c := range value.Cards {
			if c.Type == "system" {
				hasSystemCard = true
				break
			}
		}
		if !hasSystemCard {
			AddDefaultSystemGroup(value)
		}
		value.SchemaVersion = 3
	}
	if value.SchemaVersion < 4 {
		AddDefaultDockerGroupIfAvailable(value)
		sort.SliceStable(value.Groups, func(i, j int) bool {
			pi := defaultGroupPriority(value.Groups[i].Title)
			pj := defaultGroupPriority(value.Groups[j].Title)
			if pi != pj {
				return pi < pj
			}
			return value.Groups[i].Sort < value.Groups[j].Sort
		})
		for i := range value.Groups {
			value.Groups[i].Sort = i
		}
		value.SchemaVersion = 4
	}
	if value.SchemaVersion < 5 {
		value.Page.Banner.ShowDate = true
		value.Page.Banner.ShowWeekday = true
		value.SchemaVersion = 5
	}
	normalizeServiceTypes(value)
	if value.SchemaVersion < 6 {
		value.SchemaVersion = 6
	}
	if value.SchemaVersion < 7 {
		if math.Abs(value.Site.BackgroundOverlay-0.42) < 0.0001 {
			value.Site.BackgroundOverlay = 0.20
		}
		value.SchemaVersion = 7
	}
	if value.SchemaVersion < 8 {
		value.Page.TabsShowAll = true
		value.SchemaVersion = 8
	}
	if !hexColorPattern.MatchString(value.Site.ThemeColor) {
		value.Site.ThemeColor = defaults.Site.ThemeColor
	}
	if value.SchemaVersion < 9 {
		value.SchemaVersion = 9
	}
	if value.SchemaVersion < 10 {
		value.Page.SearchVisible = true
		value.Page.SurfaceTransparency = defaults.Page.SurfaceTransparency
		value.Page.SurfaceRadius = defaults.Page.SurfaceRadius
		value.SchemaVersion = 10
	}
	transparency := value.Page.SurfaceTransparency
	if math.IsNaN(transparency) || math.IsInf(transparency, 0) {
		transparency = defaults.Page.SurfaceTransparency
	}
	value.Page.SurfaceTransparency = math.Max(0, math.Min(0.9, transparency))
	if value.Page.SurfaceRadius < 0 {
		value.Page.SurfaceRadius = 0
	} else if value.Page.SurfaceRadius > 32 {
		value.Page.SurfaceRadius = 32
	}
}

func normalizeServiceTypes(value *model.PanelConfig) {
	supported := map[string]bool{
		"generic":  true,
		"emby":     true,
		"ani-rss":  true,
		"qbit":     true,
		"openlist": true,
	}
	for i := range value.Cards {
		card := &value.Cards[i]
		if card.Type == "service" && card.Service != nil {
			t := card.Service.ServiceType
			if strings.EqualFold(t, "qbittorrent") {
				card.Service.ServiceType = "qbit"
			} else if !supported[strings.ToLower(t)] {
				card.Service.ServiceType = "generic"
				card.Service.Token = ""
			}
		}
	}
}

func defaultGroupPriority(title string) int {
	if title == "系统信息" {
		return 0
	}
	if strings.EqualFold(title, "Docker") {
		return 1
	}
	if title == "常用网站" {
		return 2
	}
	return 3
}

func migrateDefaultWallpaper(value *model.PanelConfig) {
	const remoteDefault = "https://api.imlazy.ink/img"
	const oldDefault = "https://images.unsplash.com/photo-1519681393784-d120267933ba3ee?auto=format&fit=crop&w=2400&q=85"
	if len(value.Page.Cover.Wallpapers) == 1 {
		w := value.Page.Cover.Wallpapers[0]
		if w == remoteDefault || w == oldDefault {
			value.Page.Cover.Wallpapers = []string{"assets/default-wallpaper.webp"}
		}
	}
	if value.Site.Background == remoteDefault || value.Site.Background == oldDefault {
		value.Site.Background = "assets/default-wallpaper.webp"
	}
}

func cloneConfig(src *model.PanelConfig) *model.PanelConfig {
	if src == nil {
		return nil
	}
	b, _ := json.Marshal(src)
	var dst model.PanelConfig
	_ = json.Unmarshal(b, &dst)
	return &dst
}

func marshalPretty(v any) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
	return strings.TrimRight(buf.String(), "\n")
}
