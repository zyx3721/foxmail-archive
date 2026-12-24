// Package httpapi exposes the JSON REST API, SSE event stream and embedded SPA.
package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"foxmail-archive/internal/archiver"
	"foxmail-archive/internal/config"
	"foxmail-archive/internal/events"
	"foxmail-archive/internal/foxmailenv"
	"foxmail-archive/internal/imapserver"
	"foxmail-archive/internal/mailparse"
	"foxmail-archive/internal/store"
	"foxmail-archive/internal/vault"
	"foxmail-archive/internal/webui"
)

type Deps struct {
	Cfg      *config.Config
	Store    *store.Store
	Search   *store.SearchIndex
	Vault    *vault.Service
	Archiver *archiver.Manager
	Push     *imapserver.Service
	Bus      *events.Bus
}

type Server struct {
	d        Deps
	indexMu  sync.Mutex
	indexing bool

	foxmailMu      sync.Mutex
	foxmailAt      time.Time
	foxmailRunning bool
	foxmailDetect  func() bool
}

const foxmailStatusTTL = time.Second

// foxmailRunningStatus detects Foxmail process state with a short coalescing cache
// so concurrent pollers share one tasklist invocation.
func (s *Server) foxmailRunningStatus() bool {
	s.foxmailMu.Lock()
	defer s.foxmailMu.Unlock()
	if !s.foxmailAt.IsZero() && time.Since(s.foxmailAt) < foxmailStatusTTL {
		return s.foxmailRunning
	}
	detect := s.foxmailDetect
	if detect == nil {
		detect = foxmailenv.FoxmailRunning
	}
	s.foxmailRunning = detect()
	s.foxmailAt = time.Now()
	return s.foxmailRunning
}

func (s *Server) resetFoxmailRunningCache() {
	s.foxmailMu.Lock()
	s.foxmailAt = time.Time{}
	s.foxmailMu.Unlock()
}

func New(d Deps) http.Handler {
	return &Server{d: d}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Server) ok(w http.ResponseWriter, data any) {
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "data": data})
}

func (s *Server) fail(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]any{
		"ok":    false,
		"error": map[string]string{"code": code, "message": msg},
	})
}

func (s *Server) failErr(w http.ResponseWriter, status int, err error) {
	if err == nil {
		err = errors.New("未知错误")
	}
	s.fail(w, status, "error", err.Error())
}

func decodeBody(r *http.Request, dst any) error {
	if r.Body == nil {
		return errors.New("请求体为空")
	}
	data, err := io.ReadAll(io.LimitReader(r.Body, 4*1024*1024))
	if err != nil {
		return err
	}
	if len(data) == 0 {
		return nil
	}
	if err := json.Unmarshal(data, dst); err != nil {
		return fmt.Errorf("请求 JSON 格式不正确：%w", err)
	}
	return nil
}

func qInt(r *http.Request, key string, def int) int {
	v := strings.TrimSpace(r.URL.Query().Get(key))
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return n
}

func (s *Server) hostAllowed(r *http.Request) bool {
	host := strings.TrimSpace(r.Host)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	allowed := map[string]bool{"127.0.0.1": true, "localhost": true, "::1": true}
	if cfgHost := strings.Trim(s.d.Cfg.Host, "[]"); cfgHost != "" && cfgHost != "0.0.0.0" && cfgHost != "::" {
		allowed[cfgHost] = true
	}
	if !allowed[host] {
		return false
	}
	if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" {
		if u, err := url.Parse(origin); err != nil {
			return false
		} else {
			oh := strings.Trim(u.Hostname(), "[]")
			if !allowed[oh] {
				return false
			}
		}
	}
	return true
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if !s.hostAllowed(r) {
		http.Error(w, "forbidden host", http.StatusForbidden)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		if r.Header.Get("X-Foxmail-Archive") != "1" {
			s.fail(w, http.StatusForbidden, "forbidden", "缺少请求校验头 X-Foxmail-Archive")
			return
		}
	}
	if r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/") {
		segs := splitPath(strings.TrimPrefix(r.URL.Path, "/api/"))
		s.route(w, r, segs)
		return
	}
	s.static(w, r)
}

func splitPath(p string) []string {
	p = strings.Trim(p, "/")
	if p == "" {
		return nil
	}
	return strings.Split(p, "/")
}

func (s *Server) static(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.NotFound(w, r)
		return
	}
	dist := webui.Dist()
	p := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if p == "" || p == "." {
		p = "index.html"
	}
	data, err := fs.ReadFile(dist, p)
	if err != nil {
		data, err = fs.ReadFile(dist, "index.html")
		if err != nil {
			http.NotFound(w, r)
			return
		}
		p = "index.html"
	}
	ct := "application/octet-stream"
	switch strings.ToLower(path.Ext(p)) {
	case ".html":
		ct = "text/html; charset=utf-8"
	case ".js", ".mjs":
		ct = "text/javascript; charset=utf-8"
	case ".css":
		ct = "text/css; charset=utf-8"
	case ".svg":
		ct = "image/svg+xml"
	case ".json":
		ct = "application/json; charset=utf-8"
	case ".png":
		ct = "image/png"
	case ".ico":
		ct = "image/x-icon"
	case ".woff2":
		ct = "font/woff2"
	}
	w.Header().Set("Content-Type", ct)
	if strings.HasPrefix(p, "assets/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	_, _ = w.Write(data)
}

func (s *Server) route(w http.ResponseWriter, r *http.Request, segs []string) {
	if len(segs) == 0 {
		s.fail(w, http.StatusNotFound, "not_found", "接口不存在")
		return
	}
	switch segs[0] {
	case "health":
		if r.Method != http.MethodGet {
			s.fail(w, 405, "method_not_allowed", "方法不允许")
			return
		}
		s.ok(w, map[string]any{
			"version": s.d.Cfg.Version, "commit": s.d.Cfg.Commit, "build_date": s.d.Cfg.BuildDate,
			"time": store.NowStr(), "app_dir": s.d.Cfg.AppDir, "data_dir": s.d.Cfg.DataDir,
			"port": s.d.Cfg.Port, "ok": true,
		})
	case "overview":
		s.handleOverview(w, r)
	case "stats":
		s.handleStats(w, r)
	case "settings":
		s.handleSettings(w, r)
	case "probe":
		s.handleProbe(w, r, segs[1:])
	case "search":
		s.handleSearch(w, r)
	case "events":
		s.handleEvents(w, r)
	case "archive":
		s.handleArchive(w, r, segs[1:])
	case "browse":
		s.handleBrowse(w, r, segs[1:])
	case "vault":
		s.handleVault(w, r, segs[1:])
	case "foxmail":
		s.handleFoxmailStatus(w, r, segs[1:])
	case "push":
		s.handlePush(w, r, segs[1:])
	default:
		s.fail(w, http.StatusNotFound, "not_found", "接口不存在")
	}
}

