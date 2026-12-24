package archiver

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"foxmail-archive/internal/config"
	"foxmail-archive/internal/store"
)

func writeImportTestArchive(t *testing.T, zipPath string) {
	t.Helper()
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	w, err := zw.Create("001_收件箱/00001_a.eml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte("From: A <a@b.com>\r\nTo: c@d.com\r\nSubject: import test\r\nDate: Mon, 21 Dec 2026 10:30:00 +0800\r\nMessage-ID: <1@x>\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nbody\r\n")); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestEnsureFoxmailProfilesForWindowsImport(t *testing.T) {
	base := t.TempDir()
	cfg := &config.Config{
		AppDir: base, DataDir: filepath.Join(base, "data"), DBPath: filepath.Join(base, "data", "tasks.db"),
		SearchDBPath: filepath.Join(base, "data", "mail_search.db"), SettingsPath: filepath.Join(base, "data", "settings.json"),
		VaultPath: filepath.Join(base, "data", "vault.json"), TmpDir: filepath.Join(base, "tmp"),
		DefaultArchiveDir: filepath.Join(base, "archive"), LogDir: filepath.Join(base, "data", "logs"),
	}
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(cfg.DBPath, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	zipPath := filepath.Join(base, "mail.zip")
	writeImportTestArchive(t, zipPath)
	task := &store.Task{
		ID: "task-1", Mailbox: "staff@example.com", ImapHost: "imap.example.com", ImapPort: 993,
		Status: store.StatusSuccess, FolderCount: 1, MailCount: 1, DoneCount: 1,
		TotalSize: 100, ArchiveDir: base, ZipPath: zipPath, CreateTime: store.NowStr(),
	}
	if err := st.CreateTask(task); err != nil {
		t.Fatal(err)
	}
	m := NewManager(cfg, st, nil, nil)
	defer m.Shutdown()
	backupDir := filepath.Join(base, "backup")
	if err := os.MkdirAll(backupDir, 0o755); err != nil {
		t.Fatal(err)
	}
	items, err := m.EnsureFoxmailProfiles([]string{task.ID}, backupDir)
	if err != nil || len(items) != 1 {
		t.Fatalf("ensure profiles: items=%+v err=%v", items, err)
	}
	target := filepath.Join(backupDir, "staff@example.com")
	if !fileExists(filepath.Join(target, "messages.db")) || !dirExists(filepath.Join(target, "Mail")) {
		t.Fatalf("profile not generated at %s", target)
	}
	if reused, _ := items[0]["reused"].(bool); reused {
		t.Fatalf("first run should generate a new profile: %+v", items[0])
	}
	if leftovers, _ := filepath.Glob(filepath.Join(backupDir, ".foxmail-import-*")); len(leftovers) > 0 {
		t.Fatalf("temp dirs not cleaned: %v", leftovers)
	}
	again, err := m.EnsureFoxmailProfiles([]string{task.ID}, backupDir)
	if err != nil || len(again) != 1 {
		t.Fatalf("ensure existing profiles: items=%+v err=%v", again, err)
	}
	if reused, _ := again[0]["reused"].(bool); !reused {
		t.Fatalf("second run should reuse existing profile: %+v", again[0])
	}

	if _, err := m.EnsureFoxmailProfiles([]string{task.ID, task.ID}, backupDir); err == nil || !strings.Contains(err.Error(), "重复邮箱") {
		t.Fatalf("duplicate task should be rejected, err=%v", err)
	}

	badTask := *task
	badTask.ID = "task-2"
	badTask.Mailbox = "broken@example.com"
	if err := st.CreateTask(&badTask); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(backupDir, "broken@example.com"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := m.EnsureFoxmailProfiles([]string{badTask.ID}, backupDir); err == nil || !strings.Contains(err.Error(), "不是完整") {
		t.Fatalf("existing non-profile dir should be rejected, err=%v", err)
	}
}
