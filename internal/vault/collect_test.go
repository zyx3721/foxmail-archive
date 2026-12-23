package vault

import (
	"crypto/tls"
	"os"
	"path/filepath"
	"testing"
	"time"

	"foxmail-archive/internal/config"
	"foxmail-archive/internal/imapclient"
	"foxmail-archive/internal/testsupport/imapstub"
)

func TestCollectEndToEnd(t *testing.T) {
	mail1 := []byte("From: Zhang <a@b.com>\r\nTo: c@d.com\r\nSubject: =?UTF-8?B?5rWL6K+V6YCa55+l?=\r\nDate: Mon, 21 Dec 2026 10:30:00 +0800\r\nMessage-ID: <m1@x>\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nhello collect body\r\n")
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
	backup := filepath.Join(base, "backup")
	cfg := &config.Config{
		AppDir: base, DataDir: filepath.Join(base, "data"), VaultPath: filepath.Join(base, "data", "vault.json"),
		TmpDir: filepath.Join(base, "tmp"), DefaultArchiveDir: filepath.Join(base, "archive"),
	}
	if err := os.MkdirAll(cfg.DataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	vc := cfg.LoadVault()
	vc.BackupDir = backup
	if err := cfg.SaveVault(vc); err != nil {
		t.Fatal(err)
	}
	svc := New(cfg, nil)

	view, err := svc.CollectSync([]string{"zhangsan@example.com"}, "pw", "127.0.0.1", stub.Port(), false)
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	if view.Status != "success" || len(view.Accounts) != 1 {
		t.Fatalf("job result: %+v", view)
	}
	acc := view.Accounts[0]
	if acc.Status != "success" || acc.Mails != 3 || acc.FoldersTotal != 2 || acc.FoldersDone != 2 {
		t.Fatalf("account result: %+v", acc)
	}
	accDir := filepath.Join(backup, "zhangsan@example.com")
	for _, f := range []string{"messages.db", "config/key_value.db", filepath.Join(".mail_archive.json")} {
		if _, err := os.Stat(filepath.Join(accDir, f)); err != nil {
			t.Fatalf("missing %s: %v", f, err)
		}
	}
	var mailFiles int
	_ = filepath.Walk(filepath.Join(accDir, "Mail"), func(_ string, info os.FileInfo, err error) error {
		if err == nil && info != nil && !info.IsDir() && filepath.Ext(info.Name()) == ".mail" {
			mailFiles++
		}
		return nil
	})
	if mailFiles != 3 {
		t.Fatalf("mail files = %d want 3", mailFiles)
	}

	// second collect for the same mailbox must fail clearly (directory exists)
	view2, err := svc.CollectSync([]string{"zhangsan@example.com"}, "pw", "127.0.0.1", stub.Port(), false)
	if err != nil {
		t.Fatalf("second collect start: %v", err)
	}
	if view2.Status != "fail" || len(view2.Accounts) != 1 || view2.Accounts[0].Status != "fail" {
		t.Fatalf("duplicate collect should fail: %+v", view2)
	}
	if view2.Accounts[0].Resumable {
		t.Fatalf("duplicate directory failure should not be resumable: %+v", view2.Accounts[0])
	}
}

func TestCollectResumableFlags(t *testing.T) {
	cases := []struct {
		msg  string
		want bool
	}{
		{"备份库里已经有同名目录「a@example.com」，先改名或删除旧的再采", false},
		{"目标目录已存在，无法落盘", false},
		{"未设置备份库目录", false},
		{"建不了备份库目录：permission denied", false},
		{"连接 IMAP 失败：dial tcp: refused", true},
		{"登录被拒绝：密码错误", true},
		{"下载 INBOX 失败：timeout", true},
	}
	for _, tc := range cases {
		if got := isResumableCollectError(tc.msg); got != tc.want {
			t.Errorf("isResumableCollectError(%q) = %v, want %v", tc.msg, got, tc.want)
		}
	}

	base := t.TempDir()
	cfg := &config.Config{
		AppDir: base, DataDir: filepath.Join(base, "data"), VaultPath: filepath.Join(base, "data", "vault.json"),
		TmpDir: filepath.Join(base, "tmp"), DefaultArchiveDir: filepath.Join(base, "archive"),
	}
	if err := os.MkdirAll(cfg.DataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	vc := cfg.LoadVault()
	vc.BackupDir = filepath.Join(base, "backup")
	if err := cfg.SaveVault(vc); err != nil {
		t.Fatal(err)
	}
	svc := New(cfg, nil)
	job := &CollectJob{
		ID: "cancelled-job", Status: "running",
		Accounts: []*CollectAccount{{Email: "a@example.com", Status: "waiting", Folders: []CollectFolder{}}},
		cancel:   make(chan struct{}), done: make(chan struct{}),
	}
	svc.jobMu.Lock()
	svc.job = job
	svc.recentJobs = []*CollectJob{job}
	svc.jobMu.Unlock()
	job.cancelReq()
	svc.runCollect(job)

	svc.jobMu.Lock()
	view := svc.viewOfLocked(job)
	svc.jobMu.Unlock()
	if view.Status != "cancelled" || len(view.Accounts) != 1 {
		t.Fatalf("cancelled job view: %+v", view)
	}
	acc := view.Accounts[0]
	if acc.Status != "cancelled" || !acc.Resumable {
		t.Fatalf("cancelled account should be resumable: %+v", acc)
	}
}
