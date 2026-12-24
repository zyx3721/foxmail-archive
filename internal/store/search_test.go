package store

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func makeArchiveZip(t *testing.T, path string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	entries := map[string]string{
		"001_收件箱/00001_a.eml":      "From: =?UTF-8?B?5byg5LiJ?= <a@b.com>\r\nTo: c@d.com\r\nSubject: =?UTF-8?B?5rWL6K+V6YCa55+l?=\r\nDate: Mon, 21 Dec 2026 10:30:00 +0800\r\nMessage-ID: <1@x>\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n请查看登录提醒正文 hello\r\n",
		"002_其他文件夹_告警/00002_b.eml": "From: x@y.com\r\nTo: z@w.com\r\nSubject: alarm\r\nDate: Tue, 22 Dec 2026 11:00:00 +0800\r\nMessage-ID: <2@x>\r\nContent-Type: application/pdf; name=\"report.pdf\"\r\nContent-Disposition: attachment; filename=\"report.pdf\"\r\nContent-Transfer-Encoding: base64\r\n\r\nJVBERi0xLjQ=\r\n",
	}
	for name, body := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestSearchIndexAndManifest(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "archive.zip")
	makeArchiveZip(t, zipPath)

	idx, err := OpenSearch(filepath.Join(dir, "search.db"), nil)
	if err != nil {
		t.Fatalf("open search: %v", err)
	}
	defer idx.Close()
	if err := idx.IndexArchive("t1", "a@b.com", zipPath); err != nil {
		t.Fatalf("index: %v", err)
	}
	if !idx.HasTaskIndex("t1") {
		t.Fatal("index rows not found")
	}
	total, items, err := idx.Search(SearchParams{Q: "登录", Mailboxes: []string{"a@b.com"}})
	if err != nil || total != 1 || len(items) != 1 {
		t.Fatalf("search 登录: total=%d items=%d err=%v", total, len(items), err)
	}
	if items[0].Folder != "收件箱" || items[0].TaskID != "t1" {
		t.Fatalf("unexpected item: %+v", items[0])
	}
	if !strings.Contains(items[0].Snippet, "登录") {
		t.Fatalf("snippet = %q, want body excerpt containing 登录", items[0].Snippet)
	}
	total, items, _ = idx.Search(SearchParams{Body: "登录提醒", Mailboxes: []string{"a@b.com"}})
	if total != 1 || !strings.Contains(items[0].Snippet, "登录提醒") {
		t.Fatalf("body search snippet: total=%d items=%+v", total, items)
	}
	allTotal, minimal, err := idx.SearchAllMinimal(SearchParams{Q: "登录", Mailboxes: []string{"a@b.com"}})
	if err != nil || allTotal != 1 || len(minimal) != 1 {
		t.Fatalf("search all minimal: total=%d items=%+v err=%v", allTotal, minimal, err)
	}
	if minimal[0].TaskID != "t1" || minimal[0].Folder != "收件箱" || minimal[0].Name != "001_收件箱/00001_a.eml" {
		t.Fatalf("minimal selection fields: %+v", minimal[0])
	}
	total, items, _ = idx.Search(SearchParams{Attachment: "report.pdf", Mailboxes: []string{"a@b.com"}})
	if total != 1 || items[0].Folder != "其他文件夹/告警" {
		t.Fatalf("attachment search: total=%d items=%+v", total, items)
	}
	total, _, _ = idx.Search(SearchParams{Q: "登录", Mailboxes: []string{"other@b.com"}})
	if total != 0 {
		t.Fatalf("mailbox filter failed: %d", total)
	}
	total, _, _ = idx.Search(SearchParams{Q: "登录", SentFrom: "2026-12-21 10:30", SentTo: "2026-12-21 10:30"})
	if total != 1 {
		t.Fatalf("minute range inclusive failed: %d", total)
	}
	total, _, _ = idx.Search(SearchParams{Q: "登录", SentTo: "2026-12-21 10:29"})
	if total != 0 {
		t.Fatalf("minute end bound failed: %d", total)
	}
	total, _, _ = idx.Search(SearchParams{Q: "登录", SentFrom: "2026-12-21 10:31"})
	if total != 0 {
		t.Fatalf("minute start bound failed: %d", total)
	}
	total, _, _ = idx.Search(SearchParams{Q: "登录", SentFrom: "2026-12-21", SentTo: "2026-12-21"})
	if total != 1 {
		t.Fatalf("date-only range failed: %d", total)
	}
	if err := idx.DeleteTaskIndex("t1"); err != nil {
		t.Fatal(err)
	}
	total, _, _ = idx.Search(SearchParams{Q: "登录"})
	if total != 0 {
		t.Fatalf("delete index failed: %d", total)
	}

	m, err := GetManifest(zipPath)
	if err != nil {
		t.Fatalf("manifest: %v", err)
	}
	if m.Total != 2 || len(m.Folders) != 2 {
		t.Fatalf("manifest total=%d folders=%+v", m.Total, m.Folders)
	}
	if m.Folders[0].Path != "收件箱" || m.Folders[0].Count != 1 {
		t.Fatalf("first folder: %+v", m.Folders[0])
	}
	total, rows := ListFolderMails(m, "其他文件夹/告警", 1, 50)
	if total != 1 || len(rows) != 1 || rows[0].Name != "00002_b.eml" {
		t.Fatalf("list mails: %d %+v", total, rows)
	}
	raw, err := ReadZipEntry(zipPath, "收件箱", "00001_a.eml")
	if err != nil || len(raw) == 0 {
		t.Fatalf("read zip entry: %v", err)
	}
}

func TestSearchTaskIDFilter(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "archive.zip")
	makeArchiveZip(t, zipPath)
	idx, err := OpenSearch(filepath.Join(dir, "search.db"), nil)
	if err != nil {
		t.Fatalf("open search: %v", err)
	}
	defer idx.Close()
	if err := idx.IndexArchive("t1", "same@example.com", zipPath); err != nil {
		t.Fatal(err)
	}
	if err := idx.IndexArchive("t2", "same@example.com", zipPath); err != nil {
		t.Fatal(err)
	}
	total, items, err := idx.Search(SearchParams{Q: "登录"})
	if err != nil || total != 2 || len(items) != 2 {
		t.Fatalf("unscoped search: total=%d items=%d err=%v", total, len(items), err)
	}
	total, items, err = idx.Search(SearchParams{Q: "登录", TaskID: "t1"})
	if err != nil || total != 1 || len(items) != 1 || items[0].TaskID != "t1" {
		t.Fatalf("task scoped search: total=%d items=%+v err=%v", total, items, err)
	}
	allTotal, minimal, err := idx.SearchAllMinimal(SearchParams{Q: "登录", TaskID: "t2"})
	if err != nil || allTotal != 1 || len(minimal) != 1 || minimal[0].TaskID != "t2" {
		t.Fatalf("task scoped minimal search: total=%d items=%+v err=%v", allTotal, minimal, err)
	}
}

func TestFolderDirNameAndNormalize(t *testing.T) {
	if got := FolderDirName(1, "收件箱"); got != "001_收件箱" {
		t.Fatalf("FolderDirName: %q", got)
	}
	if got := NormalizeFolderFromEntry("005_其他文件夹_公司相关/00001_x.eml"); got != "其他文件夹/公司相关" {
		t.Fatalf("normalize: %q", got)
	}
}
