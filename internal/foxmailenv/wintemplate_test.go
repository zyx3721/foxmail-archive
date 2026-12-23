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
	if login != "wanhoujun@sunline.cn" {
		t.Fatalf("login should use original email: %q", login)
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
		t.Fatalf("generated Account.rec0 contains email %d times, want 6", got)
	}
	if got := bytes.Count(built, utf16LEASCII(login)); got != 2 {
		t.Fatalf("generated Account.rec0 contains UTF-16 email %d times, want 2", got)
	}
	if got := accountEmailFromRec0(built); got != login {
		t.Fatalf("Account.rec0 Account field = %q, want %q", got, login)
	}
	// A 21-character address exercises variable-length RECF block rebuilding.
	longerLogin, _, _, longerRec, err := buildWinTemplateFiles("hongzelong@sunline.cn", 143)
	if err != nil {
		t.Fatal(err)
	}
	if longerLogin != "hongzelong@sunline.cn" || accountEmailFromRec0(longerRec) != longerLogin {
		t.Fatalf("longer email was not written: login=%q field=%q", longerLogin, accountEmailFromRec0(longerRec))
	}
	if got := bytes.Count(longerRec, []byte("hongzelong@sunline.cn")); got != 6 {
		t.Fatalf("longer email appears %d times in ASCII records, want 6", got)
	}
	// Addresses too large for the fixed 2 KB template blocks fall back to an internal alias.
	tooLong := "verylonglocalpart1234567890@sunline.cn"
	fallbackLogin, fallbackCfg, _, fallbackRec, err := buildWinTemplateFiles(tooLong, 143)
	if err != nil {
		t.Fatal(err)
	}
	if fallbackLogin != WindowsImapLoginEmail(tooLong) {
		t.Fatalf("oversized account should fall back to alias, got %q", fallbackLogin)
	}
	if !bytes.Contains(fallbackCfg, utf16LEASCII(tooLong)) {
		t.Fatal("oversized account display name should still use original email")
	}
	if !bytes.Contains(fallbackRec, []byte(fallbackLogin)) {
		t.Fatal("oversized account fallback record should contain internal alias")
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
	initial := append([]byte{0xff, 0xfe}, utf16LEASCII("Storage\\base@example.com\\"+"\r\n")...)
	if err := os.WriteFile(listPath, initial, 0o644); err != nil {
		t.Fatal(err)
	}
	created, err := CreateWindowsImapAccount(root, "wanhoujun@sunline.cn", 1143)
	if err != nil {
		t.Fatal(err)
	}
	if created.LoginEmail != "wanhoujun@sunline.cn" {
		t.Fatalf("unexpected login: %q", created.LoginEmail)
	}
	if created.Dir != filepath.Join(root, "Storage", "wanhoujun@sunline.cn") {
		t.Fatalf("unexpected dir: %q", created.Dir)
	}
	if !IsGeneratedWindowsAccount(created.Dir) {
		t.Fatal("generated marker missing")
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
	if !ListRegistered(root)[strings.ToLower("wanhoujun@sunline.cn")] {
		t.Fatal("new account was not registered under original email in FMStorage.list")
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
	if login, err := SyncWindowsAccount(root, "wanhoujun@sunline.cn"); err != nil || login != "wanhoujun@sunline.cn" {
		t.Fatalf("sync account: login=%q err=%v", login, err)
	}
	if _, err := CreateWindowsImapAccount(root, "wanhoujun@sunline.cn", 1143); !errors.Is(err, ErrFoxmailAccountExists) {
		t.Fatalf("second create should return ErrFoxmailAccountExists, got %v", err)
	}
	second, err := CreateWindowsImapAccount(root, "sunprint@sunline.cn", 143)
	if err != nil {
		t.Fatal(err)
	}
	if second.LoginEmail != "sunprint@sunline.cn" || second.Dir != filepath.Join(root, "Storage", "sunprint@sunline.cn") {
		t.Fatalf("second account should use its original email: %+v", second)
	}
	gid1, _ := os.ReadFile(filepath.Join(created.Dir, "FMStorage.gid"))
	gid2, _ := os.ReadFile(filepath.Join(second.Dir, "FMStorage.gid"))
	if bytes.Equal(gid1, gid2) {
		t.Fatal("each account must have a unique FMStorage.gid")
	}
	longName := "verylonglocalpart1234567890@sunline.cn"
	third, err := CreateWindowsImapAccount(root, longName, 143)
	if err != nil {
		t.Fatal(err)
	}
	if third.Dir != filepath.Join(root, "Storage", longName) || !strings.Contains(third.LoginEmail, "@local.test") {
		t.Fatalf("oversized account should keep original dir and alias login: %+v", third)
	}
	if !ListRegistered(root)[strings.ToLower(longName)] {
		t.Fatal("oversized account should register under original email")
	}
}

func TestMigrateWindowsAliasAccount(t *testing.T) {
	if !IsWindows {
		t.Skip("Windows migration only runs on Windows")
	}
	root := t.TempDir()
	listPath := filepath.Join(root, ListName)
	initial := append([]byte{0xff, 0xfe}, utf16LEASCII("Storage\\base@example.com\\"+"\r\n")...)
	if err := os.WriteFile(listPath, initial, 0o644); err != nil {
		t.Fatal(err)
	}
	name := "wanhoujun@sunline.cn"
	created, err := CreateWindowsImapAccount(root, name, 1143)
	if err != nil {
		t.Fatal(err)
	}
	alias := WindowsImapLoginEmail(name)
	legacy := filepath.Join(root, "Storage", alias)
	if err := os.Rename(created.Dir, legacy); err != nil {
		t.Fatal(err)
	}
	if ok, note := ReplaceRegisteredAccount(root, name, alias); !ok {
		t.Fatalf("prepare legacy list: %s", note)
	}
	_ = os.Remove(filepath.Join(legacy, WindowsGeneratedMarker))
	recPath := filepath.Join(legacy, "Accounts", "Account.rec0")
	rec, err := os.ReadFile(recPath)
	if err != nil {
		t.Fatal(err)
	}
	rec = bytes.ReplaceAll(rec, []byte(name), []byte(alias))
	rec = bytes.ReplaceAll(rec, utf16LEASCII(name), utf16LEASCII(alias))
	rec = bytes.ReplaceAll(rec, utf16LEASCII("wanhoujun"), utf16LEASCII("wanh33d1b"))
	if err := os.WriteFile(recPath, rec, 0o644); err != nil {
		t.Fatal(err)
	}
	if got := accountEmailFromRec0(rec); got != alias {
		t.Fatalf("legacy record should contain alias, got %q", got)
	}
	login, err := MigrateWindowsAliasAccount(root, name)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if login != name {
		t.Fatalf("login after migration = %q, want original email", login)
	}
	if _, err := os.Stat(legacy); !os.IsNotExist(err) {
		t.Fatalf("legacy directory still exists: %v", err)
	}
	target := filepath.Join(root, "Storage", name)
	if !IsGeneratedWindowsAccount(target) {
		t.Fatal("migrated account marker missing")
	}
	registered := ListRegistered(root)
	if !registered[strings.ToLower(name)] || registered[strings.ToLower(alias)] {
		t.Fatalf("registration list not migrated: %+v", registered)
	}
	rec, err = os.ReadFile(filepath.Join(target, "Accounts", "Account.rec0"))
	if err != nil {
		t.Fatal(err)
	}
	if got := accountEmailFromRec0(rec); got != name {
		t.Fatalf("migrated Account field = %q, want %q", got, name)
	}
}

func TestActivateFoxmailAccount(t *testing.T) {
	if !IsWindows {
		t.Skip("Windows-only Foxmail activation")
	}
	root := t.TempDir()
	account := "active@sunline.cn"
	if err := os.MkdirAll(filepath.Join(root, "Storage", account), 0o755); err != nil {
		t.Fatal(err)
	}
	gid := "E3541FD5-BAAA-4F61-BF07-8C419243D4CE"
	if err := os.WriteFile(filepath.Join(root, "Storage", account, "FMStorage.gid"), []byte(gid), 0o644); err != nil {
		t.Fatal(err)
	}
	iniDir := filepath.Join(root, "Global", "Config")
	if err := os.MkdirAll(iniDir, 0o755); err != nil {
		t.Fatal(err)
	}
	old := "Another=1\r\nActiveAccNodeId={11111111-2222-3333-4444-555555555555}:00000003\r\nTail=1\r\n"
	iniPath := filepath.Join(iniDir, "System.ini")
	raw := append([]byte{0xef, 0xbb, 0xbf}, []byte(old)...)
	if err := os.WriteFile(iniPath, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ActivateFoxmailAccount(root, account); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(iniPath)
	if err != nil {
		t.Fatal(err)
	}
	want := "Another=1\r\nActiveAccNodeId={E3541FD5-BAAA-4F61-BF07-8C419243D4CE}:00000003\r\nTail=1\r\n"
	if string(got) != string(append([]byte{0xef, 0xbb, 0xbf}, []byte(want)...)) {
		t.Fatalf("unexpected System.ini: %q", string(got))
	}
}
