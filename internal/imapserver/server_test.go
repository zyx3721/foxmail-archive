package imapserver

import (
	"bufio"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"foxmail-archive/internal/foxmailenv"
	"foxmail-archive/internal/foxmailprofile"
)

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

func readUntilTagged(t *testing.T, r *bufio.Reader, conn net.Conn, tag string) string {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	var sb strings.Builder
	for {
		line, err := r.ReadString('\n')
		if len(line) > 0 {
			sb.WriteString(line)
		}
		if err != nil {
			return sb.String()
		}
		if strings.HasPrefix(line, tag+" ") {
			return sb.String()
		}
	}
}

func TestReadOnlyImapFlow(t *testing.T) {
	backup := t.TempDir()
	acc := filepath.Join(backup, "acc@example.com")
	b, err := foxmailprofile.Open(acc, "acc@example.com", []foxmailprofile.Folder{
		{Raw: "INBOX", Display: "收件箱"},
		{Raw: "Other/团队", Display: "其他文件夹/团队"},
	}, "", false)
	if err != nil {
		t.Fatal(err)
	}
	raw1 := []byte("From: Zhang <a@b.com>\r\nTo: c@d.com\r\nSubject: =?UTF-8?B?5rWL6K+V5Li76aKY?=\r\nDate: Mon, 21 Dec 2026 10:30:00 +0800\r\nMessage-ID: <m1@x>\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nhello body\r\n")
	raw2 := []byte("From: x@y.com\r\nTo: z@w.com\r\nSubject: second\r\nDate: Tue, 22 Dec 2026 11:00:00 +0800\r\nMessage-ID: <m2@x>\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nsecond body\r\n")
	if ok, err := b.AddMail("收件箱", raw1); !ok || err != nil {
		t.Fatalf("add1: %v %v", ok, err)
	}
	if ok, err := b.AddMail("其他文件夹/团队", raw2); !ok || err != nil {
		t.Fatalf("add2: %v %v", ok, err)
	}
	if _, _, err := b.Close(); err != nil {
		t.Fatal(err)
	}

	svc := NewService(func() string { return backup })
	port, err := svc.Start(freePort(t), "secret")
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer svc.Stop()

	conn, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	r := bufio.NewReader(conn)
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	greet, err := r.ReadString('\n')
	if err != nil || !strings.HasPrefix(greet, "* OK") {
		t.Fatalf("greeting: %q %v", greet, err)
	}

	send := func(tag, cmd string) string {
		if _, err := conn.Write([]byte(tag + " " + cmd + "\r\n")); err != nil {
			t.Fatalf("write %s: %v", cmd, err)
		}
		return readUntilTagged(t, r, conn, tag)
	}

	if out := send("a1", `LOGIN "acc@example.com" "wrong"`); !strings.Contains(out, "a1 NO") {
		t.Fatalf("bad login should fail: %s", out)
	}
	if out := send("a2", `LOGIN "acc@example.com" "secret"`); !strings.Contains(out, "a2 OK") {
		t.Fatalf("login failed: %s", out)
	}
	out := send("a3", `LIST "" "*"`)
	if !strings.Contains(out, `"INBOX"`) || !strings.Contains(out, `"/"`) {
		t.Fatalf("LIST output: %s", out)
	}
	// Chinese folder name must be modified UTF-7 on the wire.
	if !strings.Contains(out, "&") {
		t.Fatalf("expected UTF-7 encoded folder in LIST: %s", out)
	}
	out = send("a4", `SELECT "INBOX"`)
	if !strings.Contains(out, "* 1 EXISTS") {
		t.Fatalf("SELECT output: %s", out)
	}
	out = send("a4b", `SELECT "INBOX"`)
	if !strings.Contains(out, "* 1 EXISTS") {
		t.Fatalf("repeated SELECT output: %s", out)
	}
	out = send("a5", `UID SEARCH ALL`)
	if !strings.Contains(out, "* SEARCH 1") {
		t.Fatalf("SEARCH output: %s", out)
	}
	out = send("a6", `UID FETCH 1 (UID BODY.PEEK[] RFC822.SIZE INTERNALDATE)`)
	if !strings.Contains(out, "UID 1") || !strings.Contains(out, string(raw1)) {
		t.Fatalf("FETCH body missing raw mail: %s", out)
	}
	out = send("a7", `UID FETCH 1 (ENVELOPE BODYSTRUCTURE)`)
	if !strings.Contains(out, "ENVELOPE") || !strings.Contains(out, "BODYSTRUCTURE") || strings.Contains(out, "a7 BAD") {
		t.Fatalf("ENVELOPE/BODYSTRUCTURE output: %s", out)
	}
	out = send("a8", `APPEND "INBOX" (\Seen) "x"`)
	if !strings.Contains(out, "a8 NO") {
		t.Fatalf("APPEND must be refused: %s", out)
	}
	out = send("a9", `LOGOUT`)
	if !strings.Contains(out, "BYE") {
		t.Fatalf("LOGOUT: %s", out)
	}
	st := svc.State()
	if logins, _ := st["stats"].(Stats); logins.Logins < 1 {
		t.Fatalf("stats not updated: %+v", st["stats"])
	}
	accounts, _ := st["accounts"].([]accountView)
	if len(accounts) != 1 || len(accounts[0].FolderList) == 0 || accounts[0].FolderList[0].Name != "收件箱" {
		t.Fatalf("folder labels should be localized: %+v", st["accounts"])
	}
	selectLogs := 0
	for _, line := range svc.LogLines(0) {
		if strings.Contains(line, "选中 收件箱") {
			selectLogs++
		}
	}
	if selectLogs != 1 {
		t.Fatalf("repeated SELECT should log once, got %d: %v", selectLogs, svc.LogLines(0))
	}
}

