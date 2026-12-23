package foxmailenv

import (
	"bytes"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWindowsImapLoginEmail(t *testing.T) {
	email := WindowsImapLoginEmail("wanhoujun@sunline.cn")
	if len(email) != 20 || !strings.HasSuffix(email, "@local.test") {
		t.Fatalf("unexpected alias format: %q (len %d)", email, len(email))
	}
	if strings.HasPrefix(email, "wanh") != true {
		t.Fatalf("alias should keep readable 4-char prefix: %q", email)
	}
	if got := WindowsImapLoginEmail("  WANHOUJUN@SUNLINE.CN "); got != email {
		t.Fatalf("alias should be deterministic/case-insensitive: %q != %q", got, email)
	}
	if other := WindowsImapLoginEmail("sunprint@sunline.cn"); other == email || len(other) != 20 {
		t.Fatalf("different accounts must have distinct aliases: %q vs %q", email, other)
	}
}

func checkIncomingPorts(t *testing.T, rec []byte, want int) int {
	t.Helper()
	prefix := append([]byte{12, 0, 0, 0}, []byte("IncomingPort")...)
	prefix = append(prefix, 3, 0, 0, 0)
	count := 0
	off := 0
	for {
		i := bytes.Index(rec[off:], prefix)
		if i < 0 {
			break
		}
		pos := off + i + len(prefix)
		if pos+4 > len(rec) {
			t.Fatal("truncated IncomingPort record")
		}
		if got := int(binary.LittleEndian.Uint32(rec[pos : pos+4])); got != want {
			t.Fatalf("IncomingPort = %d, want %d", got, want)
		}
		count++
		off = pos + 4
	}
	if count == 0 {
		t.Fatal("no IncomingPort records found")
	}
	return count
}

func TestWinTemplateSanitizedAndBuild(t *testing.T) {
	_, _, rec, err := loadWinTemplate()
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(rec, []byte("wanhoujun")) || bytes.Contains(rec, utf16LEASCII("wanhoujun")) {
		t.Fatal("embedded template still contains original account name")
	}
	login, cfg, htb, built, err := buildWinTemplateFiles("wanhoujun@sunline.cn", 1143)
	if err != nil {
		t.Fatal(err)
	}
	if login != WindowsImapLoginEmail("wanhoujun@sunline.cn") {
		t.Fatalf("login mismatch: %q", login)
	}
	if len(cfg) != 2048 || len(htb) != 176 || len(built) != winTemplateRec0Size {
		t.Fatalf("unexpected template sizes: cfg=%d htb=%d rec=%d", len(cfg), len(htb), len(built))
	}
	if bytes.Contains(built, []byte(winTemplateEmail)) || bytes.Contains(built, utf16LEASCII(winTemplateEmail)) {
		t.Fatal("placeholder email remains in generated Account.rec0")
	}
	if bytes.Contains(built, utf16LEASCII(winTemplateLocal)) {
		t.Fatal("placeholder local part remains in generated Account.rec0")
	}
	if got := bytes.Count(built, []byte(login)); got != 6 {
		t.Fatalf("generated Account.rec0 contains alias %d times, want 6", got)
	}
	if got := bytes.Count(built, utf16LEASCII(login)); got != 2 {
		t.Fatalf("generated Account.rec0 contains UTF-16 alias %d times, want 2", got)
	}
	if bytes.Contains(cfg, utf16LEASCII(winTemplateLocal)) {
		t.Fatal("placeholder remains in generated Account.cfg")
	}
	if !bytes.Contains(cfg, utf16LEASCII("wanhoujun@sunline.cn")) {
		t.Fatal("generated Account.cfg should display the original email name")
	}
	if checkIncomingPorts(t, built, 1143) == 0 {
		t.Fatal("port not patched")
	}
}

func TestCreateWindowsImapAccount(t *testing.T) {
	if !IsWindows {
		t.Skip("Windows template account creation only runs on Windows")
	}
	root := t.TempDir()
	listPath := filepath.Join(root, ListName)
	initial := append([]byte{0xff, 0xfe}, utf16LEASCII("Storage\\base@example.com\\\r\n")...)
	if err := os.WriteFile(listPath, initial, 0o644); err != nil {
		t.Fatal(err)
	}
	created, err := CreateWindowsImapAccount(root, "wanhoujun@sunline.cn", 1143)
	if err != nil {
		t.Fatal(err)
	}
	if created.LoginEmail != WindowsImapLoginEmail("wanhoujun@sunline.cn") {
		t.Fatalf("unexpected login: %q", created.LoginEmail)
	}
	if created.Dir != filepath.Join(root, "Storage", created.LoginEmail) {
		t.Fatalf("unexpected dir: %q", created.Dir)
	}
	for _, name := range []string{"Account.cfg", "Account.htb", "Account.rec0"} {
		if st, err := os.Stat(filepath.Join(created.Dir, "Accounts", name)); err != nil || st.IsDir() {
			t.Fatalf("missing %s: %v", name, err)
		}
	}
	if st, err := os.Stat(filepath.Join(created.Dir, "FMStorage.gid")); err != nil || st.Size() != 36 {
		t.Fatalf("invalid FMStorage.gid: %v", err)
	}
	rec, err := os.ReadFile(filepath.Join(created.Dir, "Accounts", "Account.rec0"))
	if err != nil {
		t.Fatal(err)
	}
	if len(rec) != winTemplateRec0Size || bytes.Contains(rec, []byte(winTemplateEmail)) {
		t.Fatal("generated Account.rec0 is invalid")
	}
	checkIncomingPorts(t, rec, 1143)
	if !ListRegistered(root)[strings.ToLower(created.LoginEmail)] {
		t.Fatal("new account was not registered in FMStorage.list")
	}
	cfg, err := os.ReadFile(filepath.Join(created.Dir, "Accounts", "Account.cfg"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(cfg, utf16LEASCII("wanhoujun@sunline.cn")) {
		t.Fatal("generated Account.cfg should display the original email name")
	}
	if err := UpdateWindowsAccountDisplay(root, "wanhoujun@sunline.cn"); err != nil {
		t.Fatalf("update display: %v", err)
	}
	if _, err := CreateWindowsImapAccount(root, "wanhoujun@sunline.cn", 1143); !errors.Is(err, ErrFoxmailAccountExists) {
		t.Fatalf("second create should return ErrFoxmailAccountExists, got %v", err)
	}
	second, err := CreateWindowsImapAccount(root, "sunprint@sunline.cn", 143)
	if err != nil {
		t.Fatal(err)
	}
	if second.LoginEmail == created.LoginEmail {
		t.Fatal("different accounts generated the same alias")
	}
	gid1, _ := os.ReadFile(filepath.Join(created.Dir, "FMStorage.gid"))
	gid2, _ := os.ReadFile(filepath.Join(second.Dir, "FMStorage.gid"))
	if bytes.Equal(gid1, gid2) {
		t.Fatal("each account must have a unique FMStorage.gid")
	}
}
