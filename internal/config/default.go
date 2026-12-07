package config

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/wushuo894/open-panel/internal/model"
)

// NewUUID 生成标准 UUID v4 字符串。
func NewUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func randomSecret() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// CreateDefault 生成默认的面板配置。
func CreateDefault() *model.PanelConfig {
	cfg := model.NewEmptyPanelConfig()
	cfg.Security.JwtSecret = randomSecret()

	cfg.Site.Background = "assets/default-wallpaper.webp"
	cfg.Page.Cover.Wallpapers = []string{cfg.Site.Background}
	cfg.Page.Footer.Lines = []string{"Open Panel · Your services, one place"}

	AddDefaultSystemGroup(cfg)
	AddDefaultDockerGroupIfAvailable(cfg)

	groupID := NewUUID()
	cfg.Groups = append(cfg.Groups, model.Group{
		Id:          groupID,
		Title:       "常用网站",
		Icon:        "mdi-view-grid-outline",
		DisplayMode: "detail",
		Enabled:     true,
		Sort:        len(cfg.Groups),
	})

	addLink(cfg, groupID, "知乎", "发现问题背后的答案", "mdi-alpha-z-box", "https://www.zhihu.com/", 0)
	addLink(cfg, groupID, "百度贴吧", "兴趣社区", "mdi-forum-outline", "https://tieba.baidu.com/", 1)
	addLink(cfg, groupID, "QQ邮箱", "收发邮件", "mdi-email-outline", "https://mail.qq.com/", 2)
	addLink(cfg, groupID, "GitHub", "代码与项目", "mdi-github", "https://github.com/", 3)
	addLink(cfg, groupID, "哔哩哔哩", "视频与直播", "mdi-television-play", "https://www.bilibili.com/", 4)
	addLink(cfg, groupID, "YouTube", "视频平台", "mdi-youtube", "https://www.youtube.com/", 5)
	addLink(cfg, groupID, "ChatGPT", "AI 助手", "mdi-robot-outline", "https://chatgpt.com/", 6)
	addLink(cfg, groupID, "Cloudflare", "网络与安全", "mdi-cloud-outline", "https://dash.cloudflare.com/", 7)

	addSearch(cfg, "Google", "mdi-google", "https://www.google.com/search?q={query}", 0)
	addSearch(cfg, "Bing", "mdi-microsoft-bing", "https://www.bing.com/search?q={query}", 1)
	addSearch(cfg, "GitHub", "mdi-github", "https://github.com/search?q={query}", 2)
	return cfg
}

func AddDefaultSystemGroup(cfg *model.PanelConfig) {
	groupID := NewUUID()
	cfg.Groups = append(cfg.Groups, model.Group{
		Id:          groupID,
		Title:       "系统信息",
		Icon:        "mdi-server-outline",
		DisplayMode: "detail",
		Enabled:     true,
		Sort:        len(cfg.Groups),
	})
	addSystem(cfg, groupID, "CPU", "处理器使用率", "mdi-cpu-64-bit", "cpu", 0)
	addSystem(cfg, groupID, "RAM", "已用与总内存", "mdi-memory", "memory", 1)
	addSystem(cfg, groupID, "Network", "累计接收与发送", "mdi-lan", "network", 2)
}

func AddDefaultDockerGroupIfAvailable(cfg *model.PanelConfig) bool {
	if !DockerAvailable() {
		return false
	}
	for _, g := range cfg.Groups {
		if strings.EqualFold(g.Title, "Docker") {
			return false
		}
	}
	cfg.Groups = append(cfg.Groups, model.Group{
		Id:          NewUUID(),
		Title:       "Docker",
		Icon:        "mdi-docker",
		DisplayMode: "detail",
		Enabled:     true,
		Sort:        len(cfg.Groups),
	})
	return true
}

func DockerAvailable() bool {
	if strings.TrimSpace(os.Getenv("DOCKER_HOST")) != "" {
		return true
	}
	if fileExists("/var/run/docker.sock") || fileExists("/run/docker.sock") {
		return true
	}
	if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
		if fileExists(filepath.Join(home, ".docker", "run", "docker.sock")) {
			return true
		}
	}
	return false
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func addLink(cfg *model.PanelConfig, groupID, title, remark, icon, url string, sort int) {
	cfg.Cards = append(cfg.Cards, model.Card{
		Id:         NewUUID(),
		GroupId:    groupID,
		Type:       "custom",
		Title:      title,
		Remark:     remark,
		Icon:       icon,
		Enabled:    true,
		Sort:       sort,
		OpenTarget: "new",
		Custom: &model.CustomCard{
			InternalUrl: url,
			ExternalUrl: url,
		},
	})
}

func addSystem(cfg *model.PanelConfig, groupID, title, remark, icon, metric string, sort int) {
	cfg.Cards = append(cfg.Cards, model.Card{
		Id:         NewUUID(),
		GroupId:    groupID,
		Type:       "system",
		Title:      title,
		Remark:     remark,
		Icon:       icon,
		Enabled:    true,
		Sort:       sort,
		OpenTarget: "self",
		System: &model.SystemCard{
			Metric:      metric,
			StoragePath: ".",
		},
	})
}

func addSearch(cfg *model.PanelConfig, name, icon, template string, sort int) {
	cfg.SearchEngines = append(cfg.SearchEngines, model.SearchEngine{
		Id:          NewUUID(),
		Name:        name,
		Icon:        icon,
		UrlTemplate: template,
		Enabled:     true,
		Sort:        sort,
	})
}
