package vault

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCleanIngestAccounts(t *testing.T) {
	s := &Service{}
	names, err := s.cleanIngestAccounts([]string{" A@B.com ", "a@b.com", "c@d.com"})
	if err != nil {
		t.Fatal(err)
	}
	if len(names) != 2 || names[0] != "A@B.com" || names[1] != "c@d.com" {
		t.Fatalf("unexpected dedupe result: %#v", names)
	}
	if _, err := s.cleanIngestAccounts([]string{" ", "..", "a/b"}); err == nil {
		t.Fatal("invalid account names should be rejected")
	}
	if _, err := s.cleanIngestAccounts(nil); err == nil {
		t.Fatal("empty account selection should be rejected")
	}
}

func TestBackupProfileReady(t *testing.T) {
	root := t.TempDir()
	account := filepath.Join(root, "acc@example.com")
	if backupProfileReady(root, "acc@example.com") {
		t.Fatal("empty account directory should not be ready")
	}
	if err := os.MkdirAll(filepath.Join(account, "Mail"), 0o755); err != nil {
		t.Fatal(err)
	}
	if backupProfileReady(root, "acc@example.com") {
		t.Fatal("missing messages.db should not be ready")
	}
	if err := os.WriteFile(filepath.Join(account, "messages.db"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !backupProfileReady(root, "acc@example.com") {
		t.Fatal("account with messages.db and Mail should be ready")
	}
}

func TestIngestReportFillCounts(t *testing.T) {
	r := &IngestReport{Items: []IngestItem{
		{Name: "a", Status: "created"},
		{Name: "b", Status: "skipped"},
		{Name: "c", Status: "failed"},
		{Name: "d", Status: "created"},
	}}
	r.fillCounts()
	if r.Created != 2 || r.Skipped != 1 || r.Failed != 1 {
		t.Fatalf("unexpected counts: %+v", r)
	}
}