func (s *Server) handleFoxmailStatus(w http.ResponseWriter, r *http.Request, segs []string) {
	if len(segs) != 1 || segs[0] != "status" {
		s.fail(w, 404, "not_found", "接口不存在")
		return
	}
	if r.Method != http.MethodGet {
		s.fail(w, 405, "method_not_allowed", "方法不允许")
		return
	}
	s.ok(w, map[string]any{"running": s.foxmailRunningStatus()})
}

func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.fail(w, 405, "method_not_allowed", "方法不允许")
		return
	}
	s.ok(w, s.d.Store.Stats())
}

func (s *Server) handleOverview(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.fail(w, 405, "method_not_allowed", "方法不允许")
		return
	}
	vs := s.d.Vault.Summary()
	set := s.d.Cfg.LoadSettings()
	events := vs.Events
	if len(events) > 8 {
		events = events[:8]
	}
	collect := s.d.Vault.CollectStatus()
	s.ok(w, map[string]any{
		"archive":           s.d.Store.Stats(),
		"archive_dir":       set.ArchiveDir,
		"data_dir":          s.d.Cfg.DataDir,
		"foxmail_root":      vs.FoxmailRoot,
		"accounts_dir_name": vs.AccountsDirName,
		"profiles_dir":      vs.ProfilesDir,
		"storage_list":      vs.StorageList,
		"backup_dir":        vs.BackupDir,
		"backup_ok":         vs.BackupOK,
		"foxmail_running":   vs.Running,
		"vault_stats":       vs.Stats,
		"platform":          vs.Platform,
		"is_win":            vs.IsWin,
		"events":            events,
		"collect_running":   collect["running"],
		"push_running":      s.d.Push.IsRunning(),
		"version":           s.d.Cfg.Version,
		"commit":            s.d.Cfg.Commit,
		"build_date":        s.d.Cfg.BuildDate,
	})
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		vs := s.d.Cfg.LoadVault()
		set := s.d.Cfg.LoadSettings()
		autoRoot := ""
		if strings.TrimSpace(vs.FoxmailRoot) == "" {
			autoRoot = s.d.Vault.FoxmailRoot()
		}
		s.ok(w, map[string]any{
			"archive_dir": set.ArchiveDir, "archive_roots": set.ArchiveRoots,
			"backup_dir": vs.BackupDir, "foxmail_root": vs.FoxmailRoot, "foxmail_root_auto": autoRoot,
			"app_dir": s.d.Cfg.AppDir, "data_dir": s.d.Cfg.DataDir, "tmp_dir": s.d.Cfg.TmpDir,
			"version": s.d.Cfg.Version, "commit": s.d.Cfg.Commit, "build_date": s.d.Cfg.BuildDate,
			"platform": foxmailenv.Platform(),
		})
	case http.MethodPut, http.MethodPost:
		var body struct {
			ArchiveDir  *string `json:"archive_dir"`
			BackupDir   *string `json:"backup_dir"`
			FoxmailRoot *string `json:"foxmail_root"`
		}
		if err := decodeBody(r, &body); err != nil {
			s.failErr(w, 400, err)
			return
		}
		if body.ArchiveDir != nil {
			if _, err := s.d.Cfg.SetArchiveDir(*body.ArchiveDir); err != nil {
				s.failErr(w, 400, err)
				return
			}
		}
		if body.BackupDir != nil || body.FoxmailRoot != nil {
			cur := s.d.Cfg.LoadVault()
			bd := cur.BackupDir
			fr := cur.FoxmailRoot
			if body.BackupDir != nil {
				bd = *body.BackupDir
			}
			if body.FoxmailRoot != nil {
				fr = *body.FoxmailRoot
			}
			if err := s.d.Vault.SaveSettings(bd, fr); err != nil {
				s.failErr(w, 400, err)
				return
			}
		}
		vs := s.d.Cfg.LoadVault()
		set := s.d.Cfg.LoadSettings()
		autoRoot := ""
		if strings.TrimSpace(vs.FoxmailRoot) == "" {
			autoRoot = s.d.Vault.FoxmailRoot()
		}
		s.ok(w, map[string]any{
			"archive_dir": set.ArchiveDir, "archive_roots": set.ArchiveRoots,
			"backup_dir": vs.BackupDir, "foxmail_root": vs.FoxmailRoot, "foxmail_root_auto": autoRoot,
		})
	default:
		s.fail(w, 405, "method_not_allowed", "方法不允许")
	}
}

func (s *Server) handleProbe(w http.ResponseWriter, r *http.Request, segs []string) {
	if len(segs) == 1 && segs[0] == "state" {
		switch r.Method {
		case http.MethodGet:
			s.ok(w, s.d.Archiver.ProbeSnapshot())
		case http.MethodDelete:
			if err := s.d.Archiver.ClearProbe(); err != nil {
				s.failErr(w, 400, err)
				return
			}
			s.ok(w, s.d.Archiver.ProbeSnapshot())
		default:
			s.fail(w, 405, "method_not_allowed", "方法不允许")
		}
		return
	}
	if len(segs) != 0 {
		s.fail(w, 404, "not_found", "接口不存在")
		return
	}
	if r.Method != http.MethodPost {
		s.fail(w, 405, "method_not_allowed", "方法不允许")
		return
	}
	var body struct {
		Mailbox  string `json:"mailbox"`
		Password string `json:"password"`
		Host     string `json:"host"`
		Port     int    `json:"port"`
	}
	if err := decodeBody(r, &body); err != nil {
		s.failErr(w, 400, err)
		return
	}
	st, err := s.d.Archiver.StartProbe(body.Mailbox, body.Password, body.Host, body.Port)
	body.Password = ""
	if err != nil {
		s.failErr(w, 400, err)
		return
	}
	s.ok(w, st)
}

