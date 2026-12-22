package store

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSyncArchiveRoots(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "archive")
	writeZip := func(rel string) string {
		t.Helper()
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("PK\x03\x04fake"), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	aliceZip := writeZip(filepath.Join("alice@example.com", "alice_20261222.zip"))
	bobZip := writeZip(filepath.Join("bob@example.com", "bob_20261222.zip"))
	writeZip(filepath.Join("alice@example.com", "alice_20261222_平铺.zip"))

	st, err := Open(filepath.Join(dir, "tasks.db"), nil)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	if _, err := st.db.Exec(
		`INSERT INTO tasks(id, mailbox, imap_host, imap_port, status, zip_path) VALUES(?,?,?,?,?,?)`,
		"real1", "bob@example.com", "", 0, StatusSuccess, bobZip,
	); err != nil {
		t.Fatalf("seed real task: %v", err)
	}

	added, err := st.SyncArchiveRoots([]string{root})
	if err != nil {
		t.Fatalf("sync roots: %v", err)
	}
	if added != 1 {
		t.Fatalf("added = %d, want 1", added)
	}

	tasks, err := st.TasksWithZip()
	if err != nil {
		t.Fatalf("list tasks: %v", err)
	}
	if len(tasks) != 2 {
		t.Fatalf("tasks with zip = %d, want 2: %+v", len(tasks), tasks)
	}
	var synthetic *Task
	for i := range tasks {
		if strings.HasPrefix(tasks[i].ID, "root_") {
			synthetic = &tasks[i]
		}
	}
	if synthetic == nil {
		t.Fatal("no synthetic root task inserted")
	}
	if synthetic.Mailbox != "alice@example.com" || synthetic.Status != StatusSuccess ||
		synthetic.ZipPath != aliceZip || synthetic.ArchiveDir != root {
		t.Fatalf("unexpected synthetic task: %+v", *synthetic)
	}

	again, err := st.SyncArchiveRoots([]string{root})
	if err != nil {
		t.Fatalf("resync roots: %v", err)
	}
	if again != 0 {
		t.Fatalf("resync added = %d, want 0", again)
	}

	catalog, err := sql.Open("sqlite", filepath.Join(root, "catalog.db"))
	if err != nil {
		t.Fatalf("open catalog: %v", err)
	}
	defer catalog.Close()
	var count int
	if err := catalog.QueryRow(`SELECT COUNT(*) FROM archives`).Scan(&count); err != nil {
		t.Fatalf("count catalog: %v", err)
	}
	if count != 2 {
		t.Fatalf("catalog rows = %d, want 2 (flat zip excluded)", count)
	}
	var mailbox string
	if err := catalog.QueryRow(`SELECT mailbox FROM archives WHERE zip_path=?`, aliceZip).Scan(&mailbox); err != nil {
		t.Fatalf("query catalog: %v", err)
	}
	if mailbox != "alice@example.com" {
		t.Fatalf("catalog mailbox = %q", mailbox)
	}
}
