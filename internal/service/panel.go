package service

import (
	"sort"
	"strings"

	"github.com/wushuo894/open-panel/internal/config"
	"github.com/wushuo894/open-panel/internal/model"
)

type PanelService struct {
	repo *config.Repository
}

func NewPanelService(repo *config.Repository) *PanelService {
	return &PanelService{repo: repo}
}

func (s *PanelService) PublicConfig(requestedNetwork string, clientIsPrivate bool) *model.PanelConfig {
	cfg := s.repo.Get()
	network := normalizeNetwork(requestedNetwork, clientIsPrivate)
	redactSecurity(cfg)
	cfg.Update = nil

	groups := make([]model.Group, 0, len(cfg.Groups))
	enabledGroups := make(map[string]bool)
	for _, g := range cfg.Groups {
		if g.Enabled {
			groups = append(groups, g)
			enabledGroups[g.Id] = true
		}
	}
	sort.SliceStable(groups, func(i, j int) bool { return groups[i].Sort < groups[j].Sort })
	cfg.Groups = groups

	cards := make([]model.Card, 0, len(cfg.Cards))
	for _, c := range cfg.Cards {
		if !c.Enabled || !enabledGroups[c.GroupId] {
			continue
		}
		c.ResolvedUrl = resolveUrl(&c, network)
		if c.Service != nil {
			c.Service.Token = ""
			c.Service.StatusUrl = ""
		}
		cards = append(cards, c)
	}
	sort.SliceStable(cards, func(i, j int) bool { return cards[i].Sort < cards[j].Sort })
	cfg.Cards = cards

	engines := make([]model.SearchEngine, 0, len(cfg.SearchEngines))
	for _, e := range cfg.SearchEngines {
		if e.Enabled {
			engines = append(engines, e)
		}
	}
	sort.SliceStable(engines, func(i, j int) bool { return engines[i].Sort < engines[j].Sort })
	cfg.SearchEngines = engines

	return cfg
}

func (s *PanelService) AdminConfig() *model.PanelConfig {
	cfg := s.repo.Get()
	redactSecrets(cfg)
	return cfg
}

func (s *PanelService) SaveAdminConfig(next *model.PanelConfig) (*model.PanelConfig, error) {
	if next == nil {
		return nil, model.BadRequest("配置不能为空")
	}
	current := s.repo.Get()
	if next.Security == nil {
		next.Security = current.Security
	}
	next.Security.Username = current.Security.Username
	next.Security.PasswordHash = current.Security.PasswordHash
	next.Security.JwtSecret = current.Security.JwtSecret
	next.Security.TokenVersion = current.Security.TokenVersion
	next.Security.ActiveSessionId = current.Security.ActiveSessionId
	next.Security.RevokedTokens = current.Security.RevokedTokens

	if next.Update == nil {
		next.Update = current.Update
	} else if next.Update.GithubToken == "********" {
		next.Update.GithubToken = current.Update.GithubToken
	}

	existingCards := make(map[string]model.Card, len(current.Cards))
	for _, c := range current.Cards {
		if c.Id != "" {
			existingCards[c.Id] = c
		}
	}
	for i := range next.Cards {
		if existing, ok := existingCards[next.Cards[i].Id]; ok {
			preserveMaskedServiceSecrets(&next.Cards[i], &existing)
		}
	}

	normalizeIDs(next)
	if err := s.repo.Replace(next); err != nil {
		return nil, err
	}
	return s.AdminConfig(), nil
}

func (s *PanelService) IsInitialized() bool {
	return s.repo.Get().Security.Initialized
}

func (s *PanelService) IsAnonymousAccess() bool {
	return s.repo.Get().Security.AnonymousAccess
}

func redactSecurity(cfg *model.PanelConfig) {
	pub := model.NewDefaultSecurity()
	pub.Initialized = cfg.Security.Initialized
	pub.AnonymousAccess = cfg.Security.AnonymousAccess
	cfg.Security = pub
}

func redactSecrets(cfg *model.PanelConfig) {
	cfg.Security.PasswordHash = ""
	cfg.Security.JwtSecret = ""
	cfg.Security.ActiveSessionId = ""
	cfg.Security.RevokedTokens = []model.RevokedToken{}
	if cfg.Update != nil {
		if strings.TrimSpace(cfg.Update.GithubToken) == "" {
			cfg.Update.GithubToken = ""
		} else {
			cfg.Update.GithubToken = "********"
		}
	}
	for i := range cfg.Cards {
		if cfg.Cards[i].Service != nil {
			if strings.TrimSpace(cfg.Cards[i].Service.Token) == "" {
				cfg.Cards[i].Service.Token = ""
			} else {
				cfg.Cards[i].Service.Token = "********"
			}
		}
	}
}

func normalizeNetwork(network string, clientIsPrivate bool) string {
	if network == "internal" || network == "external" {
		return network
	}
	if clientIsPrivate {
		return "internal"
	}
	return "external"
}

func resolveUrl(card *model.Card, network string) string {
	var internal, external string
	switch card.Type {
	case "custom":
		if card.Custom != nil {
			internal = card.Custom.InternalUrl
			external = card.Custom.ExternalUrl
		}
	case "service":
		if card.Service != nil {
			internal = card.Service.InternalUrl
			external = card.Service.ExternalUrl
		}
	case "docker":
		if card.Docker != nil {
			internal = card.Docker.InternalUrl
			external = card.Docker.ExternalUrl
		}
	default:
		return ""
	}
	if network == "internal" {
		if strings.TrimSpace(internal) != "" {
			return internal
		}
		return external
	}
	if strings.TrimSpace(external) != "" {
		return external
	}
	return internal
}

func normalizeIDs(cfg *model.PanelConfig) {
	for i := range cfg.Groups {
		if strings.TrimSpace(cfg.Groups[i].Id) == "" {
			cfg.Groups[i].Id = config.NewUUID()
		}
	}
	for i := range cfg.Cards {
		if strings.TrimSpace(cfg.Cards[i].Id) == "" {
			cfg.Cards[i].Id = config.NewUUID()
		}
	}
	for i := range cfg.SearchEngines {
		if strings.TrimSpace(cfg.SearchEngines[i].Id) == "" {
			cfg.SearchEngines[i].Id = config.NewUUID()
		}
	}
}

func preserveMaskedServiceSecrets(card, existing *model.Card) {
	if card.Service == nil || existing.Service == nil {
		return
	}
	if card.Service.Token == "********" {
		card.Service.Token = existing.Service.Token
	}
}