func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.fail(w, 405, "method_not_allowed", "方法不允许")
		return
	}
	if s.d.Search == nil {
		s.fail(w, 500, "no_index", "检索库未初始化")
		return
	}
	q := r.URL.Query()
	params := store.SearchParams{
		Q: q.Get("q"), Subject: q.Get("subject"), Body: q.Get("body"),
		Sender: q.Get("sender"), Recipient: q.Get("recipient"), Attachment: q.Get("attachment"),
		TaskID: q.Get("task_id"), Mailboxes: q["mailbox"],
		SentFrom: q.Get("sent_from"), SentTo: q.Get("sent_to"),
		ReceivedFrom: q.Get("received_from"), ReceivedTo: q.Get("received_to"),
		Page: qInt(r, "page", 1), Size: qInt(r, "size", 50),
	}
	if q.Get("all") == "1" {
		total, items, err := s.d.Search.SearchAllMinimal(params)
		if err != nil {
			s.failErr(w, 500, err)
			return
		}
		s.ok(w, map[string]any{"total": total, "page": 1, "size": len(items), "items": items})
		return
	}
	total, items, err := s.d.Search.Search(params)
	if err != nil {
		s.failErr(w, 500, err)
		return
	}
	s.ok(w, map[string]any{"total": total, "page": params.Page, "size": params.Size, "items": items})
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.fail(w, 405, "method_not_allowed", "方法不允许")
		return
	}
	fl, ok := w.(http.Flusher)
	if !ok {
		s.fail(w, 500, "no_flush", "当前连接不支持 SSE")
		return
	}
	ch, cancel := s.d.Bus.Subscribe()
	defer cancel()
	h := w.Header()
	h.Set("Content-Type", "text/event-stream; charset=utf-8")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	_, _ = io.WriteString(w, ": connected\n\n")
	fl.Flush()
	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case ev := <-ch:
			data, _ := json.Marshal(map[string]string{"type": ev})
			_, _ = fmt.Fprintf(w, "data: %s\n\n", data)
			fl.Flush()
		case <-ticker.C:
			_, _ = io.WriteString(w, ": ping\n\n")
			fl.Flush()
		}
	}
}

func safeAttachmentName(name string) string {
	name = strings.TrimSpace(strings.ReplaceAll(name, "\\", "/"))
	name = path.Base(name)
	if safe := mailparse.SafeFilename(name, 120); safe != "" {
		return safe
	}
	return "attachment"
}

func serveFileDownloadAs(w http.ResponseWriter, r *http.Request, filePath, downloadName string) bool {
	f, err := os.Open(filePath)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": map[string]string{"code": "not_found", "message": "文件不存在"}})
		return false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.IsDir() {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": map[string]string{"code": "bad_file", "message": "不是文件"}})
		return false
	}
	low := strings.ToLower(filePath)
	ct := "application/octet-stream"
	if strings.HasSuffix(low, ".zip") {
		ct = "application/zip"
	} else if strings.HasSuffix(low, ".eml") {
		ct = "message/rfc822"
	}
	if downloadName == "" {
		downloadName = filepath.Base(filePath)
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(downloadName))
	http.ServeContent(w, r, downloadName, st.ModTime(), f)
	return true
}

func serveFileDownload(w http.ResponseWriter, r *http.Request, filePath string) bool {
	return serveFileDownloadAs(w, r, filePath, filepath.Base(filePath))
}

// syncArchiveRoots scans registered archive roots and schedules search indexing for new roots.
func (s *Server) syncArchiveRoots() {
	set := s.d.Cfg.LoadSettings()
	if len(set.ArchiveRoots) == 0 {
		return
	}
	n, err := s.d.Store.SyncArchiveRoots(set.ArchiveRoots)
	if err != nil {
		return
	}
	if n > 0 {
		s.scheduleIndexBackfill()
	}
}

func (s *Server) scheduleIndexBackfill() {
	s.indexMu.Lock()
	if s.indexing {
		s.indexMu.Unlock()
		return
	}
	s.indexing = true
	s.indexMu.Unlock()
	go func() {
		defer func() {
			s.indexMu.Lock()
			s.indexing = false
			s.indexMu.Unlock()
		}()
		if s.d.Search == nil {
			return
		}
		tasks, err := s.d.Store.TasksWithZip()
		if err != nil {
			return
		}
		forceReindex := s.d.Search.NeedsReindex()
		failed := false
		for _, t := range tasks {
			if t.ZipPath == "" {
				continue
			}
			if st, e := os.Stat(t.ZipPath); e != nil || st.IsDir() {
				continue
			}
			if !forceReindex && s.d.Search.HasTaskIndex(t.ID) {
				continue
			}
			if err := s.d.Search.IndexArchive(t.ID, t.Mailbox, t.ZipPath); err != nil {
				failed = true
				continue
			}
			if s.d.Bus != nil {
				s.d.Bus.Publish("index-updated")
			}
		}
		if forceReindex && !failed {
			_ = s.d.Search.MarkIndexCurrent()
		}
	}()
}

