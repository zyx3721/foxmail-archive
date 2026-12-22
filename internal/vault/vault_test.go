package vault

import (
	"path/filepath"
	"testing"

	"foxmail-archive/internal/config"
)

func TestSaveSettingsResetsDefaults(t *testing.T) {
	base := t.TempDir()
	cfg := &config.Config{
		AppDir:           base,
		DataDir:          filepath.Join(base, "data"),
		VaultPath:        filepath.Join(base, "data", "vault.json"),
		DefaultBackupDir: filepath.Join(base, "backup"),
	}
	t.Setenv("FOXMAIL_ROOT", "")
	t.Setenv("VAULT_BACKUP_DIR", "")
	svc := New(cfg, nil)

	customBackup := filepath.Join(base, "custom-backup")
	customRoot := filepath.Join(base, "custom-root")
	if err := svc.SaveSettings(customBackup, customRoot); err != nil {
		t.Fatalf("SaveSettings custom: %v", err)
	}
	v := cfg.LoadVault()
	if v.BackupDir != customBackup || v.FoxmailRoot != customRoot {
		t.Fatalf("saved values = backup %q root %q", v.BackupDir, v.FoxmailRoot)
	}

	if err := svc.SaveSettings("", ""); err != nil {
		t.Fatalf("SaveSettings reset: %v", err)
	}
	v = cfg.LoadVault()
	if v.BackupDir != cfg.DefaultBackupDir {
		t.Fatalf("reset backup dir = %q, want %q", v.BackupDir, cfg.DefaultBackupDir)
	}
	if v.FoxmailRoot != "" {
		t.Fatalf("reset foxmail root = %q, want empty", v.FoxmailRoot)
	}
}
