// Package store owns the SQLite task database (legacy-compatible) and the search index.
package store

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"

	"foxmail-archive/internal/logx"
)

const schema = `
CREATE TABLE IF NOT EXISTS tasks (
    id             TEXT PRIMARY KEY,
    mailbox        TEXT NOT NULL,
    imap_host      TEXT NOT NULL,
    imap_port      INTEGER NOT NULL,
    status         TEXT NOT NULL DEFAULT '0',
    folder_count   INTEGER DEFAULT 0,
    mail_count     INTEGER DEFAULT 0,
    done_count     INTEGER DEFAULT 0,
    fail_count     INTEGER DEFAULT 0,
    total_size     INTEGER DEFAULT 0,
    current_folder TEXT,
    archive_dir    TEXT,
    folders        TEXT,
    zip_path       TEXT,
    error_msg      TEXT,
    retry_count    INTEGER DEFAULT 0,
    done_size      INTEGER DEFAULT 0,
    est_size       INTEGER DEFAULT 0,
    foxmail_profile TEXT,
    foxmail_time   TEXT,
    foxmail_mails  INTEGER DEFAULT 0,
    create_time    TEXT,
    start_time     TEXT,
    end_time       TEXT
);
CREATE INDEX IF NOT EXISTS idx_tasks_mailbox ON tasks(mailbox);
CREATE INDEX IF NOT EXISTS idx_tasks_create ON tasks(create_time DESC);
CREATE TABLE IF NOT EXISTS retries (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    task_id    TEXT NOT NULL,
    at         TEXT NOT NULL,
    kind       TEXT NOT NULL,
    target     TEXT,
    attempt    INTEGER,
    total      INTEGER,
    message    TEXT,
    result     TEXT
);
CREATE INDEX IF NOT EXISTS idx_retries_task ON retries(task_id, id);
CREATE TABLE IF NOT EXISTS task_folders (
    task_id    TEXT NOT NULL,
    raw        TEXT NOT NULL,
    display    TEXT,
    mail_total INTEGER DEFAULT 0,
    mail_done  INTEGER DEFAULT 0,
    size_total INTEGER DEFAULT 0,
    size_done  INTEGER DEFAULT 0,
    seq        INTEGER DEFAULT 0,
    PRIMARY KEY (task_id, raw)
);
CREATE INDEX IF NOT EXISTS idx_task_folders ON task_folders(task_id, seq);
CREATE TABLE IF NOT EXISTS schema_migrations (
    version     INTEGER PRIMARY KEY,
    applied_at  TEXT NOT NULL,
    description TEXT
);
CREATE TABLE IF NOT EXISTS deleted_archives (
    id           TEXT PRIMARY KEY,
    mailbox      TEXT,
    zip_path     TEXT,
    archive_dir  TEXT,
    create_time  TEXT,
    deleted_at   TEXT NOT NULL,
    task_json    TEXT NOT NULL,
    folders_json TEXT NOT NULL DEFAULT '[]',
    retries_json TEXT NOT NULL DEFAULT '[]'
);
CREATE INDEX IF NOT EXISTS idx_deleted_archives_deleted ON deleted_archives(deleted_at DESC);
`

// Task status values are shared with the Python version.
const (
	StatusWait      = "0"
	StatusRunning   = "1"
	StatusSuccess   = "2"
	StatusFail      = "3"
	StatusPaused    = "4"
	StatusCancelled = "5"
)

// InterruptedErrorMsg is shown when the service stops or restarts mid-task.
const InterruptedErrorMsg = "服务已停止或重启，任务已中断；已下载的邮件已保留，点击「继续」重新输入密码可接着下载，完成后才会生成归档包"

var StatusText = map[string]string{
	StatusWait:      "排队中",
	StatusRunning:   "归档中",
	StatusSuccess:   "已完成",
	StatusFail:      "失败",
	StatusPaused:    "已暂停",
	StatusCancelled: "已取消",
}

