package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveCreatesDefaultBackupDir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("FOXMAIL_ARCHIVE_HOME", home)
	t.Setenv("VAULT_BACKUP_DIR", "")
	t.Setenv("FOXMAIL_ROOT", "")

	cfg, err := Resolve(0, "", true, "", "test")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	wantBackup := filepath.Join(home, "backup")
	if cfg.DefaultBackupDir != wantBackup {
		t.Fatalf("DefaultBackupDir = %q, want %q", cfg.DefaultBackupDir, wantBackup)
	}
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatalf("EnsureDirs: %v", err)
	}
	if st, err := os.Stat(wantBackup); err != nil || !st.IsDir() {
		t.Fatalf("default backup dir was not created: %v", err)
	}
	if got := cfg.LoadVault().BackupDir; got != wantBackup {
		t.Fatalf("LoadVault().BackupDir = %q, want %q", got, wantBackup)
	}
}

func TestLoadVaultBackupDirPrecedence(t *testing.T) {
	base := t.TempDir()
	cfg := &Config{
		AppDir:           base,
		DataDir:          filepath.Join(base, "data"),
		VaultPath:        filepath.Join(base, "data", "vault.json"),
		DefaultBackupDir: filepath.Join(base, "backup"),
	}
	t.Setenv("VAULT_BACKUP_DIR", "")

	if got := cfg.LoadVault().BackupDir; got != cfg.DefaultBackupDir {
		t.Fatalf("default fallback = %q, want %q", got, cfg.DefaultBackupDir)
	}

	custom := filepath.Join(base, "custom-backup")
	v := cfg.LoadVault()
	v.BackupDir = custom
	if err := cfg.SaveVault(v); err != nil {
		t.Fatalf("SaveVault: %v", err)
	}
	if got := cfg.LoadVault().BackupDir; got != custom {
		t.Fatalf("saved backup dir = %q, want %q", got, custom)
	}

	envBackup := filepath.Join(base, "env-backup")
	t.Setenv("VAULT_BACKUP_DIR", envBackup)
	if got := cfg.LoadVault().BackupDir; got != envBackup {
		t.Fatalf("env override = %q, want %q", got, envBackup)
	}
}
