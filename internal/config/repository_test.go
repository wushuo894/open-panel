package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRepositoryInitAndNormalize(t *testing.T) {
	dir := t.TempDir()
	repo, err := NewRepository(dir)
	if err != nil {
		t.Fatalf("NewRepository failed: %v", err)
	}
	cfg := repo.Get()
	if cfg.SchemaVersion != 10 {
		t.Fatalf("expected schemaVersion=10, got %d", cfg.SchemaVersion)
	}
	if cfg.Security.JwtSecret == "" {
		t.Fatalf("expected generated jwtSecret")
	}
	if len(cfg.Groups) < 2 || len(cfg.Cards) < 5 {
		t.Fatalf("expected default groups and cards, got groups=%d cards=%d", len(cfg.Groups), len(cfg.Cards))
	}
}

func TestRepositoryLegacySchemaMigration(t *testing.T) {
	dir := t.TempDir()
	legacy := `{
		"schemaVersion": 1,
		"site": {
			"title": "Legacy Panel",
			"background": "https://api.imlazy.ink/img",
			"backgroundOverlay": 0.42,
			"themeColor": "invalid"
		},
		"page": {
			"groupLayout": "unknown",
			"surfaceTransparency": 1.5,
			"surfaceRadius": 99
		},
		"cards": [
			{"id": "c1", "type": "service", "service": {"serviceType": "qbittorrent", "token": "abc"}},
			{"id": "c2", "type": "service", "service": {"serviceType": "unknown-type", "token": "secret"}}
		]
	}`
	if err := os.WriteFile(filepath.Join(dir, "open-panel.json"), []byte(legacy), 0o644); err != nil {
		t.Fatalf("write legacy config: %v", err)
	}
	repo, err := NewRepository(dir)
	if err != nil {
		t.Fatalf("NewRepository failed: %v", err)
	}
	cfg := repo.Get()
	if cfg.SchemaVersion != 10 {
		t.Fatalf("expected migrated schemaVersion=10, got %d", cfg.SchemaVersion)
	}
	if cfg.Site.Background != "assets/default-wallpaper.webp" {
		t.Fatalf("expected migrated background, got %q", cfg.Site.Background)
	}
	if cfg.Site.BackgroundOverlay != 0.20 {
		t.Fatalf("expected migrated overlay 0.20, got %v", cfg.Site.BackgroundOverlay)
	}
	if cfg.Site.ThemeColor != "#d8f257" {
		t.Fatalf("expected fallback themeColor, got %q", cfg.Site.ThemeColor)
	}
	if cfg.Page.GroupLayout != "sections" {
		t.Fatalf("expected fallback groupLayout=sections, got %q", cfg.Page.GroupLayout)
	}
	if cfg.Page.SurfaceTransparency != 0.28 || cfg.Page.SurfaceRadius != 8 {
		t.Fatalf("expected schema 10 defaults, got transparency=%v radius=%d", cfg.Page.SurfaceTransparency, cfg.Page.SurfaceRadius)
	}
	for _, c := range cfg.Cards {
		if c.Id == "c1" && c.Service.ServiceType != "qbit" {
			t.Fatalf("expected qbittorrent -> qbit, got %q", c.Service.ServiceType)
		}
		if c.Id == "c2" && (c.Service.ServiceType != "generic" || c.Service.Token != "") {
			t.Fatalf("expected unknown service -> generic with empty token, got %+v", c.Service)
		}
	}
}
