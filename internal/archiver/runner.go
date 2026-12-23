package archiver

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"foxmail-archive/internal/imapclient"
	"foxmail-archive/internal/mailparse"
	"foxmail-archive/internal/store"
)

const maxConsecutiveFail = 30

type folderDelta struct {
	mails int
	size  int64
}

type shared struct {
	mu         sync.Mutex
	doneCount  int
	doneSize   int64
	failCount  int
	consecFail int
	abort      string
	tooMany    bool
	rows       []csvRow
	per        map[string]*folderDelta
	curFolder  string
}

func newShared() *shared {
	return &shared{per: map[string]*folderDelta{}}
}

func (s *shared) perAdd(raw string, mails int, size int64) {
	d := s.per[raw]
	if d == nil {
		d = &folderDelta{}
		s.per[raw] = d
	}
	d.mails += mails
	d.size += size
}

func (s *shared) addSkip(raw string, size int64, row csvRow) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.doneCount++
	s.doneSize += size
	s.perAdd(raw, 1, size)
	s.rows = append(s.rows, row)
}

func (s *shared) addMail(raw string, size int64, row csvRow) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.doneCount++
	s.doneSize += size
	s.consecFail = 0
	s.curFolder = row.Folder
	s.perAdd(raw, 1, size)
	s.rows = append(s.rows, row)
}

func (s *shared) addFail(folder, msg string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failCount++
	s.consecFail++
	if s.consecFail >= maxConsecutiveFail && s.abort == "" {
		s.abort = fmt.Sprintf("连续 %d 封下载失败，连接已无法恢复（最后一封：%s）。已成功 %d 封，可点「继续」接着下，已下载的会自动跳过", maxConsecutiveFail, msg, s.doneCount)
	}
	return s.failCount
}

func (s *shared) info(folder string) {
	s.mu.Lock()
	s.curFolder = folder
	s.mu.Unlock()
}

func (s *shared) takeProgress() (doneCount int, doneSize int64, failCount int, curFolder string, per map[string]*folderDelta) {
	s.mu.Lock()
	defer s.mu.Unlock()
	per = s.per
	s.per = map[string]*folderDelta{}
	return s.doneCount, s.doneSize, s.failCount, s.curFolder, per
}

func (s *shared) totals() (int, int64, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.doneCount, s.doneSize, s.failCount
}

func (s *shared) rowsCopy() []csvRow {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]csvRow, len(s.rows))
	copy(out, s.rows)
	return out
}

func (s *shared) setAbort(msg string) {
	s.mu.Lock()
	if s.abort == "" {
		s.abort = msg
	}
	s.mu.Unlock()
}

func (s *shared) getAbort() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.abort
}

func (s *shared) isAborted() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.abort != "" || s.tooMany
}

func (s *shared) setTooMany() {
	s.mu.Lock()
	s.tooMany = true
	s.mu.Unlock()
}

func (s *shared) takeTooMany() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	v := s.tooMany
	s.tooMany = false
	return v
}

type runFolder struct {
	Raw       string
	RawKey    string
	Display   string
	DirName   string
	Dir       string
	Seq       int
	UIDs      []uint32
	Sizes     map[uint32]int64
	SizeTotal int64
}

type batchJob struct {
	FolderIdx int
	UIDs      []uint32
}

type batchQueue struct {
	mu    sync.Mutex
	items []*batchJob
}

func (q *batchQueue) pop() *batchJob {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.items) == 0 {
		return nil
	}
	it := q.items[0]
	q.items = q.items[1:]
	return it
}

func (q *batchQueue) pushFront(b *batchJob) {
	q.mu.Lock()
	q.items = append([]*batchJob{b}, q.items...)
	q.mu.Unlock()
}

func (q *batchQueue) len() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.items)
}

func (m *Manager) archiveRootFor(task *store.Task) string {
	if strings.TrimSpace(task.ArchiveDir) != "" {
		return task.ArchiveDir
	}
	s := m.cfg.LoadSettings()
	if strings.TrimSpace(s.ArchiveDir) != "" {
		return s.ArchiveDir
	}
	return m.cfg.DefaultArchiveDir
}

