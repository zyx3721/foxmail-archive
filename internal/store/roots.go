package store

import (
	"archive/zip"
	"crypto/sha1"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

const catalogSchema = `
CREATE TABLE IF NOT EXISTS archives (
    id         TEXT PRIMARY KEY,
    mailbox    TEXT,
    zip_path   TEXT UNIQUE,
    zip_size   INTEGER,
    updated_at TEXT
)`

// SyncArchiveRoots scans registered archive roots for zip archives, records them
// in each root's catalog.db and inserts synthetic root_<sha1> tasks for archives
// not already represented by a task. It returns the number of synthetic tasks added.
func (s *Store) SyncArchiveRoots(roots []string) (int, error) {
	if s == nil {
		return 0, nil
	}
	s.rootsMu.Lock()
	defer s.rootsMu.Unlock()
	deleted := s.loadDeletedArchivePaths()
	added := 0
	for _, raw := range roots {
		root := strings.TrimSpace(raw)
		if root == "" {
			continue
		}
		root = filepath.Clean(root)
		st, err := os.Stat(root)
		if err != nil || !st.IsDir() {
			continue
		}
		n, err := s.syncArchiveRoot(root, deleted)
		if err != nil {
			if s.logger != nil {
				s.logger.Warnf("[归档根] 扫描 %s 失败：%v", root, err)
			}
			continue
		}
		added += n
	}
	return added, nil
}

func (s *Store) syncArchiveRoot(root string, deleted map[string]bool) (int, error) {
	catalogPath := filepath.Join(root, "catalog.db")
	catalog, err := sql.Open("sqlite", catalogPath)
	if err == nil {
		catalog.SetMaxOpenConns(1)
		_, _ = catalog.Exec(`PRAGMA busy_timeout=30000`)
		if _, e := catalog.Exec(catalogSchema); e != nil {
			_ = catalog.Close()
			catalog = nil
			err = e
		}
	}
	if catalog != nil {
		defer catalog.Close()
	} else if s.logger != nil {
		s.logger.Warnf("[归档根] 写入 catalog.db 失败（仍继续扫描）：%s：%v", catalogPath, err)
	}

	added := 0
	walkErr := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		name := d.Name()
		if !strings.EqualFold(filepath.Ext(name), ".zip") || strings.HasSuffix(name, "_平铺.zip") {
			// 兼容旧版本生成的平铺包，避免被重复登记为归档。
			return nil
		}
		abs, err := filepath.Abs(p)
		if err != nil {
			return nil
		}
		abs = filepath.Clean(abs)
		if deleted[archivePathKey(abs)] {
			return nil
		}
		st, err := os.Stat(abs)
		if err != nil || st.IsDir() {
			return nil
		}
		sum := sha1.Sum([]byte(abs))
		id := "root_" + hex.EncodeToString(sum[:])
		mailbox := filepath.Base(filepath.Dir(abs))
		updated := time.Now().Format("2006-01-02 15:04:05")
		if catalog != nil {
			_, _ = catalog.Exec(
				`INSERT OR REPLACE INTO archives(id, mailbox, zip_path, zip_size, updated_at) VALUES(?,?,?,?,?)`,
				id, mailbox, abs, st.Size(), updated,
			)
		}
		var existing string
		err = s.db.QueryRow(`SELECT id FROM tasks WHERE zip_path=? LIMIT 1`, abs).Scan(&existing)
		if err == nil {
			if strings.HasPrefix(existing, "root_") {
				var folderCount, mailCount int
				var totalSize int64
				_ = s.db.QueryRow(`SELECT COALESCE(folder_count,0), COALESCE(mail_count,0), COALESCE(total_size,0) FROM tasks WHERE id=?`, existing).
					Scan(&folderCount, &mailCount, &totalSize)
				if (folderCount == 0 && mailCount == 0) || totalSize != st.Size() {
					s.hydrateRootTask(existing, abs, st.Size())
				}
			}
			return nil
		}
		if err != sql.ErrNoRows {
			return nil
		}
		_, err = s.db.Exec(
			`INSERT OR IGNORE INTO tasks(id, mailbox, imap_host, imap_port, status, zip_path, archive_dir, create_time)
			 VALUES(?,?,?,?,?,?,?,?)`,
			id, mailbox, "", 0, StatusSuccess, abs, root, st.ModTime().Format("2006-01-02 15:04:05"),
		)
		if err == nil {
			added++
			s.hydrateRootTask(id, abs, st.Size())
		}
		return nil
	})
	return added, walkErr
}

func structureFolderCount(zipPath string) int {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return 0
	}
	defer zr.Close()
	for _, f := range zr.File {
		if !strings.EqualFold(path.Base(strings.ReplaceAll(f.Name, "\\", "/")), "归档结构.json") {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return 0
		}
		data, _ := io.ReadAll(io.LimitReader(rc, 2*1024*1024))
		_ = rc.Close()
		var payload struct {
			Folders []struct {
				Raw   string `json:"raw"`
				Mails int    `json:"mails"`
			} `json:"folders"`
		}
		if json.Unmarshal(data, &payload) == nil {
			return len(payload.Folders)
		}
		return 0
	}
	return 0
}

// hydrateRootTask fills archive metadata for a synthetic root_<sha1> task from its zip manifest
// so restored records show folder/message counts, sizes and per-folder progress like real tasks.
func (s *Store) hydrateRootTask(taskID, zipPath string, zipSize int64) {
	m, err := GetManifest(zipPath)
	if err != nil || m == nil {
		return
	}
	folderCount := len(m.Folders)
	if n := structureFolderCount(zipPath); n > folderCount {
		folderCount = n
	}
	type folderRow struct {
		path  string
		mails int
		size  int64
	}
	rows := make([]folderRow, 0, len(m.Folders))
	var downloadedSize int64
	for _, f := range m.Folders {
		var fsize int64
		for _, mm := range f.Mails {
			fsize += mm.Size
		}
		downloadedSize += fsize
		rows = append(rows, folderRow{path: f.Path, mails: f.Count, size: fsize})
	}
	tx, err := s.db.Begin()
	if err != nil {
		return
	}
	defer tx.Rollback()
	if _, err := tx.Exec(
		`UPDATE tasks SET folder_count=?, mail_count=?, done_count=?, fail_count=0, total_size=?, done_size=?,
		 est_size=0, error_msg='', current_folder='' WHERE id=?`,
		folderCount, m.Total, m.Total, zipSize, downloadedSize, taskID,
	); err != nil {
		return
	}
	if _, err := tx.Exec(`DELETE FROM task_folders WHERE task_id=?`, taskID); err != nil {
		return
	}
	for i, r := range rows {
		if _, err := tx.Exec(
			`INSERT OR REPLACE INTO task_folders(task_id, raw, display, mail_total, mail_done, size_total, size_done, seq)
			 VALUES(?,?,?,?,?,?,?,?)`,
			taskID, r.path, r.path, r.mails, r.mails, r.size, r.size, i+1,
		); err != nil {
			return
		}
	}
	_ = tx.Commit()
}
