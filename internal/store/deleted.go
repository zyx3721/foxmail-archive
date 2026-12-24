package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

func archivePathKey(p string) string {
	p = filepath.Clean(strings.TrimSpace(p))
	if runtime.GOOS == "windows" {
		p = strings.ToLower(p)
	}
	return p
}

// DeletedArchive describes a deleted task record whose zip was kept and can be restored manually.
type DeletedArchive struct {
	ID          string `json:"id"`
	Mailbox     string `json:"mailbox"`
	ZipPath     string `json:"zip_path"`
	ArchiveDir  string `json:"archive_dir"`
	CreateTime  string `json:"create_time"`
	StartTime   string `json:"start_time"`
	EndTime     string `json:"end_time"`
	DeletedAt   string `json:"deleted_at"`
	FolderCount int    `json:"folder_count"`
	MailCount   int    `json:"mail_count"`
	TotalSize   int64  `json:"total_size"`
	Missing     bool   `json:"missing"`
}

// RestoreFailure reports one deleted archive that could not be restored.
type RestoreFailure struct {
	ID    string `json:"id"`
	Error string `json:"error"`
}

func deletedArchiveAvailable(zipPath string) bool {
	zipPath = strings.TrimSpace(zipPath)
	if zipPath == "" {
		return false
	}
	st, err := os.Stat(zipPath)
	return err == nil && !st.IsDir()
}

