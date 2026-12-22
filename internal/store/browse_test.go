package store

import (
	"archive/zip"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestEntryRelPathAcceptsBaseAndRelativePath(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "archive.zip")
	makeArchiveZip(t, zipPath)

	cases := []struct {
		folder string
		name   string
		want   string
	}{
		{"收件箱", "00001_a.eml", "001_收件箱/00001_a.eml"},
		{"收件箱", "001_收件箱/00001_a.eml", "001_收件箱/00001_a.eml"},
		{"其他文件夹/告警", "00002_b.eml", "002_其他文件夹_告警/00002_b.eml"},
		{"其他文件夹/告警", "002_其他文件夹_告警/00002_b.eml", "002_其他文件夹_告警/00002_b.eml"},
	}
	for _, c := range cases {
		got, err := EntryRelPath(zipPath, c.folder, c.name)
		if err != nil {
			t.Fatalf("EntryRelPath(%q, %q): %v", c.folder, c.name, err)
		}
		if got != c.want {
			t.Fatalf("EntryRelPath(%q, %q) = %q, want %q", c.folder, c.name, got, c.want)
		}
	}
	if _, err := EntryRelPath(zipPath, "收件箱", "missing.eml"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing entry err = %v, want os.ErrNotExist", err)
	}
}

func TestManifestSortsFolderMailsNewestFirst(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "ordered.zip")
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	write := func(name, body string) {
		t.Helper()
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	write("001_收件箱/00001_20261221_100000_old.eml", "Subject: old\r\n\r\nold")
	write("001_收件箱/00002_20261222_090000_new.eml", "Subject: new\r\n\r\nnew")
	write("邮件清单.csv", "文件夹,发送时间,发件人,主题,文件名\n"+
		"收件箱,2026-12-21 10:00:00,a,old,001_收件箱/00001_20261221_100000_old.eml\n"+
		"收件箱,2026-12-22 09:00:00,b,new,001_收件箱/00002_20261222_090000_new.eml\n")
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	m, err := GetManifest(zipPath)
	if err != nil {
		t.Fatalf("manifest: %v", err)
	}
	if len(m.Folders) != 1 || len(m.Folders[0].Mails) != 2 {
		t.Fatalf("unexpected folders: %+v", m.Folders)
	}
	if got := m.Folders[0].Mails[0].Name; got != "00002_20261222_090000_new.eml" {
		t.Fatalf("first mail = %q, want newest", got)
	}
	if got := m.Folders[0].Mails[1].Name; got != "00001_20261221_100000_old.eml" {
		t.Fatalf("second mail = %q, want older", got)
	}
}
