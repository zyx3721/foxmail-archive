package archiver

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"foxmail-archive/internal/config"
	"foxmail-archive/internal/store"
)

func TestProbeStatePersistsAndMarksInterrupted(t *testing.T) {
	base := t.TempDir()
	dataDir := filepath.Join(base, "data")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{
		AppDir: base, DataDir: dataDir, DBPath: filepath.Join(dataDir, "tasks.db"),
		TmpDir: filepath.Join(base, "tmp"), DefaultArchiveDir: filepath.Join(base, "archive"),
	}
	st, err := store.Open(cfg.DBPath, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	m := NewManager(cfg, st, nil, nil)
	defer m.Shutdown()

	running := &ProbeState{
		Status: ProbeStatusRunning, Mailbox: "a@b.com", Host: "imap.example.com", Port: 993,
		FoldersTotal: 3, FoldersDone: 1, CurrentFolder: "收件箱", FolderMailsDone: 400, FolderMailsTotal: 1200,
		Result: &ProbeResult{Mailbox: "a@b.com", Folders: []ProbeFolder{{Raw: "INBOX", Display: "收件箱", Mails: 1}}},
	}
	raw, _ := json.Marshal(running)
	if err := os.WriteFile(filepath.Join(dataDir, "probe_state.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	m2 := NewManager(cfg, st, nil, nil)
	defer m2.Shutdown()
	snap := m2.ProbeSnapshot()
	if snap.Status != ProbeStatusFail || !strings.Contains(snap.Error, "中断") {
		t.Fatalf("restored running probe should be marked interrupted: %+v", snap)
	}
	if snap.CurrentFolder != "" || snap.FolderMailsDone != 0 {
		t.Fatalf("interrupted probe progress not reset: %+v", snap)
	}

	success := &ProbeState{
		Status: ProbeStatusSuccess, Mailbox: "ok@example.com", Host: "imap.example.com", Port: 993,
		FinishedAt: "2026-12-24 12:00:00", FoldersTotal: 1, FoldersDone: 1,
		Result: &ProbeResult{Mailbox: "ok@example.com", TotalMails: 2, TotalSize: 123, Folders: []ProbeFolder{{Raw: "INBOX", Display: "收件箱", Mails: 2, Size: 123}}},
	}
	raw, _ = json.Marshal(success)
	if err := os.WriteFile(filepath.Join(dataDir, "probe_state.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	m3 := NewManager(cfg, st, nil, nil)
	defer m3.Shutdown()
	snap = m3.ProbeSnapshot()
	if snap.Status != ProbeStatusSuccess || snap.Result == nil || snap.Result.TotalMails != 2 {
		t.Fatalf("successful probe result should persist: %+v", snap)
	}
}