func (s *Server) handleBrowse(w http.ResponseWriter, r *http.Request, segs []string) {
	if r.Method == http.MethodPost && len(segs) == 1 {
		switch segs[0] {
		case "download":
			s.handleBrowseDownload(w, r)
			return
		case "pick-folder":
			s.handleBrowsePickFolder(w, r)
			return
		}
	}
	if r.Method != http.MethodGet {
		s.fail(w, 405, "method_not_allowed", "方法不允许")
		return
	}
	if len(segs) == 1 && segs[0] == "tasks" {
		s.syncArchiveRoots()
		tasks, err := s.d.Store.TasksWithZip()
		if err != nil {
			s.failErr(w, 500, err)
			return
		}
		items := make([]store.Task, 0, len(tasks))
		for _, t := range tasks {
			if st, e := os.Stat(t.ZipPath); e == nil && !st.IsDir() {
				items = append(items, t)
			}
		}
		s.ok(w, map[string]any{"items": items})
		return
	}
	if len(segs) >= 3 && segs[0] == "tasks" {
		id := segs[1]
		t, err := s.d.Store.GetTask(id)
		if err != nil || t == nil {
			s.fail(w, 404, "not_found", "任务不存在")
			return
		}
		if t.ZipPath == "" {
			s.fail(w, 404, "no_zip", "该任务没有归档文件")
			return
		}
		if _, err := os.Stat(t.ZipPath); err != nil {
			s.fail(w, 404, "no_zip", "归档文件已不在磁盘上（可能被移动或删除）")
			return
		}
		switch segs[2] {
		case "folders":
			m, err := store.GetManifest(t.ZipPath)
			if err != nil {
				s.failErr(w, 500, err)
				return
			}
			folders := make([]map[string]any, 0, len(m.Folders))
			for _, f := range m.Folders {
				folders = append(folders, map[string]any{"path": f.Path, "name": f.Name, "count": f.Count})
			}
			s.ok(w, map[string]any{"task_id": id, "mailbox": t.Mailbox, "total": m.Total, "folders": folders})
		case "mails":
			m, err := store.GetManifest(t.ZipPath)
			if err != nil {
				s.failErr(w, 500, err)
				return
			}
			folder := r.URL.Query().Get("folder")
			page, size := qInt(r, "page", 1), qInt(r, "size", 50)
			total, rows := store.ListFolderMails(m, folder, page, size)
			s.ok(w, map[string]any{"total": total, "page": page, "size": size, "items": rows})
		case "mail":
			folder := r.URL.Query().Get("folder")
			name := r.URL.Query().Get("name")
			rel, err := store.EntryRelPath(t.ZipPath, folder, name)
			if err != nil {
				if errors.Is(err, os.ErrNotExist) {
					s.fail(w, 404, "not_found", "归档包里找不到这封邮件（归档包可能已变化，请重新搜索）")
				} else {
					s.failErr(w, 404, err)
				}
				return
			}
			raw, err := store.ReadZipEntryAny(t.ZipPath, rel)
			if err != nil {
				s.failErr(w, 404, err)
				return
			}
			pm := mailparse.Parse(raw)
			s.ok(w, map[string]any{
				"task_id": id, "folder": folder, "name": name, "size": len(raw), "parsed": pm,
				"raw_url": "/api/browse/tasks/" + url.PathEscape(id) + "/raw?folder=" + url.QueryEscape(folder) + "&name=" + url.QueryEscape(name),
			})
		case "attachment":
			folder := r.URL.Query().Get("folder")
			name := r.URL.Query().Get("name")
			index := qInt(r, "index", -1)
			if index < 0 {
				s.fail(w, 400, "bad_index", "附件序号不正确")
				return
			}
			rel, err := store.EntryRelPath(t.ZipPath, folder, name)
			if err != nil {
				if errors.Is(err, os.ErrNotExist) {
					s.fail(w, 404, "not_found", "归档包里找不到这封邮件（归档包可能已变化，请重新搜索）")
				} else {
					s.failErr(w, 404, err)
				}
				return
			}
			raw, err := store.ReadZipEntryAny(t.ZipPath, rel)
			if err != nil {
				s.failErr(w, 404, err)
				return
			}
			att, err := mailparse.ExtractAttachment(raw, index)
			if err != nil {
				s.fail(w, 404, "attachment_not_found", "邮件里找不到这个附件")
				return
			}
			contentType := strings.TrimSpace(att.ContentType)
			if contentType == "" {
				contentType = "application/octet-stream"
			}
			w.Header().Set("Content-Type", contentType)
			w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(safeAttachmentName(att.Name)))
			w.Header().Set("Content-Length", strconv.Itoa(len(att.Data)))
			_, _ = w.Write(att.Data)
		case "raw":
			folder := r.URL.Query().Get("folder")
			name := r.URL.Query().Get("name")
			rel, err := store.EntryRelPath(t.ZipPath, folder, name)
			if err != nil {
				if errors.Is(err, os.ErrNotExist) {
					s.fail(w, 404, "not_found", "归档包里找不到这封邮件（归档包可能已变化，请重新搜索）")
				} else {
					s.failErr(w, 404, err)
				}
				return
			}
			raw, err := store.ReadZipEntryAny(t.ZipPath, rel)
			if err != nil {
				s.failErr(w, 404, err)
				return
			}
			w.Header().Set("Content-Type", "message/rfc822")
			w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(filepath.Base(name)))
			_, _ = w.Write(raw)
		default:
			s.fail(w, 404, "not_found", "接口不存在")
		}
		return
	}
	s.fail(w, 404, "not_found", "接口不存在")
}

