package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDeleteTaskKeepArchiveAndRestore(t *testing.T) {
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
	if err := st.AddRetry(task.ID, "continue", task.Mailbox, 1, 1, "继续测试", "已提交"); err != nil {
		t.Fatal(err)
	}
	foldersBefore, err := st.FolderProgress(task.ID)
	if err != nil || len(foldersBefore) != 2 {
		t.Fatalf("folders before delete: %+v err=%v", foldersBefore, err)
	}

	if err := st.DeleteTaskKeepArchive(task.ID); err != nil {
		t.Fatalf("delete keep archive: %v", err)
	}
	if got, err := st.GetTask(task.ID); err != nil || got != nil {
		t.Fatalf("task should be deleted: %+v err=%v", got, err)
	}
	deleted, err := st.ListDeletedArchives()
	if err != nil || len(deleted) != 1 {
		t.Fatalf("deleted list=%+v err=%v", deleted, err)
	}
	d := deleted[0]
	if d.ID != task.ID || d.Mailbox != task.Mailbox || d.Missing || d.FolderCount != 2 || d.MailCount != 2 || d.TotalSize <= 0 {
		t.Fatalf("deleted metadata unexpected: %+v", d)
	}

	// Automatic root scans must not resurrect a manually deleted record.
	if n, err := st.SyncArchiveRoots([]string{root}); err != nil || n != 0 {
		t.Fatalf("resync after delete added=%d err=%v", n, err)
	}
	if list, err := st.TasksWithZip(); err != nil || len(list) != 0 {
		t.Fatalf("deleted task was auto restored: %+v err=%v", list, err)
	}

	restored, failed, err := st.RestoreDeletedArchives([]string{task.ID})
	if err != nil || restored != 1 || len(failed) != 0 {
		t.Fatalf("restore restored=%d failed=%+v err=%v", restored, failed, err)
	}
	if list, err := st.ListDeletedArchives(); err != nil || len(list) != 0 {
		t.Fatalf("deleted list after restore=%+v err=%v", list, err)
	}
	got, err := st.GetTask(task.ID)
	if err != nil || got == nil {
		t.Fatalf("restored task missing: %+v err=%v", got, err)
	}
	if got.FolderCount != task.FolderCount || got.MailCount != task.MailCount || got.TotalSize != task.TotalSize || got.DoneSize != task.DoneSize {
		t.Fatalf("restored task metadata changed: got=%+v want=%+v", got, task)
	}
	foldersAfter, err := st.FolderProgress(task.ID)
	if err != nil || len(foldersAfter) != len(foldersBefore) {
		t.Fatalf("folders after restore=%+v err=%v", foldersAfter, err)
	}
	for i := range foldersBefore {
		a, b := foldersBefore[i], foldersAfter[i]
		if a.Raw != b.Raw || a.MailTotal != b.MailTotal || a.MailDone != b.MailDone || a.SizeTotal != b.SizeTotal || a.SizeDone != b.SizeDone {
			t.Fatalf("folder %d changed: got=%+v want=%+v", i, b, a)
		}
	}
	retries, err := st.ListRetries(task.ID)
	if err != nil || len(retries) != 1 || retries[0].Message != "继续测试" || retries[0].Result != "已提交" {
		t.Fatalf("retries after restore=%+v err=%v", retries, err)
	}
	if n, err := st.SyncArchiveRoots([]string{root}); err != nil || n != 0 {
		t.Fatalf("resync after restore added=%d err=%v", n, err)
	}
}

func TestRestoreDeletedArchiveMissingZip(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "archive")
	zipPath := filepath.Join(root, "bob@example.com", "bob_20261224.zip")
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
		t.Fatal(err)
	}
	tasks, _ := st.TasksWithZip()
	if len(tasks) != 1 {
		t.Fatalf("expected one synthetic task, got %+v", tasks)
	}
	if err := st.DeleteTaskKeepArchive(tasks[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(zipPath); err != nil {
		t.Fatal(err)
	}
	deleted, err := st.ListDeletedArchives()
	if err != nil || len(deleted) != 1 || !deleted[0].Missing {
		t.Fatalf("missing zip should be flagged: %+v err=%v", deleted, err)
	}
	restored, failed, err := st.RestoreDeletedArchives([]string{tasks[0].ID})
	if err != nil || restored != 0 || len(failed) != 1 || !strings.Contains(failed[0].Error, "不存在") {
		t.Fatalf("restore missing zip restored=%d failed=%+v err=%v", restored, failed, err)
	}
	if list, err := st.GetTask(tasks[0].ID); err != nil || list != nil {
		t.Fatalf("missing zip should not restore task: %+v err=%v", list, err)
	}
}
