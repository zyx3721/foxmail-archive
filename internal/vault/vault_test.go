package vault

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"foxmail-archive/internal/config"
	"foxmail-archive/internal/foxmailenv"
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

func TestRestoreRejectsCrossPlatformBackup(t *testing.T) {
	base := t.TempDir()
	backup := filepath.Join(base, "backup")
	foxRoot := filepath.Join(base, "foxmail")
	cfg := &config.Config{
		AppDir:           base,
		DataDir:          filepath.Join(base, "data"),
		VaultPath:        filepath.Join(base, "data", "vault.json"),
		DefaultBackupDir: backup,
	}
	t.Setenv("FOXMAIL_ROOT", "")
	t.Setenv("VAULT_BACKUP_DIR", "")
	if err := cfg.SaveVault(&config.VaultConfig{BackupDir: backup, FoxmailRoot: foxRoot}); err != nil {
		t.Fatal(err)
	}
	svc := New(cfg, nil)
	name := "collected@example.com"
	dir := filepath.Join(backup, name)
	if foxmailenv.IsWindows {
		if err := os.MkdirAll(filepath.Join(dir, "Mail"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "messages.db"), []byte("db"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.RestoreAccounts([]string{name}); err == nil || !strings.Contains(err.Error(), "macOS") {
			t.Fatalf("windows restore of mac backup should fail, got %v", err)
		}
	} else if foxmailenv.IsMac {
		if err := os.MkdirAll(filepath.Join(dir, "Accounts"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "Accounts", "Account.rec0"), []byte("recf"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.RestoreAccounts([]string{name}); err == nil || !strings.Contains(err.Error(), "Windows") {
			t.Fatalf("mac restore of windows backup should fail, got %v", err)
		}
	} else {
		t.Skip("cross-platform restore guard only applies on Windows/macOS")
	}
	if _, err := os.Stat(dir); err != nil {
		t.Fatalf("rejected restore should leave backup untouched: %v", err)
	}
}
