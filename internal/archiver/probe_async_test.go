package archiver

import (
	"crypto/tls"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"foxmail-archive/internal/config"
	"foxmail-archive/internal/imapclient"
	"foxmail-archive/internal/store"
	"foxmail-archive/internal/testsupport/imapstub"
)

func TestStartProbeAsyncPersistsStateAndProgress(t *testing.T) {
	var mails []imapstub.Mail
	for i := 1; i <= 3; i++ {
		raw := []byte("From: A <a@b.com>\r\nTo: c@d.com\r\nSubject: probe " + string(rune('0'+i)) +
			"\r\nDate: Mon, 21 Dec 2026 10:30:00 +0800\r\nMessage-ID: <p" + string(rune('0'+i)) + "@x>\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nbody\r\n")
		mails = append(mails, imapstub.Mail{UID: uint32(i), Raw: raw, Date: time.Date(2026, 12, 21, 10, 30, 0, 0, time.FixedZone("CST", 8*3600))})
	}
	stub, err := imapstub.Start("probe@example.com", "secret-password", []imapstub.Folder{{Name: "INBOX", Mails: mails}})
	if err != nil {
		t.Fatalf("stub: %v", err)
	}
	defer stub.Close()
	imapclient.TLSConfigHook = func() *tls.Config { return &tls.Config{InsecureSkipVerify: true} }
	defer func() { imapclient.TLSConfigHook = nil }()

	base := t.TempDir()
	dataDir := filepath.Join(base, "data")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{
		AppDir: base, DataDir: dataDir, DBPath: filepath.Join(dataDir, "tasks.db"),
		SearchDBPath: filepath.Join(dataDir, "mail_search.db"), SettingsPath: filepath.Join(dataDir, "settings.json"),
		VaultPath: filepath.Join(dataDir, "vault.json"), TmpDir: filepath.Join(base, "tmp"),
		DefaultArchiveDir: filepath.Join(base, "archive"), LogDir: filepath.Join(dataDir, "logs"),
		Version: "test", Port: 0, Host: "127.0.0.1",
	}
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(cfg.DBPath, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	m := NewManager(cfg, st, nil, nil)
	defer m.Shutdown()

	state, err := m.StartProbe("probe@example.com", "secret-password", "127.0.0.1", stub.Port())
	if err != nil {
		t.Fatalf("start probe: %v", err)
	}
	if state.Status != ProbeStatusRunning || state.Mailbox != "probe@example.com" {
		t.Fatalf("initial state: %+v", state)
	}
	deadline := time.Now().Add(10 * time.Second)
	var snap *ProbeState
	for time.Now().Before(deadline) {
		snap = m.ProbeSnapshot()
		if snap.Status == ProbeStatusSuccess || snap.Status == ProbeStatusFail {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if snap == nil || snap.Status != ProbeStatusSuccess {
		t.Fatalf("probe did not succeed: %+v", snap)
	}
	if snap.Result == nil || snap.Result.TotalMails != 3 || snap.Result.TotalSize <= 0 || snap.FoldersDone != snap.FoldersTotal || snap.FoldersDone != 1 {
		t.Fatalf("probe result: %+v", snap)
	}
	raw, err := os.ReadFile(filepath.Join(dataDir, "probe_state.json"))
	if err != nil {
		t.Fatalf("read persisted probe state: %v", err)
	}
	if !strings.Contains(string(raw), `"status": "success"`) {
		t.Fatalf("persisted state unexpected: %s", string(raw))
	}
	if strings.Contains(string(raw), "secret-password") {
		t.Fatalf("password must not be persisted: %s", string(raw))
	}
}
