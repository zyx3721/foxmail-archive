package store

import (
	"crypto/sha1"
	"database/sql"
	"encoding/hex"
	"io/fs"
	"os"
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
		n, err := s.syncArchiveRoot(root)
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

func (s *Store) syncArchiveRoot(root string) (int, error) {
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
		}
		return nil
	})
	return added, walkErr
}
