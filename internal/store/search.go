package store

import (
	"archive/zip"
	"database/sql"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	_ "modernc.org/sqlite"

	"foxmail-archive/internal/logx"
	"foxmail-archive/internal/mailparse"
)

// SearchIndexVersion is bumped whenever the semantics of indexed fields change.
// Existing mail_search.db files with an older version are rebuilt once at startup.
const SearchIndexVersion = 2

type SearchIndex struct {
	db     *sql.DB
	path   string
	logger *logx.Logger
	mu     sync.Mutex
}

type SearchParams struct {
	Q            string
	Subject      string
	Body         string
	Sender       string
	Recipient    string
	Attachment   string
	TaskID       string
	Mailboxes    []string
	SentFrom     string
	SentTo       string
	ReceivedFrom string
	ReceivedTo   string
	Page         int
	Size         int
}

type SearchItem struct {
	ID           int64  `json:"id"`
	TaskID       string `json:"task_id"`
	Mailbox      string `json:"mailbox"`
	Folder       string `json:"folder"`
	Name         string `json:"name"`
	Date         string `json:"date"`
	SentDate     string `json:"sent_date"`
	ReceivedDate string `json:"received_date"`
	Sender       string `json:"sender"`
	Recipients   string `json:"recipients"`
	Subject      string `json:"subject"`
	Attachments  string `json:"attachments"`
	Size         int64  `json:"size"`
	Snippet      string `json:"snippet,omitempty"`
}

