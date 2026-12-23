package foxmailenv

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAccountFormatAndHasAccountDir(t *testing.T) {
	root := t.TempDir()
	winDir := filepath.Join(root, "win")
	if err := os.MkdirAll(filepath.Join(winDir, "Accounts"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(winDir, "Accounts", "Account.rec0"), []byte("recf"), 0o644); err != nil {
		t.Fatal(err)
	}
	macDir := filepath.Join(root, "mac")
	if err := os.MkdirAll(filepath.Join(macDir, "Mail"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(macDir, "messages.db"), []byte("db"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := AccountFormat(winDir); got != AccountFormatWindows {
		t.Fatalf("windows account format = %q", got)
	}
	if got := AccountFormat(macDir); got != AccountFormatMac {
		t.Fatalf("mac account format = %q", got)
	}
	if got := AccountFormat(t.TempDir()); got != "" {
		t.Fatalf("unknown account format = %q", got)
	}

	foxRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(foxRoot, AccountsDirName(), "acc@example.com"), 0o755); err != nil {
		t.Fatal(err)
	}
	if !HasAccountDir(foxRoot, "acc@example.com") {
		t.Fatal("existing account directory not detected")
	}
	if HasAccountDir(foxRoot, "missing@example.com") {
		t.Fatal("missing account directory reported as existing")
	}
}
