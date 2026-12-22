package store

import (
	"database/sql"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

// TestSQLiteCapabilities records which FTS modules the pure-Go SQLite driver provides.
// Foxmail profile generation prefers FTS3; the unified search index prefers FTS5.
func TestSQLiteCapabilities(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "probe.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, ddl := range []string{
		`CREATE VIRTUAL TABLE f3 USING fts3(subject, from, to, text)`,
		`CREATE VIRTUAL TABLE f4 USING fts4(subject)`,
		`CREATE VIRTUAL TABLE f5 USING fts5(subject, body)`,
	} {
		if _, err := db.Exec(ddl); err != nil {
			t.Logf("UNSUPPORTED: %s -> %v", ddl, err)
		} else {
			t.Logf("OK: %s", ddl)
		}
	}
}
