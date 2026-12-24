package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSyncArchiveRootsHydratesSyntheticTask(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "archive")
	zipPath := filepath.Join(root, "alice@example.com", "alice_20261224.zip")
	if err := os.MkdirAll(filepath.Dir(zipPath), 0o755); err != nil {
		t.Fatal(err)
	}
	makeArchiveZip(t, zipPath)
	st, err := Open(filepath.Join(dir, "tasks.db"), nil)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	if _, err := st.SyncArchiveRoots([]string{root}); err != nil {
		t.Fatalf("sync roots: %v", err)
	}
	tasks, err := st.TasksWithZip()
	if err != nil || len(tasks) != 1 {
		t.Fatalf("tasks=%+v err=%v", tasks, err)
	}
	task := tasks[0]
	if !strings.HasPrefix(task.ID, "root_") {
		t.Fatalf("expected synthetic task, got %+v", task)
	}
	if task.FolderCount != 2 || task.MailCount != 2 || task.DoneCount != 2 || task.FailCount != 0 {
		t.Fatalf("synthetic counts not hydrated: %+v", task)
	}
	if task.TotalSize <= 0 || task.DoneSize <= 0 || task.EstSize != 0 {
		t.Fatalf("synthetic sizes not hydrated: %+v", task)
	}
	folders, err := st.FolderProgress(task.ID)
	if err != nil || len(folders) != 2 {
		t.Fatalf("folder progress: %+v err=%v", folders, err)
	}
	totalMails := 0
	for _, f := range folders {
		if f.MailTotal != f.MailDone || f.SizeTotal != f.SizeDone || f.MailTotal <= 0 {
			t.Fatalf("folder progress row not hydrated: %+v", f)
		}
		totalMails += f.MailTotal
	}
	if totalMails != 2 {
		t.Fatalf("folder progress total mails = %d, want 2", totalMails)
	}

	// Simulate an old synthetic record created without metadata; rescan should hydrate it in place.
	if _, err := st.db.Exec(
		`UPDATE tasks SET folder_count=0, mail_count=0, done_count=0, total_size=0, done_size=0 WHERE id=?`,
		task.ID,
	); err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.Exec(`DELETE FROM task_folders WHERE task_id=?`, task.ID); err != nil {
		t.Fatal(err)
	}
	again, err := st.SyncArchiveRoots([]string{root})
	if err != nil || again != 0 {
		t.Fatalf("resync added=%d err=%v", again, err)
	}
	hydrated, err := st.GetTask(task.ID)
	if err != nil || hydrated == nil {
		t.Fatalf("get task: %v", err)
	}
	if hydrated.FolderCount != 2 || hydrated.MailCount != 2 || hydrated.TotalSize <= 0 {
		t.Fatalf("existing synthetic task not rehydrated: %+v", hydrated)
	}
	rows, _ := st.FolderProgress(task.ID)
	if len(rows) != 2 {
		t.Fatalf("existing synthetic folders not rehydrated: %+v", rows)
	}
}
