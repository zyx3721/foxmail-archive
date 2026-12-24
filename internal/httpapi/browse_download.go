package httpapi

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"foxmail-archive/internal/foxmailenv"
	"foxmail-archive/internal/mailparse"
	"foxmail-archive/internal/store"
)

type browseDownloadItem struct {
	TaskID string `json:"task_id"`
	Folder string `json:"folder"`
	Name   string `json:"name"`
}

type resolvedMailEntry struct {
	task *store.Task
	file *zip.File
	rel  string
}

type zipSession struct {
	zr    *zip.ReadCloser
	byRel map[string]*zip.File
}

func openZipSession(path string) (*zipSession, error) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return nil, err
	}
	byRel := make(map[string]*zip.File, len(zr.File))
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		rel := strings.TrimPrefix(strings.ReplaceAll(f.Name, "\\", "/"), "/")
		if rel != "" {
			byRel[rel] = f
		}
	}
	return &zipSession{zr: zr, byRel: byRel}, nil
}

func (z *zipSession) match(folder, name string) (*zip.File, string, error) {
	norm := strings.TrimSpace(strings.ReplaceAll(name, "\\", "/"))
	if strings.Contains(norm, "/") {
		rel := strings.TrimPrefix(norm, "/")
		if f := z.byRel[rel]; f != nil {
			return f, rel, nil
		}
	}
	return store.MatchZipEntryFile(z.zr.File, folder, name)
}

// handleBrowsePickFolder opens the native folder picker on the host machine.
func (s *Server) handleBrowsePickFolder(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Title string `json:"title"`
	}
	if err := decodeBody(r, &body); err != nil {
		s.failErr(w, 400, err)
		return
	}
	title := strings.TrimSpace(body.Title)
	if title == "" {
		title = "选择邮件下载文件夹"
	}
	dir, err := foxmailenv.PickFolder(title)
	if err != nil {
		if errors.Is(err, foxmailenv.ErrPickFolderCancelled) {
			s.ok(w, map[string]any{"path": "", "canceled": true})
			return
		}
		s.failErr(w, 400, err)
		return
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		s.failErr(w, 400, fmt.Errorf("文件夹路径不正确：%w", err))
		return
	}
	if st, err := os.Stat(abs); err != nil || !st.IsDir() {
		s.fail(w, 400, "bad_dir", "所选路径不是可用文件夹："+abs)
		return
	}
	s.ok(w, map[string]any{"path": abs, "canceled": false})
}

// handleBrowseDownload saves selected search-result mails either directly into dest_dir
// as .eml files or, when dest_dir is omitted, streams them as one zip download.
func (s *Server) handleBrowseDownload(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Items   []browseDownloadItem `json:"items"`
		DestDir string               `json:"dest_dir"`
	}
	if r.Body == nil {
		s.fail(w, 400, "empty_body", "请求体为空")
		return
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		s.failErr(w, 400, fmt.Errorf("请求 JSON 格式不正确：%w", err))
		return
	}
	if len(body.Items) == 0 {
		s.fail(w, 400, "empty_selection", "请先勾选要下载的邮件")
		return
	}

	seen := map[string]bool{}
	items := make([]browseDownloadItem, 0, len(body.Items))
	for _, it := range body.Items {
		it.TaskID = strings.TrimSpace(it.TaskID)
		it.Folder = strings.TrimSpace(it.Folder)
		it.Name = strings.TrimSpace(it.Name)
		if it.TaskID == "" || it.Name == "" {
			s.fail(w, 400, "bad_item", "邮件参数不完整，请刷新页面后重试")
			return
		}
		key := it.TaskID + "\x00" + it.Folder + "\x00" + it.Name
		if seen[key] {
			continue
		}
		seen[key] = true
		items = append(items, it)
	}

	destDir := strings.TrimSpace(body.DestDir)
	if destDir != "" {
		abs, err := filepath.Abs(destDir)
		if err != nil {
			s.failErr(w, 400, fmt.Errorf("下载目录不正确：%w", err))
			return
		}
		if st, err := os.Stat(abs); err != nil || !st.IsDir() {
			s.fail(w, 400, "bad_dir", "下载目录不存在或不是文件夹："+abs)
			return
		}
		destDir = abs
	}

	readers := map[string]*zipSession{}
	tasks := map[string]*store.Task{}
	defer func() {
		for _, zs := range readers {
			_ = zs.zr.Close()
		}
	}()

	resolved := make([]resolvedMailEntry, 0, len(items))
	for _, it := range items {
		task, ok := tasks[it.TaskID]
		if !ok {
			t, err := s.d.Store.GetTask(it.TaskID)
			if err != nil || t == nil {
				s.fail(w, 404, "not_found", "归档任务不存在："+it.TaskID)
				return
			}
			if strings.TrimSpace(t.ZipPath) == "" {
				s.fail(w, 404, "no_zip", "该任务没有归档文件："+t.Mailbox)
				return
			}
			if st, err := os.Stat(t.ZipPath); err != nil || st.IsDir() {
				s.fail(w, 404, "no_zip", "归档文件已不在磁盘上："+t.Mailbox)
				return
			}
			tasks[it.TaskID] = t
			task = t
		}
		zs, ok := readers[it.TaskID]
		if !ok {
			z, err := openZipSession(task.ZipPath)
			if err != nil {
				s.failErr(w, 400, fmt.Errorf("打开归档包失败：%w", err))
				return
			}
			readers[it.TaskID] = z
			zs = z
		}
		file, rel, err := zs.match(it.Folder, it.Name)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				s.fail(w, 404, "not_found", "归档包里找不到所选邮件（归档包可能已变化，请重新搜索）")
				return
			}
			s.failErr(w, 400, err)
			return
		}
		resolved = append(resolved, resolvedMailEntry{task: task, file: file, rel: rel})
	}

	if destDir != "" {
		s.saveResolvedMailsToDir(w, destDir, resolved)
		return
	}
	s.streamResolvedMailsAsZip(w, resolved)
}