func TestStateReleasesBackupDBHandle(t *testing.T) {
	backup := t.TempDir()
	acc := filepath.Join(backup, "locktest@example.com")
	b, err := foxmailprofile.Open(acc, "locktest@example.com", []foxmailprofile.Folder{
		{Raw: "INBOX", Display: "收件箱"},
	}, "", false)
	if err != nil {
		t.Fatal(err)
	}
	raw := []byte("From: a@b.com\r\nTo: c@d.com\r\nSubject: lock test\r\nDate: Mon, 21 Dec 2026 10:30:00 +0800\r\n\r\nbody\r\n")
	if ok, err := b.AddMail("收件箱", raw); !ok || err != nil {
		t.Fatalf("add mail: %v %v", ok, err)
	}
	if _, _, err := b.Close(); err != nil {
		t.Fatal(err)
	}
	svc := NewService(func() string { return backup })
	defer svc.Stop()
	if st := svc.State(); st["accounts"] == nil {
		t.Fatalf("unexpected state: %+v", st)
	}
	// On Windows an open SQLite handle prevents RemoveAll; State must close it before returning.
	if err := os.RemoveAll(acc); err != nil {
		t.Fatalf("backup directory still locked after State: %v", err)
	}
}

func TestFindProfileRefreshesAfterRename(t *testing.T) {
	backup := t.TempDir()
	oldName := "old@example.com"
	newName := "renamed@example.com"
	acc := filepath.Join(backup, oldName)
	b, err := foxmailprofile.Open(acc, oldName, []foxmailprofile.Folder{
		{Raw: "INBOX", Display: "收件箱"},
	}, "", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := b.Close(); err != nil {
		t.Fatal(err)
	}
	svc := NewService(func() string { return backup })
	defer svc.Stop()
	if p := svc.findProfile(oldName); p == nil {
		t.Fatalf("initial profile lookup failed")
	}
	if err := os.Rename(acc, filepath.Join(backup, newName)); err != nil {
		t.Fatal(err)
	}
	if p := svc.findProfile(newName); p == nil || p.Name != newName {
		t.Fatalf("renamed profile lookup failed: %+v", p)
	}
}

func TestFindProfileWindowsIngestAlias(t *testing.T) {
	backup := t.TempDir()
	acc := filepath.Join(backup, "wanhoujun@sunline.cn")
	b, err := foxmailprofile.Open(acc, "wanhoujun@sunline.cn", []foxmailprofile.Folder{
		{Raw: "INBOX", Display: "收件箱"},
	}, "", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := b.Close(); err != nil {
		t.Fatal(err)
	}
	svc := NewService(func() string { return backup })
	defer svc.Stop()
	alias := foxmailenv.WindowsImapLoginEmail("wanhoujun@sunline.cn")
	if p := svc.findProfile(alias); p == nil || p.Name != "wanhoujun@sunline.cn" {
		t.Fatalf("alias %q did not resolve: %+v", alias, p)
	}
	if p := svc.findProfile("wanhoujun@local.test"); p == nil || p.Name != "wanhoujun@sunline.cn" {
		t.Fatalf("prefix fallback failed: %+v", p)
	}
}

func TestSelectLogDeduplicatesAcrossConnections(t *testing.T) {
	backup := t.TempDir()
	acc := filepath.Join(backup, "multi@example.com")
	b, err := foxmailprofile.Open(acc, "multi@example.com", []foxmailprofile.Folder{
		{Raw: "INBOX", Display: "收件箱"},
		{Raw: "Drafts", Display: "草稿箱"},
		{Raw: "Other", Display: "其他"},
	}, "", false)
	if err != nil {
		t.Fatal(err)
	}
	raw := []byte("From: a@b.com\r\nTo: c@d.com\r\nSubject: dedupe\r\nDate: Mon, 21 Dec 2026 10:30:00 +0800\r\n\r\nbody\r\n")
	if ok, err := b.AddMail("收件箱", raw); !ok || err != nil {
		t.Fatalf("add inbox: %v %v", ok, err)
	}
	if ok, err := b.AddMail("其他", raw); !ok || err != nil {
		t.Fatalf("add other: %v %v", ok, err)
	}
	if _, _, err := b.Close(); err != nil {
		t.Fatal(err)
	}
	svc := NewService(func() string { return backup })
	port, err := svc.Start(freePort(t), "secret")
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer svc.Stop()

	open := func() (net.Conn, *bufio.Reader) {
		conn, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", port))
		if err != nil {
			t.Fatal(err)
		}
		r := bufio.NewReader(conn)
		_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
		if greet, err := r.ReadString('\n'); err != nil || !strings.HasPrefix(greet, "* OK") {
			t.Fatalf("greeting: %q %v", greet, err)
		}
		return conn, r
	}
	send := func(conn net.Conn, r *bufio.Reader, tag, cmd string) {
		if _, err := conn.Write([]byte(tag + " " + cmd + "\r\n")); err != nil {
			t.Fatalf("write %s: %v", cmd, err)
		}
		if out := readUntilTagged(t, r, conn, tag); !strings.Contains(out, tag+" OK") {
			t.Fatalf("%s failed: %s", cmd, out)
		}
	}
	c1, r1 := open()
	defer c1.Close()
	c2, r2 := open()
	defer c2.Close()
	send(c1, r1, "a1", `LOGIN "multi@example.com" "secret"`)
	send(c2, r2, "b1", `LOGIN "multi@example.com" "secret"`)
	send(c1, r1, "a2", `SELECT "INBOX"`)
	send(c2, r2, "b2", `SELECT "INBOX"`)
	send(c1, r1, "a3", `SELECT "Drafts"`)
	send(c2, r2, "b3", `SELECT "Drafts"`)
	send(c1, r1, "a4", `SELECT "其他"`)
	send(c2, r2, "b4", `SELECT "其他"`)

	want := map[string]int{"选中 收件箱（1 封）": 1, "选中 草稿箱（0 封）": 1, "选中 Other（1 封）": 1}
	got := map[string]int{}
	for _, line := range svc.LogLines(0) {
		for k := range want {
			if strings.Contains(line, k) {
				got[k]++
			}
		}
	}
	for k, n := range want {
		if got[k] != n {
			t.Fatalf("%s logged %d times, want %d: %v", k, got[k], n, svc.LogLines(0))
		}
	}
	loginLogs := 0
	for _, line := range svc.LogLines(0) {
		if strings.Contains(line, "multi@example.com：登录成功") {
			loginLogs++
		}
	}
	if loginLogs != 1 {
		t.Fatalf("concurrent logins should log once, got %d: %v", loginLogs, svc.LogLines(0))
	}
	for _, line := range svc.LogLines(0) {
		if strings.Contains(line, "选中 收件箱") && !strings.Contains(line, "multi@example.com：选中 收件箱（1 封）") {
			t.Fatalf("select log format unexpected: %s", line)
		}
	}
}

func TestStateReportsExistsAndLastIngest(t *testing.T) {
	backup := t.TempDir()
	acc := filepath.Join(backup, "exists@example.com")
	b, err := foxmailprofile.Open(acc, "exists@example.com", []foxmailprofile.Folder{
		{Raw: "INBOX", Display: "收件箱"},
	}, "", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := b.Close(); err != nil {
		t.Fatal(err)
	}
	svc := NewService(func() string { return backup })
	defer svc.Stop()
	svc.SetAccountExists(func(name string) bool { return name == "exists@example.com" })
	svc.SetLastIngestReport(map[string]any{"created": 1})
	st := svc.State()
	accounts, _ := st["accounts"].([]accountView)
	if len(accounts) != 1 || !accounts[0].Exists {
		t.Fatalf("exists flag not reported: %+v", st["accounts"])
	}
	report, _ := st["last_ingest"].(map[string]any)
	if report == nil || report["created"] != 1 {
		t.Fatalf("last_ingest not reported: %+v", st["last_ingest"])
	}
}
