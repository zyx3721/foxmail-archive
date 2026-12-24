package archiver

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"foxmail-archive/internal/store"
)

const (
	ProbeStatusIdle    = "idle"
	ProbeStatusRunning = "running"
	ProbeStatusSuccess = "success"
	ProbeStatusFail    = "fail"
)

// ProbeState is the persisted snapshot of the latest mailbox preflight job.
// It never contains the mailbox password.
type ProbeState struct {
	Status           string       `json:"status"`
	Mailbox          string       `json:"mailbox"`
	Host             string       `json:"host"`
	Port             int          `json:"port"`
	StartedAt        string       `json:"started_at,omitempty"`
	UpdatedAt        string       `json:"updated_at,omitempty"`
	FinishedAt       string       `json:"finished_at,omitempty"`
	Error            string       `json:"error,omitempty"`
	FoldersTotal     int          `json:"folders_total"`
	FoldersDone      int          `json:"folders_done"`
	CurrentFolder    string       `json:"current_folder,omitempty"`
	FolderMailsDone  int          `json:"folder_mails_done"`
	FolderMailsTotal int          `json:"folder_mails_total"`
	Result           *ProbeResult `json:"result,omitempty"`
}

func cloneProbeResult(src *ProbeResult) *ProbeResult {
	if src == nil {
		return nil
	}
	cp := *src
	cp.Folders = make([]ProbeFolder, len(src.Folders))
	copy(cp.Folders, src.Folders)
	return &cp
}

func cloneProbeState(src *ProbeState) *ProbeState {
	if src == nil {
		return &ProbeState{Status: ProbeStatusIdle}
	}
	cp := *src
	cp.Result = cloneProbeResult(src.Result)
	return &cp
}

func (m *Manager) probeStatePath() string {
	if m == nil || m.cfg == nil || strings.TrimSpace(m.cfg.DataDir) == "" {
		return ""
	}
	return filepath.Join(m.cfg.DataDir, "probe_state.json")
}

func (m *Manager) loadProbeState() {
	if m == nil {
		return
	}
	st := &ProbeState{Status: ProbeStatusIdle}
	path := m.probeStatePath()
	if path != "" {
		if data, err := os.ReadFile(path); err == nil && len(data) > 0 {
			var saved ProbeState
			if json.Unmarshal(data, &saved) == nil && strings.TrimSpace(saved.Status) != "" {
				st = &saved
			}
		}
	}
	if st.Status == ProbeStatusRunning {
		st.Status = ProbeStatusFail
		st.Error = "服务已停止或重启，预检已中断，请重新开始预检"
		st.FinishedAt = store.NowStr()
		st.UpdatedAt = st.FinishedAt
		st.CurrentFolder = ""
		st.FolderMailsDone = 0
		st.FolderMailsTotal = 0
	}
	m.probeMu.Lock()
	m.probeState = st
	m.saveProbeLocked()
	m.probeMu.Unlock()
}

func (m *Manager) saveProbeLocked() {
	path := m.probeStatePath()
	if path == "" || m.probeState == nil {
		return
	}
	data, err := json.MarshalIndent(m.probeState, "", "  ")
	if err != nil {
		return
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
	}
}

// ProbeSnapshot returns a copy of the latest preflight state (never includes passwords).
func (m *Manager) ProbeSnapshot() *ProbeState {
	if m == nil {
		return &ProbeState{Status: ProbeStatusIdle}
	}
	m.probeMu.Lock()
	defer m.probeMu.Unlock()
	return cloneProbeState(m.probeState)
}

// ClearProbe removes the persisted preflight result; a running probe cannot be cleared.
func (m *Manager) ClearProbe() error {
	if m == nil {
		return nil
	}
	m.probeMu.Lock()
	if m.probeState != nil && m.probeState.Status == ProbeStatusRunning {
		m.probeMu.Unlock()
		return errors.New("预检正在进行中，请等待完成后再删除")
	}
	m.probeState = &ProbeState{Status: ProbeStatusIdle}
	if path := m.probeStatePath(); path != "" {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			m.probeMu.Unlock()
			return fmt.Errorf("删除预检记录失败：%w", err)
		}
	}
	m.probeMu.Unlock()
	m.emit("probe-updated")
	return nil
}