func uniqueDirFileName(base, dir string, used map[string]bool) string {
	base = strings.TrimSpace(base)
	if base == "" || base == "." || base == "/" {
		base = "未命名.eml"
	}
	ext := path.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	candidate := base
	for n := 2; ; n++ {
		key := strings.ToLower(candidate)
		if !used[key] {
			if _, err := os.Stat(filepath.Join(dir, candidate)); err != nil {
				used[key] = true
				return candidate
			}
		}
		candidate = fmt.Sprintf("%s(%d)%s", stem, n, ext)
	}
}

func (s *Server) saveResolvedMailsToDir(w http.ResponseWriter, destDir string, resolved []resolvedMailEntry) {
	used := map[string]bool{}
	for _, e := range resolved {
		base := path.Base(strings.ReplaceAll(e.rel, "\\", "/"))
		outName := uniqueDirFileName(base, destDir, used)
		target := filepath.Join(destDir, outName)

		rc, err := e.file.Open()
		if err != nil {
			s.fail(w, 500, "save_failed", fmt.Sprintf("读取邮件失败：%v", err))
			return
		}
		tmp, err := os.CreateTemp(destDir, ".mail-export-*.part")
		if err != nil {
			_ = rc.Close()
			s.fail(w, 500, "save_failed", fmt.Sprintf("写入下载目录失败：%v", err))
			return
		}
		tmpName := tmp.Name()
		_, copyErr := io.Copy(tmp, rc)
		closeErr := tmp.Close()
		_ = rc.Close()
		if copyErr != nil || closeErr != nil {
			_ = os.Remove(tmpName)
			msg := copyErr
			if msg == nil {
				msg = closeErr
			}
			s.fail(w, 500, "save_failed", fmt.Sprintf("写入邮件失败：%v", msg))
			return
		}
		if err := os.Rename(tmpName, target); err != nil {
			_ = os.Remove(tmpName)
			s.fail(w, 500, "save_failed", fmt.Sprintf("保存邮件失败：%v", err))
			return
		}
	}
	s.ok(w, map[string]any{"saved": len(resolved), "dir": destDir})
}

func (s *Server) streamResolvedMailsAsZip(w http.ResponseWriter, resolved []resolvedMailEntry) {
	used := map[string]bool{}
	outNames := make([]string, len(resolved))
	for i, e := range resolved {
		dir := mailparse.SafeFilename(e.task.Mailbox, 80)
		if dir == "" {
			dir = "unknown"
		}
		rel := strings.TrimPrefix(path.Clean("/"+strings.ReplaceAll(e.rel, "\\", "/")), "/")
		if rel == "" || rel == "." || rel == ".." || strings.HasPrefix(rel, "../") {
			rel = path.Base(strings.ReplaceAll(e.rel, "\\", "/"))
		}
		name := dir + "/" + rel
		if used[name] {
			ext := path.Ext(name)
			stem := strings.TrimSuffix(name, ext)
			n := 2
			for used[fmt.Sprintf("%s(%d)%s", stem, n, ext)] {
				n++
			}
			name = fmt.Sprintf("%s(%d)%s", stem, n, ext)
		}
		used[name] = true
		outNames[i] = name
	}

	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape("邮件导出_"+time.Now().Format("20060102_150405")+".zip"))
	w.WriteHeader(http.StatusOK)
	zw := zip.NewWriter(w)
	for i, e := range resolved {
		rc, err := e.file.Open()
		if err != nil {
			continue
		}
		header := &zip.FileHeader{Name: outNames[i], Method: zip.Deflate}
		if e.file.UncompressedSize64 >= 1024*1024 {
			header.Method = zip.Store
		}
		out, err := zw.CreateHeader(header)
		if err != nil {
			_ = rc.Close()
			_ = zw.Close()
			return
		}
		_, copyErr := io.Copy(out, rc)
		_ = rc.Close()
		if copyErr != nil {
			_ = zw.Close()
			return
		}
	}
	_ = zw.Close()
}
