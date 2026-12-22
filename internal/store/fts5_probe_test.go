package store

import (
	"database/sql"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

func TestFTS5DocidInsert(t *testing.T) {
	db, _ := sql.Open("sqlite", filepath.Join(t.TempDir(), "p.db"))
	defer db.Close()
	if _, err := db.Exec(`CREATE VIRTUAL TABLE mail_fts USING fts5(subject, "from", "to", text)`); err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO mail_fts(docid, subject, "from", "to", text) VALUES(1,'主题','a','b','正文')`); err != nil {
		t.Logf("docid insert failed: %v", err)
	} else {
		t.Logf("docid insert OK")
	}
	if _, err := db.Exec(`INSERT INTO mail_fts(rowid, subject, "from", "to", text) VALUES(2,'主题2','a','b','正文')`); err != nil {
		t.Logf("rowid insert failed: %v", err)
	} else {
		t.Logf("rowid insert OK")
	}
	var n int
	_ = db.QueryRow(`SELECT COUNT(*) FROM mail_fts WHERE mail_fts MATCH '正文'`).Scan(&n)
	t.Logf("match count=%d", n)
}
