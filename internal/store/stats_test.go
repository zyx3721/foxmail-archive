package store

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStatsUsesActualZipSizeAndTracksRunning(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "tasks.db")
	zipOK := filepath.Join(dir, "ok.zip")
	zipCancelled := filepath.Join(dir, "cancelled.zip")
	if err := os.WriteFile(zipOK, make([]byte, 123), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(zipCancelled, make([]byte, 50), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := Open(dbPath, nil)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	seed := []*Task{
		{ID: "ok", Mailbox: "a@b.com", Status: StatusSuccess, DoneCount: 5, MailCount: 6,
			TotalSize: 999, DoneSize: 500, EstSize: 999, ZipPath: zipOK, EndTime: "2026-12-22 22:27:00"},
		{ID: "ok-missing", Mailbox: "b@b.com", Status: StatusSuccess, DoneCount: 2, MailCount: 2,
			TotalSize: 77, ZipPath: filepath.Join(dir, "missing.zip"), EndTime: "2026-12-21 10:00:00"},
		{ID: "cancel", Mailbox: "c@b.com", Status: StatusCancelled, DoneCount: 1, MailCount: 3,
			TotalSize: 888, ZipPath: zipCancelled, EndTime: "2026-12-20 09:00:00"},
		{ID: "run", Mailbox: "d@b.com", Status: StatusRunning},
		{ID: "wait", Mailbox: "e@b.com", Status: StatusWait},
	}
	for _, task := range seed {
		if err := st.CreateTask(task); err != nil {
			t.Fatalf("create %s: %v", task.ID, err)
		}
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	st, err = Open(dbPath, nil)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer st.Close()
	gotOK, _ := st.GetTask("ok")
	if gotOK == nil || gotOK.TotalSize != 123 {
		t.Fatalf("ok total_size = %+v, want 123", gotOK)
	}
	gotCancel, _ := st.GetTask("cancel")
	if gotCancel == nil || gotCancel.TotalSize != 50 {
		t.Fatalf("cancelled total_size = %+v, want 50", gotCancel)
	}
	gotMissing, _ := st.GetTask("ok-missing")
	if gotMissing == nil || gotMissing.TotalSize != 77 {
		t.Fatalf("missing zip total_size = %+v, want fallback 77", gotMissing)
	}
	stats := st.Stats()
	if stats.CompletedTasks != 2 || stats.TotalMails != 7 || stats.TotalSize != 200 {
		t.Fatalf("stats = %+v, want completed=2 mails=7 size=200", stats)
	}
	if stats.LastArchiveTime != "2026-12-22 22:27:00" {
		t.Fatalf("last_archive_time = %q", stats.LastArchiveTime)
	}
	if stats.RunningTasks != 2 {
		t.Fatalf("running_tasks = %d, want 2", stats.RunningTasks)
	}
}
