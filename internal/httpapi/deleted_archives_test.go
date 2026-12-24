package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"foxmail-archive/internal/config"
	"foxmail-archive/internal/store"
)

func TestDeletedArchivesListAndRestoreAPI(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "archive.zip")
	if err := os.WriteFile(zipPath, []byte("zip-placeholder"), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(dir, "tasks.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	task := &store.Task{
		ID: "t-deleted", Mailbox: "a@b.com", ImapHost: "imap.example.com", ImapPort: 993,
		Status: store.StatusSuccess, FolderCount: 1, MailCount: 2, DoneCount: 2,
		TotalSize: 128, ArchiveDir: dir, ZipPath: zipPath,
		CreateTime: "2026-12-24 10:00:00", StartTime: "2026-12-24 10:00:01", EndTime: "2026-12-24 10:00:10",
	}
	if err := st.CreateTask(task); err != nil {
		t.Fatal(err)
	}
	if err := st.FolderTotalsSet(task.ID, []store.FolderTotal{{Raw: "INBOX", Display: "收件箱", MailTotal: 2, SizeTotal: 128}}); err != nil {
		t.Fatal(err)
	}
	if err := st.AddRetry(task.ID, "continue", task.Mailbox, 1, 1, "继续测试", "已提交"); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteTaskKeepArchive(task.ID); err != nil {
		t.Fatal(err)
	}

	h := New(Deps{Cfg: &config.Config{Host: "127.0.0.1", AppDir: dir}, Store: st})

	getReq := httptest.NewRequest(http.MethodGet, "/api/archive/deleted", nil)
	getReq.Host = "127.0.0.1:8765"
	getRec := httptest.NewRecorder()
	h.ServeHTTP(getRec, getReq)
	if getRec.Code != http.StatusOK {
		t.Fatalf("list status=%d body=%s", getRec.Code, getRec.Body.String())
	}
	var listResp struct {
		OK   bool `json:"ok"`
		Data struct {
			Items []store.DeletedArchive `json:"items"`
		} `json:"data"`
	}
	if err := json.Unmarshal(getRec.Body.Bytes(), &listResp); err != nil {
		t.Fatal(err)
	}
	if !listResp.OK || len(listResp.Data.Items) != 1 {
		t.Fatalf("list response unexpected: %s", getRec.Body.String())
	}
	item := listResp.Data.Items[0]
	if item.ID != task.ID || item.Mailbox != task.Mailbox || item.Missing || item.MailCount != 2 || item.TotalSize != 128 {
		t.Fatalf("deleted item unexpected: %+v", item)
	}

	body, _ := json.Marshal(map[string]any{"ids": []string{task.ID}})
	postReq := httptest.NewRequest(http.MethodPost, "/api/archive/deleted/restore", bytes.NewReader(body))
	postReq.Host = "127.0.0.1:8765"
	postReq.Header.Set("Content-Type", "application/json")
	postReq.Header.Set("X-Foxmail-Archive", "1")
	postRec := httptest.NewRecorder()
	h.ServeHTTP(postRec, postReq)
	if postRec.Code != http.StatusOK {
		t.Fatalf("restore status=%d body=%s", postRec.Code, postRec.Body.String())
	}
	var restoreResp struct {
		OK   bool `json:"ok"`
		Data struct {
			Restored int                    `json:"restored"`
			Failed   []store.RestoreFailure `json:"failed"`
		} `json:"data"`
	}
	if err := json.Unmarshal(postRec.Body.Bytes(), &restoreResp); err != nil {
		t.Fatal(err)
	}
	if !restoreResp.OK || restoreResp.Data.Restored != 1 || len(restoreResp.Data.Failed) != 0 {
		t.Fatalf("restore response unexpected: %s", postRec.Body.String())
	}
	got, err := st.GetTask(task.ID)
	if err != nil || got == nil || got.MailCount != 2 || got.TotalSize != 128 {
		t.Fatalf("restored task unexpected: %+v err=%v", got, err)
	}
	folders, err := st.FolderProgress(task.ID)
	if err != nil || len(folders) != 1 {
		t.Fatalf("restored folders unexpected: %+v err=%v", folders, err)
	}
	retries, err := st.ListRetries(task.ID)
	if err != nil || len(retries) != 1 {
		t.Fatalf("restored retries unexpected: %+v err=%v", retries, err)
	}
}