func (s *Server) handleArchive(w http.ResponseWriter, r *http.Request, segs []string) {
	if len(segs) == 0 {
		s.fail(w, 404, "not_found", "接口不存在")
		return
	}
	switch segs[0] {
	case "tasks":
		if len(segs) == 1 {
			switch r.Method {
			case http.MethodGet:
				status := strings.TrimSpace(r.URL.Query().Get("status"))
				mailbox := strings.TrimSpace(r.URL.Query().Get("mailbox"))
				page, size := qInt(r, "page", 1), qInt(r, "size", 100)
				if page < 1 {
					page = 1
				}
				if size < 1 || size > 500 {
					size = 100
				}
				items, err := s.d.Store.ListTasks(status, mailbox, size, (page-1)*size)
				if err != nil {
					s.failErr(w, 500, err)
					return
				}
				if items == nil {
					items = []store.Task{}
				}
				s.ok(w, map[string]any{"items": items, "page": page, "size": size})
			case http.MethodPost:
				var req archiver.CreateRequest
				if err := decodeBody(r, &req); err != nil {
					s.failErr(w, 400, err)
					return
				}
				t, err := s.d.Archiver.CreateTask(req)
				req.Password = ""
				if err != nil {
					s.failErr(w, 400, err)
					return
				}
				s.ok(w, t)
			default:
				s.fail(w, 405, "method_not_allowed", "方法不允许")
			}
			return
		}
		if segs[1] == "batch" {
			if r.Method != http.MethodPost {
				s.fail(w, 405, "method_not_allowed", "方法不允许")
				return
			}
			var body struct {
				Text     string `json:"text"`
				Password string `json:"password"`
				Host     string `json:"host"`
				Port     int    `json:"port"`
			}
			if err := decodeBody(r, &body); err != nil {
				s.failErr(w, 400, err)
				return
			}
			results, err := s.d.Archiver.SubmitBatch(body.Text, body.Password, body.Host, body.Port)
			body.Password = ""
			if err != nil {
				s.failErr(w, 400, err)
				return
			}
			s.ok(w, map[string]any{"items": results})
			return
		}
		id := segs[1]
		sub := ""
		if len(segs) > 2 {
			sub = segs[2]
		}
		if sub == "" {
			if r.Method != http.MethodGet {
				s.fail(w, 405, "method_not_allowed", "方法不允许")
				return
			}
			t, err := s.d.Store.GetTask(id)
			if err != nil || t == nil {
				s.fail(w, 404, "not_found", "任务不存在")
				return
			}
			s.ok(w, t)
			return
		}
		if r.Method == http.MethodGet {
			switch sub {
			case "folders":
				rows, err := s.d.Store.FolderProgress(id)
				if err != nil {
					s.failErr(w, 500, err)
					return
				}
				if rows == nil {
					rows = []store.FolderProgress{}
				}
				s.ok(w, map[string]any{"items": rows})
			case "retries":
				rows, err := s.d.Store.ListRetries(id)
				if err != nil {
					s.failErr(w, 500, err)
					return
				}
				if rows == nil {
					rows = []store.RetryRow{}
				}
				s.ok(w, map[string]any{"items": rows})
			case "download":
				t, err := s.d.Store.GetTask(id)
				if err != nil || t == nil {
					s.fail(w, 404, "not_found", "任务不存在")
					return
				}
				kind := r.URL.Query().Get("kind")
				var target string
				cleanup := false
				switch kind {
				case "", "zip":
					target = t.ZipPath
					if target == "" {
						s.fail(w, 404, "no_zip", "任务还没有生成归档包")
						return
					}
				case "foxmail":
					p, err := s.d.Archiver.BuildFoxmailPackage([]string{id})
					if err != nil {
						s.failErr(w, 400, err)
						return
					}
					target = p
					cleanup = true
				default:
					s.fail(w, 400, "bad_kind", "不支持的下载类型")
					return
				}
				if cleanup {
					defer os.Remove(target)
				}
				serveFileDownload(w, r, target)
			default:
				s.fail(w, 404, "not_found", "接口不存在")
			}
			return
		}
		if r.Method != http.MethodPost {
			s.fail(w, 405, "method_not_allowed", "方法不允许")
			return
		}
		switch sub {
		case "pause":
			s.failMaybe(w, s.d.Archiver.PauseTask(id))
		case "resume":
			s.failMaybe(w, s.d.Archiver.ResumeTask(id))
		case "cancel":
			s.failMaybe(w, s.d.Archiver.CancelTask(id))
		case "retry":
			var req archiver.RetryRequest
			if err := decodeBody(r, &req); err != nil {
				s.failErr(w, 400, err)
				return
			}
			t, err := s.d.Archiver.RetryTask(id, req)
			req.Password = ""
			if err != nil {
				s.failErr(w, 400, err)
				return
			}
			s.ok(w, t)
		case "reveal":
			t, err := s.d.Store.GetTask(id)
			if err != nil || t == nil {
				s.fail(w, 404, "not_found", "任务不存在")
				return
			}
			target := t.ZipPath
			if target == "" || !fileExists(target) {
				target = t.ArchiveDir
			}
			if target == "" {
				target = s.d.Cfg.LoadSettings().ArchiveDir
			}
			if err := s.d.Vault.Reveal(target); err != nil {
				s.failErr(w, 400, err)
				return
			}
			s.ok(w, map[string]any{})
		case "delete":
			var body struct {
				DeleteFiles bool `json:"delete_files"`
			}
			_ = decodeBody(r, &body)
			if err := s.d.Archiver.DeleteTask(id, body.DeleteFiles); err != nil {
				s.failErr(w, 400, err)
				return
			}
			s.ok(w, map[string]any{})
		default:
			s.fail(w, 404, "not_found", "接口不存在")
		}
	case "foxmail-package":
		if len(segs) > 1 && segs[1] == "save" {
			if r.Method != http.MethodPost {
				s.fail(w, 405, "method_not_allowed", "方法不允许")
				return
			}
			var body struct {
				IDs []string `json:"ids"`
			}
			if err := decodeBody(r, &body); err != nil {
				s.failErr(w, 400, err)
				return
			}
			seen := map[string]bool{}
			ids := make([]string, 0, len(body.IDs))
			for _, id := range body.IDs {
				id = strings.TrimSpace(id)
				if id == "" || seen[id] {
					continue
				}
				seen[id] = true
				ids = append(ids, id)
			}
			if len(ids) == 0 {
				s.fail(w, 400, "ids_required", "请先选择要保存的归档记录")
				return
			}
			backupDir := strings.TrimSpace(s.d.Vault.BackupDir())
			if backupDir == "" {
				s.fail(w, 400, "no_backup_dir", "还没有设置备份库目录，请先在「设置」中填写备份库目录")
				return
			}
			items, err := s.d.Archiver.SaveFoxmailProfiles(ids, backupDir)
			if err != nil {
				s.failErr(w, 400, err)
				return
			}
			dirs := make([]string, 0, len(items))
			for _, item := range items {
				if dir, _ := item["dir"].(string); dir != "" {
					dirs = append(dirs, dir)
				}
			}
			s.d.Vault.InvalidatePaths(dirs...)
			s.d.Vault.NotifyChanged()
			s.ok(w, map[string]any{"items": items, "backup_dir": backupDir})
			return
		}
		if r.Method != http.MethodGet {
			s.fail(w, 405, "method_not_allowed", "方法不允许")
			return
		}
		raw := strings.TrimSpace(r.URL.Query().Get("ids"))
		if raw == "" {
			raw = strings.TrimSpace(r.URL.Query().Get("id"))
		}
		seen := map[string]bool{}
		var ids []string
		for _, part := range strings.Split(raw, ",") {
			id := strings.TrimSpace(part)
			if id == "" || seen[id] {
				continue
			}
			seen[id] = true
			ids = append(ids, id)
		}
		if len(ids) == 0 {
			s.fail(w, 400, "ids_required", "请先选择要导出的归档记录")
			return
		}
		pkg, err := s.d.Archiver.BuildFoxmailPackage(ids)
		if err != nil {
			s.failErr(w, 400, err)
			return
		}
		defer os.Remove(pkg)
		name := "Foxmail档案_" + strconv.Itoa(len(ids)) + "个账号_" + time.Now().Format("20060102_1504") + ".zip"
		if len(ids) == 1 {
			if t, e := s.d.Store.GetTask(ids[0]); e == nil && t != nil && strings.TrimSpace(t.Mailbox) != "" {
				if safe := mailparse.SafeFilename(t.Mailbox, 60); safe != "" {
					name = safe + "_Foxmail档案.zip"
				}
			}
		}
		serveFileDownloadAs(w, r, pkg, name)
	case "deleted":
		switch {
		case len(segs) == 1 && r.Method == http.MethodGet:
			items, err := s.d.Store.ListDeletedArchives()
			if err != nil {
				s.failErr(w, 500, err)
				return
			}
			if items == nil {
				items = []store.DeletedArchive{}
			}
			s.ok(w, map[string]any{"items": items})
		case len(segs) == 2 && segs[1] == "restore" && r.Method == http.MethodPost:
			var body struct {
				IDs []string `json:"ids"`
			}
			if err := decodeBody(r, &body); err != nil {
				s.failErr(w, 400, err)
				return
			}
			if len(body.IDs) == 0 {
				s.fail(w, 400, "ids_required", "请先选择要恢复的归档记录")
				return
			}
			restored, failed, err := s.d.Store.RestoreDeletedArchives(body.IDs)
			if err != nil {
				s.failErr(w, 500, err)
				return
			}
			if failed == nil {
				failed = []store.RestoreFailure{}
			}
			if restored > 0 {
				if s.d.Bus != nil {
					s.d.Bus.Publish("task-updated")
				}
				s.scheduleIndexBackfill()
			}
			s.ok(w, map[string]any{"restored": restored, "failed": failed})
		default:
			s.fail(w, 404, "not_found", "接口不存在")
		}
	case "roots":
		switch {
		case len(segs) == 1 && r.Method == http.MethodGet:
			s.syncArchiveRoots()
			set := s.d.Cfg.LoadSettings()
			s.ok(w, map[string]any{"archive_dir": set.ArchiveDir, "roots": set.ArchiveRoots})
		case len(segs) == 1 && r.Method == http.MethodPost:
			var body struct {
				Path string `json:"path"`
			}
			if err := decodeBody(r, &body); err != nil {
				s.failErr(w, 400, err)
				return
			}
			roots, err := s.d.Cfg.RegisterArchiveRoot(body.Path)
			if err != nil {
				s.failErr(w, 400, err)
				return
			}
			s.syncArchiveRoots()
			s.ok(w, map[string]any{"roots": roots})
		case len(segs) == 2 && segs[1] == "cleanup" && r.Method == http.MethodPost:
			removed, kept, err := s.d.Cfg.CleanupArchiveRoots()
			if err != nil {
				s.failErr(w, 400, err)
				return
			}
			s.syncArchiveRoots()
			s.ok(w, map[string]any{"removed": removed, "roots": kept})
		default:
			s.fail(w, 404, "not_found", "接口不存在")
		}
	case "import-foxmail":
		if r.Method != http.MethodPost {
			s.fail(w, 405, "method_not_allowed", "方法不允许")
			return
		}
		var body struct {
			IDs []string `json:"ids"`
		}
		if err := decodeBody(r, &body); err != nil {
			s.failErr(w, 400, err)
			return
		}
		if foxmailenv.IsWindows {
			results, report, err := s.importTasksToFoxmailWindows(body.IDs)
			if err != nil {
				s.failErr(w, 400, err)
				return
			}
			s.ok(w, map[string]any{"items": results, "report": report})
			return
		}
		results, err := s.d.Archiver.ImportTasksToFoxmail(body.IDs)
		if err != nil {
			s.failErr(w, 400, err)
			return
		}
		s.ok(w, map[string]any{"items": results})
	default:
		s.fail(w, 404, "not_found", "接口不存在")
	}
}

