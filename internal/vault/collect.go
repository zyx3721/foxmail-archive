package vault

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"foxmail-archive/internal/foxmailenv"
	"foxmail-archive/internal/foxmailprofile"
	"foxmail-archive/internal/imapclient"
)

const (
	collectBatchBytes = 8 * 1024 * 1024
	collectBatchMax   = 25
	collectKeepJobs   = 20
)

type CollectFolder struct {
	Name      string `json:"name"`
	Done      int    `json:"done"`
	Total     int    `json:"total"`
	SizeTotal int64  `json:"size_total"`
	SizeDone  int64  `json:"size_done"`
}

type CollectAccount struct {
	Email        string          `json:"email"`
	Status       string          `json:"status"` // waiting / running / success / fail / cancelled
	Error        string          `json:"error,omitempty"`
	Resumable    bool            `json:"resumable"`
	Mails        int             `json:"mails"`
	Bytes        int64           `json:"bytes"`
	Failed       int             `json:"failed"`
	FoldersTotal int             `json:"folders_total"`
	FoldersDone  int             `json:"folders_done"`
	Folders      []CollectFolder `json:"folders"`
}

// isResumableCollectError reports whether a failed account can be retried safely.
// Existing target directories and missing backup settings block resuming.
func isResumableCollectError(msg string) bool {
	for _, blocked := range []string{"已经有同名目录", "目标目录已存在", "未设置备份库目录", "建不了备份库目录"} {
		if strings.Contains(msg, blocked) {
			return false
		}
	}
	return true
}

type CollectJob struct {
	ID        string
	Status    string // running / success / partial / fail / cancelled
	Started   string
	Finished  string
	Current   string
	Host      string
	Port      int
	Accounts  []*CollectAccount
	Error     string
	Password  string
	Restart   bool
	Deletable bool

	outsideMu bool
	// targets limits runCollect to selected emails; nil means all accounts.
	targets map[string]bool
	cancel  chan struct{}
	done    chan struct{}
}

type CollectJobView struct {
	ID        string           `json:"id"`
	Status    string           `json:"status"`
	Started   string           `json:"started"`
	Finished  string           `json:"finished,omitempty"`
	Current   string           `json:"current,omitempty"`
	Host      string           `json:"host"`
	Port      int              `json:"port"`
	Accounts  []CollectAccount `json:"accounts"`
	Error     string           `json:"error,omitempty"`
	Deletable bool             `json:"deletable,omitempty"`
}

func newJobID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func (j *CollectJob) isCancelled() bool {
	select {
	case <-j.cancel:
		return true
	default:
		return false
	}
}

func (j *CollectJob) cancelReq() {
	select {
	case <-j.cancel:
	default:
		close(j.cancel)
	}
}

func (j *CollectJob) isTarget(email string) bool {
	if len(j.targets) == 0 {
		return true
	}
	return j.targets[strings.ToLower(email)]
}

func (s *Service) viewOfLocked(j *CollectJob) CollectJobView {
	v := CollectJobView{
		ID: j.ID, Status: j.Status, Started: j.Started, Finished: j.Finished, Current: j.Current,
		Host: j.Host, Port: j.Port, Error: j.Error, Deletable: j.Deletable,
	}
	v.Accounts = make([]CollectAccount, 0, len(j.Accounts))
	for _, a := range j.Accounts {
		cp := *a
		cp.Folders = append([]CollectFolder{}, a.Folders...)
		if cp.Folders == nil {
			cp.Folders = []CollectFolder{}
		}
		v.Accounts = append(v.Accounts, cp)
	}
	return v
}

