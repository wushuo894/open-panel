package model

// PanelConfig 表示整个面板的持久化配置，与历史 Java 版 open-panel.json 100% 兼容。
type PanelConfig struct {
	SchemaVersion int            `json:"schemaVersion"`
	Site          *Site          `json:"site"`
	Page          *Page          `json:"page"`
	Security      *Security      `json:"security"`
	Update        *Update        `json:"update,omitempty"`
	Groups        []Group        `json:"groups"`
	Cards         []Card         `json:"cards"`
	SearchEngines []SearchEngine `json:"searchEngines"`
}

type Site struct {
	Title                   string  `json:"title"`
	Icon                    string  `json:"icon"`
	Background              string  `json:"background"`
	BackgroundOverlay       float64 `json:"backgroundOverlay"`
	Theme                   string  `json:"theme"`
	ThemeColor              string  `json:"themeColor"`
	CornerControlsHoverOnly bool    `json:"cornerControlsHoverOnly"`
}

type Page struct {
	Mode                string  `json:"mode"`
	GroupLayout         string  `json:"groupLayout"`
	TabsShowAll         bool    `json:"tabsShowAll"`
	SearchVisible       bool    `json:"searchVisible"`
	SnowEffect          string  `json:"snowEffect"`
	SurfaceTransparency float64 `json:"surfaceTransparency"`
	SurfaceRadius       int     `json:"surfaceRadius"`
	Banner              *Banner `json:"banner"`
	Cover               *Cover  `json:"cover"`
	Footer              *Footer `json:"footer"`
}

type Banner struct {
	Visible     bool   `json:"visible"`
	ShowTime    bool   `json:"showTime"`
	ShowSeconds bool   `json:"showSeconds"`
	ShowDate    bool   `json:"showDate"`
	ShowWeekday bool   `json:"showWeekday"`
	ShowTitle   bool   `json:"showTitle"`
	Title       string `json:"title"`
	ShowQuote   bool   `json:"showQuote"`
	Quote       string `json:"quote"`
}

type Cover struct {
	Wallpapers      []string `json:"wallpapers"`
	IntervalSeconds int      `json:"intervalSeconds"`
	GroupIds        []string `json:"groupIds"`
}

type Footer struct {
	Visible bool     `json:"visible"`
	Lines   []string `json:"lines"`
}

type Security struct {
	Initialized          bool           `json:"initialized"`
	Username             string         `json:"username"`
	PasswordHash         string         `json:"passwordHash"`
	JwtSecret            string         `json:"jwtSecret"`
	TokenVersion         int            `json:"tokenVersion"`
	ActiveSessionId      string         `json:"activeSessionId"`
	AnonymousAccess      bool           `json:"anonymousAccess"`
	ForbidMultipleLogin  bool           `json:"forbidMultipleLogin"`
	ForbidPublicAccess   bool           `json:"forbidPublicAccess"`
	InvalidateOnIpChange bool           `json:"invalidateOnIpChange"`
	LimitLoginAttempts   bool           `json:"limitLoginAttempts"`
	MaxLoginAttempts     int            `json:"maxLoginAttempts"`
	LoginLockMinutes     int            `json:"loginLockMinutes"`
	AllowCors            bool           `json:"allowCors"`
	CorsOrigins          []string       `json:"corsOrigins"`
	IpAllowlist          []string       `json:"ipAllowlist"`
	TrustedProxyIps      []string       `json:"trustedProxyIps"`
	TokenValidHours      int            `json:"tokenValidHours"`
	RevokedTokens        []RevokedToken `json:"revokedTokens"`
}

type RevokedToken struct {
	IdHash    string `json:"idHash"`
	ExpiresAt int64  `json:"expiresAt"`
}

type Update struct {
	AutoCheck     bool   `json:"autoCheck"`
	Notify        bool   `json:"notify"`
	Channel       string `json:"channel"`
	GithubToken   string `json:"githubToken"`
	LastCheckedAt int64  `json:"lastCheckedAt"`
}

type Group struct {
	Id          string `json:"id"`
	Title       string `json:"title"`
	Icon        string `json:"icon"`
	DisplayMode string `json:"displayMode"`
	Enabled     bool   `json:"enabled"`
	Sort        int    `json:"sort"`
}