func (s *Server) failMaybe(w http.ResponseWriter, err error) {
	if err != nil {
		s.failErr(w, 400, err)
		return
	}
	s.ok(w, map[string]any{})
}

func (s *Server) handleVault(w http.ResponseWriter, r *http.Request, segs []string) {
	if len(segs) == 0 {
		s.fail(w, 404, "not_found", "接口不存在")
		return
	}
	switch segs[0] {
	case "state":
		if r.Method != http.MethodGet {
			s.fail(w, 405, "method_not_allowed", "方法不允许")
			return
		}
		s.ok(w, s.d.Vault.State())
	case "reveal":
		if r.Method != http.MethodPost {
			s.fail(w, 405, "method_not_allowed", "方法不允许")
			return
		}
		var body struct {
			Path string `json:"path"`
		}
		if err := decodeBody(r, &body); err != nil {
			s.failErr(w, 400, err)
			return
		}
		if err := s.d.Vault.Reveal(body.Path); err != nil {
			s.failErr(w, 400, err)
			return
		}
		s.ok(w, map[string]any{})
	case "events":
		if r.Method != http.MethodPost || len(segs) < 2 || segs[1] != "clear" {
			s.fail(w, 405, "method_not_allowed", "方法不允许")
			return
		}
		var body struct {
			Events  []map[string]any `json:"events"`
			Confirm bool             `json:"confirm"`
		}
		if err := decodeBody(r, &body); err != nil {
			s.failErr(w, 400, err)
			return
		}
		if !body.Confirm {
			s.fail(w, 400, "confirm_required", "清空操作记录需要二次确认")
			return
		}
		n, err := s.d.Vault.ClearEvents(body.Events)
		if err != nil {
			s.failErr(w, 400, err)
			return
		}
		s.ok(w, map[string]any{"cleared": n})
	case "accounts":
		if r.Method != http.MethodPost || len(segs) < 2 {
			s.fail(w, 405, "method_not_allowed", "方法不允许")
			return
		}
		switch segs[1] {
		case "archive":
			var body struct {
				Dirs []string `json:"dirs"`
			}
			if err := decodeBody(r, &body); err != nil {
				s.failErr(w, 400, err)
				return
			}
			res, err := s.d.Vault.ArchiveAccounts(body.Dirs)
			if err != nil {
				s.failErr(w, 400, err)
				return
			}
			s.ok(w, map[string]any{"items": res})
		case "restore":
			var body struct {
				Names []string `json:"names"`
			}
			if err := decodeBody(r, &body); err != nil {
				s.failErr(w, 400, err)
				return
			}
			res, err := s.d.Vault.RestoreAccounts(body.Names)
			if err != nil {
				s.failErr(w, 400, err)
				return
			}
			s.ok(w, map[string]any{"items": res})
		case "delete":
			var body struct {
				Names   []string `json:"names"`
				Confirm bool     `json:"confirm"`
			}
			if err := decodeBody(r, &body); err != nil {
				s.failErr(w, 400, err)
				return
			}
			res, err := s.d.Vault.DeleteBackups(body.Names, body.Confirm)
			if err != nil {
				s.failErr(w, 400, err)
				return
			}
			s.ok(w, map[string]any{"items": res})
		case "rename":
			var body struct {
				Name    string `json:"name"`
				NewName string `json:"new_name"`
			}
			if err := decodeBody(r, &body); err != nil {
				s.failErr(w, 400, err)
				return
			}
			newName, warnings, err := s.d.Vault.RenameBackup(body.Name, body.NewName)
			if err != nil {
				s.failErr(w, 400, err)
				return
			}
			if s.d.Push != nil {
				s.d.Push.InvalidateProfiles()
			}
			if warnings == nil {
				warnings = []string{}
			}
			s.ok(w, map[string]any{"name": newName, "warnings": warnings})
		default:
			s.fail(w, 404, "not_found", "接口不存在")
		}
	case "collect":
		if len(segs) == 1 {
			if r.Method != http.MethodPost {
				s.fail(w, 405, "method_not_allowed", "方法不允许")
				return
			}
			var body struct {
				Emails   []string `json:"emails"`
				Text     string   `json:"text"`
				Password string   `json:"password"`
				Host     string   `json:"host"`
				Port     int      `json:"port"`
				Restart  bool     `json:"restart"`
			}
			if err := decodeBody(r, &body); err != nil {
				s.failErr(w, 400, err)
				return
			}
			emails := body.Emails
			if len(emails) == 0 && strings.TrimSpace(body.Text) != "" {
				emails = splitEmails(body.Text)
			}
			view, err := s.d.Vault.StartCollect(emails, body.Password, body.Host, body.Port, body.Restart)
			body.Password = ""
			if err != nil {
				s.failErr(w, 400, err)
				return
			}
			s.ok(w, view)
			return
		}
		switch segs[1] {
		case "status":
			if r.Method != http.MethodGet {
				s.fail(w, 405, "method_not_allowed", "方法不允许")
				return
			}
			s.ok(w, s.d.Vault.CollectStatus())
		case "cancel":
			if r.Method != http.MethodPost {
				s.fail(w, 405, "method_not_allowed", "方法不允许")
				return
			}
			var body struct {
				ID string `json:"id"`
			}
			if err := decodeBody(r, &body); err != nil {
				s.failErr(w, 400, err)
				return
			}
			if err := s.d.Vault.CancelCollect(body.ID); err != nil {
				s.failErr(w, 400, err)
				return
			}
			s.ok(w, map[string]any{})
		case "resume":
			if r.Method != http.MethodPost {
				s.fail(w, 405, "method_not_allowed", "方法不允许")
				return
			}
			var body struct {
				ID       string   `json:"id"`
				Emails   []string `json:"emails"`
				Password string   `json:"password"`
			}
			if err := decodeBody(r, &body); err != nil {
				s.failErr(w, 400, err)
				return
			}
			view, err := s.d.Vault.ResumeCollect(body.ID, body.Emails, body.Password)
			body.Password = ""
			if err != nil {
				s.failErr(w, 400, err)
				return
			}
			s.ok(w, view)
		case "delete":
			if r.Method != http.MethodPost {
				s.fail(w, 405, "method_not_allowed", "方法不允许")
				return
			}
			var body struct {
				ID     string   `json:"id"`
				Emails []string `json:"emails"`
			}
			if err := decodeBody(r, &body); err != nil {
				s.failErr(w, 400, err)
				return
			}
			if err := s.d.Vault.DeleteCollectJob(body.ID, body.Emails); err != nil {
				s.failErr(w, 400, err)
				return
			}
			s.ok(w, s.d.Vault.CollectStatus())
		default:
			s.fail(w, 404, "not_found", "接口不存在")
		}
	case "foxmail":
		if r.Method != http.MethodPost || len(segs) < 2 {
			s.fail(w, 405, "method_not_allowed", "方法不允许")
			return
		}
		switch segs[1] {
		case "quit":
			ok := s.d.Vault.QuitFoxmail()
			s.resetFoxmailRunningCache()
			s.ok(w, map[string]any{"quit": ok})
		case "open":
			if err := s.d.Vault.OpenFoxmail(); err != nil {
				s.failErr(w, 400, err)
				return
			}
			s.resetFoxmailRunningCache()
			s.ok(w, map[string]any{})
		default:
			s.fail(w, 404, "not_found", "接口不存在")
		}
	default:
		s.fail(w, 404, "not_found", "接口不存在")
	}
}