// StartCollect creates a serial batch-collection job. Multiple jobs may run concurrently;
// an email already executing in another running job is rejected.
func (s *Service) StartCollect(emails []string, password, host string, port int, restart bool) (CollectJobView, error) {
	if strings.TrimSpace(password) == "" {
		return CollectJobView{}, errors.New("请填写统一密码（或客户端授权码）")
	}
	host = strings.TrimSpace(host)
	if host == "" {
		host = "imap.exmail.qq.com"
	}
	if port <= 0 {
		port = 993
	}
	seen := map[string]bool{}
	var list []string
	for _, e := range emails {
		e = strings.ToLower(strings.TrimSpace(e))
		if e == "" || !strings.Contains(e, "@") {
			continue
		}
		local, domain, found := strings.Cut(e, "@")
		if !found || local == "" || !strings.Contains(domain, ".") {
			continue
		}
		if !seen[e] {
			seen[e] = true
			list = append(list, e)
		}
	}
	if len(list) == 0 {
		return CollectJobView{}, errors.New("没有识别到有效的邮箱地址")
	}
	s.jobMu.Lock()
	if busy := s.busyCollectEmailsLocked(list); len(busy) > 0 {
		s.jobMu.Unlock()
		return CollectJobView{}, fmt.Errorf("以下邮箱正在其他采集任务中执行：%s；请等待对应任务结束或先停止", strings.Join(busy, "、"))
	}
	job := &CollectJob{
		ID: newJobID(), Status: "running", Started: time.Now().Format("2006-01-02 15:04:05"),
		Host: host, Port: port, Password: password, Restart: restart,
		cancel: make(chan struct{}), done: make(chan struct{}),
	}
	targets := make(map[string]bool, len(list))
	for _, e := range list {
		targets[e] = true
		job.Accounts = append(job.Accounts, &CollectAccount{Email: e, Status: "waiting", Folders: []CollectFolder{}})
	}
	job.targets = targets
	s.job = job
	s.recentJobs = append([]*CollectJob{job}, s.recentJobs...)
	s.trimRecentJobsLocked()
	s.saveCollectJobsLocked(true)
	view := s.viewOfLocked(job)
	s.jobMu.Unlock()
	s.notify("collect-updated")
	go s.runCollect(job)
	return view, nil
}

// busyCollectEmailsLocked returns requested emails actively handled by another running job.
func (s *Service) busyCollectEmailsLocked(list []string) []string {
	active := map[string]bool{}
	for _, j := range s.recentJobs {
		if j.Status != "running" {
			continue
		}
		for _, a := range j.Accounts {
			if a.Status == "waiting" || a.Status == "running" {
				active[strings.ToLower(a.Email)] = true
			}
		}
	}
	var busy []string
	for _, e := range list {
		if active[strings.ToLower(e)] {
			busy = append(busy, e)
		}
	}
	return busy
}

func (s *Service) trimRecentJobsLocked() {
	for len(s.recentJobs) > collectKeepJobs {
		idx := -1
		for i := len(s.recentJobs) - 1; i >= 0; i-- {
			if s.recentJobs[i].Status != "running" {
				idx = i
				break
			}
		}
		if idx < 0 {
			break
		}
		s.recentJobs = append(s.recentJobs[:idx], s.recentJobs[idx+1:]...)
	}
}

// CancelCollect requests the job with the given ID to stop, or the latest running job
// when id is empty. Partial data is kept for resume.
func (s *Service) CancelCollect(id string) error {
	id = strings.TrimSpace(id)
	s.jobMu.Lock()
	var job *CollectJob
	if id == "" {
		for _, j := range s.recentJobs {
			if j.Status == "running" {
				job = j
				break
			}
		}
		if job == nil {
			s.jobMu.Unlock()
			return errors.New("当前没有正在运行的采集任务")
		}
	} else {
		for _, j := range s.recentJobs {
			if j.ID == id {
				job = j
				break
			}
		}
		if job == nil {
			s.jobMu.Unlock()
			return errors.New("采集任务不存在或已结束")
		}
		if job.Status != "running" {
			s.jobMu.Unlock()
			return errors.New("该采集任务已结束，无需停止")
		}
	}
	job.Deletable = true
	job.cancelReq()
	s.saveCollectJobsLocked(true)
	s.jobMu.Unlock()
	s.notify("collect-updated")
	return nil
}

