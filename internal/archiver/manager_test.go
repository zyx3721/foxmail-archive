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

	// flat packages are no longer generated after success
	if flats, _ := filepath.Glob(filepath.Join(filepath.Dir(done.ZipPath), "*_平铺.zip")); len(flats) > 0 {
		t.Fatalf("unexpected flat packages: %v", flats)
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
	// Foxmail profile package builder (works on any OS)
	foxPkg, err := m.BuildFoxmailPackage([]string{task.ID})
	if err != nil || !fileExists(foxPkg) {
		t.Fatalf("foxmail package: %v", err)
	}
	fzr, err := zip.OpenReader(foxPkg)
	if err != nil {
		t.Fatalf("open foxmail package: %v", err)
	}
	hasGuide := false
	hasProfile := false
	for _, f := range fzr.File {
		if f.Name == "如何导入Foxmail.txt" {
			hasGuide = true
			rc, _ := f.Open()
			data, _ := io.ReadAll(rc)
			_ = rc.Close()
			if !strings.Contains(string(data), "Windows") || !strings.Contains(string(data), "备份库") {
				t.Fatalf("foxmail guide missing Windows/backup instructions: %s", string(data))
			}
		}
		if strings.HasSuffix(f.Name, "/messages.db") {
			hasProfile = true
		}
	}
	_ = fzr.Close()
	_ = os.Remove(foxPkg)
	if !hasGuide || !hasProfile {
		t.Fatalf("foxmail package layout unexpected: guide=%v profile=%v", hasGuide, hasProfile)
	}

	// SaveFoxmailProfiles writes account directories directly into the backup dir.
	backupDir := filepath.Join(base, "backup")
	if err := os.MkdirAll(backupDir, 0o755); err != nil {
		t.Fatal(err)
	}
	items, err := m.SaveFoxmailProfiles([]string{task.ID}, backupDir)
	if err != nil || len(items) != 1 {
		t.Fatalf("save foxmail profiles: items=%v err=%v", items, err)
	}
	profileDir := filepath.Join(backupDir, "zhangsan@example.com")
	if !fileExists(filepath.Join(profileDir, "messages.db")) || !fileExists(filepath.Join(profileDir, "config", "key_value.db")) ||
		!fileExists(filepath.Join(profileDir, "Mail")) && !dirExists(filepath.Join(profileDir, "Mail")) {
		t.Fatalf("saved profile missing files: %s", profileDir)
	}
	if marker := filepath.Join(profileDir, ".mail_archive.json"); !fileExists(marker) {
		t.Fatalf("saved profile missing marker: %s", marker)
	}
	if leftovers, _ := filepath.Glob(filepath.Join(backupDir, ".foxmail-save-*")); len(leftovers) > 0 {
		t.Fatalf("temp save dirs not cleaned: %v", leftovers)
	}
	if _, err := m.SaveFoxmailProfiles([]string{task.ID}, backupDir); err == nil || !strings.Contains(err.Error(), "已存在同名目录") {
		t.Fatalf("expected duplicate dir error, got %v", err)
	}
}