func splitEmails(text string) []string {
	repl := strings.NewReplacer(",", " ", "，", " ", ";", " ", "；", " ", "、", " ", "\t", " ")
	return strings.Fields(repl.Replace(text))
}

func (s *Server) handlePush(w http.ResponseWriter, r *http.Request, segs []string) {
	if len(segs) == 0 {
		s.fail(w, 404, "not_found", "接口不存在")
		return
	}
	switch segs[0] {
	case "state":
		if r.Method != http.MethodGet {
			s.fail(w, 405, "method_not_allowed", "方法不允许")
			return
		}
		s.ok(w, s.d.Push.State())
	case "start":
		if r.Method != http.MethodPost {
			s.fail(w, 405, "method_not_allowed", "方法不允许")
			return
		}
		var body struct {
			Port     int    `json:"port"`
			Password string `json:"password"`
		}
		if err := decodeBody(r, &body); err != nil {
			s.failErr(w, 400, err)
			return
		}
		port, err := s.d.Push.Start(body.Port, body.Password)
		if err != nil {
			s.failErr(w, 400, err)
			return
		}
		s.ok(w, map[string]any{"port": port})
	case "stop":
		if r.Method != http.MethodPost {
			s.fail(w, 405, "method_not_allowed", "方法不允许")
			return
		}
		if err := s.d.Push.Stop(); err != nil {
			s.failErr(w, 500, err)
			return
		}
		s.ok(w, map[string]any{})
	case "ingest":
		if r.Method != http.MethodPost {
			s.fail(w, 405, "method_not_allowed", "方法不允许")
			return
		}
		var body struct {
			Accounts []string `json:"accounts"`
			Port     int      `json:"port"`
			Password string   `json:"password"`
		}
		if err := decodeBody(r, &body); err != nil {
			s.failErr(w, 400, err)
			return
		}
		var (
			report *vault.IngestReport
			err    error
		)
		switch {
		case foxmailenv.IsMac:
			report, err = s.d.Vault.BatchIngestMac(body.Accounts)
		case foxmailenv.IsWindows:
			pwd := strings.TrimSpace(body.Password)
			if pwd == "" {
				pwd = foxmailenv.WindowsIngestPassword
			}
			actualPort := body.Port
			running, curPort, curPwd := s.d.Push.Status()
			if running {
				pwd = curPwd
				actualPort = curPort
			}
			if pwd != foxmailenv.WindowsIngestPassword {
				s.fail(w, 400, "error", "Windows 自动批量灌入仅支持默认本机口令 foxmail，请将口令改回 foxmail 后重试，或使用手动灌入")
				return
			}
			if actualPort <= 0 {
				actualPort = 143
			}
			if !running {
				port, startErr := s.d.Push.Start(actualPort, pwd)
				if startErr != nil {
					s.failErr(w, 400, startErr)
					return
				}
				actualPort = port
			}
			report, err = s.d.Vault.BatchIngestWindows(body.Accounts, actualPort)
		default:
			s.fail(w, 400, "error", "当前平台不支持自动批量灌入")
			return
		}
		if err != nil {
			s.failErr(w, 400, err)
			return
		}
		if report != nil {
			s.d.Push.SetLastIngestReport(report)
		}
		if report != nil && report.Created > 0 {
			s.d.Push.AddLog(fmt.Sprintf("自动批量灌入完成：新建 %d 个，跳过 %d 个，失败 %d 个", report.Created, report.Skipped, report.Failed))
		}
		s.ok(w, report)
	default:
		s.fail(w, 404, "not_found", "接口不存在")
	}
}

