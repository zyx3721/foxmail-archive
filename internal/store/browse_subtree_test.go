package store

import "testing"

func TestListFolderMailsIncludesSubfolders(t *testing.T) {
	m := &Manifest{Folders: []FolderInfo{
		{Path: "其他文件夹", Count: 1, Mails: []ManifestMail{{Name: "a.eml", Date: "2026-12-20 10:00:00"}}},
		{Path: "其他文件夹/电脑补助", Count: 1, Mails: []ManifestMail{{Name: "b.eml", Date: "2026-12-22 10:00:00"}}},
		{Path: "已发送", Count: 1, Mails: []ManifestMail{{Name: "c.eml", Date: "2026-12-21 10:00:00"}}},
	}}
	total, rows := ListFolderMails(m, "其他文件夹", 1, 50)
	if total != 2 || len(rows) != 2 {
		t.Fatalf("total=%d rows=%+v", total, rows)
	}
	if rows[0].Name != "b.eml" || rows[1].Name != "a.eml" {
		t.Fatalf("rows not sorted newest first across subtree: %+v", rows)
	}
	if rows[0].Folder != "其他文件夹/电脑补助" || rows[1].Folder != "其他文件夹" {
		t.Fatalf("unexpected folders: %+v", rows)
	}
}
