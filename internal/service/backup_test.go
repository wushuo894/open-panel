package service

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/wushuo894/open-panel/internal/config"
	"github.com/wushuo894/open-panel/internal/model"
)

func TestConfigBackupExportAndImport(t *testing.T) {
	srcDir := t.TempDir()
	srcRepo, err := config.NewRepository(srcDir)
	if err != nil {
		t.Fatalf("NewRepository: %v", err)
	}
	srcBackup, err := NewConfigBackupService(srcRepo)
	if err != nil {
		t.Fatalf("NewConfigBackupService: %v", err)
	}

	assetName := "icon-test-123456.png"
	assetContent := []byte("fake-png-bytes")
	if err := os.WriteFile(filepath.Join(srcDir, "uploads", assetName), assetContent, 0o644); err != nil {
		t.Fatalf("write asset: %v", err)
	}
	_, err = srcRepo.Update(func(cfg *model.PanelConfig) {
		cfg.Site.Title = "Backup Test Panel"
		cfg.Site.Icon = "assets/uploads/" + assetName
	})
	if err != nil {
		t.Fatalf("update config: %v", err)
	}

	var buf bytes.Buffer
	if err := srcBackup.ExportTo(&buf); err != nil {
		t.Fatalf("ExportTo failed: %v", err)
	}

	dstDir := t.TempDir()
	dstRepo, err := config.NewRepository(dstDir)
	if err != nil {
		t.Fatalf("dst NewRepository: %v", err)
	}
	dstBackup, err := NewConfigBackupService(dstRepo)
	if err != nil {
		t.Fatalf("dst NewConfigBackupService: %v", err)
	}

	imported, err := dstBackup.ImportArchive("backup.zip", int64(buf.Len()), buf.Bytes())
	if err != nil {
		t.Fatalf("ImportArchive failed: %v", err)
	}
	if imported.Site.Title != "Backup Test Panel" {
		t.Fatalf("expected restored title, got %q", imported.Site.Title)
	}
	restoredAsset, err := os.ReadFile(filepath.Join(dstDir, "uploads", assetName))
	if err != nil || !bytes.Equal(restoredAsset, assetContent) {
		t.Fatalf("expected restored asset to match, err=%v", err)
	}
}