// ResumeCollect continues selected resumable accounts inside the original job.
func (s *Service) ResumeCollect(jobID string, emails []string, password string) (CollectJobView, error) {
	if strings.TrimSpace(password) == "" {
		return CollectJobView{}, errors.New("请填写统一密码（或客户端授权码）")
	}
	jobID = strings.TrimSpace(jobID)
	if jobID == "" {
		return CollectJobView{}, errors.New("缺少采集任务 ID")
	}
	seen := map[string]bool{}
	var list []string
	for _, e := range emails {
		e = strings.ToLower(strings.TrimSpace(e))
		if e == "" || seen[e] {
			continue
		}
		seen[e] = true
		list = append(list, e)
	}
	if len(list) == 0 {
		return CollectJobView{}, errors.New("没有选择要继续采集的邮箱")
	}
	s.jobMu.Lock()
	var job *CollectJob
	for _, j := range s.recentJobs {
		if j.ID == jobID {
			job = j
			break
		}
	}
	if job == nil {
		s.jobMu.Unlock()
		return CollectJobView{}, errors.New("采集任务不存在或已结束")
	}
	if job.Status == "running" {
		s.jobMu.Unlock()
		return CollectJobView{}, errors.New("该采集任务正在运行，无需继续")
	}
	accounts := map[string]*CollectAccount{}
	for _, a := range job.Accounts {
		accounts[strings.ToLower(a.Email)] = a
	}
	for _, e := range list {
		a := accounts[e]
		if a == nil {
			s.jobMu.Unlock()
			return CollectJobView{}, fmt.Errorf("邮箱 %s 不在该采集任务中", e)
		}
		if !a.Resumable {
			s.jobMu.Unlock()
			return CollectJobView{}, fmt.Errorf("邮箱 %s 当前状态不可继续采集", a.Email)
		}
	}
	if busy := s.busyCollectEmailsLocked(list); len(busy) > 0 {
		s.jobMu.Unlock()
		return CollectJobView{}, fmt.Errorf("以下邮箱正在其他采集任务中执行：%s；请等待对应任务结束或先停止", strings.Join(busy, "、"))
	}
	targets := make(map[string]bool, len(list))
	for _, e := range list {
		a := accounts[e]
		targets[e] = true
		a.Status = "waiting"
		a.Error = ""
		a.Resumable = false
	}
	job.targets = targets
	job.Status = "running"
	job.Finished = ""
	job.Error = ""
	job.Current = ""
	job.Password = password
	job.Restart = false
	job.cancel = make(chan struct{})
	job.done = make(chan struct{})
	s.saveCollectJobsLocked(true)
	view := s.viewOfLocked(job)
	s.jobMu.Unlock()
	s.notify("collect-updated")
	go s.runCollect(job)
	return view, nil
}

// CollectStatus returns whether any job is running, the latest job and recent jobs.
func (s *Service) CollectStatus() map[string]any {
	s.jobMu.Lock()
	defer s.jobMu.Unlock()
	running := false
	for _, j := range s.recentJobs {
		if j.Status == "running" {
			running = true
			break
		}
	}
	var cur any
	if s.job != nil {
		cur = s.viewOfLocked(s.job)
	}
	recent := make([]CollectJobView, 0, len(s.recentJobs))
	for _, j := range s.recentJobs {
		recent = append(recent, s.viewOfLocked(j))
	}
	return map[string]any{"running": running, "job": cur, "recent": recent}
}

// CollectSync runs a collection job and waits for completion (CLI usage).
func (s *Service) CollectSync(emails []string, password, host string, port int, restart bool) (CollectJobView, error) {
	view, err := s.StartCollect(emails, password, host, port, restart)
	if err != nil {
		return CollectJobView{}, err
	}
	s.jobMu.Lock()
	var job *CollectJob
	for _, j := range s.recentJobs {
		if j.ID == view.ID {
			job = j
			break
		}
	}
	s.jobMu.Unlock()
	if job == nil {
		return CollectJobView{}, errors.New("采集任务不存在")
	}
	<-job.done
	s.jobMu.Lock()
	defer s.jobMu.Unlock()
	return s.viewOfLocked(job), nil
}

