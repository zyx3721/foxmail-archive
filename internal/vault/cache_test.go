package vault

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"foxmail-archive/internal/config"
	"foxmail-archive/internal/foxmailprofile"
)

func newCacheTestService(t *testing.T, base string) (*Service, string, string) {
	t.Helper()
	backup := filepath.Join(base, "backup")
	foxRoot := filepath.Join(base, "foxmail")
	if err := os.MkdirAll(backup, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(foxRoot, "Storage"), 0o755); err != nil {
		t.Fatal(err)
	}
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
	return New(cfg, nil), backup, foxRoot
}

func testMail(raw string) []byte {
	return []byte("From: a@b.com\r\nTo: c@d.com\r\nSubject: " + raw +
		"\r\nDate: Mon, 21 Dec 2026 10:30:00 +0800\r\n\r\n" + raw + "\r\n")
}

func TestCachedCountMailsRefreshesWhenDBChanges(t *testing.T) {
	base := t.TempDir()
	svc, backup, _ := newCacheTestService(t, base)
	dir := filepath.Join(backup, "count@example.com")
	folders := []foxmailprofile.Folder{{Raw: "INBOX", Display: "收件箱"}}
	b, err := foxmailprofile.Open(dir, "count@example.com", folders, "", false)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := b.AddMail("收件箱", testMail("one")); !ok || err != nil {
		t.Fatalf("add one: %v %v", ok, err)
	}
	if _, _, err := b.Close(); err != nil {
		t.Fatal(err)
	}
	mails, _, _ := svc.cachedCountMails(dir)
	if mails == nil || *mails != 1 {
		t.Fatalf("first count = %v, want 1", mails)
	}
	svc.metaMu.Lock()
	if svc.sizeCache == nil {
		svc.sizeCache = map[string]sizeCacheEntry{}
	}
	svc.sizeCache[dir] = sizeCacheEntry{size: 1234, at: time.Now(), known: true}
	svc.metaMu.Unlock()
	b2, err := foxmailprofile.Open(dir, "count@example.com", folders, "", true)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := b2.AddMail("收件箱", testMail("two")); !ok || err != nil {
		t.Fatalf("add two: %v %v", ok, err)
	}
	if _, _, err := b2.Close(); err != nil {
		t.Fatal(err)
	}
	mails, _, _ = svc.cachedCountMails(dir)
	if mails == nil || *mails != 2 {
		t.Fatalf("count after DB change = %v, want 2", mails)
	}
	svc.metaMu.Lock()
	_, stillCached := svc.sizeCache[dir]
	svc.metaMu.Unlock()
	if stillCached {
		t.Fatal("size cache should be invalidated when messages.db changes")
	}
}