// finishInterrupted records an interrupted task without packaging or removing its work dir.
func (m *Manager) finishInterrupted(id string, done int, doneSize int64, failCount int) {
	_ = m.st.UpdateTask(id, map[string]any{
		"status": store.StatusFail, "error_msg": store.InterruptedErrorMsg, "end_time": store.NowStr(),
		"current_folder": "", "done_count": done, "done_size": doneSize, "fail_count": failCount,
	})
	m.emitTask()
}

func (m *Manager) finishFail(id, msg string, done int, doneSize int64, failCount int) {
	_ = m.st.UpdateTask(id, map[string]any{
		"status": store.StatusFail, "error_msg": msg, "end_time": store.NowStr(),
		"current_folder": "", "done_count": done, "done_size": doneSize, "fail_count": failCount,
	})
	if m.logger != nil {
		m.logger.Warnf("[任务失败] %s: %s", id, msg)
	}
	m.emitTask()
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func (m *Manager) flushShared(id string, sh *shared) {
	dc, ds, fc, cur, per := sh.takeProgress()
	fields := map[string]any{"done_count": dc, "done_size": ds, "fail_count": fc}
	if cur != "" {
		fields["current_folder"] = cur
	}
	_ = m.st.UpdateTask(id, fields)
	for raw, d := range per {
		if raw == "" || (d.mails == 0 && d.size == 0) {
			continue
		}
		_ = m.st.FolderDoneAdd(id, raw, d.mails, d.size)
	}
	m.emitTask()
}

func (m *Manager) runTask(id string) {
	t, err := m.st.GetTask(id)
	if err != nil || t == nil {
		m.dropPassword(id)
		return
	}
	m.mu.Lock()
	pw := m.pw[id]
	m.mu.Unlock()
	if pw == "" {
		m.finishFail(id, "任务凭据已失效，请重新提交（继续时需重新输入密码）", 0, 0, 0)
		return
	}
	ctrl := newControl()
	m.mu.Lock()
	m.ctrls[id] = ctrl
	if m.shuttingDown {
		ctrl.interrupt()
	}
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		delete(m.ctrls, id)
		delete(m.pw, id)
		m.mu.Unlock()
	}()

	_ = m.st.UpdateTask(id, map[string]any{
		"status": store.StatusRunning, "start_time": store.NowStr(), "current_folder": "正在连接邮箱",
		"error_msg": "", "folder_count": 0, "mail_count": 0, "done_count": 0, "fail_count": 0,
		"total_size": 0, "done_size": 0,
	})
	m.emitTask()
	workDir := filepath.Join(m.cfg.TmpDir, "task-"+id)
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		m.finishFail(id, "创建临时目录失败："+err.Error(), 0, 0, 0)
		return
	}
	// Retry of a completed task: unpack the old zip so already-downloaded messages are skipped.
	if countFiles(workDir, ".eml") == 0 && t.ZipPath != "" && fileExists(t.ZipPath) {
		_ = extractZipToDir(t.ZipPath, workDir)
	}

	conn, err := dialLogin(t.ImapHost, t.ImapPort, t.Mailbox, pw, m.logger)
	if err != nil {
		m.finishFail(id, friendlyLoginError(err), 0, 0, 0)
		return
	}
	defer func() {
		if conn != nil {
			conn.Close()
		}
	}()

	boxes, err := conn.List()
	if err != nil {
		m.finishFail(id, "读取文件夹失败："+err.Error(), 0, 0, 0)
		return
	}
	imapclient.SortMailboxes(boxes)
	var selected map[string]bool
	if strings.TrimSpace(t.FoldersJSON) != "" {
		var arr []string
		if json.Unmarshal([]byte(t.FoldersJSON), &arr) == nil && len(arr) > 0 {
			selected = map[string]bool{}
			for _, r := range arr {
				selected[r] = true
			}
		}
	}
	var chosen []imapclient.Mailbox
	for _, b := range boxes {
		if b.NoSelect() || strings.TrimSpace(b.Raw) == "" {
			continue
		}
		if selected != nil && !selected[b.Raw] {
			continue
		}
		chosen = append(chosen, b)
	}
	if len(chosen) == 0 {
		if selected != nil {
			m.finishFail(id, "勾选的文件夹在邮箱里都找不到了，可能是文件夹被改名或删除了，请重新预检后再提交", 0, 0, 0)
		} else {
			m.finishFail(id, "未发现任何可用文件夹，请确认账号与 IMAP 服务是否正常", 0, 0, 0)
		}
		return
	}

	sh := newShared()
	var folders []*runFolder
	var totals []store.FolderTotal
	var batches []*batchJob
	totalMails := 0
	var totalSize int64
	seenDisp := map[string]bool{}

	for i, b := range chosen {
		if !ctrl.waitPaused() {
			break
		}
		disp := imapclient.LocalizeFolderName(b.Raw, b.Display)
		if disp == "" {
			disp = b.Raw
		}
		if seenDisp[disp] {
			disp = disp + " (" + b.Raw + ")"
		}
		seenDisp[disp] = true

		selectErr := func() error {
			_, e := conn.Select(b.Raw, true)
			if e != nil && imapclient.IsNetError(e) {
				if nc, de := dialLogin(t.ImapHost, t.ImapPort, t.Mailbox, pw, m.logger); de == nil {
					conn.Close()
					conn = nc
					_, e = conn.Select(b.Raw, true)
				}
			}
			return e
		}()
		if selectErr != nil {
			if m.logger != nil {
				m.logger.Warnf("[跳过] 无法打开文件夹 %s: %v", disp, selectErr)
			}
			continue
		}
		uids, err := conn.UidSearchAll()
		if err != nil && imapclient.IsNetError(err) {
			if nc, de := dialLogin(t.ImapHost, t.ImapPort, t.Mailbox, pw, m.logger); de == nil {
				conn.Close()
				conn = nc
				_, _ = conn.Select(b.Raw, true)
				uids, err = conn.UidSearchAll()
			}
		}
		if err != nil {
			continue
		}
		sizes := map[uint32]int64{}
		if infos, ierr := conn.UidFetchInfo(uids); ierr == nil {
			for u, info := range infos {
				sizes[u] = info.Size
			}
		}
		rf := &runFolder{
			Raw: b.Raw, RawKey: b.Raw, Display: disp, Seq: i + 1,
			DirName: store.FolderDirName(i+1, disp), UIDs: uids, Sizes: sizes,
		}
		if rf.RawKey == "" {
			rf.RawKey = disp
		}
		rf.Dir = filepath.Join(workDir, rf.DirName)
		_ = os.MkdirAll(rf.Dir, 0o755)

		existing := map[uint32]string{}
		if entries, e := os.ReadDir(rf.Dir); e == nil {
			for _, ent := range entries {
				if ent.IsDir() || !strings.HasSuffix(strings.ToLower(ent.Name()), ".eml") {
					continue
				}
				idx := strings.IndexByte(ent.Name(), '_')
				if idx <= 0 {
					continue
				}
				n, e2 := strconv.ParseUint(ent.Name()[:idx], 10, 32)
				if e2 != nil {
					continue
				}
				existing[uint32(n)] = ent.Name()
			}
		}
		var sizeTotal int64
		for _, u := range uids {
			sizeTotal += sizes[u]
		}
		rf.SizeTotal = sizeTotal
		var pending []uint32
		for _, u := range uids {
			size := sizes[u]
			if name, ok := existing[u]; ok {
				fileSize := size
				if st, e := os.Stat(filepath.Join(rf.Dir, name)); e == nil {
					fileSize = st.Size()
				}
				sh.addSkip(rf.RawKey, fileSize, csvRow{
					Folder: disp, Subject: "（已下载，本次跳过）", File: rf.DirName + "/" + name,
				})
				continue
			}
			pending = append(pending, u)
		}
		totals = append(totals, store.FolderTotal{Raw: rf.Raw, Display: disp, MailTotal: len(uids), SizeTotal: sizeTotal, Seq: i + 1})
		totalMails += len(uids)
		totalSize += sizeTotal

		const maxBytes = int64(8 * 1024 * 1024)
		const maxMails = 200
		var cur []uint32
		var curBytes int64
		folderIdx := len(folders)
		for _, u := range pending {
			sz := sizes[u]
			if len(cur) > 0 && (curBytes+sz > maxBytes || len(cur) >= maxMails) {
				batches = append(batches, &batchJob{FolderIdx: folderIdx, UIDs: cur})
				cur = nil
				curBytes = 0
			}
			cur = append(cur, u)
			curBytes += sz
		}
		if len(cur) > 0 {
			batches = append(batches, &batchJob{FolderIdx: folderIdx, UIDs: cur})
		}
		folders = append(folders, rf)
	}

	if len(folders) == 0 {
		if ctrl.isInterrupted() {
			m.finishInterrupted(id, 0, 0, 0)
		} else if ctrl.isCancelled() {
			_ = m.st.UpdateTask(id, map[string]any{
				"status": store.StatusCancelled, "error_msg": "任务已被手动取消", "end_time": store.NowStr(), "current_folder": "",
			})
			m.emitTask()
		} else {
			m.finishFail(id, "未发现任何可用文件夹，请确认账号与 IMAP 服务是否正常", 0, 0, 0)
		}
		return
	}

	_ = m.st.FolderTotalsSet(id, totals)
	estSize := t.EstSize
	if estSize <= 0 {
		estSize = totalSize
	}
	_ = m.st.UpdateTask(id, map[string]any{
		"folder_count": len(folders), "mail_count": totalMails, "total_size": 0, "est_size": estSize,
	})

	// Flush initial skipped-resume counts.
	m.flushShared(id, sh)

	stopCh := make(chan struct{})
	flushDone := make(chan struct{})
	go func() {
		ticker := time.NewTicker(1500 * time.Millisecond)
		defer ticker.Stop()
		defer close(flushDone)
		for {
			select {
			case <-stopCh:
				return
			case <-ticker.C:
				m.flushShared(id, sh)
			}
		}
	}()
	var stopOnce sync.Once
	stopFlush := func() {
		stopOnce.Do(func() {
			close(stopCh)
			<-flushDone
			m.flushShared(id, sh)
		})
	}

	queue := &batchQueue{items: batches}
	active := Workers()
	if active > len(batches) {
		active = len(batches)
	}
	if active < 1 {
		active = 1
	}

	worker := func() {
		if !ctrl.waitPaused() {
			return
		}
		wconn, derr := dialLogin(t.ImapHost, t.ImapPort, t.Mailbox, pw, m.logger)
		if derr != nil {
			if imapclient.IsTooManyConnections(derr) {
				sh.setTooMany()
				return
			}
			for attempt := 0; attempt < 3 && derr != nil; attempt++ {
				if ctrl.isCancelled() {
					return
				}
				time.Sleep(time.Duration(attempt+1) * 2 * time.Second)
				wconn, derr = dialLogin(t.ImapHost, t.ImapPort, t.Mailbox, pw, m.logger)
			}
			if derr != nil {
				if imapclient.IsTooManyConnections(derr) {
					sh.setTooMany()
				} else {
					sh.setAbort("无法建立下载连接：" + friendlyLoginError(derr))
				}
				return
			}
		}
		defer func() {
			if wconn != nil {
				wconn.Close()
			}
		}()
		selRaw := ""
		reconnect := func() bool {
			if wconn != nil {
				wconn.Close()
				wconn = nil
			}
			var lastErr error
			for attempt := 0; attempt < 3; attempt++ {
				if ctrl.isCancelled() {
					return false
				}
				nc, e := dialLogin(t.ImapHost, t.ImapPort, t.Mailbox, pw, m.logger)
				if e == nil {
					wconn = nc
					selRaw = ""
					return true
				}
				lastErr = e
				if imapclient.IsTooManyConnections(e) {
					sh.setTooMany()
					return false
				}
				time.Sleep(time.Duration(attempt+1) * 2 * time.Second)
			}
			_ = lastErr
			return false
		}

		for {
			if !ctrl.waitPaused() || sh.isAborted() {
				return
			}
			job := queue.pop()
			if job == nil {
				return
			}
			f := folders[job.FolderIdx]
			if selRaw != f.Raw {
				_, err := wconn.Select(f.Raw, true)
				if err != nil {
					if imapclient.IsTooManyConnections(err) {
						queue.pushFront(job)
						sh.setTooMany()
						return
					}
					if imapclient.IsNetError(err) && reconnect() {
						_, err = wconn.Select(f.Raw, true)
					}
					if err != nil {
						queue.pushFront(job)
						sh.setAbort("打开文件夹失败：" + err.Error())
						return
					}
				}
				selRaw = f.Raw
			}

			var got map[uint32][]byte
			var ferr error
			for attempt := 0; attempt < 3; attempt++ {
				if ctrl.isCancelled() || sh.isAborted() {
					queue.pushFront(job)
					return
				}
				got, ferr = wconn.UidFetchRaw(job.UIDs)
				if ferr == nil {
					break
				}
				if imapclient.IsTooManyConnections(ferr) {
					queue.pushFront(job)
					sh.setTooMany()
					return
				}
				if !imapclient.IsNetError(ferr) {
					break
				}
				if !reconnect() {
					break
				}
				if _, e := wconn.Select(f.Raw, true); e != nil {
					break
				}
				selRaw = f.Raw
				time.Sleep(time.Duration(attempt+1) * time.Second)
			}
			if ferr != nil && len(got) == 0 {
				_ = m.st.AddRetry(id, "batch", f.Display, 1, 1, errString(ferr), "fail")
			} else if ferr != nil {
				_ = m.st.AddRetry(id, "batch", f.Display, 1, 1, errString(ferr), "partial")
			}

			for _, uid := range job.UIDs {
				if ctrl.isCancelled() || sh.isAborted() {
					return
				}
				rawBytes := got[uid]
				if rawBytes == nil {
					var serr error
					for attempt := 0; attempt < 5; attempt++ {
						if ctrl.isCancelled() {
							return
						}
						g1, e := wconn.UidFetchRaw([]uint32{uid})
						if e == nil && g1[uid] != nil {
							rawBytes = g1[uid]
							serr = nil
							break
						}
						if e != nil {
							serr = e
						} else {
							serr = errors.New("服务器未返回该邮件内容")
						}
						if imapclient.IsTooManyConnections(serr) {
							sh.setAbort("服务器拒绝新连接（Too many simultaneous connections），已停止")
							return
						}
						if imapclient.IsNetError(serr) {
							if reconnect() {
								if _, e2 := wconn.Select(f.Raw, true); e2 == nil {
									selRaw = f.Raw
								}
							}
						}
						time.Sleep(time.Duration(attempt+1) * 2 * time.Second)
					}
					if rawBytes == nil {
						fails := sh.addFail(f.Display, errString(serr))
						_ = m.st.AddRetry(id, "mail", fmt.Sprintf("%s UID=%d", f.Display, uid), fails, 1, errString(serr), "fail")
						continue
					}
				}
				fileName, meta := mailparse.EmlName(uid, rawBytes)
				if fileName == "" {
					fileName = fmt.Sprintf("%05d_未命名.eml", uid)
				}
				full := filepath.Join(f.Dir, fileName)
				if werr := os.WriteFile(full, rawBytes, 0o644); werr != nil {
					fileName = fmt.Sprintf("%05d_未命名.eml", uid)
					full = filepath.Join(f.Dir, fileName)
					if werr2 := os.WriteFile(full, rawBytes, 0o644); werr2 != nil {
						fails := sh.addFail(f.Display, werr2.Error())
						_ = m.st.AddRetry(id, "save", f.Display+"/"+fileName, fails, 1, werr2.Error(), "fail")
						continue
					}
				}
				sh.addMail(f.RawKey, int64(len(rawBytes)), csvRow{
					Folder: f.Display, Date: meta.Date, From: meta.From, Subject: meta.Subject, File: f.DirName + "/" + fileName,
				})
			}
		}
	}

	if len(batches) > 0 {
		retries := 2
		for queue.len() > 0 {
			if ctrl.isCancelled() || sh.isAborted() {
				break
			}
			var wg sync.WaitGroup
			for i := 0; i < active; i++ {
				wg.Add(1)
				go func() {
					defer wg.Done()
					worker()
				}()
			}
			wg.Wait()
			if queue.len() == 0 || ctrl.isCancelled() || sh.isAborted() {
				break
			}
			if sh.takeTooMany() {
				if active > 1 {
					active = 1
					continue
				}
				sh.setAbort("服务器拒绝新的连接（Too many simultaneous connections），请稍后重试")
				break
			}
			retries--
			if retries < 0 {
				sh.setAbort("下载过程中连接反复中断，已停止。已下载的不会丢，可点「继续」接着下")
				break
			}
		}
	}

	stopFlush()
	done, doneSize, failCount := sh.totals()
	archiveRoot := m.archiveRootFor(t)

	if ctrl.isInterrupted() {
		m.finishInterrupted(id, done, doneSize, failCount)
		return
	}
	if ctrl.isCancelled() {
		var zipPath string
		var zipSize int64
		if done > 0 && countFiles(workDir, ".eml") > 0 {
			if zp, size, e := PackWorkDir(archiveRoot, t, workDir, totals, sh.rowsCopy(), "_已取消"); e == nil {
				zipPath = zp
				zipSize = size
			}
		}
		fields := map[string]any{
			"status": store.StatusCancelled, "done_count": done, "done_size": doneSize, "fail_count": failCount,
			"current_folder": "", "end_time": store.NowStr(),
		}
		if zipPath != "" {
			fields["zip_path"] = zipPath
			fields["total_size"] = zipSize
			fields["error_msg"] = "任务已被手动取消，已下载部分已打包"
			_ = os.RemoveAll(workDir)
		} else {
			fields["error_msg"] = "任务已被手动取消"
		}
		_ = m.st.UpdateTask(id, fields)
		m.emitTask()
		return
	}
	if ab := sh.getAbort(); ab != "" {
		m.finishFail(id, ab, done, doneSize, failCount)
		return
	}
	allowed := int(float64(totalMails) * 0.02)
	if totalMails > 0 && failCount > allowed {
		msg := fmt.Sprintf("有 %d 封邮件下载失败（超过 2%% 容差），已下载的不会丢，可点「继续」接着下", failCount)
		m.finishFail(id, msg, done, doneSize, failCount)
		return
	}
	zipPath, zipSize, perr := PackWorkDir(archiveRoot, t, workDir, totals, sh.rowsCopy(), "")
	if perr != nil {
		m.finishFail(id, "打包失败："+perr.Error(), done, doneSize, failCount)
		return
	}
	_ = m.st.UpdateTask(id, map[string]any{
		"status": store.StatusSuccess, "zip_path": zipPath, "done_count": done, "done_size": doneSize,
		"total_size": zipSize, "fail_count": failCount, "current_folder": "", "error_msg": "", "end_time": store.NowStr(),
	})
	_ = os.RemoveAll(workDir)
	if m.logger != nil {
		m.logger.Infof("[完成] %s 邮件 %d 封，失败 %d 封 -> %s", t.Mailbox, done, failCount, zipPath)
	}
	m.emitTask()
	go func(taskID, mailbox, zip string) {
		if _, e := m.BuildFlatForTask(taskID); e != nil && m.logger != nil {
			m.logger.Warnf("[平铺包] 生成失败：%v", e)
		}
		if m.idx != nil {
			if e := m.idx.IndexArchive(taskID, mailbox, zip); e != nil && m.logger != nil {
				m.logger.Warnf("[检索索引] 建立失败：%v", e)
			}
			m.emit("index-updated")
		}
	}(id, t.Mailbox, zipPath)
}