// OpenSearch opens data/mail_search.db and creates the shared schema (same table names as the old tool).
func OpenSearch(path string, logger *logx.Logger) (*SearchIndex, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	for _, p := range []string{`PRAGMA busy_timeout=30000`, `PRAGMA journal_mode=WAL`} {
		_, _ = db.Exec(p)
	}
	s := &SearchIndex{db: db, path: path, logger: logger}
	if err := s.ensure(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *SearchIndex) Close() error {
	if s == nil {
		return nil
	}
	return s.db.Close()
}

func (s *SearchIndex) ensure() error {
	if _, err := s.db.Exec(`
CREATE TABLE IF NOT EXISTS mail_search (
  id INTEGER PRIMARY KEY AUTOINCREMENT, task_id TEXT NOT NULL,
  mailbox TEXT NOT NULL, folder TEXT NOT NULL, name TEXT NOT NULL,
  date TEXT, sent_date TEXT, received_date TEXT, sender TEXT, recipients TEXT, subject TEXT,
  attachments TEXT, size INTEGER DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_mail_search_task ON mail_search(task_id);
CREATE INDEX IF NOT EXISTS idx_mail_search_mailbox ON mail_search(mailbox);
CREATE TABLE IF NOT EXISTS mail_search_meta (
  key TEXT PRIMARY KEY, value TEXT NOT NULL
);`); err != nil {
		return err
	}
	var oldSQL sql.NullString
	_ = s.db.QueryRow(`SELECT sql FROM sqlite_master WHERE name='mail_search_fts'`).Scan(&oldSQL)
	if oldSQL.Valid && strings.Contains(strings.ToLower(oldSQL.String), "content='mail_search'") {
		_, _ = s.db.Exec(`DROP TABLE IF EXISTS mail_search_fts`)
	}
	if _, err := s.db.Exec(`CREATE VIRTUAL TABLE IF NOT EXISTS mail_search_fts USING fts5(subject, sender, recipients, body, attachments)`); err != nil {
		// SQLite builds without FTS5: fall back to a plain table with the same name so LIKE queries still work.
		if s.logger != nil {
			s.logger.Warnf("FTS5 不可用，检索索引改用普通表：%v", err)
		}
		if _, err2 := s.db.Exec(`CREATE TABLE IF NOT EXISTS mail_search_fts (subject TEXT, sender TEXT, recipients TEXT, body TEXT, attachments TEXT)`); err2 != nil {
			return err2
		}
	}
	cols := map[string]bool{}
	rows, err := s.db.Query(`PRAGMA table_info(mail_search)`)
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
	for _, col := range []string{"sent_date", "received_date"} {
		if !cols[col] {
			if _, err := s.db.Exec(`ALTER TABLE mail_search ADD COLUMN ` + col + ` TEXT`); err != nil {
				return err
			}
		}
	}
	return nil
}

// NeedsReindex reports whether the stored index version differs from the current parser rules.
func (s *SearchIndex) NeedsReindex() bool {
	if s == nil || s.db == nil {
		return false
	}
	var version string
	if err := s.db.QueryRow(`SELECT value FROM mail_search_meta WHERE key='index_version'`).Scan(&version); err != nil {
		return true
	}
	return strings.TrimSpace(version) != strconv.Itoa(SearchIndexVersion)
}

// MarkIndexCurrent records the current index version after all existing archives were indexed.
func (s *SearchIndex) MarkIndexCurrent() error {
	if s == nil || s.db == nil {
		return nil
	}
	_, err := s.db.Exec(
		`INSERT OR REPLACE INTO mail_search_meta(key, value) VALUES('index_version', ?)`,
		strconv.Itoa(SearchIndexVersion),
	)
	return err
}

// HasTaskIndex reports whether any rows exist for taskID.
func (s *SearchIndex) HasTaskIndex(taskID string) bool {
	var n int
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM mail_search WHERE task_id=? LIMIT 1`, taskID).Scan(&n)
	return n > 0
}

// DeleteTaskIndex removes a task's search rows.
func (s *SearchIndex) DeleteTaskIndex(taskID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := tx.Query(`SELECT id FROM mail_search WHERE task_id=?`, taskID)
	if err == nil {
		var ids []int64
		for rows.Next() {
			var id int64
			if rows.Scan(&id) == nil {
				ids = append(ids, id)
			}
		}
		rows.Close()
		for _, id := range ids {
			_, _ = tx.Exec(`DELETE FROM mail_search_fts WHERE rowid=?`, id)
		}
	}
	if _, err := tx.Exec(`DELETE FROM mail_search WHERE task_id=?`, taskID); err != nil {
		return err
	}
	return tx.Commit()
}

// IndexArchive parses every .eml inside the zip and rebuilds the task's index rows.
func (s *SearchIndex) IndexArchive(taskID, mailbox, zipPath string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer zr.Close()

	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	rows, err := tx.Query(`SELECT id FROM mail_search WHERE task_id=?`, taskID)
	if err == nil {
		var ids []int64
		for rows.Next() {
			var id int64
			if rows.Scan(&id) == nil {
				ids = append(ids, id)
			}
		}
		rows.Close()
		for _, id := range ids {
			_, _ = tx.Exec(`DELETE FROM mail_search_fts WHERE rowid=?`, id)
		}
	}
	if _, err := tx.Exec(`DELETE FROM mail_search WHERE task_id=?`, taskID); err != nil {
		return err
	}
	insSearch, err := tx.Prepare(`INSERT INTO mail_search(task_id,mailbox,folder,name,date,sent_date,received_date,sender,recipients,subject,attachments,size)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`)
	if err != nil {
		return err
	}
	defer insSearch.Close()
	insFTS, err := tx.Prepare(`INSERT INTO mail_search_fts(rowid,subject,sender,recipients,body,attachments) VALUES(?,?,?,?,?,?)`)
	if err != nil {
		return err
	}
	defer insFTS.Close()

	count := 0
	for _, f := range zr.File {
		if f.FileInfo().IsDir() || !strings.HasSuffix(strings.ToLower(f.Name), ".eml") {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			continue
		}
		raw, rerr := io.ReadAll(rc)
		_ = rc.Close()
		if rerr != nil {
			continue
		}
		pm := mailparse.Parse(raw)
		folder := NormalizeFolderFromEntry(f.Name)
		rel := strings.TrimPrefix(strings.ReplaceAll(f.Name, "\\", "/"), "/")
		recipients := strings.TrimSpace(pm.To + " " + pm.Cc)
		sent := pm.Date
		received := mailparse.ReceivedDateString(raw)
		if received == "" {
			received = sent
		}
		att := mailparse.AttachmentNames(pm)
		res, err := insSearch.Exec(taskID, mailbox, folder, rel, sent, sent, received, pm.From, recipients, pm.Subject, att, len(raw))
		if err != nil {
			return err
		}
		id, _ := res.LastInsertId()
		if _, err := insFTS.Exec(id, pm.Subject, pm.From, recipients, pm.TextBody, att); err != nil {
			return err
		}
		count++
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if s.logger != nil {
		s.logger.Infof("[检索索引] %s 已索引 %d 封邮件", mailbox, count)
	}
	return nil
}

func normalizeSearchTime(v string, end bool) string {
	v = strings.TrimSpace(strings.ReplaceAll(v, "T", " "))
	if v == "" {
		return ""
	}
	switch len(v) {
	case 10:
		if end {
			return v + " 23:59:59"
		}
		return v + " 00:00:00"
	case 16:
		if end {
			return v + ":59"
		}
		return v + ":00"
	default:
		return v
	}
}

func searchTimeExpr(col string, end bool) string {
	suffix := " 00:00:00"
	if end {
		suffix = " 23:59:59"
	}
	return fmt.Sprintf(
		"(CASE WHEN length(COALESCE(s.%s,'')) = 10 THEN COALESCE(s.%s,'') || '%s' ELSE COALESCE(s.%s,'') END)",
		col, col, suffix, col,
	)
}

func likeValue(v string) string {
	v = strings.ReplaceAll(v, `\`, `\\`)
	v = strings.ReplaceAll(v, `%`, `\%`)
	v = strings.ReplaceAll(v, `_`, `\_`)
	return "%" + v + "%"
}

func hasSearchCriteria(p SearchParams) bool {
	return strings.TrimSpace(p.Q) != "" || strings.TrimSpace(p.Subject) != "" || strings.TrimSpace(p.Body) != "" ||
		strings.TrimSpace(p.Sender) != "" || strings.TrimSpace(p.Recipient) != "" || strings.TrimSpace(p.Attachment) != "" ||
		strings.TrimSpace(p.SentFrom) != "" || strings.TrimSpace(p.SentTo) != "" ||
		strings.TrimSpace(p.ReceivedFrom) != "" || strings.TrimSpace(p.ReceivedTo) != ""
}

func buildSearchWhere(p SearchParams) (string, []any) {
	where := "1=1"
	var args []any
	addLike := func(col, val string) {
		if strings.TrimSpace(val) == "" {
			return
		}
		where += fmt.Sprintf(" AND f.%s LIKE ? ESCAPE '\\'", col)
		args = append(args, likeValue(strings.TrimSpace(val)))
	}
	if q := strings.TrimSpace(p.Q); q != "" {
		where += " AND (f.subject LIKE ? ESCAPE '\\' OR f.body LIKE ? ESCAPE '\\' OR f.sender LIKE ? ESCAPE '\\' OR f.recipients LIKE ? ESCAPE '\\' OR f.attachments LIKE ? ESCAPE '\\')"
		lv := likeValue(q)
		args = append(args, lv, lv, lv, lv, lv)
	}
	addLike("subject", p.Subject)
	addLike("body", p.Body)
	addLike("sender", p.Sender)
	addLike("recipients", p.Recipient)
	addLike("attachments", p.Attachment)
	if id := strings.TrimSpace(p.TaskID); id != "" {
		where += " AND s.task_id = ?"
		args = append(args, id)
	}
	if len(p.Mailboxes) > 0 {
		ph := make([]string, 0, len(p.Mailboxes))
		for _, m := range p.Mailboxes {
			m = strings.ToLower(strings.TrimSpace(m))
			if m == "" {
				continue
			}
			ph = append(ph, "?")
			args = append(args, m)
		}
		if len(ph) > 0 {
			where += " AND lower(s.mailbox) IN (" + strings.Join(ph, ",") + ")"
		}
	}
	for _, dc := range []struct {
		col, low, high string
	}{
		{"sent_date", p.SentFrom, p.SentTo},
		{"received_date", p.ReceivedFrom, p.ReceivedTo},
	} {
		if v := strings.TrimSpace(dc.low); v != "" {
			where += " AND " + searchTimeExpr(dc.col, false) + " >= ?"
			args = append(args, normalizeSearchTime(v, false))
		}
		if v := strings.TrimSpace(dc.high); v != "" {
			where += " AND " + searchTimeExpr(dc.col, true) + " <= ?"
			args = append(args, normalizeSearchTime(v, true))
		}
	}
	return where, args
}

// SearchAllMinimal returns every matching row with only selection fields (id/task/folder/name).
// Used by search-result select-all so the browser needs one lightweight request.
func (s *SearchIndex) SearchAllMinimal(p SearchParams) (int, []SearchItem, error) {
	if !hasSearchCriteria(p) {
		return 0, []SearchItem{}, nil
	}
	where, args := buildSearchWhere(p)
	join := "mail_search_fts f JOIN mail_search s ON s.id=f.rowid"
	s.mu.Lock()
	defer s.mu.Unlock()
	query := `SELECT s.id, s.task_id, s.folder, s.name FROM ` + join + ` WHERE ` + where +
		` ORDER BY COALESCE(s.received_date,s.sent_date,s.date) DESC, s.id DESC`
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return 0, nil, err
	}
	defer rows.Close()
	items := []SearchItem{}
	for rows.Next() {
		var it SearchItem
		if err := rows.Scan(&it.ID, &it.TaskID, &it.Folder, &it.Name); err != nil {
			return 0, nil, err
		}
		items = append(items, it)
	}
	return len(items), items, rows.Err()
}

// Search runs the same LIKE-based query semantics as the legacy tool (reliable for Chinese terms).
func (s *SearchIndex) Search(p SearchParams) (int, []SearchItem, error) {
	if p.Page < 1 {
		p.Page = 1
	}
	if p.Size < 1 {
		p.Size = 50
	}
	if p.Size > 200 {
		p.Size = 200
	}
	if !hasSearchCriteria(p) {
		return 0, []SearchItem{}, nil
	}
	where, args := buildSearchWhere(p)
	join := "mail_search_fts f JOIN mail_search s ON s.id=f.rowid"
	s.mu.Lock()
	defer s.mu.Unlock()
	var total int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM `+join+` WHERE `+where, args...).Scan(&total); err != nil {
		return 0, nil, err
	}
	snippetTerms := []string{}
	for _, v := range []string{p.Q, p.Body} {
		if v = strings.TrimSpace(v); v != "" {
			snippetTerms = append(snippetTerms, v)
		}
	}
	bodyCol := "''"
	if len(snippetTerms) > 0 {
		bodyCol = "COALESCE(f.body,'')"
	}
	query := `SELECT s.id, s.task_id, s.mailbox, s.folder, s.name, COALESCE(s.date,''), COALESCE(s.sent_date,''),
		COALESCE(s.received_date,''), COALESCE(s.sender,''), COALESCE(s.recipients,''), COALESCE(s.subject,''),
		COALESCE(s.attachments,''), COALESCE(s.size,0), ` + bodyCol + `
		FROM ` + join + ` WHERE ` + where + ` ORDER BY COALESCE(s.received_date,s.sent_date,s.date) DESC, s.id DESC LIMIT ? OFFSET ?`
	args = append(args, p.Size, (p.Page-1)*p.Size)
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return 0, nil, err
	}
	defer rows.Close()
	items := []SearchItem{}
	for rows.Next() {
		var it SearchItem
		var body string
		if err := rows.Scan(&it.ID, &it.TaskID, &it.Mailbox, &it.Folder, &it.Name, &it.Date, &it.SentDate, &it.ReceivedDate,
			&it.Sender, &it.Recipients, &it.Subject, &it.Attachments, &it.Size, &body); err != nil {
			return 0, nil, err
		}
		it.Snippet = makeSearchSnippet(body, snippetTerms, 120)
		items = append(items, it)
	}
	return total, items, rows.Err()
}

// makeSearchSnippet returns a short plain-text body excerpt around the first matched term.
func makeSearchSnippet(body string, terms []string, maxRunes int) string {
	if maxRunes < 8 {
		maxRunes = 8
	}
	flat := strings.Join(strings.Fields(body), " ")
	if flat == "" {
		return ""
	}
	lower := strings.ToLower(flat)
	hit := -1
	for _, term := range terms {
		term = strings.ToLower(strings.TrimSpace(term))
		if term == "" {
			continue
		}
		if idx := strings.Index(lower, term); idx >= 0 && (hit < 0 || idx < hit) {
			hit = idx
		}
	}
	if hit < 0 {
		return ""
	}
	runes := []rune(flat)
	hitRune := utf8.RuneCountInString(flat[:hit])
	start := hitRune - maxRunes/2
	if start < 0 {
		start = 0
	}
	end := start + maxRunes
	if end > len(runes) {
		end = len(runes)
	}
	if end-start < maxRunes && start > 0 {
		start = end - maxRunes
		if start < 0 {
			start = 0
		}
	}
	prefix, suffix := "", ""
	if start > 0 {
		prefix = "…"
	}
	if end < len(runes) {
		suffix = "…"
	}
	return prefix + string(runes[start:end]) + suffix
}