// StartProbe validates the request and runs the preflight asynchronously.
func (m *Manager) StartProbe(mailbox, password, host string, port int) (*ProbeState, error) {
	mailbox = strings.TrimSpace(mailbox)
	if !mailboxRe.MatchString(mailbox) {
		return nil, errors.New("邮箱格式不正确")
	}
	if strings.TrimSpace(password) == "" {
		return nil, errors.New("请填写邮箱密码或客户端授权码")
	}
	host = strings.TrimSpace(host)
	if host == "" {
		host = defaultHost
	}
	if port <= 0 {
		port = defaultPort
	}
	m.probeMu.Lock()
	if m.probeState != nil && m.probeState.Status == ProbeStatusRunning {
		m.probeMu.Unlock()
		return nil, errors.New("已有预检任务正在进行，请等待完成")
	}
	now := store.NowStr()
	st := &ProbeState{
		Status:        ProbeStatusRunning,
		Mailbox:       mailbox,
		Host:          host,
		Port:          port,
		StartedAt:     now,
		UpdatedAt:     now,
		CurrentFolder: "连接邮箱、读取文件夹列表…",
		Result: &ProbeResult{
			Mailbox: mailbox, Host: host, Port: port, Workers: Workers(), Folders: []ProbeFolder{},
		},
	}
	m.probeState = st
	m.saveProbeLocked()
	snap := cloneProbeState(st)
	m.probeMu.Unlock()
	m.emit("probe-updated")
	go m.runProbeJob(mailbox, password, host, port)
	return snap, nil
}

func (m *Manager) updateProbe(fn func(*ProbeState)) {
	m.probeMu.Lock()
	if m.probeState == nil {
		m.probeState = &ProbeState{Status: ProbeStatusIdle}
	}
	fn(m.probeState)
	m.probeState.UpdatedAt = store.NowStr()
	m.saveProbeLocked()
	m.probeMu.Unlock()
	m.emit("probe-updated")
}

func (m *Manager) runProbeJob(mailbox, password, host string, port int) {
	hooks := &probeHooks{
		onFolders: func(total, workers int) {
			m.updateProbe(func(st *ProbeState) {
				st.FoldersTotal = total
				if st.Result == nil {
					st.Result = &ProbeResult{Mailbox: mailbox, Host: host, Port: port, Folders: []ProbeFolder{}}
				}
				st.Result.Workers = workers
				st.CurrentFolder = "读取文件夹列表完成，准备统计…"
			})
		},
		onFolderStart: func(display string, mails int) {
			m.updateProbe(func(st *ProbeState) {
				st.CurrentFolder = display
				st.FolderMailsDone = 0
				st.FolderMailsTotal = mails
			})
		},
		onMailProgress: func(done, total int) {
			m.updateProbe(func(st *ProbeState) {
				st.FolderMailsDone = done
				st.FolderMailsTotal = total
			})
		},
		onFolderDone: func(res *ProbeResult, done, total int) {
			m.updateProbe(func(st *ProbeState) {
				st.FoldersDone = done
				st.FoldersTotal = total
				st.CurrentFolder = ""
				st.FolderMailsDone = 0
				st.FolderMailsTotal = 0
				st.Result = cloneProbeResult(res)
			})
		},
	}
	res, err := m.probeRun(mailbox, password, host, port, hooks)
	m.updateProbe(func(st *ProbeState) {
		st.FinishedAt = store.NowStr()
		st.CurrentFolder = ""
		st.FolderMailsDone = 0
		st.FolderMailsTotal = 0
		if err != nil {
			st.Status = ProbeStatusFail
			st.Error = err.Error()
			return
		}
		st.Status = ProbeStatusSuccess
		st.Error = ""
		st.Result = cloneProbeResult(res)
		st.FoldersDone = st.FoldersTotal
	})
}
