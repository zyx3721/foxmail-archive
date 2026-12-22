package foxmailprofile

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func sampleMail(subjectHeader, from, to, date, body string) []byte {
	return []byte("From: " + from + "\r\nTo: " + to + "\r\nSubject: " + subjectHeader +
		"\r\nDate: " + date + "\r\nMessage-ID: <x@example.com>\r\nMIME-Version: 1.0\r\n" +
		"Content-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: 8bit\r\n\r\n" + body + "\r\n")
}

func TestBuildProfileAndResume(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "test@example.com")
	folders := []Folder{
		{Raw: "INBOX", Display: "收件箱"},
		{Raw: "Other/Team", Display: "其他文件夹/Team"},
	}
	b, err := Open(out, "test@example.com", folders, "", false)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	raw1 := sampleMail("测试主题一", "张三 <a@b.com>", "c@d.com", "Mon, 21 Dec 2026 10:30:00 +0800", "hello one")
	raw2 := sampleMail("Team notice", "x@y.com", "z@w.com", "Tue, 22 Dec 2026 11:00:00 +0800", "hello two")
	if ok, err := b.AddMail("收件箱", raw1); !ok || err != nil {
		t.Fatalf("add mail1: %v %v", ok, err)
	}
	if ok, err := b.AddMail("其他文件夹/Team", raw2); !ok || err != nil {
		t.Fatalf("add mail2: %v %v", ok, err)
	}
	w, boxes, err := b.Close()
	if err != nil || w != 2 || boxes != 2 {
		t.Fatalf("close: written=%d boxes=%d err=%v", w, boxes, err)
	}
	for _, f := range []string{"messages.db", "config/key_value.db", MarkerFile} {
		if _, err := os.Stat(filepath.Join(out, f)); err != nil {
			t.Fatalf("missing %s: %v", f, err)
		}
	}
	db, err := sql.Open("sqlite", filepath.Join(out, "messages.db"))
	if err != nil {
		t.Fatal(err)
	}
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM mailinfo`).Scan(&n); err != nil || n != 2 {
		t.Fatalf("mailinfo count=%d err=%v", n, err)
	}
	var ftsSQL string
	if err := db.QueryRow(`SELECT sql FROM sqlite_master WHERE name='mail_fts'`).Scan(&ftsSQL); err != nil {
		t.Fatalf("mail_fts missing: %v", err)
	}
	if !strings.Contains(strings.ToLower(ftsSQL), "fts5") && !strings.Contains(strings.ToLower(ftsSQL), "fts3") {
		t.Fatalf("unexpected mail_fts DDL: %s", ftsSQL)
	}
	var mailid int64
	var size int
	if err := db.QueryRow(`SELECT mailid, size FROM mailinfo ORDER BY date LIMIT 1`).Scan(&mailid, &size); err != nil {
		t.Fatal(err)
	}
	mailFile := filepath.Join(out, "Mail", itoa((mailid>>5)&31), itoa(mailid&31), itoa(mailid)+".mail")
	data, err := os.ReadFile(mailFile)
	if err != nil || string(data) != string(raw1) {
		t.Fatalf("mail file missing/mismatch: %v", err)
	}
	// folder mapping for nested custom folder
	var title string
	if err := db.QueryRow(`SELECT title FROM boxes WHERE serverpath='Other/Team'`).Scan(&title); err != nil || title != "Team" {
		t.Fatalf("custom folder box: title=%q err=%v", title, err)
	}
	db.Close()

	// key_value.db content
	kv, _ := sql.Open("sqlite", filepath.Join(out, "config", "key_value.db"))
	var bind string
	if err := kv.QueryRow(`SELECT val FROM key_value WHERE key='bind_account'`).Scan(&bind); err != nil || bind != "test@example.com" {
		t.Fatalf("key_value bind_account=%q err=%v", bind, err)
	}
	kv.Close()

	// Resume
	b2, err := Open(out, "test@example.com", folders, "", true)
	if err != nil {
		t.Fatalf("resume open: %v", err)
	}
	if got := b2.ExistingCount("收件箱"); got != 1 {
		t.Fatalf("ExistingCount(收件箱)=%d want 1", got)
	}
	if got := b2.ExistingCount("其他文件夹/Team"); got != 1 {
		t.Fatalf("ExistingCount(Team)=%d want 1", got)
	}
	raw3 := sampleMail("续采主题", "m@n.com", "p@q.com", "Wed, 23 Dec 2026 09:00:00 +0800", "hello three")
	if ok, err := b2.AddMail("收件箱", raw3); !ok || err != nil {
		t.Fatalf("resume add: %v %v", ok, err)
	}
	w2, _, err := b2.Close()
	if err != nil || w2 != 3 {
		t.Fatalf("resume close written=%d err=%v", w2, err)
	}
}

func itoa(v int64) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [24]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
