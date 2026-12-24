// Package archiver implements mailbox probing, queued archive tasks (parallel IMAP downloads),
// packaging (zip / Foxmail / Windows packages) and Foxmail import.
package archiver

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"foxmail-archive/internal/config"
	"foxmail-archive/internal/logx"
	"foxmail-archive/internal/store"
)

var mailboxRe = regexp.MustCompile(`^[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}$`)

const (
	defaultHost = "imap.exmail.qq.com"
	defaultPort = 993
)

type control struct {
	mu          sync.Mutex
	cond        *sync.Cond
	paused      bool
	cancelled   bool
	interrupted bool
}

func newControl() *control {
	c := &control{}
	c.cond = sync.NewCond(&c.mu)
	return c
}

func (c *control) pause() {
	c.mu.Lock()
	c.paused = true
	c.mu.Unlock()
}

func (c *control) resume() {
	c.mu.Lock()
	c.paused = false
	c.cond.Broadcast()
	c.mu.Unlock()
}

func (c *control) cancel() {
	c.mu.Lock()
	c.cancelled = true
	c.paused = false
	c.cond.Broadcast()
	c.mu.Unlock()
}

// interrupt stops the task because the service is shutting down, keeping partial files.
func (c *control) interrupt() {
	c.mu.Lock()
	c.interrupted = true
	c.cancelled = true
	c.paused = false
	c.cond.Broadcast()
	c.mu.Unlock()
}

func (c *control) isCancelled() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cancelled
}

func (c *control) isInterrupted() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.interrupted
}

// waitPaused blocks while paused; returns false when cancelled.
func (c *control) waitPaused() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for c.paused && !c.cancelled {
		c.cond.Wait()
	}
	return !c.cancelled
}

// Workers reads MAIL_WORKERS (1..8, default 4) like the legacy tool.
func Workers() int {
	def := 4
	v := strings.TrimSpace(getenv("MAIL_WORKERS"))
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	if n < 1 {
		n = 1
	}
	if n > 8 {
		n = 8
	}
	return n
}

type Manager struct {
	cfg    *config.Config
	st     *store.Store
	idx    *store.SearchIndex
	logger *logx.Logger

	// Emit notifies the HTTP/SSE layer about task/index changes.
	Emit func(event string)

	queue  chan string
	mu     sync.Mutex
	pw     map[string]string
	ctrls  map[string]*control
	queued map[string]bool

	shuttingDown bool
	taskWG       sync.WaitGroup

	probeMu    sync.Mutex
	probeState *ProbeState

	backupMu sync.Mutex
}

func NewManager(cfg *config.Config, st *store.Store, idx *store.SearchIndex, logger *logx.Logger) *Manager {
	m := &Manager{
		cfg: cfg, st: st, idx: idx, logger: logger,
		queue: make(chan string, 1024),
		pw:    map[string]string{}, ctrls: map[string]*control{}, queued: map[string]bool{},
	}
	m.loadProbeState()
	go m.worker()
	return m
}

func (m *Manager) emit(event string) {
	if m != nil && m.Emit != nil {
		m.Emit(event)
	}
}

func (m *Manager) emitTask() { m.emit("task-updated") }

func randomID() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func (m *Manager) worker() {
	for id := range m.queue {
		m.mu.Lock()
		delete(m.queued, id)
		if m.shuttingDown {
			m.mu.Unlock()
			continue
		}
		m.taskWG.Add(1)
		m.mu.Unlock()
		m.runQueued(id)
		m.taskWG.Done()
	}
}

func (m *Manager) runQueued(id string) {
	t, err := m.st.GetTask(id)
	if err != nil || t == nil {
		m.dropPassword(id)
		return
	}
	if t.Status == store.StatusCancelled || t.Status == store.StatusSuccess {
		m.dropPassword(id)
		return
	}
	m.runTask(id)
}

func (m *Manager) dropPassword(id string) {
	m.mu.Lock()
	delete(m.pw, id)
	m.mu.Unlock()
}

func (m *Manager) submit(id, password string) {
	m.mu.Lock()
	m.pw[id] = password
	need := !m.queued[id]
	if need {
		m.queued[id] = true
	}
	m.mu.Unlock()
	if need {
		m.queue <- id
	}
}

func (m *Manager) hasActiveTask(mailbox string) *store.Task {
	for _, st := range []string{store.StatusWait, store.StatusRunning, store.StatusPaused} {
		tasks, _ := m.st.ListTasks(st, "", 500, 0)
		for i := range tasks {
			if strings.EqualFold(tasks[i].Mailbox, mailbox) {
				return &tasks[i]
			}
		}
	}
	return nil
}

type CreateRequest struct {
	Mailbox   string   `json:"mailbox"`
	Password  string   `json:"password"`
	Host      string   `json:"host"`
	Port      int      `json:"port"`
	Folders   []string `json:"folders"`
	EstSize   int64    `json:"est_size"`
	EstSecond float64  `json:"est_seconds"`
}