func TestShutdownInterruptKeepsWorkDirAndContinueSucceeds(t *testing.T) {
	var mails []imapstub.Mail
	for i := 1; i <= 6; i++ {
		raw := []byte("From: A <a@b.com>\r\nTo: c@d.com\r\nSubject: mail " + string(rune('0'+i)) + "\r\nDate: Mon, 21 Dec 2026 10:30:00 +0800\r\nMessage-ID: <i" + string(rune('0'+i)) + "@x>\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nbody\r\n")
		mails = append(mails, imapstub.Mail{UID: uint32(i), Raw: raw, Date: time.Date(2026, 12, 21, 10, 30, 0, 0, time.FixedZone("CST", 8*3600))})
	}
	stub, err := imapstub.Start("zhangsan@example.com", "pw", []imapstub.Folder{{Name: "INBOX", Mails: mails}})
	if err != nil {
		t.Fatalf("stub: %v", err)
	}
	defer stub.Close()
	stub.Delay = 80 * time.Millisecond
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
	task, err := m.CreateTask(CreateRequest{Mailbox: "zhangsan@example.com", Password: "pw", Host: "127.0.0.1", Port: stub.Port()})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	started := false
	for time.Now().Before(deadline) {
		m.mu.Lock()
		_, hasCtrl := m.ctrls[task.ID]
		m.mu.Unlock()
		cur, _ := st.GetTask(task.ID)
		if hasCtrl && cur != nil && cur.Status == store.StatusRunning {
			started = true
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !started {
		t.Fatal("task did not start in time")
	}
	m.ShutdownWait(3 * time.Second)

	cur, _ := st.GetTask(task.ID)
	if cur == nil || cur.Status != store.StatusFail || cur.ErrorMsg != store.InterruptedErrorMsg {
		t.Fatalf("interrupted task: %+v", cur)
	}
	if cur.ZipPath != "" {
		t.Fatalf("interrupted task should not have a zip: %s", cur.ZipPath)
	}
	workDir := filepath.Join(cfg.TmpDir, "task-"+task.ID)
	if _, err := os.Stat(workDir); err != nil {
		t.Fatalf("work dir should remain for resume: %v", err)
	}
	// No cancelled zip should be created while the service stops.
	_ = filepath.Walk(cfg.DefaultArchiveDir, func(path string, info os.FileInfo, err error) error {
		if err == nil && info != nil && !info.IsDir() && strings.Contains(info.Name(), "已取消") {
			t.Fatalf("unexpected cancelled archive: %s", path)
		}
		return nil
	})

	// Simulate a restart: a new manager continues the interrupted task.
	stub.Delay = 0
	m2 := NewManager(cfg, st, idx, nil)
	defer m2.Shutdown()
	if _, err := m2.RetryTask(task.ID, RetryRequest{Password: "pw"}); err != nil {
		t.Fatalf("continue: %v", err)
	}
	var done *store.Task
	deadline = time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		cur, _ = st.GetTask(task.ID)
		if cur != nil && (cur.Status == store.StatusSuccess || cur.Status == store.StatusFail) {
			done = cur
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if done == nil || done.Status != store.StatusSuccess {
		t.Fatalf("continued task did not succeed: %+v", done)
	}
	if done.ZipPath == "" || strings.Contains(filepath.Base(done.ZipPath), "已取消") || !fileExists(done.ZipPath) {
		t.Fatalf("final archive should be created only after continue: %+v", done)
	}
	if done.DoneCount != 6 || done.MailCount != 6 {
		t.Fatalf("continued task counts: done=%d total=%d", done.DoneCount, done.MailCount)
	}
	retryRows, err := st.ListRetries(task.ID)
	if err != nil {
		t.Fatalf("list retries: %v", err)
	}
	foundContinue := false
	for _, r := range retryRows {
		if r.Kind == "continue" && r.Result == "已提交" {
			foundContinue = true
			break
		}
	}
	if !foundContinue {
		t.Fatalf("manual continue record not written: %+v", retryRows)
	}
}

func TestMarkInterruptedFailedIncludesQueuedTasks(t *testing.T) {
	base := t.TempDir()
	st, err := store.Open(filepath.Join(base, "tasks.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	for i, status := range []string{store.StatusWait, store.StatusRunning, store.StatusPaused, store.StatusSuccess} {
		task := &store.Task{
			ID: "t" + string(rune('0'+i)), Mailbox: "u" + string(rune('0'+i)) + "@example.com",
			Status: status, CreateTime: store.NowStr(),
		}
		if err := st.CreateTask(task); err != nil {
			t.Fatal(err)
		}
	}
	n, err := st.MarkInterruptedFailed()
	if err != nil {
		t.Fatal(err)
	}
	if n != 3 {
		t.Fatalf("marked %d tasks, want 3", n)
	}
	for i := 0; i < 3; i++ {
		task, _ := st.GetTask("t" + string(rune('0'+i)))
		if task == nil || task.Status != store.StatusFail || task.ErrorMsg != store.InterruptedErrorMsg {
			t.Fatalf("task %d: %+v", i, task)
		}
	}
	okTask, _ := st.GetTask("t3")
	if okTask == nil || okTask.Status != store.StatusSuccess {
		t.Fatalf("success task should not be changed: %+v", okTask)
	}
}