type Task struct {
	ID             string `json:"id"`
	Mailbox        string `json:"mailbox"`
	ImapHost       string `json:"imap_host"`
	ImapPort       int    `json:"imap_port"`
	Status         string `json:"status"`
	FolderCount    int    `json:"folder_count"`
	MailCount      int    `json:"mail_count"`
	DoneCount      int    `json:"done_count"`
	FailCount      int    `json:"fail_count"`
	TotalSize      int64  `json:"total_size"`
	CurrentFolder  string `json:"current_folder"`
	ArchiveDir     string `json:"archive_dir"`
	FoldersJSON    string `json:"folders"`
	ZipPath        string `json:"zip_path"`
	ErrorMsg       string `json:"error_msg"`
	RetryCount     int    `json:"retry_count"`
	DoneSize       int64  `json:"done_size"`
	EstSize        int64  `json:"est_size"`
	FoxmailProfile string `json:"foxmail_profile"`
	FoxmailTime    string `json:"foxmail_time"`
	FoxmailMails   int    `json:"foxmail_mails"`
	CreateTime     string `json:"create_time"`
	StartTime      string `json:"start_time"`
	EndTime        string `json:"end_time"`
}

type FolderTotal struct {
	Raw       string
	Display   string
	MailTotal int
	SizeTotal int64
	Seq       int
}

type FolderProgress struct {
	TaskID    string `json:"task_id"`
	Raw       string `json:"raw"`
	Display   string `json:"display"`
	MailTotal int    `json:"mail_total"`
	MailDone  int    `json:"mail_done"`
	SizeTotal int64  `json:"size_total"`
	SizeDone  int64  `json:"size_done"`
	Seq       int    `json:"seq"`
}

type RetryRow struct {
	ID      int64  `json:"id"`
	TaskID  string `json:"task_id"`
	At      string `json:"at"`
	Kind    string `json:"kind"`
	Target  string `json:"target"`
	Attempt int    `json:"attempt"`
	Total   int    `json:"total"`
	Message string `json:"message"`
	Result  string `json:"result"`
}

type Store struct {
	db      *sql.DB
	path    string
	logger  *logx.Logger
	rootsMu sync.Mutex
}

func NowStr() string { return time.Now().Format("2006-01-02 15:04:05") }

// Open opens (and migrates) tasks.db. Old Python databases are upgraded in place with additive changes only.
func Open(path string, logger *logx.Logger) (*Store, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	for _, p := range []string{`PRAGMA busy_timeout=30000`, `PRAGMA journal_mode=WAL`, `PRAGMA foreign_keys=ON`} {
		_, _ = db.Exec(p)
	}
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("初始化任务库失败：%w", err)
	}
	cols := map[string]bool{}
	rows, err := db.Query(`PRAGMA table_info(tasks)`)
	if err == nil {
		for rows.Next() {
			var cid int
			var name, typ string
			var notnull, pk int
			var dflt sql.NullString
			if rows.Scan(&cid, &name, &typ, &notnull, &dflt, &pk) == nil {
				cols[name] = true
			}
		}
		rows.Close()
	}
	addCols := [][2]string{
		{"folders", "TEXT"},
		{"retry_count", "INTEGER DEFAULT 0"},
		{"done_size", "INTEGER DEFAULT 0"},
		{"est_size", "INTEGER DEFAULT 0"},
		{"foxmail_profile", "TEXT"},
		{"foxmail_time", "TEXT"},
		{"foxmail_mails", "INTEGER DEFAULT 0"},
	}
	for _, ac := range addCols {
		if !cols[ac[0]] {
			if _, err := db.Exec("ALTER TABLE tasks ADD COLUMN " + ac[0] + " " + ac[1]); err != nil {
				db.Close()
				return nil, fmt.Errorf("迁移任务库字段 %s 失败：%w", ac[0], err)
			}
		}
	}
	_, _ = db.Exec(`INSERT OR IGNORE INTO schema_migrations(version, applied_at, description) VALUES(1, ?, 'baseline legacy schema')`, NowStr())
	s := &Store{db: db, path: path, logger: logger}
	s.syncArchiveSizes()
	return s, nil
}

// syncArchiveSizes replaces legacy total_size (download estimate) with the actual zip file size
// for finished archive tasks so overview/sidebar totals reflect real packages on disk.
func (s *Store) syncArchiveSizes() {
	rows, err := s.db.Query(`SELECT id, zip_path FROM tasks WHERE status IN (?,?) AND zip_path IS NOT NULL AND TRIM(zip_path) != ''`, StatusSuccess, StatusCancelled)
	if err != nil {
		return
	}
	type update struct {
		id   string
		size int64
	}
	var updates []update
	for rows.Next() {
		var id, zipPath string
		if rows.Scan(&id, &zipPath) != nil {
			continue
		}
		st, err := os.Stat(zipPath)
		if err != nil || st.IsDir() {
			continue
		}
		updates = append(updates, update{id: id, size: st.Size()})
	}
	rows.Close()
	for _, u := range updates {
		_, _ = s.db.Exec(`UPDATE tasks SET total_size=? WHERE id=? AND COALESCE(total_size,0) != ?`, u.size, u.id, u.size)
	}
}

