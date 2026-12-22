package archiver

import (
	"archive/zip"
	"crypto/tls"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"foxmail-archive/internal/config"
	"foxmail-archive/internal/imapclient"
	"foxmail-archive/internal/store"
	"foxmail-archive/internal/testsupport/imapstub"
)

func TestProbeAndArchiveEndToEnd(t *testing.T) {
	mail1 := []byte("From: Zhang <a@b.com>\r\nTo: c@d.com\r\nSubject: =?UTF-8?B?5rWL6K+V6YCa55+l?=\r\nDate: Mon, 21 Dec 2026 10:30:00 +0800\r\nMessage-ID: <m1@x>\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nhello archive body 登录提醒\r\n")
	mail2 := []byte("From: Li <e@f.com>\r\nTo: g@h.com\r\nSubject: second mail\r\nDate: Tue, 22 Dec 2026 11:00:00 +0800\r\nMessage-ID: <m2@x>\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nsecond body\r\n")
	mail3 := []byte("From: Wang <i@j.com>\r\nTo: k@l.com\r\nSubject: sent mail\r\nDate: Wed, 23 Dec 2026 12:00:00 +0800\r\nMessage-ID: <m3@x>\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nsent body\r\n")
	stub, err := imapstub.Start("zhangsan@example.com", "pw", []imapstub.Folder{
		{Name: "INBOX", Mails: []imapstub.Mail{
			{UID: 1, Raw: mail1, Date: time.Date(2026, 12, 21, 10, 30, 0, 0, time.FixedZone("CST", 8*3600))},
			{UID: 2, Raw: mail2, Date: time.Date(2026, 12, 22, 11, 0, 0, 0, time.FixedZone("CST", 8*3600))},
		}},
		{Name: "Sent Messages", Mails: []imapstub.Mail{
			{UID: 10, Raw: mail3, Date: time.Date(2026, 12, 23, 12, 0, 0, 0, time.FixedZone("CST", 8*3600))},
		}},
	})
	if err != nil {
		t.Fatalf("stub: %v", err)
	}
	defer stub.Close()
	imapclient.TLSConfigHook = func() *tls.Config { return &tls.Config{InsecureSkipVerify: true} }
	defer func() { imapclient.TLSConfigHook = nil }()

	base := t.TempDir()
	cfg := &config.Config{
		AppDir: base, DataDir: filepath.Join(base, "data"), DBPath: filepath.Join(base, "data", "tasks.db"),
		SearchDBPath: filepath.Join(base, "data", "mail_search.db"), SettingsPath: filepath.Join(base, "data", "settings.json"),
		VaultPath: filepath.Join(base, "data", "vault.json"), TmpDir: filepath.Join(base, "tmp"),
		DefaultArchiveDir: filepath.Join(base, "archive"), LogDir: filepath.Join(base, "data", "logs"),
		Version: "test", Port: 0, Host: "127.0.0.1",
	}
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(cfg.DBPath, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	idx, err := store.OpenSearch(cfg.SearchDBPath, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer idx.Close()

	m := NewManager(cfg, st, idx, nil)
	defer m.Shutdown()

	pr, err := m.Probe("zhangsan@example.com", "pw", "127.0.0.1", stub.Port())
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if pr.TotalMails != 3 || len(pr.Folders) != 2 || pr.EstSeconds <= 0 {
		t.Fatalf("probe result: %+v", pr)
	}
	disp := map[string]int{}
	for _, f := range pr.Folders {
		disp[f.Display] = f.Mails
	}
	if disp["收件箱"] != 2 || disp["已发送"] != 1 {
		t.Fatalf("probe folders: %+v", disp)
	}

	task, err := m.CreateTask(CreateRequest{Mailbox: "zhangsan@example.com", Password: "pw", Host: "127.0.0.1", Port: stub.Port()})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	var done *store.Task
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		cur, _ := st.GetTask(task.ID)
		if cur != nil && (cur.Status == store.StatusSuccess || cur.Status == store.StatusFail) {
			done = cur
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if done == nil || done.Status != store.StatusSuccess {
		if done != nil {
			t.Fatalf("task ended status=%s err=%s", done.Status, done.ErrorMsg)
		}
		t.Fatal("task did not finish in time")
	}
	if done.MailCount != 3 || done.DoneCount != 3 || done.FolderCount != 2 || done.ZipPath == "" {
		t.Fatalf("task result: %+v", done)
	}
	zr, err := zip.OpenReader(done.ZipPath)
	if err != nil {
		t.Fatalf("open zip: %v", err)
	}
	names := map[string]bool{}
	var mail1Found bool
	for _, f := range zr.File {
		names[f.Name] = true
		if strings.Contains(f.Name, "00001_") && strings.HasSuffix(strings.ToLower(f.Name), ".eml") {
			rc, _ := f.Open()
			data, _ := io.ReadAll(rc)
			_ = rc.Close()
			if string(data) == string(mail1) {
				mail1Found = true
			}
		}
	}
	zr.Close()
	if !names["归档结构.json"] || !names["邮件清单.csv"] {
		t.Fatalf("zip missing metadata files: %v", names)
	}
	hasInboxDir := false
	hasSentDir := false
	for n := range names {
		if strings.HasPrefix(n, "001_收件箱/") {
			hasInboxDir = true
		}
		if strings.HasPrefix(n, "002_已发送/") {
			hasSentDir = true
		}
	}
	if !hasInboxDir || !hasSentDir || !mail1Found {
		t.Fatalf("zip layout unexpected: inbox=%v sent=%v mail1=%v names=%v", hasInboxDir, hasSentDir, mail1Found, names)
	}

	// flat package is generated asynchronously after success
	flatDeadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(flatDeadline) && !fileExists(FlatZipPath(done.ZipPath)) {
		time.Sleep(100 * time.Millisecond)
	}
	if !fileExists(FlatZipPath(done.ZipPath)) {
		t.Fatal("flat zip was not generated")
	}
	// search index is generated asynchronously after success
	idxDeadline := time.Now().Add(8 * time.Second)
	var hits int
	for time.Now().Before(idxDeadline) {
		hits, _, _ = idx.Search(store.SearchParams{Q: "登录提醒", Mailboxes: []string{"zhangsan@example.com"}})
		if hits > 0 {
			break
		}
		time.Sleep(150 * time.Millisecond)
	}
	if hits == 0 {
		t.Fatal("search index has no rows for archived mail")
	}
	// Windows package builder
	wPkg, err := m.BuildWindowsPackage(task.ID)
	if err != nil || !fileExists(wPkg) {
		t.Fatalf("windows package: %v", err)
	}
	_ = os.Remove(wPkg)
	// Mac profile package builder (works on any OS)
	macPkg, err := m.BuildFoxmailPackage([]string{task.ID})
	if err != nil || !fileExists(macPkg) {
		t.Fatalf("foxmail package: %v", err)
	}
	_ = os.Remove(macPkg)
}
