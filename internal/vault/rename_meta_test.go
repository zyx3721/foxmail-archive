package vault

import (
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"foxmail-archive/internal/config"
	_ "modernc.org/sqlite"
)

func TestRenameBackupUpdatesProfileIdentity(t *testing.T) {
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
	oldName := "old@example.com"
	newName := "renamed@example.com"
	dir := filepath.Join(backup, oldName)
	if err := os.MkdirAll(filepath.Join(dir, "config"), 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", filepath.Join(dir, "config", "key_value.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE key_value(id INTEGER PRIMARY KEY AUTOINCREMENT, key VARCHAR NOT NULL, val VARCHAR DEFAULT '' NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE UNIQUE INDEX key_value_idx ON key_value(key)`); err != nil {
		t.Fatal(err)
	}
	initial := map[string]string{
		"bind_account": oldName, "name": oldName, "showname": oldName,
		"imapname": oldName, "exchangename": oldName, "pop3name": oldName, "smapname": oldName,
		"nickname": "old", "imapserver": "imap.example.com",
	}
	for k, v := range initial {
		if _, err := db.Exec(`INSERT INTO key_value(key, val) VALUES(?, ?)`, k, v); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	marker := map[string]any{"tool": "foxmail_archive", "mailbox": oldName, "imported_at": "2026-12-24 10:00:00"}
	if data, err := json.Marshal(marker); err != nil {
		t.Fatal(err)
	} else if err := os.WriteFile(filepath.Join(dir, ".mail_archive.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}

	got, warnings, err := svc.RenameBackup(oldName, newName)
	if err != nil || got != newName || len(warnings) != 0 {
		t.Fatalf("rename: got=%q warnings=%v err=%v", got, warnings, err)
	}
	if _, err := os.Stat(filepath.Join(backup, oldName)); !os.IsNotExist(err) {
		t.Fatalf("old dir still exists: %v", err)
	}
	newDir := filepath.Join(backup, newName)
	db, err = sql.Open("sqlite", filepath.Join(newDir, "config", "key_value.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, key := range []string{"bind_account", "name", "showname", "imapname", "exchangename", "pop3name", "smapname"} {
		var val string
		if err := db.QueryRow(`SELECT val FROM key_value WHERE key=?`, key).Scan(&val); err != nil || val != newName {
			t.Fatalf("%s = %q err=%v, want %q", key, val, err, newName)
		}
	}
	var nick, server string
	if err := db.QueryRow(`SELECT val FROM key_value WHERE key='nickname'`).Scan(&nick); err != nil || nick != "renamed" {
		t.Fatalf("nickname = %q err=%v", nick, err)
	}
	if err := db.QueryRow(`SELECT val FROM key_value WHERE key='imapserver'`).Scan(&server); err != nil || server != "imap.example.com" {
		t.Fatalf("imapserver changed: %q err=%v", server, err)
	}
	data, err := os.ReadFile(filepath.Join(newDir, ".mail_archive.json"))
	if err != nil {
		t.Fatal(err)
	}
	var updated map[string]any
	if err := json.Unmarshal(data, &updated); err != nil {
		t.Fatal(err)
	}
	if updated["mailbox"] != newName || updated["renamed_at"] == nil {
		t.Fatalf("marker not updated: %+v", updated)
	}
}