func (s *Store) Close() error {
	if s == nil {
		return nil
	}
	return s.db.Close()
}

// MarkInterruptedFailed marks leftover queued/running/paused tasks as resumable failures on startup.
func (s *Store) MarkInterruptedFailed() (int64, error) {
	res, err := s.db.Exec(`UPDATE tasks SET status=?, error_msg=?, end_time=?, current_folder='' WHERE status IN (?,?,?)`,
		StatusFail, InterruptedErrorMsg, NowStr(), StatusWait, StatusRunning, StatusPaused)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

const taskCols = `id, mailbox, imap_host, imap_port, status, folder_count, mail_count, done_count, fail_count,
 total_size, current_folder, archive_dir, folders, zip_path, error_msg, retry_count, done_size, est_size,
 foxmail_profile, foxmail_time, foxmail_mails, create_time, start_time, end_time`

type rowScanner interface {
	Scan(dest ...any) error
}

func nullStr(v sql.NullString) string {
	if v.Valid {
		return v.String
	}
	return ""
}

func nullInt(v sql.NullInt64) int {
	if v.Valid {
		return int(v.Int64)
	}
	return 0
}

func nullI64(v sql.NullInt64) int64 {
	if v.Valid {
		return v.Int64
	}
	return 0
}

func scanTask(sc rowScanner) (*Task, error) {
	var t Task
	var mailbox, host, status sql.NullString
	var port, folderCount, mailCount, doneCount, failCount, retryCount, foxmailMails sql.NullInt64
	var totalSize, doneSize, estSize sql.NullInt64
	var currentFolder, archiveDir, folders, zipPath, errorMsg sql.NullString
	var foxProfile, foxTime, createTime, startTime, endTime sql.NullString
	err := sc.Scan(&t.ID, &mailbox, &host, &port, &status, &folderCount, &mailCount, &doneCount, &failCount,
		&totalSize, &currentFolder, &archiveDir, &folders, &zipPath, &errorMsg, &retryCount, &doneSize, &estSize,
		&foxProfile, &foxTime, &foxmailMails, &createTime, &startTime, &endTime)
	if err != nil {
		return nil, err
	}
	t.Mailbox = nullStr(mailbox)
	t.ImapHost = nullStr(host)
	t.ImapPort = nullInt(port)
	t.Status = nullStr(status)
	if t.Status == "" {
		t.Status = StatusWait
	}
	t.FolderCount = nullInt(folderCount)
	t.MailCount = nullInt(mailCount)
	t.DoneCount = nullInt(doneCount)
	t.FailCount = nullInt(failCount)
	t.TotalSize = nullI64(totalSize)
	t.CurrentFolder = nullStr(currentFolder)
	t.ArchiveDir = nullStr(archiveDir)
	t.FoldersJSON = nullStr(folders)
	t.ZipPath = nullStr(zipPath)
	t.ErrorMsg = nullStr(errorMsg)
	t.RetryCount = nullInt(retryCount)
	t.DoneSize = nullI64(doneSize)
	t.EstSize = nullI64(estSize)
	t.FoxmailProfile = nullStr(foxProfile)
	t.FoxmailTime = nullStr(foxTime)
	t.FoxmailMails = nullInt(foxmailMails)
	t.CreateTime = nullStr(createTime)
	t.StartTime = nullStr(startTime)
	t.EndTime = nullStr(endTime)
	return &t, nil
}

func (s *Store) CreateTask(t *Task) error {
	_, err := s.db.Exec(`INSERT INTO tasks(id, mailbox, imap_host, imap_port, status, folder_count, mail_count,
		done_count, fail_count, total_size, current_folder, archive_dir, folders, zip_path, error_msg, retry_count,
		done_size, est_size, foxmail_profile, foxmail_time, foxmail_mails, create_time, start_time, end_time)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		t.ID, t.Mailbox, t.ImapHost, t.ImapPort, t.Status, t.FolderCount, t.MailCount,
		t.DoneCount, t.FailCount, t.TotalSize, t.CurrentFolder, t.ArchiveDir, t.FoldersJSON, t.ZipPath, t.ErrorMsg, t.RetryCount,
		t.DoneSize, t.EstSize, t.FoxmailProfile, t.FoxmailTime, t.FoxmailMails, t.CreateTime, t.StartTime, t.EndTime)
	return err
}

func (s *Store) GetTask(id string) (*Task, error) {
	row := s.db.QueryRow(`SELECT `+taskCols+` FROM tasks WHERE id=?`, id)
	t, err := scanTask(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return t, err
}

func (s *Store) FindTaskByZip(zipPath string) (*Task, error) {
	row := s.db.QueryRow(`SELECT `+taskCols+` FROM tasks WHERE zip_path=? ORDER BY create_time DESC LIMIT 1`, zipPath)
	t, err := scanTask(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return t, err
}

func (s *Store) ListTasks(status, mailbox string, limit, offset int) ([]Task, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	q := `SELECT ` + taskCols + ` FROM tasks WHERE 1=1`
	var args []any
	if status != "" {
		q += ` AND status=?`
		args = append(args, status)
	}
	if mailbox != "" {
		q += ` AND lower(mailbox) LIKE ?`
		args = append(args, "%"+strings.ToLower(mailbox)+"%")
	}
	q += ` ORDER BY create_time DESC, rowid DESC LIMIT ? OFFSET ?`
	args = append(args, limit, offset)
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Task
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *t)
	}
	return out, rows.Err()
}

func (s *Store) TasksWithZip() ([]Task, error) {
	rows, err := s.db.Query(`SELECT ` + taskCols + ` FROM tasks WHERE zip_path IS NOT NULL AND TRIM(zip_path) != '' ORDER BY create_time DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Task
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *t)
	}
	return out, rows.Err()
}

