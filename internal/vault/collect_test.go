package vault

import (
	"crypto/tls"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"foxmail-archive/internal/config"
	"foxmail-archive/internal/foxmailprofile"
	"foxmail-archive/internal/imapclient"
	"foxmail-archive/internal/testsupport/imapstub"
)

func newCollectTestConfig(t *testing.T) (*config.Config, string) {
	t.Helper()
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
	return cfg, backup
}

func newCollectTestService(t *testing.T) (*Service, string) {
	t.Helper()
	cfg, backup := newCollectTestConfig(t)
	return New(cfg, nil), backup
}

func waitCollectJob(t *testing.T, svc *Service, id string) CollectJobView {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		status := svc.CollectStatus()
		if recent, ok := status["recent"].([]CollectJobView); ok {
			for _, v := range recent {
				if v.ID == id && v.Status != "running" {
					return v
				}
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("collect job %s did not finish", id)
	return CollectJobView{}
}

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

func TestCollectCancelThenResume(t *testing.T) {
	var mails []imapstub.Mail
	for i := 1; i <= 5; i++ {
		raw := []byte(fmt.Sprintf("From: A <a@b.com>\r\nTo: c@d.com\r\nSubject: mail %d\r\nDate: Mon, 21 Dec 2026 10:30:00 +0800\r\nMessage-ID: <m%d@x>\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nbody %d\r\n", i, i, i))
		mails = append(mails, imapstub.Mail{
			UID: uint32(i), Raw: raw,
			Date: time.Date(2026, 12, 21, 10, 30, 0, 0, time.FixedZone("CST", 8*3600)),
		})
	}
	stub, err := imapstub.Start("zhangsan@example.com", "pw", []imapstub.Folder{{Name: "INBOX", Mails: mails}})
	if err != nil {
		t.Fatalf("stub: %v", err)
	}
	defer stub.Close()
	stub.Delay = 40 * time.Millisecond
	imapclient.TLSConfigHook = func() *tls.Config { return &tls.Config{InsecureSkipVerify: true} }
	defer func() { imapclient.TLSConfigHook = nil }()

	svc, _ := newCollectTestService(t)
	started, err := svc.StartCollect([]string{"zhangsan@example.com"}, "pw", "127.0.0.1", stub.Port(), false)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if err := svc.CancelCollect(started.ID); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	cancelled := waitCollectJob(t, svc, started.ID)
	if cancelled.Status != "cancelled" || len(cancelled.Accounts) != 1 || !cancelled.Accounts[0].Resumable {
		t.Fatalf("cancelled job: %+v", cancelled)
	}

	resumed, err := svc.ResumeCollect(started.ID, []string{"zhangsan@example.com"}, "pw")
	if err != nil {
		t.Fatalf("resume start: %v", err)
	}
	if resumed.ID != started.ID || resumed.Status != "running" {
		t.Fatalf("resume should reuse original job: %+v", resumed)
	}
	done := waitCollectJob(t, svc, started.ID)
	if done.ID != started.ID || done.Status != "success" || len(done.Accounts) != 1 ||
		done.Accounts[0].Status != "success" || done.Accounts[0].Mails != 5 {
		t.Fatalf("resumed job: %+v", done)
	}
	status := svc.CollectStatus()
	recent, _ := status["recent"].([]CollectJobView)
	if len(recent) != 1 || recent[0].ID != started.ID {
		t.Fatalf("resume must not create a new job: %+v", recent)
	}
	if running, _ := status["running"].(bool); running {
		t.Fatal("running should be false after resumed job finished")
	}
}

func TestResumeCollectInPlaceAfterLoginFailure(t *testing.T) {
	var mails []imapstub.Mail
	for i := 1; i <= 2; i++ {
		raw := []byte(fmt.Sprintf("From: A <a@b.com>\r\nTo: c@d.com\r\nSubject: mail %d\r\nDate: Mon, 21 Dec 2026 10:30:00 +0800\r\nMessage-ID: <m%d@x>\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nbody %d\r\n", i, i, i))
		mails = append(mails, imapstub.Mail{
			UID: uint32(i), Raw: raw,
			Date: time.Date(2026, 12, 21, 10, 30, 0, 0, time.FixedZone("CST", 8*3600)),
		})
	}
	stub, err := imapstub.Start("zhangsan@example.com", "pw", []imapstub.Folder{{Name: "INBOX", Mails: mails}})
	if err != nil {
		t.Fatalf("stub: %v", err)
	}
	defer stub.Close()
	imapclient.TLSConfigHook = func() *tls.Config { return &tls.Config{InsecureSkipVerify: true} }
	defer func() { imapclient.TLSConfigHook = nil }()

	svc, backup := newCollectTestService(t)
	started, err := svc.StartCollect([]string{"zhangsan@example.com"}, "wrong", "127.0.0.1", stub.Port(), false)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	failed := waitCollectJob(t, svc, started.ID)
	if failed.Status != "fail" || len(failed.Accounts) != 1 || !failed.Accounts[0].Resumable {
		t.Fatalf("initial login failure: %+v", failed)
	}

	// Continuing with another wrong password must update the same job, not create a new card.
	wrongResume, err := svc.ResumeCollect(started.ID, []string{"zhangsan@example.com"}, "still-wrong")
	if err != nil {
		t.Fatalf("resume with wrong password: %v", err)
	}
	if wrongResume.ID != started.ID {
		t.Fatalf("wrong-password resume created another job: %+v", wrongResume)
	}
	wrongDone := waitCollectJob(t, svc, started.ID)
	if wrongDone.Status != "fail" || !wrongDone.Accounts[0].Resumable {
		t.Fatalf("resume login failure should stay resumable: %+v", wrongDone)
	}
	if recent, _ := svc.CollectStatus()["recent"].([]CollectJobView); len(recent) != 1 {
		t.Fatalf("wrong-password resume must not add a job: %d", len(recent))
	}

	resumed, err := svc.ResumeCollect(started.ID, []string{"zhangsan@example.com"}, "pw")
	if err != nil {
		t.Fatalf("resume with correct password: %v", err)
	}
	if resumed.ID != started.ID {
		t.Fatalf("resume created another job: %+v", resumed)
	}
	done := waitCollectJob(t, svc, started.ID)
	if done.Status != "success" || done.Accounts[0].Status != "success" || done.Accounts[0].Mails != 2 || done.Accounts[0].Resumable {
		t.Fatalf("resumed job should succeed in place: %+v", done)
	}
	if recent, _ := svc.CollectStatus()["recent"].([]CollectJobView); len(recent) != 1 || recent[0].ID != started.ID {
		t.Fatalf("recent jobs after in-place resume: %+v", recent)
	}
	if _, err := os.Stat(filepath.Join(backup, "zhangsan@example.com")); err != nil {
		t.Fatalf("missing resumed account dir: %v", err)
	}
}

func TestResumeCollectValidation(t *testing.T) {
	svc := &Service{}
	job := &CollectJob{
		ID: "job-1", Status: "fail",
		Accounts: []*CollectAccount{
			{Email: "ok@example.com", Status: "success"},
			{Email: "retry@example.com", Status: "fail", Error: "x", Resumable: true},
		},
		cancel: make(chan struct{}), done: make(chan struct{}),
	}
	svc.recentJobs = []*CollectJob{job}

	if _, err := svc.ResumeCollect("job-1", []string{"retry@example.com"}, ""); err == nil || !strings.Contains(err.Error(), "密码") {
		t.Fatalf("empty password err=%v", err)
	}
	if _, err := svc.ResumeCollect("", []string{"retry@example.com"}, "pw"); err == nil || !strings.Contains(err.Error(), "ID") {
		t.Fatalf("missing job id err=%v", err)
	}
	if _, err := svc.ResumeCollect("missing", []string{"retry@example.com"}, "pw"); err == nil || !strings.Contains(err.Error(), "不存在") {
		t.Fatalf("missing job err=%v", err)
	}
	if _, err := svc.ResumeCollect("job-1", []string{"nobody@example.com"}, "pw"); err == nil || !strings.Contains(err.Error(), "不在该采集任务") {
		t.Fatalf("unknown account err=%v", err)
	}
	if _, err := svc.ResumeCollect("job-1", []string{"ok@example.com"}, "pw"); err == nil || !strings.Contains(err.Error(), "不可继续") {
		t.Fatalf("non-resumable account err=%v", err)
	}
	job.Status = "running"
	if _, err := svc.ResumeCollect("job-1", []string{"retry@example.com"}, "pw"); err == nil || !strings.Contains(err.Error(), "正在运行") {
		t.Fatalf("running job err=%v", err)
	}
	job.Status = "fail"
	other := &CollectJob{
		ID: "busy-job", Status: "running",
		Accounts: []*CollectAccount{{Email: "retry@example.com", Status: "waiting"}},
	}
	svc.recentJobs = append([]*CollectJob{other}, job)
	if _, err := svc.ResumeCollect("job-1", []string{"retry@example.com"}, "pw"); err == nil ||
		!strings.Contains(err.Error(), "正在其他采集任务中执行") {
		t.Fatalf("busy account resume err=%v", err)
	}
}

func TestCollectConcurrentJobs(t *testing.T) {
	imapclient.TLSConfigHook = func() *tls.Config { return &tls.Config{InsecureSkipVerify: true} }
	defer func() { imapclient.TLSConfigHook = nil }()
	svc, backup := newCollectTestService(t)

	startStub := func(user string) *imapstub.Server {
		raw := []byte(fmt.Sprintf("From: A <a@b.com>\r\nTo: c@d.com\r\nSubject: %s\r\nDate: Mon, 21 Dec 2026 10:30:00 +0800\r\nMessage-ID: <1@x>\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nbody\r\n", user))
		stub, err := imapstub.Start(user, "pw", []imapstub.Folder{{Name: "INBOX", Mails: []imapstub.Mail{{
			UID: 1, Raw: raw, Date: time.Date(2026, 12, 21, 10, 30, 0, 0, time.FixedZone("CST", 8*3600)),
		}}}})
		if err != nil {
			t.Fatalf("stub: %v", err)
		}
		stub.Delay = 20 * time.Millisecond
		t.Cleanup(stub.Close)
		return stub
	}
	stubA, stubB := startStub("a@example.com"), startStub("b@example.com")
	viewA, err := svc.StartCollect([]string{"a@example.com"}, "pw", "127.0.0.1", stubA.Port(), false)
	if err != nil {
		t.Fatalf("start a: %v", err)
	}
	viewB, err := svc.StartCollect([]string{"b@example.com"}, "pw", "127.0.0.1", stubB.Port(), false)
	if err != nil {
		t.Fatalf("start b: %v", err)
	}
	doneA := waitCollectJob(t, svc, viewA.ID)
	doneB := waitCollectJob(t, svc, viewB.ID)
	if doneA.Status != "success" || doneB.Status != "success" {
		t.Fatalf("concurrent jobs: a=%+v b=%+v", doneA, doneB)
	}
	for _, name := range []string{"a@example.com", "b@example.com"} {
		if _, err := os.Stat(filepath.Join(backup, name)); err != nil {
			t.Fatalf("missing backup %s: %v", name, err)
		}
	}
	status := svc.CollectStatus()
	if running, _ := status["running"].(bool); running {
		t.Fatal("running should be false after jobs finish")
	}
	if recent, _ := status["recent"].([]CollectJobView); len(recent) < 2 {
		t.Fatalf("recent jobs = %d, want at least 2", len(recent))
	}
}

func TestCollectCancelByIDAndBusyEmail(t *testing.T) {
	svc, _ := newCollectTestService(t)
	busy := &CollectJob{
		ID: "run-1", Status: "running",
		Accounts: []*CollectAccount{{Email: "a@example.com", Status: "running"}},
		cancel:   make(chan struct{}), done: make(chan struct{}),
	}
	svc.jobMu.Lock()
	svc.job = busy
	svc.recentJobs = []*CollectJob{busy}
	svc.jobMu.Unlock()

	if _, err := svc.StartCollect([]string{"A@example.com"}, "pw", "127.0.0.1", 1, false); err == nil ||
		!strings.Contains(err.Error(), "正在其他采集任务中执行") {
		t.Fatalf("busy email should be rejected, err=%v", err)
	}
	if err := svc.CancelCollect("missing-id"); err == nil || !strings.Contains(err.Error(), "不存在") {
		t.Fatalf("missing job cancel err=%v", err)
	}
	if err := svc.CancelCollect("run-1"); err != nil {
		t.Fatalf("cancel by id: %v", err)
	}
	select {
	case <-busy.cancel:
	default:
		t.Fatal("cancel channel was not closed")
	}
	svc.jobMu.Lock()
	busy.Status = "cancelled"
	svc.jobMu.Unlock()
	if err := svc.CancelCollect("run-1"); err == nil || !strings.Contains(err.Error(), "已结束") {
		t.Fatalf("finished job cancel err=%v", err)
	}

	// Failed accounts are no longer active in a running job and do not block new jobs.
	svc.jobMu.Lock()
	svc.recentJobs = []*CollectJob{{
		ID: "run-2", Status: "running",
		Accounts: []*CollectAccount{{Email: "c@example.com", Status: "fail"}, {Email: "d@example.com", Status: "waiting"}},
	}}
	gotBusy := svc.busyCollectEmailsLocked([]string{"c@example.com", "d@example.com", "e@example.com"})
	svc.jobMu.Unlock()
	if len(gotBusy) != 1 || gotBusy[0] != "d@example.com" {
		t.Fatalf("busy emails = %v, want [d@example.com]", gotBusy)
	}
}

func TestCollectRestoreAfterRestartAndResume(t *testing.T) {
	var mails []imapstub.Mail
	var raws [][]byte
	for i := 1; i <= 5; i++ {
		raw := []byte(fmt.Sprintf("From: A <a@b.com>\r\nTo: c@d.com\r\nSubject: mail %d\r\nDate: Mon, 21 Dec 2026 10:30:00 +0800\r\nMessage-ID: <m%d@x>\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nbody %d\r\n", i, i, i))
		raws = append(raws, raw)
		mails = append(mails, imapstub.Mail{
			UID: uint32(i), Raw: raw,
			Date: time.Date(2026, 12, 21, 10, 30, 0, 0, time.FixedZone("CST", 8*3600)),
		})
	}
	stub, err := imapstub.Start("zhangsan@example.com", "pw", []imapstub.Folder{{Name: "INBOX", Mails: mails}})
	if err != nil {
		t.Fatalf("stub: %v", err)
	}
	defer stub.Close()
	imapclient.TLSConfigHook = func() *tls.Config { return &tls.Config{InsecureSkipVerify: true} }
	defer func() { imapclient.TLSConfigHook = nil }()

	cfg, backup := newCollectTestConfig(t)
	partialDir := filepath.Join(backup, ".collect-zhangsan@example.com.partial")
	builder, err := foxmailprofile.Open(partialDir, "zhangsan@example.com", []foxmailprofile.Folder{{Raw: "INBOX", Display: "收件箱"}}, "", true)
	if err != nil {
		t.Fatalf("open partial: %v", err)
	}
	for i := 0; i < 2; i++ {
		if _, err := builder.AddMail("收件箱", raws[i]); err != nil {
			t.Fatalf("add partial mail: %v", err)
		}
		if err := builder.Checkpoint(); err != nil {
			t.Fatalf("checkpoint: %v", err)
		}
	}
	if _, _, err := builder.Close(); err != nil {
		t.Fatalf("close partial: %v", err)
	}

	// Simulate a job persisted while still running before the service stopped.
	svc1 := New(cfg, nil)
	job := &CollectJob{
		ID: "restore-1", Status: "running", Started: "2026-12-23 12:00:00",
		Host: "127.0.0.1", Port: stub.Port(),
		Accounts: []*CollectAccount{{
			Email: "zhangsan@example.com", Status: "running",
			FoldersTotal: 1, Folders: []CollectFolder{{Name: "收件箱", Total: 5}},
		}},
		cancel: make(chan struct{}), done: make(chan struct{}),
	}
	svc1.jobMu.Lock()
	svc1.recentJobs = []*CollectJob{job}
	svc1.job = job
	svc1.saveCollectJobsLocked(true)
	svc1.jobMu.Unlock()

	svc2 := New(cfg, nil)
	status := svc2.CollectStatus()
	recent, _ := status["recent"].([]CollectJobView)
	if len(recent) != 1 {
		t.Fatalf("restored jobs = %d, want 1", len(recent))
	}
	restored := recent[0]
	if restored.ID != "restore-1" || restored.Status != "cancelled" || !restored.Deletable {
		t.Fatalf("restored job: %+v", restored)
	}
	acc := restored.Accounts[0]
	if acc.Status != "cancelled" || !acc.Resumable || acc.Mails != 2 || len(acc.Folders) != 1 || acc.Folders[0].Done != 2 {
		t.Fatalf("restored account progress: %+v", acc)
	}

	if _, err := svc2.ResumeCollect("restore-1", []string{"zhangsan@example.com"}, "pw"); err != nil {
		t.Fatalf("resume after restart: %v", err)
	}
	done := waitCollectJob(t, svc2, "restore-1")
	if done.Status != "success" || len(done.Accounts) != 1 || done.Accounts[0].Mails != 5 ||
		done.Accounts[0].Folders[0].Done != 5 {
		t.Fatalf("resumed job after restart: %+v", done)
	}
	if final, _ := svc2.CollectStatus()["recent"].([]CollectJobView); len(final) != 1 || final[0].ID != "restore-1" {
		t.Fatalf("resume after restart should keep one job: %+v", final)
	}
	if _, err := os.Stat(filepath.Join(backup, "zhangsan@example.com")); err != nil {
		t.Fatalf("missing final account dir: %v", err)
	}
	// Completed jobs are not restored after another restart.
	svc3 := New(cfg, nil)
	if re, _ := svc3.CollectStatus()["recent"].([]CollectJobView); len(re) != 0 {
		t.Fatalf("completed job should not be restored: %+v", re)
	}
}

func TestCollectPersistSkipsCompletedJobs(t *testing.T) {
	cfg, _ := newCollectTestConfig(t)
	svc1 := New(cfg, nil)
	successJob := &CollectJob{
		ID: "done-1", Status: "success", Started: "2026-12-23 12:00:00", Host: "imap.exmail.qq.com", Port: 993,
		Accounts: []*CollectAccount{{Email: "done@example.com", Status: "success", Mails: 3, Folders: []CollectFolder{}}},
		cancel:   make(chan struct{}), done: make(chan struct{}),
	}
	stoppedJob := &CollectJob{
		ID: "stopped-1", Status: "cancelled", Started: "2026-12-23 12:01:00", Host: "imap.exmail.qq.com", Port: 993,
		Accounts: []*CollectAccount{{Email: "stopped@example.com", Status: "cancelled", Resumable: true, Error: "任务已停止", Folders: []CollectFolder{}}},
		cancel:   make(chan struct{}), done: make(chan struct{}),
	}
	failedJob := &CollectJob{
		ID: "failed-1", Status: "fail", Started: "2026-12-23 12:02:00", Host: "imap.exmail.qq.com", Port: 993,
		Accounts: []*CollectAccount{{Email: "failed@example.com", Status: "fail", Error: "备份库里已经有同名目录", Folders: []CollectFolder{}}},
		cancel:   make(chan struct{}), done: make(chan struct{}),
	}
	partialJob := &CollectJob{
		ID: "partial-1", Status: "partial", Started: "2026-12-23 12:03:00", Host: "imap.exmail.qq.com", Port: 993,
		Accounts: []*CollectAccount{
			{Email: "done2@example.com", Status: "success", Folders: []CollectFolder{}},
			{Email: "bad@example.com", Status: "fail", Error: "备份库里已经有同名目录", Folders: []CollectFolder{}},
		},
		cancel: make(chan struct{}), done: make(chan struct{}),
	}
	svc1.jobMu.Lock()
	svc1.recentJobs = []*CollectJob{successJob, stoppedJob, failedJob, partialJob}
	svc1.job = stoppedJob
	svc1.saveCollectJobsLocked(true)
	svc1.jobMu.Unlock()

	svc2 := New(cfg, nil)
	recent, _ := svc2.CollectStatus()["recent"].([]CollectJobView)
	if len(recent) != 1 || recent[0].ID != "stopped-1" {
		t.Fatalf("only unfinished jobs should persist, got %+v", recent)
	}
}

func TestCollectRestoreOrphanPartialDir(t *testing.T) {
	cfg, backup := newCollectTestConfig(t)
	partialDir := filepath.Join(backup, ".collect-lisi@example.com.partial")
	builder, err := foxmailprofile.Open(partialDir, "lisi@example.com", []foxmailprofile.Folder{{Raw: "INBOX", Display: "收件箱"}}, "", true)
	if err != nil {
		t.Fatalf("open partial: %v", err)
	}
	raw := []byte("From: A <a@b.com>\r\nTo: c@d.com\r\nSubject: orphan\r\nDate: Mon, 21 Dec 2026 10:30:00 +0800\r\nMessage-ID: <o1@x>\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\n\r\norphan body\r\n")
	if _, err := builder.AddMail("收件箱", raw); err != nil {
		t.Fatalf("add mail: %v", err)
	}
	if err := builder.Checkpoint(); err != nil {
		t.Fatalf("checkpoint: %v", err)
	}
	if _, _, err := builder.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	svc := New(cfg, nil)
	recent, _ := svc.CollectStatus()["recent"].([]CollectJobView)
	if len(recent) != 1 {
		t.Fatalf("recovered jobs = %d, want 1", len(recent))
	}
	job := recent[0]
	if job.Status != "cancelled" || !job.Deletable || len(job.Accounts) != 1 {
		t.Fatalf("recovered job: %+v", job)
	}
	acc := job.Accounts[0]
	if acc.Email != "lisi@example.com" || !acc.Resumable || acc.Mails != 1 || acc.Bytes == 0 {
		t.Fatalf("recovered account: %+v", acc)
	}
}

func TestDeleteCollectJobAndPartialDirs(t *testing.T) {
	svc, backup := newCollectTestService(t)
	partialA := filepath.Join(backup, ".collect-a@example.com.partial")
	partialC := filepath.Join(backup, ".collect-c@example.com.partial")
	for _, dir := range []string{partialA, partialC, filepath.Join(backup, "c@example.com")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(partialA, "x.bin"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}

	job := &CollectJob{
		ID: "stop-1", Status: "partial", Deletable: true,
		Accounts: []*CollectAccount{
			{Email: "c@example.com", Status: "success"},
			{Email: "a@example.com", Status: "cancelled", Resumable: true, Error: "已停止"},
		},
		cancel: make(chan struct{}), done: make(chan struct{}),
	}
	svc.jobMu.Lock()
	svc.recentJobs = []*CollectJob{job}
	svc.job = job
	svc.jobMu.Unlock()

	if err := svc.DeleteCollectJob(job.ID, nil); err != nil {
		t.Fatalf("delete job: %v", err)
	}
	if recent, _ := svc.CollectStatus()["recent"].([]CollectJobView); len(recent) != 0 {
		t.Fatalf("recent jobs after delete = %+v", recent)
	}
	for _, gone := range []string{partialA, partialC} {
		if _, err := os.Stat(gone); !os.IsNotExist(err) {
			t.Fatalf("partial dir %s should be removed, err=%v", gone, err)
		}
	}
	if _, err := os.Stat(filepath.Join(backup, "c@example.com")); err != nil {
		t.Fatalf("completed backup must stay: %v", err)
	}

	running := &CollectJob{
		ID: "running-1", Status: "running", Deletable: true,
		Accounts: []*CollectAccount{{Email: "r@example.com", Status: "running"}},
	}
	nonDeletable := &CollectJob{
		ID: "fail-1", Status: "fail",
		Accounts: []*CollectAccount{{Email: "f@example.com", Status: "fail", Resumable: true}},
	}
	svc.jobMu.Lock()
	svc.recentJobs = []*CollectJob{running, nonDeletable}
	svc.jobMu.Unlock()
	if err := svc.DeleteCollectJob("running-1", nil); err == nil || !strings.Contains(err.Error(), "正在运行") {
		t.Fatalf("running delete err=%v", err)
	}
	if err := svc.DeleteCollectJob("fail-1", nil); err == nil || !strings.Contains(err.Error(), "只有已停止") {
		t.Fatalf("non-deletable delete err=%v", err)
	}
}

func TestDeleteFailedAccountFromNonDeletableJob(t *testing.T) {
	svc, _ := newCollectTestService(t)
	failJob := &CollectJob{
		ID: "fail-only", Status: "fail",
		Accounts: []*CollectAccount{{
			Email: "bad@example.com", Status: "fail", Error: "备份库里已经有同名目录", Folders: []CollectFolder{},
		}},
		cancel: make(chan struct{}), done: make(chan struct{}),
	}
	mixedJob := &CollectJob{
		ID: "mixed-partial", Status: "partial",
		Accounts: []*CollectAccount{
			{Email: "done@example.com", Status: "success", Folders: []CollectFolder{}},
			{Email: "bad2@example.com", Status: "fail", Error: "备份库里已经有同名目录", Folders: []CollectFolder{}},
		},
		cancel: make(chan struct{}), done: make(chan struct{}),
	}
	svc.jobMu.Lock()
	svc.recentJobs = []*CollectJob{failJob, mixedJob}
	svc.jobMu.Unlock()

	if err := svc.DeleteCollectJob("fail-only", nil); err == nil || !strings.Contains(err.Error(), "只有已停止") {
		t.Fatalf("whole non-deletable job delete err=%v", err)
	}
	if err := svc.DeleteCollectJob("fail-only", []string{"bad@example.com"}); err != nil {
		t.Fatalf("delete failed account: %v", err)
	}
	if recent, _ := svc.CollectStatus()["recent"].([]CollectJobView); len(recent) != 1 || recent[0].ID != "mixed-partial" {
		t.Fatalf("single failed job should be removed: %+v", recent)
	}
	if err := svc.DeleteCollectJob("mixed-partial", []string{"done@example.com"}); err == nil ||
		!strings.Contains(err.Error(), "不可删除") {
		t.Fatalf("success account delete err=%v", err)
	}
	if err := svc.DeleteCollectJob("mixed-partial", []string{"bad2@example.com"}); err != nil {
		t.Fatalf("delete failed account from mixed job: %v", err)
	}
	recent, _ := svc.CollectStatus()["recent"].([]CollectJobView)
	if len(recent) != 1 || recent[0].ID != "mixed-partial" || len(recent[0].Accounts) != 1 ||
		recent[0].Status != "success" || recent[0].Error != "" {
		t.Fatalf("mixed job after removing failed account: %+v", recent)
	}
}

func TestCollectRestoreKeepsMixedMultiAccountJobs(t *testing.T) {
	cfg, _ := newCollectTestConfig(t)
	svc1 := New(cfg, nil)
	runningMixed := &CollectJob{
		ID: "mixed-running", Status: "running", Started: "2026-12-23 14:00:00",
		Host: "imap.exmail.qq.com", Port: 993,
		Accounts: []*CollectAccount{
			{Email: "done@example.com", Status: "success", Mails: 5, Folders: []CollectFolder{}},
			{Email: "bad@example.com", Status: "fail", Error: "备份库里已经有同名目录", Folders: []CollectFolder{}},
			{Email: "live@example.com", Status: "running", Mails: 3, Folders: []CollectFolder{}},
		},
		cancel: make(chan struct{}), done: make(chan struct{}),
	}
	stoppedMixed := &CollectJob{
		ID: "mixed-stopped", Status: "fail", Deletable: true, Started: "2026-12-23 14:01:00",
		Host: "imap.exmail.qq.com", Port: 993,
		Accounts: []*CollectAccount{
			{Email: "bad2@example.com", Status: "fail", Error: "备份库里已经有同名目录", Folders: []CollectFolder{}},
			{Email: "stop2@example.com", Status: "cancelled", Error: "已停止", Resumable: true, Folders: []CollectFolder{}},
		},
		cancel: make(chan struct{}), done: make(chan struct{}),
	}
	svc1.jobMu.Lock()
	svc1.recentJobs = []*CollectJob{runningMixed, stoppedMixed}
	svc1.saveCollectJobsLocked(true)
	svc1.jobMu.Unlock()

	svc2 := New(cfg, nil)
	recent, _ := svc2.CollectStatus()["recent"].([]CollectJobView)
	if len(recent) != 2 {
		t.Fatalf("mixed jobs should survive restart: %+v", recent)
	}
	byID := map[string]CollectJobView{}
	for _, j := range recent {
		byID[j.ID] = j
	}
	rm, ok := byID["mixed-running"]
	if !ok || rm.Status != "partial" || !rm.Deletable || len(rm.Accounts) != 3 {
		t.Fatalf("restored running mixed job: %+v", rm)
	}
	if rm.Accounts[0].Status != "success" || rm.Accounts[1].Status != "fail" ||
		rm.Accounts[2].Status != "cancelled" || !rm.Accounts[2].Resumable {
		t.Fatalf("mixed accounts should keep completed/failed and mark running interrupted: %+v", rm.Accounts)
	}
	sm, ok := byID["mixed-stopped"]
	if !ok || len(sm.Accounts) != 2 || sm.Accounts[0].Status != "fail" ||
		sm.Accounts[1].Status != "cancelled" || !sm.Accounts[1].Resumable {
		t.Fatalf("restored stopped mixed job: %+v", sm)
	}
}

func TestDeleteCollectAccountAndBusyGuard(t *testing.T) {
	svc, backup := newCollectTestService(t)
	partialA := filepath.Join(backup, ".collect-a@example.com.partial")
	partialB := filepath.Join(backup, ".collect-b@example.com.partial")
	for _, dir := range []string{partialA, partialB} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	job := &CollectJob{
		ID: "stop-2", Status: "cancelled", Deletable: true,
		Accounts: []*CollectAccount{
			{Email: "a@example.com", Status: "cancelled", Resumable: true},
			{Email: "b@example.com", Status: "cancelled", Resumable: true},
		},
		cancel: make(chan struct{}), done: make(chan struct{}),
	}
	svc.jobMu.Lock()
	svc.recentJobs = []*CollectJob{job}
	svc.jobMu.Unlock()

	if err := svc.DeleteCollectJob("stop-2", []string{"a@example.com"}); err != nil {
		t.Fatalf("delete account: %v", err)
	}
	if _, err := os.Stat(partialA); !os.IsNotExist(err) {
		t.Fatalf("deleted account partial should be removed: %v", err)
	}
	if _, err := os.Stat(partialB); err != nil {
		t.Fatalf("other account partial should stay: %v", err)
	}
	recent, _ := svc.CollectStatus()["recent"].([]CollectJobView)
	if len(recent) != 1 || len(recent[0].Accounts) != 1 || recent[0].Accounts[0].Email != "b@example.com" {
		t.Fatalf("job after account delete: %+v", recent)
	}

	// A mailbox busy in another running job must not lose its partial directory.
	busyJob := &CollectJob{
		ID: "busy-3", Status: "running",
		Accounts: []*CollectAccount{{Email: "b@example.com", Status: "waiting"}},
	}
	svc.jobMu.Lock()
	svc.recentJobs = append([]*CollectJob{busyJob}, svc.recentJobs...)
	svc.jobMu.Unlock()
	if err := svc.DeleteCollectJob("stop-2", []string{"b@example.com"}); err == nil ||
		!strings.Contains(err.Error(), "正在其他采集任务中执行") {
		t.Fatalf("busy delete err=%v", err)
	}
	if _, err := os.Stat(partialB); err != nil {
		t.Fatalf("busy partial must stay: %v", err)
	}

	svc.jobMu.Lock()
	svc.recentJobs = svc.recentJobs[1:]
	svc.jobMu.Unlock()
	if err := svc.DeleteCollectJob("stop-2", []string{"b@example.com"}); err != nil {
		t.Fatalf("delete last account: %v", err)
	}
	if recent, _ := svc.CollectStatus()["recent"].([]CollectJobView); len(recent) != 0 {
		t.Fatalf("job should be removed after last account deleted: %+v", recent)
	}
	if _, err := os.Stat(partialB); !os.IsNotExist(err) {
		t.Fatalf("last account partial should be removed: %v", err)
	}
}

func TestCollectParallelWorkers(t *testing.T) {
	var mails []imapstub.Mail
	for i := 1; i <= 220; i++ {
		raw := []byte(fmt.Sprintf("From: A <a@b.com>\r\nTo: c@d.com\r\nSubject: parallel %d\r\nDate: Mon, 21 Dec 2026 10:30:00 +0800\r\nMessage-ID: <p%d@x>\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nbody %d\r\n", i, i, i))
		mails = append(mails, imapstub.Mail{
			UID: uint32(i), Raw: raw,
			Date: time.Date(2026, 12, 21, 10, 30, 0, 0, time.FixedZone("CST", 8*3600)),
		})
	}
	stub, err := imapstub.Start("zhangsan@example.com", "pw", []imapstub.Folder{{Name: "INBOX", Mails: mails}})
	if err != nil {
		t.Fatalf("stub: %v", err)
	}
	defer stub.Close()
	stub.Delay = 40 * time.Millisecond
	imapclient.TLSConfigHook = func() *tls.Config { return &tls.Config{InsecureSkipVerify: true} }
	defer func() { imapclient.TLSConfigHook = nil }()
	t.Setenv("MAIL_WORKERS", "4")

	svc, _ := newCollectTestService(t)
	started, err := svc.StartCollect([]string{"zhangsan@example.com"}, "pw", "127.0.0.1", stub.Port(), false)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	done := waitCollectJob(t, svc, started.ID)
	if done.Status != "success" || len(done.Accounts) != 1 || done.Accounts[0].Mails != 220 {
		t.Fatalf("parallel collect result: %+v", done)
	}
	if max := stub.MaxConcurrency(); max < 2 {
		t.Fatalf("expected parallel IMAP connections, max concurrency = %d", max)
	}
}

func TestTrimRecentJobsKeepsRunning(t *testing.T) {
	svc := &Service{}
	running := &CollectJob{ID: "running", Status: "running"}
	for i := 0; i < collectKeepJobs+5; i++ {
		svc.recentJobs = append(svc.recentJobs, &CollectJob{ID: fmt.Sprintf("job-%d", i), Status: "success"})
	}
	svc.recentJobs = append(svc.recentJobs, running)
	svc.trimRecentJobsLocked()
	if len(svc.recentJobs) != collectKeepJobs {
		t.Fatalf("recent jobs = %d, want %d", len(svc.recentJobs), collectKeepJobs)
	}
	found := false
	for _, j := range svc.recentJobs {
		if j.ID == "running" {
			found = true
		}
	}
	if !found {
		t.Fatal("running job should not be trimmed")
	}
}