func queryFoldersTx(tx *sql.Tx, taskID string) ([]FolderProgress, error) {
	rows, err := tx.Query(`SELECT task_id, raw, COALESCE(display,''), COALESCE(mail_total,0), COALESCE(mail_done,0),
		COALESCE(size_total,0), COALESCE(size_done,0), COALESCE(seq,0) FROM task_folders WHERE task_id=? ORDER BY seq, rowid`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []FolderProgress{}
	for rows.Next() {
		var f FolderProgress
		if err := rows.Scan(&f.TaskID, &f.Raw, &f.Display, &f.MailTotal, &f.MailDone, &f.SizeTotal, &f.SizeDone, &f.Seq); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func queryRetriesTx(tx *sql.Tx, taskID string) ([]RetryRow, error) {
	rows, err := tx.Query(`SELECT id, task_id, COALESCE(at,''), COALESCE(kind,''), COALESCE(target,''), COALESCE(attempt,0),
		COALESCE(total,0), COALESCE(message,''), COALESCE(result,'') FROM retries WHERE task_id=? ORDER BY id ASC`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []RetryRow{}
	for rows.Next() {
		var r RetryRow
		if err := rows.Scan(&r.ID, &r.TaskID, &r.At, &r.Kind, &r.Target, &r.Attempt, &r.Total, &r.Message, &r.Result); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// DeleteTaskKeepArchive snapshots a task (folders and retries included) into deleted_archives,
// then removes the active task rows. The archive zip stays on disk and is skipped by root scans
// until the record is restored manually.
func (s *Store) DeleteTaskKeepArchive(id string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	row := tx.QueryRow(`SELECT `+taskCols+` FROM tasks WHERE id=?`, id)
	t, err := scanTask(row)
	if errors.Is(err, sql.ErrNoRows) {
		return errors.New("任务不存在")
	}
	if err != nil {
		return err
	}
	if strings.TrimSpace(t.ZipPath) == "" {
		return errors.New("任务没有归档 zip，无法移入恢复列表")
	}
	folders, err := queryFoldersTx(tx, id)
	if err != nil {
		return err
	}
	retries, err := queryRetriesTx(tx, id)
	if err != nil {
		return err
	}
	taskJSON, err := json.Marshal(t)
	if err != nil {
		return err
	}
	foldersJSON, err := json.Marshal(folders)
	if err != nil {
		return err
	}
	retriesJSON, err := json.Marshal(retries)
	if err != nil {
		return err
	}
	_, err = tx.Exec(
		`INSERT OR REPLACE INTO deleted_archives(id, mailbox, zip_path, archive_dir, create_time, deleted_at, task_json, folders_json, retries_json)
		 VALUES(?,?,?,?,?,?,?,?,?)`,
		id, t.Mailbox, filepath.Clean(t.ZipPath), t.ArchiveDir, t.CreateTime, NowStr(), string(taskJSON), string(foldersJSON), string(retriesJSON),
	)
	if err != nil {
		return err
	}
	for _, q := range []string{`DELETE FROM task_folders WHERE task_id=?`, `DELETE FROM retries WHERE task_id=?`, `DELETE FROM tasks WHERE id=?`} {
		if _, err := tx.Exec(q, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ListDeletedArchives returns deleted task snapshots that can be restored manually.
func (s *Store) ListDeletedArchives() ([]DeletedArchive, error) {
	rows, err := s.db.Query(`SELECT id, task_json, deleted_at FROM deleted_archives ORDER BY deleted_at DESC, rowid DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DeletedArchive{}
	for rows.Next() {
		var id, taskJSON, deletedAt string
		if err := rows.Scan(&id, &taskJSON, &deletedAt); err != nil {
			return nil, err
		}
		var t Task
		if err := json.Unmarshal([]byte(taskJSON), &t); err != nil {
			continue
		}
		out = append(out, DeletedArchive{
			ID: id, Mailbox: t.Mailbox, ZipPath: t.ZipPath, ArchiveDir: t.ArchiveDir,
			CreateTime: t.CreateTime, StartTime: t.StartTime, EndTime: t.EndTime,
			DeletedAt: deletedAt, FolderCount: t.FolderCount, MailCount: t.MailCount,
			TotalSize: t.TotalSize, Missing: !deletedArchiveAvailable(t.ZipPath),
		})
	}
	return out, rows.Err()
}

// RestoreDeletedArchives restores the selected deleted archive snapshots back into tasks/task_folders/retries.
func (s *Store) RestoreDeletedArchives(ids []string) (int, []RestoreFailure, error) {
	failures := []RestoreFailure{}
	restored := 0
	seen := map[string]bool{}
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		var taskJSON, foldersJSON, retriesJSON string
		err := s.db.QueryRow(
			`SELECT task_json, COALESCE(folders_json,'[]'), COALESCE(retries_json,'[]') FROM deleted_archives WHERE id=?`, id,
		).Scan(&taskJSON, &foldersJSON, &retriesJSON)
		if errors.Is(err, sql.ErrNoRows) {
			failures = append(failures, RestoreFailure{ID: id, Error: "记录不存在，可能已恢复"})
			continue
		}
		if err != nil {
			failures = append(failures, RestoreFailure{ID: id, Error: err.Error()})
			continue
		}
		var t Task
		if err := json.Unmarshal([]byte(taskJSON), &t); err != nil {
			failures = append(failures, RestoreFailure{ID: id, Error: "记录数据损坏，无法恢复"})
			continue
		}
		if t.ID == "" {
			t.ID = id
		}
		if !deletedArchiveAvailable(t.ZipPath) {
			failures = append(failures, RestoreFailure{ID: id, Error: "归档 zip 已不存在，无法恢复"})
			continue
		}
		var folders []FolderProgress
		if err := json.Unmarshal([]byte(foldersJSON), &folders); err != nil {
			failures = append(failures, RestoreFailure{ID: id, Error: "文件夹记录损坏，无法恢复"})
			continue
		}
		var retries []RetryRow
		if err := json.Unmarshal([]byte(retriesJSON), &retries); err != nil {
			retries = nil
		}
		if err := s.restoreDeletedArchive(id, &t, folders, retries); err != nil {
			failures = append(failures, RestoreFailure{ID: id, Error: err.Error()})
			continue
		}
		if len(folders) == 0 {
			if st, e := os.Stat(t.ZipPath); e == nil && !st.IsDir() {
				s.hydrateRootTask(t.ID, t.ZipPath, st.Size())
			}
		}
		restored++
	}
	return restored, failures, nil
}

func (s *Store) restoreDeletedArchive(deletedID string, t *Task, folders []FolderProgress, retries []RetryRow) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var existing string
	err = tx.QueryRow(`SELECT id FROM tasks WHERE id=? OR (zip_path IS NOT NULL AND zip_path=? AND TRIM(zip_path) != '') LIMIT 1`, t.ID, filepath.Clean(t.ZipPath)).Scan(&existing)
	if err == nil {
		if _, err := tx.Exec(`DELETE FROM deleted_archives WHERE id=?`, deletedID); err != nil {
			return err
		}
		return tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	_, err = tx.Exec(`INSERT INTO tasks(id, mailbox, imap_host, imap_port, status, folder_count, mail_count,
		done_count, fail_count, total_size, current_folder, archive_dir, folders, zip_path, error_msg, retry_count,
		done_size, est_size, foxmail_profile, foxmail_time, foxmail_mails, create_time, start_time, end_time)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		t.ID, t.Mailbox, t.ImapHost, t.ImapPort, t.Status, t.FolderCount, t.MailCount,
		t.DoneCount, t.FailCount, t.TotalSize, t.CurrentFolder, t.ArchiveDir, t.FoldersJSON, t.ZipPath, t.ErrorMsg, t.RetryCount,
		t.DoneSize, t.EstSize, t.FoxmailProfile, t.FoxmailTime, t.FoxmailMails, t.CreateTime, t.StartTime, t.EndTime)
	if err != nil {
		return err
	}
	for _, f := range folders {
		if _, err := tx.Exec(
			`INSERT OR REPLACE INTO task_folders(task_id, raw, display, mail_total, mail_done, size_total, size_done, seq)
			 VALUES(?,?,?,?,?,?,?,?)`,
			t.ID, f.Raw, f.Display, f.MailTotal, f.MailDone, f.SizeTotal, f.SizeDone, f.Seq,
		); err != nil {
			return err
		}
	}
	for _, r := range retries {
		if _, err := tx.Exec(
			`INSERT INTO retries(task_id, at, kind, target, attempt, total, message, result) VALUES(?,?,?,?,?,?,?,?)`,
			t.ID, r.At, r.Kind, r.Target, r.Attempt, r.Total, r.Message, r.Result,
		); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`DELETE FROM deleted_archives WHERE id=?`, deletedID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) loadDeletedArchivePaths() map[string]bool {
	out := map[string]bool{}
	if s == nil || s.db == nil {
		return out
	}
	rows, err := s.db.Query(`SELECT zip_path FROM deleted_archives WHERE zip_path IS NOT NULL AND TRIM(zip_path) != ''`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var p string
		if rows.Scan(&p) == nil && strings.TrimSpace(p) != "" {
			out[archivePathKey(p)] = true
		}
	}
	return out
}