func (s *Server) ensurePushForWindowsImport() (int, error) {
	running, port, pwd := s.d.Push.Status()
	if running {
		if pwd != foxmailenv.WindowsIngestPassword {
			return 0, fmt.Errorf("本机只读 IMAP 服务口令不是 %s，请先在「灌入 Foxmail」页改回默认口令并重启服务", foxmailenv.WindowsIngestPassword)
		}
		return port, nil
	}
	port, err := s.d.Push.Start(143, foxmailenv.WindowsIngestPassword)
	if err == nil {
		return port, nil
	}
	// 默认 143 被占用时改用系统分配的本地空闲端口，账号模板会写入实际端口。
	ln, listenErr := net.Listen("tcp", "127.0.0.1:0")
	if listenErr != nil {
		return 0, err
	}
	freePort := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	if fallbackPort, fallbackErr := s.d.Push.Start(freePort, foxmailenv.WindowsIngestPassword); fallbackErr == nil {
		return fallbackPort, nil
	}
	return 0, err
}

func (s *Server) importTasksToFoxmailWindows(ids []string) ([]map[string]any, *vault.IngestReport, error) {
	if len(ids) == 0 {
		return nil, nil, errors.New("没有选中归档任务")
	}
	backupDir := strings.TrimSpace(s.d.Vault.BackupDir())
	if backupDir == "" {
		return nil, nil, errors.New("还没有设置备份库目录，请先在「设置」中填写备份库目录")
	}
	items, err := s.d.Archiver.EnsureFoxmailProfiles(ids, backupDir)
	if err != nil {
		return nil, nil, err
	}
	dirs := make([]string, 0, len(items))
	for _, item := range items {
		if dir, _ := item["dir"].(string); dir != "" {
			dirs = append(dirs, dir)
		}
	}
	s.d.Vault.InvalidatePaths(dirs...)
	accounts := make([]string, 0, len(items))
	for _, item := range items {
		dir, _ := item["dir"].(string)
		name := filepath.Base(dir)
		if name == "" || name == "." || name == string(filepath.Separator) {
			return items, nil, errors.New("生成的归档账号目录名不合法")
		}
		accounts = append(accounts, name)
	}
	port, err := s.ensurePushForWindowsImport()
	if err != nil {
		return items, nil, err
	}
	report, err := s.d.Vault.BatchIngestWindows(accounts, port)
	if err != nil {
		return items, nil, err
	}
	if report != nil {
		s.d.Push.SetLastIngestReport(report)
		if report.Created > 0 {
			s.d.Push.AddLog(fmt.Sprintf("归档记录导入 Foxmail 完成：新建 %d 个，跳过 %d 个，失败 %d 个", report.Created, report.Skipped, report.Failed))
		}
	}
	succeeded := map[string]bool{}
	if report != nil {
		for _, ri := range report.Items {
			if ri.Status == "created" || ri.Status == "skipped" {
				succeeded[strings.ToLower(ri.Name)] = true
			}
		}
	}
	now := store.NowStr()
	changed := false
	for _, item := range items {
		id, _ := item["task_id"].(string)
		dir, _ := item["dir"].(string)
		mails, _ := item["mails"].(int)
		if id == "" || dir == "" || !succeeded[strings.ToLower(filepath.Base(dir))] {
			continue
		}
		if err := s.d.Store.UpdateTask(id, map[string]any{
			"foxmail_profile": dir, "foxmail_time": now, "foxmail_mails": mails,
		}); err == nil {
			changed = true
		}
	}
	if changed && s.d.Bus != nil {
		s.d.Bus.Publish("task-updated")
	}
	return items, report, nil
}

func fileExists(p string) bool {
	if strings.TrimSpace(p) == "" {
		return false
	}
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}