var taskColumnWhitelist = map[string]bool{
	"status": true, "folder_count": true, "mail_count": true, "done_count": true, "fail_count": true,
	"total_size": true, "current_folder": true, "archive_dir": true, "folders": true, "zip_path": true,
	"error_msg": true, "retry_count": true, "done_size": true, "est_size": true, "foxmail_profile": true,
	"foxmail_time": true, "foxmail_mails": true, "start_time": true, "end_time": true, "imap_host": true, "imap_port": true,
}

// UpdateTask updates whitelisted columns.
func (s *Store) UpdateTask(id string, fields map[string]any) error {
	if len(fields) == 0 {
		return nil
	}
	var sets []string
	var args []any
	for k, v := range fields {
		if !taskColumnWhitelist[k] {
			continue
		}
		sets = append(sets, k+"=?")
		args = append(args, v)
	}
	if len(sets) == 0 {
		return nil
	}
	args = append(args, id)
	_, err := s.db.Exec(`UPDATE tasks SET `+strings.Join(sets, ", ")+` WHERE id=?`, args...)
	return err
}

func (s *Store) DeleteTask(id string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, q := range []string{`DELETE FROM task_folders WHERE task_id=?`, `DELETE FROM retries WHERE task_id=?`, `DELETE FROM tasks WHERE id=?`} {
		if _, err := tx.Exec(q, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) FolderTotalsSet(taskID string, folders []FolderTotal) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM task_folders WHERE task_id=?`, taskID); err != nil {
		return err
	}
	for i, f := range folders {
		seq := f.Seq
		if seq == 0 {
			seq = i + 1
		}
		if _, err := tx.Exec(`INSERT OR REPLACE INTO task_folders(task_id, raw, display, mail_total, mail_done, size_total, size_done, seq)
			VALUES(?,?,?,?,0,?,0,?)`, taskID, f.Raw, f.Display, f.MailTotal, f.SizeTotal, seq); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) FolderDoneReset(taskID string) error {
	_, err := s.db.Exec(`UPDATE task_folders SET mail_done=0, size_done=0 WHERE task_id=?`, taskID)
	return err
}

func (s *Store) FolderDoneAdd(taskID, raw string, mails int, size int64) error {
	_, err := s.db.Exec(`UPDATE task_folders SET mail_done=mail_done+?, size_done=size_done+? WHERE task_id=? AND raw=?`, mails, size, taskID, raw)
	if err == nil {
		var n int64
		row := s.db.QueryRow(`SELECT changes()`)
		_ = row.Scan(&n)
	}
	return err
}

func (s *Store) FolderProgress(taskID string) ([]FolderProgress, error) {
	rows, err := s.db.Query(`SELECT task_id, raw, COALESCE(display,''), COALESCE(mail_total,0), COALESCE(mail_done,0),
		COALESCE(size_total,0), COALESCE(size_done,0), COALESCE(seq,0) FROM task_folders WHERE task_id=? ORDER BY seq, rowid`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []FolderProgress
	for rows.Next() {
		var f FolderProgress
		if err := rows.Scan(&f.TaskID, &f.Raw, &f.Display, &f.MailTotal, &f.MailDone, &f.SizeTotal, &f.SizeDone, &f.Seq); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func (s *Store) AddRetry(taskID, kind, target string, attempt, total int, message, result string) error {
	_, err := s.db.Exec(`INSERT INTO retries(task_id, at, kind, target, attempt, total, message, result) VALUES(?,?,?,?,?,?,?,?)`,
		taskID, NowStr(), kind, target, attempt, total, message, result)
	return err
}

func (s *Store) ListRetries(taskID string) ([]RetryRow, error) {
	rows, err := s.db.Query(`SELECT id, task_id, COALESCE(at,''), COALESCE(kind,''), COALESCE(target,''), COALESCE(attempt,0),
		COALESCE(total,0), COALESCE(message,''), COALESCE(result,'') FROM retries WHERE task_id=? ORDER BY id DESC`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []RetryRow
	for rows.Next() {
		var r RetryRow
		if err := rows.Scan(&r.ID, &r.TaskID, &r.At, &r.Kind, &r.Target, &r.Attempt, &r.Total, &r.Message, &r.Result); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

type Stats struct {
	CompletedTasks  int64  `json:"completed_tasks"`
	TotalTasks      int64  `json:"total_tasks"`
	TotalMails      int64  `json:"total_mails"`
	TotalSize       int64  `json:"total_size"`
	LastArchiveTime string `json:"last_archive_time"`
	RunningTasks    int64  `json:"running_tasks"`
}

func (s *Store) Stats() Stats {
	var st Stats
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM tasks`).Scan(&st.TotalTasks)
	_ = s.db.QueryRow(
		`SELECT COUNT(*), COALESCE(SUM(done_count),0), COALESCE(SUM(total_size),0), COALESCE(MAX(end_time),'') FROM tasks WHERE status=?`,
		StatusSuccess,
	).Scan(&st.CompletedTasks, &st.TotalMails, &st.TotalSize, &st.LastArchiveTime)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM tasks WHERE status IN (?,?,?)`, StatusWait, StatusRunning, StatusPaused).Scan(&st.RunningTasks)
	return st
}

// AvgThroughputBytesPerSec estimates download speed from finished tasks; 0 when no history.
func (s *Store) AvgThroughputBytesPerSec() float64 {
	rows, err := s.db.Query(`SELECT start_time, end_time, COALESCE(done_size,0) FROM tasks WHERE status=? AND start_time IS NOT NULL AND end_time IS NOT NULL AND done_size>0 LIMIT 50`, StatusSuccess)
	if err != nil {
		return 0
	}
	defer rows.Close()
	layout := "2006-01-02 15:04:05"
	var totalBytes float64
	var totalSecs float64
	for rows.Next() {
		var s1, s2 string
		var size int64
		if rows.Scan(&s1, &s2, &size) != nil {
			continue
		}
		t1, e1 := time.ParseInLocation(layout, s1, time.Local)
		t2, e2 := time.ParseInLocation(layout, s2, time.Local)
		if e1 != nil || e2 != nil {
			continue
		}
		sec := t2.Sub(t1).Seconds()
		if sec > 1 {
			totalBytes += float64(size)
			totalSecs += sec
		}
	}
	if totalSecs <= 0 {
		return 0
	}
	return totalBytes / totalSecs
}

// AvgThroughput is exported for the archiver probe estimate.
func (s *Store) AvgThroughput() float64 {
	if s == nil {
		return 0
	}
	return s.AvgThroughputBytesPerSec()
}