// CreateTask validates and queues a new archive task.
func (m *Manager) CreateTask(req CreateRequest) (*store.Task, error) {
	mailbox := strings.TrimSpace(req.Mailbox)
	if !mailboxRe.MatchString(mailbox) {
		return nil, errors.New("邮箱格式不正确")
	}
	if strings.TrimSpace(req.Password) == "" {
		return nil, errors.New("请填写邮箱密码或客户端授权码")
	}
	host := strings.TrimSpace(req.Host)
	if host == "" {
		host = defaultHost
	}
	port := req.Port
	if port <= 0 {
		port = defaultPort
	}
	if active := m.hasActiveTask(mailbox); active != nil {
		return nil, fmt.Errorf("该邮箱已有未结束的任务（%s，状态：%s），请先等它结束或取消", active.ID, store.StatusText[active.Status])
	}
	foldersJSON := ""
	if len(req.Folders) > 0 {
		if data, err := json.Marshal(req.Folders); err == nil {
			foldersJSON = string(data)
		}
	}
	archiveDir := m.cfg.LoadSettings().ArchiveDir
	now := store.NowStr()
	t := &store.Task{
		ID: randomID(), Mailbox: mailbox, ImapHost: host, ImapPort: port,
		Status: store.StatusWait, ArchiveDir: archiveDir, FoldersJSON: foldersJSON,
		EstSize: req.EstSize, CreateTime: now,
	}
	if err := m.st.CreateTask(t); err != nil {
		return nil, fmt.Errorf("创建任务失败：%w", err)
	}
	m.submit(t.ID, req.Password)
	m.emitTask()
	return t, nil
}

type BatchLineResult struct {
	Line   string `json:"line"`
	Email  string `json:"email"`
	OK     bool   `json:"ok"`
	Error  string `json:"error,omitempty"`
	TaskID string `json:"task_id,omitempty"`
}

// SubmitBatch parses "email [password]" lines (newline/comma separated), deduplicates and queues tasks.
func (m *Manager) SubmitBatch(text, defaultPassword, host string, port int) ([]BatchLineResult, error) {
	text = strings.NewReplacer("，", ",", "；", ";", "\t", " ").Replace(text)
	seen := map[string]bool{}
	var results []BatchLineResult
	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		email := line
		pwd := ""
		if idx := strings.IndexAny(line, " ,;"); idx >= 0 {
			email = line[:idx]
			pwd = strings.TrimSpace(strings.Trim(line[idx+1:], " ,;"))
		}
		email = strings.Trim(strings.TrimSpace(email), "<>()[]\"'")
		low := strings.ToLower(email)
		res := BatchLineResult{Line: line, Email: low}
		if !mailboxRe.MatchString(email) {
			res.Error = "邮箱格式不正确"
			results = append(results, res)
			continue
		}
		if seen[low] {
			res.Error = "重复的邮箱，已跳过"
			results = append(results, res)
			continue
		}
		seen[low] = true
		usePwd := defaultPassword
		if pwd != "" {
			usePwd = pwd
		}
		if strings.TrimSpace(usePwd) == "" {
			res.Error = "缺少密码（统一密码为空且该行未单独填写）"
			results = append(results, res)
			continue
		}
		t, err := m.CreateTask(CreateRequest{Mailbox: email, Password: usePwd, Host: host, Port: port})
		if err != nil {
			res.Error = err.Error()
			results = append(results, res)
			continue
		}
		res.OK = true
		res.TaskID = t.ID
		results = append(results, res)
	}
	if len(results) == 0 {
		return nil, errors.New("没有识别到可提交的邮箱")
	}
	return results, nil
}

func (m *Manager) PauseTask(id string) error {
	t, err := m.st.GetTask(id)
	if err != nil || t == nil {
		return errors.New("任务不存在")
	}
	m.mu.Lock()
	c := m.ctrls[id]
	m.mu.Unlock()
	if t.Status != store.StatusRunning {
		return errors.New("任务当前不在运行中，无法暂停")
	}
	if c == nil {
		return errors.New("任务尚未开始或已结束，无法暂停")
	}
	c.pause()
	_ = m.st.UpdateTask(id, map[string]any{"status": store.StatusPaused})
	m.emitTask()
	return nil
}

func (m *Manager) ResumeTask(id string) error {
	t, err := m.st.GetTask(id)
	if err != nil || t == nil {
		return errors.New("任务不存在")
	}
	if t.Status != store.StatusPaused {
		return errors.New("只有已暂停的任务才能恢复")
	}
	m.mu.Lock()
	c := m.ctrls[id]
	m.mu.Unlock()
	if c == nil {
		return errors.New("任务进程已不在，无法恢复；请重置程序后重试任务")
	}
	_ = m.st.UpdateTask(id, map[string]any{"status": store.StatusRunning})
	c.resume()
	m.emitTask()
	return nil
}