type Card struct {
	Id            string       `json:"id"`
	GroupId       string       `json:"groupId"`
	Type          string       `json:"type"`
	Title         string       `json:"title"`
	Remark        string       `json:"remark"`
	Icon          string       `json:"icon"`
	IconUrl       string       `json:"iconUrl"`
	IconFrameless bool         `json:"iconFrameless"`
	Enabled       bool         `json:"enabled"`
	Sort          int          `json:"sort"`
	OpenTarget    string       `json:"openTarget"`
	Custom        *CustomCard  `json:"custom,omitempty"`
	System        *SystemCard  `json:"system,omitempty"`
	Service       *ServiceCard `json:"service,omitempty"`
	Docker        *DockerCard  `json:"docker,omitempty"`
	ResolvedUrl   string       `json:"resolvedUrl,omitempty"`
}

type CustomCard struct {
	InternalUrl string `json:"internalUrl"`
	ExternalUrl string `json:"externalUrl"`
}

type SystemCard struct {
	Metric      string `json:"metric"`
	StoragePath string `json:"storagePath"`
}

type ServiceCard struct {
	ServiceType string `json:"serviceType"`
	InternalUrl string `json:"internalUrl"`
	ExternalUrl string `json:"externalUrl"`
	StatusUrl   string `json:"statusUrl"`
	Token       string `json:"token"`
}

type DockerCard struct {
	ContainerId string `json:"containerId"`
	InternalUrl string `json:"internalUrl"`
	ExternalUrl string `json:"externalUrl"`
}

type SearchEngine struct {
	Id          string `json:"id"`
	Name        string `json:"name"`
	Icon        string `json:"icon"`
	UrlTemplate string `json:"urlTemplate"`
	Enabled     bool   `json:"enabled"`
	Sort        int    `json:"sort"`
}

func NewDefaultSite() *Site {
	return &Site{
		Title:             "Open Panel",
		Icon:              "/icons/icon.svg",
		Background:        "",
		BackgroundOverlay: 0.20,
		Theme:             "system",
		ThemeColor:        "#10b981",
	}
}

func NewDefaultBanner() *Banner {
	return &Banner{
		Visible:     true,
		ShowTime:    true,
		ShowSeconds: true,
		ShowDate:    true,
		ShowWeekday: true,
		ShowTitle:   true,
		Title:       "Open Panel",
		ShowQuote:   true,
		Quote:       "把常用服务放在触手可及的地方",
	}
}

func NewDefaultCover() *Cover {
	return &Cover{
		Wallpapers:      []string{},
		IntervalSeconds: 30,
		GroupIds:        []string{},
	}
}

func NewDefaultFooter() *Footer {
	return &Footer{
		Visible: true,
		Lines:   []string{},
	}
}

func NewDefaultPage() *Page {
	return &Page{
		Mode:                "cover",
		GroupLayout:         "sections",
		TabsShowAll:         true,
		SearchVisible:       true,
		SnowEffect:          "auto",
		SurfaceTransparency: 0.28,
		SurfaceRadius:       8,
		Banner:              NewDefaultBanner(),
		Cover:               NewDefaultCover(),
		Footer:              NewDefaultFooter(),
	}
}

func NewDefaultSecurity() *Security {
	return &Security{
		Username:           "admin",
		TokenVersion:       1,
		AnonymousAccess:    true,
		LimitLoginAttempts: true,
		MaxLoginAttempts:   5,
		LoginLockMinutes:   15,
		CorsOrigins:        []string{},
		IpAllowlist:        []string{},
		TrustedProxyIps:    []string{},
		TokenValidHours:    24,
		RevokedTokens:      []RevokedToken{},
	}
}

func NewDefaultUpdate() *Update {
	return &Update{
		AutoCheck: true,
		Notify:    true,
		Channel:   "stable",
	}
}

func NewEmptyPanelConfig() *PanelConfig {
	return &PanelConfig{
		SchemaVersion: 10,
		Site:          NewDefaultSite(),
		Page:          NewDefaultPage(),
		Security:      NewDefaultSecurity(),
		Update:        NewDefaultUpdate(),
		Groups:        []Group{},
		Cards:         []Card{},
		SearchEngines: []SearchEngine{},
	}
}