func (s *Service) mutate(job *CollectJob, fn func(j *CollectJob)) {
	s.jobMu.Lock()
	if job != nil {
		fn(job)
		s.saveCollectJobsLocked(false)
	}
	s.jobMu.Unlock()
	s.notify("collect-updated")
}

// mutateAndFinish updates the job and closes done while holding jobMu, so a follow-up
// ResumeCollect cannot start a new run before the old run has fully released done.
func (s *Service) mutateAndFinish(job *CollectJob, fn func(j *CollectJob)) {
	s.jobMu.Lock()
	if job != nil {
		fn(job)
		s.finishJob(job)
		s.saveCollectJobsLocked(true)
	}
	s.jobMu.Unlock()
	s.notify("collect-updated")
}

func (s *Service) runCollect(job *CollectJob) {
	backupDir := strings.TrimSpace(s.BackupDir())
	if backupDir == "" {
		s.mutateAndFinish(job, func(j *CollectJob) {
			j.Error = "还没有设置备份库目录，先在设置里填写"
			j.Status = "fail"
			j.Finished = time.Now().Format("2006-01-02 15:04:05")
			for _, a := range j.Accounts {
				a.Status = "fail"
				a.Error = "未设置备份库目录"
				a.Resumable = false
			}
		})
		return
	}
	if err := os.MkdirAll(backupDir, 0o755); err != nil {
		s.mutateAndFinish(job, func(j *CollectJob) {
			j.Error = "建不了备份库目录：" + err.Error()
			j.Status = "fail"
			j.Finished = time.Now().Format("2006-01-02 15:04:05")
			for _, a := range j.Accounts {
				a.Status = "fail"
				a.Error = "建不了备份库目录"
				a.Resumable = false
			}
		})
		return
	}
	for i, acc := range job.Accounts {
		if !job.isTarget(acc.Email) {
			continue
		}
		if job.isCancelled() {
			s.mutate(job, func(j *CollectJob) {
				for _, a := range j.Accounts[i:] {
					if a.Status == "waiting" {
						a.Status = "cancelled"
						a.Error = "任务已停止"
						a.Resumable = true
					}
				}
			})
			break
		}
		s.mutate(job, func(j *CollectJob) {
			j.Current = acc.Email
			j.Accounts[i].Status = "running"
			j.Accounts[i].Error = ""
		})
		s.processAccount(job, i, acc, job.Password, job.Host, job.Port, backupDir, job.Restart)
	}
	s.finalize(job)
}

func (s *Service) finalize(job *CollectJob) {
	s.mutateAndFinish(job, func(j *CollectJob) {
		j.Status = collectJobStatus(j.Accounts)
		if j.Status == "success" {
			j.Deletable = false
		}
		if j.Status == "partial" || j.Status == "fail" {
			var msgs []string
			for _, a := range j.Accounts {
				if a.Status == "fail" {
					msgs = append(msgs, a.Email+"："+a.Error)
				}
			}
			if len(msgs) > 0 {
				j.Error = strings.Join(msgs, "；")
			}
		}
		j.Finished = time.Now().Format("2006-01-02 15:04:05")
		j.Current = ""
		j.Password = ""
	})
}

func (s *Service) finishJob(job *CollectJob) {
	select {
	case <-job.done:
	default:
		close(job.done)
	}
}

func (s *Service) accountEvent(acc *CollectAccount, extra map[string]any) {
	fields := map[string]any{"dir": acc.Email, "mailbox": acc.Email, "mails": acc.Mails, "result": acc.Status}
	for k, v := range extra {
		fields[k] = v
	}
	s.addEvent("collect", fields)
}

func classifyLoginError(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	low := strings.ToLower(msg)
	if strings.Contains(low, "login") || strings.Contains(low, "auth") || strings.Contains(low, "invalid") ||
		strings.Contains(low, "denied") || strings.Contains(low, "failed") || strings.Contains(low, "password") {
		return "登录被拒绝：密码不是统一密码 / 账号停用 / 未开 IMAP / 登录太频繁，请按顺序核对（服务器返回：" + msg + "）"
	}
	return msg
}

