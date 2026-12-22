package store

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSearchIndexVersionTracking(t *testing.T) {
	idx, err := OpenSearch(filepath.Join(t.TempDir(), "search.db"), nil)
	if err != nil {
		t.Fatalf("open search: %v", err)
	}
	defer idx.Close()

	if !idx.NeedsReindex() {
		t.Fatal("new index without version must need marking")
	}
	if err := idx.MarkIndexCurrent(); err != nil {
		t.Fatalf("mark current: %v", err)
	}
	if idx.NeedsReindex() {
		t.Fatal("current index should not need reindex")
	}
	if _, err := idx.db.Exec(`UPDATE mail_search_meta SET value='1' WHERE key='index_version'`); err != nil {
		t.Fatalf("set old version: %v", err)
	}
	if !idx.NeedsReindex() {
		t.Fatal("outdated index version must trigger reindex")
	}
}

func TestSearchIndexExcludesInlineCIDImage(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "inline.zip")
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	raw := "From: a@b.com\r\n" +
		"To: c@d.com\r\n" +
		"Subject: inline image\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: multipart/related; boundary=\"B\"\r\n\r\n" +
		"--B\r\n" +
		"Content-Type: text/html; charset=utf-8\r\n\r\n" +
		"<html><body><img src=\"cid:img1@test\">hello</body></html>\r\n" +
		"--B\r\n" +
		"Content-Type: image/jpeg; name=\"inline.jpg\"\r\n" +
		"Content-Disposition: attachment; filename=\"inline.jpg\"\r\n" +
		"Content-ID: <img1@test>\r\n" +
		"Content-Transfer-Encoding: base64\r\n\r\n" +
		"/9j/4AAQSkZJRg==\r\n" +
		"--B\r\n" +
		"Content-Type: application/pdf; name=\"report.pdf\"\r\n" +
		"Content-Disposition: attachment; filename=\"report.pdf\"\r\n" +
		"Content-Transfer-Encoding: base64\r\n\r\n" +
		"JVBERi0xLjQ=\r\n" +
		"--B--\r\n"
	w, err := zw.Create("001_收件箱/00001_inline.eml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte(raw)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	idx, err := OpenSearch(filepath.Join(dir, "search.db"), nil)
	if err != nil {
		t.Fatalf("open search: %v", err)
	}
	defer idx.Close()
	if err := idx.IndexArchive("t1", "a@b.com", zipPath); err != nil {
		t.Fatalf("index: %v", err)
	}

	total, items, err := idx.Search(SearchParams{Q: "hello"})
	if err != nil || total != 1 || len(items) != 1 {
		t.Fatalf("search hello: total=%d items=%d err=%v", total, len(items), err)
	}
	if items[0].Attachments != "report.pdf" {
		t.Fatalf("indexed attachments = %q, want only report.pdf", items[0].Attachments)
	}
	if strings.Contains(items[0].Attachments, "inline.jpg") {
		t.Fatalf("inline image leaked into indexed attachments: %q", items[0].Attachments)
	}
	total, _, _ = idx.Search(SearchParams{Attachment: "inline.jpg"})
	if total != 0 {
		t.Fatalf("inline image should not be searchable as attachment: %d", total)
	}
	total, _, _ = idx.Search(SearchParams{Attachment: "report.pdf"})
	if total != 1 {
		t.Fatalf("real attachment should remain searchable: %d", total)
	}
}
