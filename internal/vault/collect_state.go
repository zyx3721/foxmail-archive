package vault

import (
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"foxmail-archive/internal/foxmailprofile"
)

const collectStateFile = "collect_jobs.json"

type collectJobsFile struct {
	Jobs []CollectJobView `json:"jobs"`
}

type partialFolderStat struct {
	Mails int
	Bytes int64
}

func collectJobStatus(accounts []*CollectAccount) string {
	success, fail, cancelled := 0, 0, 0
	for _, a := range accounts {
		switch a.Status {
		case "success":
			success++
		case "fail":
			fail++
		case "cancelled":
			cancelled++
		}
	}
	switch {
	case len(accounts) > 0 && success == len(accounts):
		return "success"
	case success > 0 && (fail > 0 || cancelled > 0):
		return "partial"
	case fail > 0:
		return "fail"
	default:
		return "cancelled"
	}
}

func (s *Service) collectStatePath() string {
	if s == nil || s.cfg == nil || strings.TrimSpace(s.cfg.DataDir) == "" {
		return ""
	}
	return filepath.Join(s.cfg.DataDir, collectStateFile)
}

// saveCollectJobsLocked writes task state without passwords; force skips throttling.
func (s *Service) saveCollectJobsLocked(force bool) {
	path := s.collectStatePath()
	if path == "" {
		return
	}
	if !force && time.Since(s.collectSavedAt) < 500*time.Millisecond {
		return
	}
	file := collectJobsFile{Jobs: make([]CollectJobView, 0, len(s.recentJobs))}
	for _, j := range s.recentJobs {
		file.Jobs = append(file.Jobs, s.viewOfLocked(j))
	}
	data, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		if s.logger != nil {
			s.logger.Warnf("保存采集任务状态失败：%v", err)
		}
		return
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		if s.logger != nil {
			s.logger.Warnf("保存采集任务状态失败：%v", err)
		}
		return
	}
	if err := os.Rename(tmp, path); err != nil {
		if s.logger != nil {
			s.logger.Warnf("保存采集任务状态失败：%v", err)
		}
		return
	}
	s.collectSavedAt = time.Now()
}

func collectJobFromView(v CollectJobView) *CollectJob {
	j := &CollectJob{
		ID: v.ID, Status: v.Status, Started: v.Started, Finished: v.Finished, Current: v.Current,
		Host: v.Host, Port: v.Port, Error: v.Error, Deletable: v.Deletable,
		cancel: make(chan struct{}), done: make(chan struct{}),
	}
	if j.ID == "" {
		j.ID = newJobID()
	}
	for _, a := range v.Accounts {
		cp := a
		if cp.Folders == nil {
			cp.Folders = []CollectFolder{}
		}
		j.Accounts = append(j.Accounts, &cp)
	}
	close(j.done)
	return j
}

// restoreCollectJobs loads persisted jobs and recovers progress from .collect-*.partial dirs.
func (s *Service) restoreCollectJobs() {
	path := s.collectStatePath()
	if path == "" {
		return
	}
	var file collectJobsFile
	if raw, err := os.ReadFile(path); err == nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, &file); err != nil {
			if s.logger != nil {
				s.logger.Warnf("读取采集任务状态失败：%v", err)
			}
			file.Jobs = nil
		}
	} else if err != nil && !os.IsNotExist(err) {
		if s.logger != nil {
			s.logger.Warnf("读取采集任务状态失败：%v", err)
		}
	}
	backupDir := strings.TrimSpace(s.BackupDir())
	restored := make([]*CollectJob, 0, len(file.Jobs))
	knownSafes := map[string]bool{}
	for _, v := range file.Jobs {
		j := collectJobFromView(v)
		interrupted := false
		for _, a := range j.Accounts {
			if a.Status == "running" || a.Status == "waiting" {
				a.Status = "cancelled"
				a.Error = "服务重启中断，已采部分保留，可继续采集"
				a.Resumable = true
				interrupted = true
			}
		}
		if interrupted {
			j.Deletable = true
			j.Status = collectJobStatus(j.Accounts)
			j.Current = ""
			if strings.TrimSpace(j.Finished) == "" {
				j.Finished = time.Now().Format("2006-01-02 15:04:05")
			}
		}
		for _, a := range j.Accounts {
			safe := foxmailprofile.SafeDirName(a.Email)
			knownSafes[safe] = true
			if backupDir == "" || a.Status == "success" {
				continue
			}
			partialDir := filepath.Join(backupDir, ".collect-"+safe+".partial")
			if st, err := os.Stat(partialDir); err == nil && st.IsDir() {
				applyPartialProgress(a, partialDir)
			}
		}
		restored = append(restored, j)
	}
	if backupDir != "" {
		if entries, err := os.ReadDir(backupDir); err == nil {
			for _, e := range entries {
				if !e.IsDir() {
					continue
				}
				name := e.Name()
				if !strings.HasPrefix(name, ".collect-") || !strings.HasSuffix(name, ".partial") {
					continue
				}
				safe := strings.TrimSuffix(strings.TrimPrefix(name, ".collect-"), ".partial")
				if safe == "" || knownSafes[safe] {
					continue
				}
				email := strings.ToLower(safe)
				if !strings.Contains(email, "@") {
					continue
				}
				partialDir := filepath.Join(backupDir, name)
				started := time.Now().Format("2006-01-02 15:04:05")
				if st, err := os.Stat(partialDir); err == nil {
					started = st.ModTime().Format("2006-01-02 15:04:05")
				}
				acc := &CollectAccount{
					Email: email, Status: "cancelled",
					Error: "上次采集中断，已采部分保留，可继续采集", Resumable: true,
					Folders: []CollectFolder{},
				}
				applyPartialProgress(acc, partialDir)
				j := &CollectJob{
					ID: newJobID(), Status: "cancelled", Started: started, Finished: started,
					Host: "imap.exmail.qq.com", Port: 993,
					Accounts: []*CollectAccount{acc}, Deletable: true,
					cancel: make(chan struct{}), done: make(chan struct{}),
				}
				close(j.done)
				restored = append(restored, j)
				knownSafes[safe] = true
			}
		}
	}
	if len(restored) == 0 {
		return
	}
	if len(restored) > collectKeepJobs {
		restored = restored[:collectKeepJobs]
	}
	s.jobMu.Lock()
	s.recentJobs = restored
	s.job = restored[0]
	s.saveCollectJobsLocked(true)
	s.jobMu.Unlock()
	if s.logger != nil {
		s.logger.Infof("已恢复 %d 个采集任务", len(restored))
	}
}