func planBatches(uids []uint32, sizes map[uint32]int64) [][]uint32 {
	var batches [][]uint32
	var cur []uint32
	var curBytes int64
	for _, u := range uids {
		sz := sizes[u]
		if len(cur) > 0 && (curBytes+sz > collectBatchBytes || len(cur) >= collectBatchMax) {
			batches = append(batches, cur)
			cur = nil
			curBytes = 0
		}
		cur = append(cur, u)
		curBytes += sz
	}
	if len(cur) > 0 {
		batches = append(batches, cur)
	}
	return batches
}

func (s *Service) processAccount(job *CollectJob, idx int, acc *CollectAccount, password, host string, port int, backupDir string, restart bool) {
	safe := foxmailprofile.SafeDirName(acc.Email)
	finalDir := filepath.Join(backupDir, safe)
	tempDir := filepath.Join(backupDir, ".collect-"+safe+".partial")

	fail := func(msg string) {
		resumable := isResumableCollectError(msg)
		s.mutate(job, func(j *CollectJob) {
			a := j.Accounts[idx]
			a.Status = "fail"
			a.Error = msg
			a.Resumable = resumable
		})
		a := AccountInfoOfCopy(acc)
		s.accountEvent(a, map[string]any{"error": msg})
	}

	if st, err := os.Stat(finalDir); err == nil && st.IsDir() {
		fail(fmt.Sprintf("备份库里已经有同名目录「%s」，先改名或删除旧的再采", safe))
		return
	}
	if restart {
		_ = os.RemoveAll(tempDir)
	}

	conn, err := imapclient.Dial(host, port, 300*time.Second)
	if err != nil {
		fail("连接 IMAP 失败：" + err.Error())
		return
	}
	conn.SetLogger(s.logger)
	defer func() {
		if conn != nil {
			conn.Close()
		}
	}()
	if err := conn.Login(acc.Email, password); err != nil {
		fail(classifyLoginError(err))
		return
	}
	boxes, err := conn.List()
	if err != nil {
		fail("读取文件夹失败：" + err.Error())
		return
	}
	imapclient.SortMailboxes(boxes)
	var folders []foxmailprofile.Folder
	seenDisplay := map[string]bool{}
	for _, b := range boxes {
		if b.NoSelect() || strings.TrimSpace(b.Raw) == "" {
			continue
		}
		disp := imapclient.LocalizeFolderName(b.Raw, b.Display)
		if disp == "" {
			disp = b.Raw
		}
		if seenDisplay[disp] {
			disp = disp + " (" + b.Raw + ")"
		}
		seenDisplay[disp] = true
		folders = append(folders, foxmailprofile.Folder{Raw: b.Raw, Display: disp})
	}
	if len(folders) == 0 {
		fail("邮箱内没有可读文件夹")
		return
	}
	s.mutate(job, func(j *CollectJob) {
		a := j.Accounts[idx]
		a.Mails = 0
		a.Bytes = 0
		a.Failed = 0
		a.FoldersTotal = len(folders)
		a.FoldersDone = 0
		a.Folders = make([]CollectFolder, len(folders))
		for i, f := range folders {
			a.Folders[i] = CollectFolder{Name: f.Display}
		}
	})

	tpl := ""
	if foxmailenv.IsMac {
		if root := s.FoxmailRoot(); root != "" {
			tpl = foxmailprofile.FindTemplateProfile(filepath.Join(root, "Profiles"))
		}
	}
	builder, err := foxmailprofile.Open(tempDir, acc.Email, folders, tpl, true)
	if err != nil {
		fail("初始化账号目录失败：" + err.Error())
		return
	}

	fatalErr := ""
	closed := false
	closeBuilder := func() (int, int, error) {
		if closed {
			return 0, 0, nil
		}
		closed = true
		return builder.Close()
	}
	defer func() {
		if !closed {
			_, _, _ = closeBuilder()
		}
	}()

	reconnect := func() error {
		if conn != nil {
			conn.Close()
		}
		var derr error
		for attempt := 0; attempt < 3; attempt++ {
			if job.isCancelled() {
				return errors.New("已停止")
			}
			nc, err := imapclient.Dial(host, port, 300*time.Second)
			if err == nil {
				nc.SetLogger(s.logger)
				if err = nc.Login(acc.Email, password); err == nil {
					conn = nc
					return nil
				}
				nc.Close()
			}
			derr = err
			time.Sleep(time.Duration(attempt+1) * 2 * time.Second)
		}
		return derr
	}

	for fi, folder := range folders {
		if job.isCancelled() {
			break
		}
		if fatalErr != "" {
			break
		}
		s.mutate(job, func(j *CollectJob) {
			if idx < len(j.Accounts) {
				j.Current = acc.Email + " · " + folder.Display
			}
		})
		if _, err := conn.Select(folder.Raw, true); err != nil {
			if imapclient.IsNetError(err) {
				if rerr := reconnect(); rerr == nil {
					if _, err = conn.Select(folder.Raw, true); err == nil {
						goto selected
					}
				}
			}
			// Folder could not be selected: skip it but keep going.
			s.mutate(job, func(j *CollectJob) {
				if idx < len(j.Accounts) && fi < len(j.Accounts[idx].Folders) {
					j.Accounts[idx].Folders[fi].Name = folder.Display + "（跳过）"
				}
			})
			continue
		}
	selected:
		uids, err := conn.UidSearchAll()
		if err != nil {
			if imapclient.IsNetError(err) {
				if rerr := reconnect(); rerr == nil {
					if _, err = conn.Select(folder.Raw, true); err == nil {
						uids, err = conn.UidSearchAll()
					}
				}
			}
			if err != nil {
				fatalErr = "读取文件夹 " + folder.Display + " 失败：" + err.Error()
				break
			}
		}
		sizes := map[uint32]int64{}
		infos, err := conn.UidFetchInfo(uids)
		if err == nil {
			for uid, info := range infos {
				sizes[uid] = info.Size
			}
		}
		var sizeTotal int64
		for _, u := range uids {
			sizeTotal += sizes[u]
		}
		existing := builder.ExistingCount(folder.Display)
		if existing > len(uids) {
			existing = len(uids)
		}
		var skippedBytes int64
		for _, u := range uids[:existing] {
			skippedBytes += sizes[u]
		}
		s.mutate(job, func(j *CollectJob) {
			a := j.Accounts[idx]
			a.Folders[fi].Total = len(uids)
			a.Folders[fi].Done = existing
			a.Folders[fi].SizeTotal = sizeTotal
			a.Folders[fi].SizeDone = skippedBytes
			a.Mails += existing
			a.Bytes += skippedBytes
		})
		pending := uids[existing:]
		for _, batch := range planBatches(pending, sizes) {
			if job.isCancelled() || fatalErr != "" {
				break
			}
			var got map[uint32][]byte
			var ferr error
			for attempt := 0; attempt < 4; attempt++ {
				got, ferr = conn.UidFetchRaw(batch)
				if ferr == nil {
					break
				}
				if job.isCancelled() {
					break
				}
				if imapclient.IsNetError(ferr) {
					if rerr := reconnect(); rerr != nil {
						ferr = rerr
						break
					}
					_, _ = conn.Select(folder.Raw, true)
				} else {
					break
				}
				time.Sleep(time.Duration(attempt+1) * time.Second)
			}
			if ferr != nil && len(got) == 0 {
				if job.isCancelled() {
					break
				}
				fatalErr = "下载 " + folder.Display + " 失败：" + ferr.Error()
				break
			}
			for _, uid := range batch {
				if job.isCancelled() {
					break
				}
				rawBytes := got[uid]
				if rawBytes == nil {
					// Retry this single message a few times before counting it as failed.
					var serr error
					for attempt := 0; attempt < 4; attempt++ {
						if imapclient.IsNetError(serr) && attempt > 0 {
							if rerr := reconnect(); rerr == nil {
								_, _ = conn.Select(folder.Raw, true)
							}
						}
						got1, e := conn.UidFetchRaw([]uint32{uid})
						if e == nil && got1[uid] != nil {
							rawBytes = got1[uid]
							serr = nil
							break
						}
						if e != nil {
							serr = e
						} else {
							serr = errors.New("服务器未返回该邮件内容")
						}
						if job.isCancelled() {
							break
						}
						time.Sleep(time.Duration(attempt+1) * 2 * time.Second)
					}
					if rawBytes == nil {
						s.mutate(job, func(j *CollectJob) { j.Accounts[idx].Failed++ })
						continue
					}
				}
				added, aerr := builder.AddMail(folder.Display, rawBytes)
				if aerr != nil {
					fatalErr = "写入索引失败：" + aerr.Error()
					break
				}
				if added {
					if cerr := builder.Checkpoint(); cerr != nil {
						fatalErr = "保存采集进度失败：" + cerr.Error()
						break
					}
					s.mutate(job, func(j *CollectJob) {
						a := j.Accounts[idx]
						a.Folders[fi].Done++
						a.Folders[fi].SizeDone += int64(len(rawBytes))
						a.Mails++
						a.Bytes += int64(len(rawBytes))
					})
				}
			}
			if fatalErr != "" {
				break
			}
			// Update finished-folder counter.
			s.mutate(job, func(j *CollectJob) {
				a := j.Accounts[idx]
				done := 0
				for _, f := range a.Folders {
					if f.Total > 0 && f.Done >= f.Total {
						done++
					}
				}
				a.FoldersDone = done
			})
		}
		if fatalErr != "" {
			break
		}
		s.mutate(job, func(j *CollectJob) {
			a := j.Accounts[idx]
			done := 0
			for _, f := range a.Folders {
				if f.Total >= 0 && f.Done >= f.Total {
					done++
				}
			}
			a.FoldersDone = done
		})
	}

	cancelled := job.isCancelled()
	written, boxCount, cerr := closeBuilder()
	if cerr != nil {
		fail("关闭账号目录失败：" + cerr.Error())
		return
	}
	if cancelled {
		s.mutate(job, func(j *CollectJob) {
			a := j.Accounts[idx]
			a.Status = "cancelled"
			a.Error = "已停止（已采部分保留，可再次采集继续）"
			a.Resumable = true
		})
		s.accountEvent(acc, map[string]any{"cancelled": true})
		return
	}
	if fatalErr != "" {
		s.mutate(job, func(j *CollectJob) {
			a := j.Accounts[idx]
			a.Status = "fail"
			a.Error = fatalErr + "（已采部分保留，可再次采集继续）"
			a.Resumable = true
		})
		s.accountEvent(acc, map[string]any{"error": fatalErr})
		return
	}
	if _, err := os.Stat(finalDir); err == nil {
		fail("目标目录已存在，无法落盘")
		return
	}
	if err := os.Rename(tempDir, finalDir); err != nil {
		if err := foxmailenv.MovePath(tempDir, finalDir); err != nil {
			fail("落盘失败：" + err.Error())
			return
		}
	}
	s.mutate(job, func(j *CollectJob) {
		a := j.Accounts[idx]
		a.Status = "success"
		a.Error = ""
		a.Resumable = false
		a.Mails = written
		a.FoldersTotal = boxCount
		a.FoldersDone = boxCount
	})
	s.accountEvent(acc, map[string]any{"folders": boxCount, "dir": safe})
}

// AccountInfoOfCopy returns a shallow copy safe for event logging after mutation.
func AccountInfoOfCopy(acc *CollectAccount) *CollectAccount {
	cp := *acc
	cp.Folders = append([]CollectFolder{}, acc.Folders...)
	return &cp
}

var _ = sort.Strings