func (m *Manager) CancelTask(id string) error {
	t, err := m.st.GetTask(id)
	if err != nil || t == nil {
		return errors.New("任务不存在")
	}
	m.mu.Lock()
	c := m.ctrls[id]
	m.mu.Unlock()
	switch t.Status {
	case store.StatusWait:
		_ = m.st.UpdateTask(id, map[string]any{
			"status": store.StatusCancelled, "error_msg": "任务已被手动取消", "end_time": store.NowStr(), "current_folder": "",
		})
		m.dropPassword(id)
		m.emitTask()
		return nil
	case store.StatusRunning, store.StatusPaused:
		if c == nil {
			return errors.New("任务不在当前进程中运行")
		}
		c.cancel()
		return nil
	default:
		return errors.New("当前状态的任务不能取消")
	}
}

type RetryRequest struct {
	Password string `json:"password"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
}

func (m *Manager) RetryTask(id string, req RetryRequest) (*store.Task, error) {
	t, err := m.st.GetTask(id)
	if err != nil || t == nil {
		return nil, errors.New("任务不存在")
	}
	if strings.TrimSpace(req.Password) == "" {
		return nil, errors.New("继续需要重新输入邮箱密码或客户端授权码")
	}
	m.mu.Lock()
	c := m.ctrls[id]
	m.mu.Unlock()
	if c != nil || t.Status == store.StatusRunning || t.Status == store.StatusPaused {
		return nil, errors.New("任务正在运行或已暂停，不能继续")
	}
	if t.Status == store.StatusSuccess && t.FailCount == 0 {
		return nil, errors.New("任务已完成且没有失败邮件，无需继续")
	}
	host := strings.TrimSpace(req.Host)
	if host == "" {
		host = t.ImapHost
	}
	port := req.Port
	if port <= 0 {
		port = t.ImapPort
	}
	if active := m.hasActiveTask(t.Mailbox); active != nil && active.ID != id {
		return nil, fmt.Errorf("该邮箱已有未结束的任务（%s），请先处理", active.ID)
	}
	nextRetry := t.RetryCount + 1
	fields := map[string]any{
		"status": store.StatusWait, "error_msg": "", "imap_host": host, "imap_port": port,
		"end_time": "", "retry_count": nextRetry, "done_count": 0, "done_size": 0,
		"fail_count": 0, "current_folder": "", "total_size": 0, "mail_count": 0, "folder_count": 0,
	}
	if err := m.st.UpdateTask(id, fields); err != nil {
		return nil, err
	}
	_ = m.st.FolderDoneReset(id)
	_ = m.st.AddRetry(id, "continue", t.Mailbox, nextRetry, 1, "手动点击继续，重新输入密码后从已下载部分续传", "已提交")
	m.submit(id, req.Password)
	m.emitTask()
	nt, _ := m.st.GetTask(id)
	return nt, nil
}

// DeleteTask removes a finished task record and optionally its archive files.
func (m *Manager) DeleteTask(id string, deleteFiles bool) error {
	t, err := m.st.GetTask(id)
	if err != nil || t == nil {
		return errors.New("任务不存在")
	}
	m.mu.Lock()
	c := m.ctrls[id]
	m.mu.Unlock()
	if c != nil || t.Status == store.StatusRunning || t.Status == store.StatusPaused || t.Status == store.StatusWait {
		return errors.New("任务正在排队或运行中，请先取消再删除")
	}
	var delErr error
	if !deleteFiles && strings.TrimSpace(t.ZipPath) != "" && fileExists(t.ZipPath) {
		delErr = m.st.DeleteTaskKeepArchive(id)
	} else {
		if deleteFiles && t.ZipPath != "" {
			_ = removeFile(t.ZipPath)
		}
		delErr = m.st.DeleteTask(id)
	}
	if delErr != nil {
		return delErr
	}
	_ = m.idx.DeleteTaskIndex(id)
	m.emitTask()
	m.emit("index-updated")
	return nil
}

// Shutdown interrupts running tasks without packaging cancelled archives, keeping partial files for resume.
func (m *Manager) Shutdown() {
	m.ShutdownWait(5 * time.Second)
}

// ShutdownWait interrupts running tasks and waits up to timeout for them to persist interrupted state.
func (m *Manager) ShutdownWait(timeout time.Duration) {
	m.mu.Lock()
	m.shuttingDown = true
	for _, c := range m.ctrls {
		c.interrupt()
	}
	m.mu.Unlock()
	done := make(chan struct{})
	go func() {
		m.taskWG.Wait()
		close(done)
	}()
	if timeout <= 0 {
		<-done
		return
	}
	select {
	case <-done:
	case <-time.After(timeout):
	}
}
