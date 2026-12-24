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
	email := WindowsImapLoginEmail("tester001@demo.local")
	if len(email) != 20 || !strings.HasSuffix(email, "@local.test") {
		t.Fatalf("unexpected alias format: %q (len %d)", email, len(email))
	}
	if strings.HasPrefix(email, "test") != true {
		t.Fatalf("alias should keep readable 4-char prefix: %q", email)
	}
	if got := WindowsImapLoginEmail("  TESTER001@DEMO.LOCAL "); got != email {
		t.Fatalf("alias should be deterministic/case-insensitive: %q != %q", got, email)
	}
	if other := WindowsImapLoginEmail("tester02@demo.local"); other == email || len(other) != 20 {
		t.Fatalf("different accounts must have distinct aliases: %q vs %q", email, other)
	}
}

func checkConfigBlockLengths(t *testing.T, rec []byte, minDlen int) {
	t.Helper()
	for _, start := range winRecConfigBlocks {
		if start+winRecHeaderLen > len(rec) {
			t.Fatalf("config block %d truncated", start)
		}
		first := int(binary.LittleEndian.Uint32(rec[start+3 : start+7]))
		second := int(binary.LittleEndian.Uint32(rec[start+12 : start+16]))
		if first != second {
			t.Fatalf("config block %d length copies disagree: offset3=%d offset12=%d", start, first, second)
		}
		if first > winRecInitialMaxDlen {
			t.Fatalf("config block %d dlen=%d exceeds initial ceiling %d", start, first, winRecInitialMaxDlen)
		}
		if minDlen > 0 && first < minDlen {
			t.Fatalf("config block %d dlen=%d, want >= %d", start, first, minDlen)
		}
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
	if bytes.Contains(rec, []byte("tester01")) || bytes.Contains(rec, utf16LEASCII("tester01")) {
		t.Fatal("embedded template still contains original account name")
	}
	login, cfg, htb, built, err := buildWinTemplateFiles("tester001@demo.local", 1143)
	if err != nil {
		t.Fatal(err)
	}
	if login != "tester001@demo.local" {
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
	checkConfigBlockLengths(t, built, 1982)
	// A 21-character address exercises variable-length RECF block rebuilding.
	longerLogin, _, _, longerRec, err := buildWinTemplateFiles("tester0001@demo.local", 143)
	if err != nil {
		t.Fatal(err)
	}
	if longerLogin != "tester0001@demo.local" || accountEmailFromRec0(longerRec) != longerLogin {
		t.Fatalf("longer email was not written: login=%q field=%q", longerLogin, accountEmailFromRec0(longerRec))
	}
	checkConfigBlockLengths(t, longerRec, 0)
	if got := bytes.Count(longerRec, []byte("tester0001@demo.local")); got != 6 {
		t.Fatalf("longer email appears %d times in ASCII records, want 6", got)
	}
	// A 30-character address should still keep the original identity by shrinking signatures.
	longLogin := "longlocalname000001@demo.local"
	gotLongLogin, _, _, longRec, err := buildWinTemplateFiles(longLogin, 143)
	if err != nil {
		t.Fatal(err)
	}
	if gotLongLogin != longLogin || accountEmailFromRec0(longRec) != longLogin {
		t.Fatalf("long email should keep original identity: login=%q", gotLongLogin)
	}
	if bytes.Contains(longRec, []byte("@local.test")) {
		t.Fatal("long email within capacity should not use local.test alias")
	}
	checkConfigBlockLengths(t, longRec, 0)
	// Addresses too large for the fixed 2 KB template blocks fall back to an internal alias,
	// while Email/ReplyEmail/SenderName still display the original address when possible.
	tooLong := strings.Repeat("a", 46) + "@demo.local"
	fallbackLogin, fallbackCfg, _, fallbackRec, err := buildWinTemplateFiles(tooLong, 143)
	if err != nil {
		t.Fatal(err)
	}
	if fallbackLogin != WindowsImapLoginEmail(tooLong) {
		t.Fatalf("oversized account should fall back to alias, got %q", fallbackLogin)
	}
	if accountEmailFromRec0(fallbackRec) != fallbackLogin {
		t.Fatal("oversized account fallback record should contain internal alias login")
	}
	if got := bytes.Count(fallbackRec, []byte(tooLong)); got != 4 {
		t.Fatalf("oversized display email appears %d times in ASCII records, want 4", got)
	}
	if got := bytes.Count(fallbackRec, utf16LEASCII(tooLong)); got != 2 {
		t.Fatalf("oversized sender name appears %d times in UTF-16 records, want 2", got)
	}
	if !bytes.Contains(fallbackCfg, utf16LEASCII(tooLong)) {
		t.Fatal("oversized account display name should still use original email")
	}
	checkConfigBlockLengths(t, fallbackRec, 0)
	if bytes.Contains(cfg, utf16LEASCII(winTemplateLocal)) {
		t.Fatal("placeholder remains in generated Account.cfg")
	}
	if !bytes.Contains(cfg, utf16LEASCII("tester001@demo.local")) {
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
	initial := append([]byte{0xff, 0xfe}, utf16LEASCII("Storage\\base@demo.local\\"+"\r\n")...)
	if err := os.WriteFile(listPath, initial, 0o644); err != nil {
		t.Fatal(err)
	}
	created, err := CreateWindowsImapAccount(root, "tester001@demo.local", 1143)
	if err != nil {
		t.Fatal(err)
	}
	if created.LoginEmail != "tester001@demo.local" {
		t.Fatalf("unexpected login: %q", created.LoginEmail)
	}
	if created.Dir != filepath.Join(root, "Storage", "tester001@demo.local") {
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
	if !ListRegistered(root)[strings.ToLower("tester001@demo.local")] {
		t.Fatal("new account was not registered under original email in FMStorage.list")
	}
	cfg, err := os.ReadFile(filepath.Join(created.Dir, "Accounts", "Account.cfg"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(cfg, utf16LEASCII("tester001@demo.local")) {
		t.Fatal("generated Account.cfg should display the original email name")
	}
	if err := UpdateWindowsAccountDisplay(root, "tester001@demo.local"); err != nil {
		t.Fatalf("update display: %v", err)
	}
	if login, err := SyncWindowsAccount(root, "tester001@demo.local"); err != nil || login != "tester001@demo.local" {
		t.Fatalf("sync account: login=%q err=%v", login, err)
	}
	if _, err := CreateWindowsImapAccount(root, "tester001@demo.local", 1143); !errors.Is(err, ErrFoxmailAccountExists) {
		t.Fatalf("second create should return ErrFoxmailAccountExists, got %v", err)
	}
	second, err := CreateWindowsImapAccount(root, "tester02@demo.local", 143)
	if err != nil {
		t.Fatal(err)
	}
	if second.LoginEmail != "tester02@demo.local" || second.Dir != filepath.Join(root, "Storage", "tester02@demo.local") {
		t.Fatalf("second account should use its original email: %+v", second)
	}
	gid1, _ := os.ReadFile(filepath.Join(created.Dir, "FMStorage.gid"))
	gid2, _ := os.ReadFile(filepath.Join(second.Dir, "FMStorage.gid"))
	if bytes.Equal(gid1, gid2) {
		t.Fatal("each account must have a unique FMStorage.gid")
	}
	longName := "verylonglocalpart1234567890@demo.local"
	third, err := CreateWindowsImapAccount(root, longName, 143)
	if err != nil {
		t.Fatal(err)
	}
	if third.Dir != filepath.Join(root, "Storage", longName) || third.LoginEmail != longName {
		t.Fatalf("long account should keep original dir and login: %+v", third)
	}
	if !ListRegistered(root)[strings.ToLower(longName)] {
		t.Fatal("long account should register under original email")
	}
	longerName := strings.Repeat("a", 46) + "@demo.local"
	fourth, err := CreateWindowsImapAccount(root, longerName, 143)
	if err != nil {
		t.Fatal(err)
	}
	if fourth.Dir != filepath.Join(root, "Storage", longerName) || !strings.Contains(fourth.LoginEmail, "@local.test") {
		t.Fatalf("oversized account should keep original dir and alias login: %+v", fourth)
	}
	if !ListRegistered(root)[strings.ToLower(longerName)] {
		t.Fatal("oversized account should register under original email")
	}
}

func TestMigrateWindowsAliasAccount(t *testing.T) {
	if !IsWindows {
		t.Skip("Windows migration only runs on Windows")
	}
	root := t.TempDir()
	listPath := filepath.Join(root, ListName)
	initial := append([]byte{0xff, 0xfe}, utf16LEASCII("Storage\\base@demo.local\\"+"\r\n")...)
	if err := os.WriteFile(listPath, initial, 0o644); err != nil {
		t.Fatal(err)
	}
	name := "tester001@demo.local"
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
	local := name[:strings.IndexByte(name, '@')]
	aliasLocal := strings.TrimSuffix(alias, "@local.test")
	rec = bytes.ReplaceAll(rec, utf16LEASCII(local), utf16LEASCII(aliasLocal))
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
	account := "active@demo.local"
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