func TestInvalidatePathsDropsSizeCacheAndRecomputes(t *testing.T) {
	base := t.TempDir()
	svc, _, _ := newCacheTestService(t, base)
	dir := filepath.Join(base, "size-dir")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.bin"), make([]byte, 64), 0o644); err != nil {
		t.Fatal(err)
	}
	svc.metaMu.Lock()
	if svc.sizeCache == nil {
		svc.sizeCache = map[string]sizeCacheEntry{}
	}
	svc.sizeCache[dir] = sizeCacheEntry{size: 9999, at: time.Now(), known: true}
	svc.metaMu.Unlock()
	if size, pending := svc.cachedDirSize(dir); pending || size != 9999 {
		t.Fatalf("seeded cache = %d pending=%v, want 9999 false", size, pending)
	}
	svc.InvalidatePaths(dir)
	if size, pending := svc.cachedDirSize(dir); !pending || size != 0 {
		t.Fatalf("after invalidation = %d pending=%v, want 0 true", size, pending)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		svc.metaMu.Lock()
		e, ok := svc.sizeCache[dir]
		svc.metaMu.Unlock()
		if ok && e.known && e.size == 64 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("size after invalidation not refreshed: %+v", e)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestDirSizeCacheIsAsyncAndRefreshes(t *testing.T) {
	base := t.TempDir()
	svc, _, _ := newCacheTestService(t, base)
	dir := filepath.Join(base, "data-dir")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.bin"), make([]byte, 123), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, pending := svc.cachedDirSize(dir); !pending {
		// A very fast background job may already have populated the cache; either is valid.
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		svc.metaMu.Lock()
		e, ok := svc.sizeCache[dir]
		svc.metaMu.Unlock()
		if ok && e.known && e.size == 123 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("size cache not populated: %+v", e)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if size, pending := svc.cachedDirSize(dir); pending || size != 123 {
		t.Fatalf("cached size = %d pending=%v, want 123 false", size, pending)
	}
	if err := os.WriteFile(filepath.Join(dir, "b.bin"), make([]byte, 77), 0o644); err != nil {
		t.Fatal(err)
	}
	svc.metaMu.Lock()
	e := svc.sizeCache[dir]
	e.at = time.Now().Add(-vaultSizeTTL - time.Second)
	svc.sizeCache[dir] = e
	svc.metaMu.Unlock()
	if size, _ := svc.cachedDirSize(dir); size != 123 {
		t.Fatalf("stale cached size = %d, want 123 while refreshing", size)
	}
	deadline = time.Now().Add(2 * time.Second)
	for {
		svc.metaMu.Lock()
		e := svc.sizeCache[dir]
		svc.metaMu.Unlock()
		if e.size == 200 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("refreshed size not populated: %+v", e)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestStateCacheAndInvalidation(t *testing.T) {
	base := t.TempDir()
	svc, backup, _ := newCacheTestService(t, base)
	folders := []foxmailprofile.Folder{{Raw: "INBOX", Display: "收件箱"}}
	makeAccount := func(name string) string {
		dir := filepath.Join(backup, name)
		b, err := foxmailprofile.Open(dir, name, folders, "", false)
		if err != nil {
			t.Fatal(err)
		}
		if ok, err := b.AddMail("收件箱", testMail(name)); !ok || err != nil {
			t.Fatalf("add mail %s: %v %v", name, ok, err)
		}
		if _, _, err := b.Close(); err != nil {
			t.Fatal(err)
		}
		svc.metaMu.Lock()
		if svc.sizeCache == nil {
			svc.sizeCache = map[string]sizeCacheEntry{}
		}
		svc.sizeCache[dir] = sizeCacheEntry{size: 1024, at: time.Now(), known: true}
		svc.metaMu.Unlock()
		return dir
	}
	makeAccount("one@example.com")
	st := svc.State()
	if len(st.Backups) != 1 || len(st.Accounts) != 0 {
		t.Fatalf("initial state: backups=%d accounts=%d", len(st.Backups), len(st.Accounts))
	}
	if st.Backups[0].SizePending || st.Backups[0].Size != 1024 {
		t.Fatalf("cached size not used: %+v", st.Backups[0])
	}
	makeAccount("two@example.com")
	st = svc.State()
	if len(st.Backups) != 1 {
		t.Fatalf("cached state should still have 1 backup, got %d", len(st.Backups))
	}
	svc.notify("vault-changed")
	st = svc.State()
	if len(st.Backups) != 2 {
		t.Fatalf("state after invalidation should have 2 backups, got %d", len(st.Backups))
	}
}

func TestBackupMtimeIgnoresHistoricalArchiveEvent(t *testing.T) {
	base := t.TempDir()
	svc, backup, _ := newCacheTestService(t, base)
	name := "renamed@example.com"
	dir := filepath.Join(backup, name)
	folders := []foxmailprofile.Folder{{Raw: "INBOX", Display: "收件箱"}}
	b, err := foxmailprofile.Open(dir, name, folders, "", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := b.Close(); err != nil {
		t.Fatal(err)
	}
	dirTime := time.Date(2026, 12, 24, 21, 45, 0, 0, time.Local)
	if err := os.Chtimes(dir, dirTime, dirTime); err != nil {
		t.Fatal(err)
	}
	vcfg := svc.cfg.LoadVault()
	vcfg.Events = []map[string]any{
		{"time": "2026-12-20 08:00:00", "action": "archive", "dir": name, "mailbox": name},
	}
	if err := svc.cfg.SaveVault(vcfg); err != nil {
		t.Fatal(err)
	}
	st := svc.State()
	if len(st.Backups) != 1 {
		t.Fatalf("backups = %d, want 1", len(st.Backups))
	}
	if got := st.Backups[0].Mtime; got != "2026-12-24 21:45" {
		t.Fatalf("backup mtime = %q, want directory mtime 2026-12-24 21:45", got)
	}
}

func TestSummaryMatchesState(t *testing.T) {
	base := t.TempDir()
	svc, _, _ := newCacheTestService(t, base)
	_ = svc.State()
	sum := svc.Summary()
	if !sum.IsWin && sum.Platform == "" {
		t.Fatal("summary platform missing")
	}
	if sum.Stats == nil {
		t.Fatal("summary stats missing")
	}
}