// applyPartialProgress updates account counters from the committed messages.db in a partial dir.
func applyPartialProgress(a *CollectAccount, partialDir string) {
	mails, totalBytes, folders, ok := readPartialProgress(partialDir)
	if !ok {
		return
	}
	a.Mails = mails
	a.Bytes = totalBytes
	for i := range a.Folders {
		f := &a.Folders[i]
		stat, found := matchPartialFolder(folders, f.Name)
		if !found {
			continue
		}
		if f.Total > 0 && stat.Mails > f.Total {
			stat.Mails = f.Total
		}
		f.Done = stat.Mails
		if f.SizeTotal > 0 && stat.Bytes > f.SizeTotal {
			stat.Bytes = f.SizeTotal
		}
		f.SizeDone = stat.Bytes
	}
	done := 0
	for _, f := range a.Folders {
		if f.Total >= 0 && f.Done >= f.Total && f.Total > 0 {
			done++
		}
	}
	a.FoldersDone = done
}

func matchPartialFolder(folders map[string]partialFolderStat, name string) (partialFolderStat, bool) {
	if st, ok := folders[name]; ok {
		return st, true
	}
	trimmed := strings.TrimSpace(name)
	if st, ok := folders[trimmed]; ok {
		return st, true
	}
	if i := strings.LastIndex(trimmed, "/"); i >= 0 {
		if st, ok := folders[strings.TrimSpace(trimmed[i+1:])]; ok {
			return st, true
		}
	}
	return partialFolderStat{}, false
}

func readPartialProgress(partialDir string) (int, int64, map[string]partialFolderStat, bool) {
	dbPath := filepath.Join(partialDir, "messages.db")
	if _, err := os.Stat(dbPath); err != nil {
		return 0, 0, nil, false
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return 0, 0, nil, false
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	_, _ = db.Exec(`PRAGMA busy_timeout=2000`)
	var mails int
	var totalBytes int64
	if err := db.QueryRow(`SELECT COUNT(*), COALESCE(SUM(size),0) FROM mailinfo`).Scan(&mails, &totalBytes); err != nil {
		return 0, 0, nil, false
	}
	folders := map[string]partialFolderStat{}
	rows, err := db.Query(`SELECT b.title, COUNT(i.mailid), COALESCE(SUM(i.size),0)
		FROM boxes b
		JOIN mail_box_info m ON m.mail_folderid = b.id
		JOIN mailinfo i ON i.mailid = m.mail_id
		GROUP BY b.id, b.title`)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var title sql.NullString
			var cnt int
			var size int64
			if rows.Scan(&title, &cnt, &size) == nil {
				if name := strings.TrimSpace(title.String); name != "" {
					folders[name] = partialFolderStat{Mails: cnt, Bytes: size}
				}
			}
		}
	}
	return mails, totalBytes, folders, true
}

// ShutdownCollect asks running jobs to stop and waits so partial progress is committed.
func (s *Service) ShutdownCollect(timeout time.Duration) {
	if s == nil {
		return
	}
	s.jobMu.Lock()
	var running []*CollectJob
	for _, j := range s.recentJobs {
		if j.Status == "running" {
			j.Deletable = true
			j.cancelReq()
			running = append(running, j)
		}
	}
	s.saveCollectJobsLocked(true)
	s.jobMu.Unlock()
	if len(running) == 0 {
		return
	}
	deadline := time.Now().Add(timeout)
	for _, j := range running {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			break
		}
		select {
		case <-j.done:
		case <-time.After(remaining):
		}
	}
	s.jobMu.Lock()
	s.saveCollectJobsLocked(true)
	s.jobMu.Unlock()
}
