package httpapi

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"foxmail-archive/internal/config"
	"foxmail-archive/internal/store"
)

func writeTestArchive(t *testing.T, zipPath string, entries map[string]string) {
	t.Helper()
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	for name, body := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, body); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestBrowseDownloadSelectedMails(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "archive.zip")
	writeTestArchive(t, zipPath, map[string]string{
		"001_收件箱/00001_a.eml": "first mail",
		"002_已发送/00002_b.eml": "second mail",
	})
	st, err := store.Open(filepath.Join(dir, "tasks.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.CreateTask(&store.Task{
		ID: "t1", Mailbox: "a@b.com", Status: store.StatusSuccess, ZipPath: zipPath,
	}); err != nil {
		t.Fatal(err)
	}
	h := New(Deps{Cfg: &config.Config{Host: "127.0.0.1"}, Store: st})
	payload, _ := json.Marshal(map[string]any{
		"items": []map[string]string{
			{"task_id": "t1", "folder": "收件箱", "name": "001_收件箱/00001_a.eml"},
			{"task_id": "t1", "folder": "已发送", "name": "00002_b.eml"},
		},
	})
	req := httptest.NewRequest(http.MethodPost, "/api/browse/download", bytes.NewReader(payload))
	req.Host = "127.0.0.1:8765"
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Foxmail-Archive", "1")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	if cd := rec.Header().Get("Content-Disposition"); !strings.Contains(cd, "attachment") || !strings.Contains(cd, ".zip") {
		t.Fatalf("content-disposition = %q", cd)
	}
	zr, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	if err != nil {
		t.Fatalf("open response zip: %v", err)
	}
	got := map[string]string{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(rc)
		_ = rc.Close()
		got[f.Name] = string(data)
	}
	if got["a@b.com/001_收件箱/00001_a.eml"] != "first mail" {
		t.Fatalf("first entry missing: %+v", got)
	}
	if got["a@b.com/002_已发送/00002_b.eml"] != "second mail" {
		t.Fatalf("second entry missing: %+v", got)
	}
}

func TestBrowseDownloadToFolderDirectly(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "archive.zip")
	writeTestArchive(t, zipPath, map[string]string{
		"001_收件箱/00001_a.eml": "first mail",
		"002_已发送/00002_b.eml": "second mail",
	})
	st, err := store.Open(filepath.Join(dir, "tasks.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.CreateTask(&store.Task{
		ID: "t1", Mailbox: "a@b.com", Status: store.StatusSuccess, ZipPath: zipPath,
	}); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(dir, "downloads")
	if err := os.MkdirAll(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dest, "00001_a.eml"), []byte("old file"), 0o644); err != nil {
		t.Fatal(err)
	}
	h := New(Deps{Cfg: &config.Config{Host: "127.0.0.1"}, Store: st})
	payload, _ := json.Marshal(map[string]any{
		"dest_dir": dest,
		"items": []map[string]string{
			{"task_id": "t1", "folder": "收件箱", "name": "001_收件箱/00001_a.eml"},
			{"task_id": "t1", "folder": "已发送", "name": "00002_b.eml"},
		},
	})
	req := httptest.NewRequest(http.MethodPost, "/api/browse/download", bytes.NewReader(payload))
	req.Host = "127.0.0.1:8765"
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Foxmail-Archive", "1")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	var resp struct {
		OK   bool `json:"ok"`
		Data struct {
			Saved int    `json:"saved"`
			Dir   string `json:"dir"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v body=%s", err, rec.Body.String())
	}
	if !resp.OK || resp.Data.Saved != 2 || resp.Data.Dir != dest {
		t.Fatalf("unexpected response: %+v body=%s", resp, rec.Body.String())
	}
	if data, err := os.ReadFile(filepath.Join(dest, "00001_a.eml")); err != nil || string(data) != "old file" {
		t.Fatalf("existing file should not be overwritten: err=%v data=%q", err, string(data))
	}
	if data, err := os.ReadFile(filepath.Join(dest, "00001_a(2).eml")); err != nil || string(data) != "first mail" {
		t.Fatalf("collision file missing/wrong: err=%v data=%q", err, string(data))
	}
	if data, err := os.ReadFile(filepath.Join(dest, "00002_b.eml")); err != nil || string(data) != "second mail" {
		t.Fatalf("second file missing/wrong: err=%v data=%q", err, string(data))
	}
	entries, _ := os.ReadDir(dest)
	if len(entries) != 3 {
		t.Fatalf("unexpected files in dest: %v", entries)
	}
}

func TestBrowseDownloadHasNoItemLimit(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "big.zip")
	const count = 1001
	entries := make(map[string]string, count)
	items := make([]map[string]string, 0, count)
	for i := 0; i < count; i++ {
		name := fmt.Sprintf("001_收件箱/%05d_m.eml", i+1)
		entries[name] = "mail"
		items = append(items, map[string]string{"task_id": "t1", "folder": "收件箱", "name": name})
	}
	writeTestArchive(t, zipPath, entries)
	st, err := store.Open(filepath.Join(dir, "tasks.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.CreateTask(&store.Task{
		ID: "t1", Mailbox: "a@b.com", Status: store.StatusSuccess, ZipPath: zipPath,
	}); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(dir, "downloads")
	if err := os.MkdirAll(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	h := New(Deps{Cfg: &config.Config{Host: "127.0.0.1"}, Store: st})
	payload, _ := json.Marshal(map[string]any{"dest_dir": dest, "items": items})
	req := httptest.NewRequest(http.MethodPost, "/api/browse/download", bytes.NewReader(payload))
	req.Host = "127.0.0.1:8765"
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Foxmail-Archive", "1")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	var resp struct {
		OK   bool `json:"ok"`
		Data struct {
			Saved int `json:"saved"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v body=%s", err, rec.Body.String())
	}
	if !resp.OK || resp.Data.Saved != count {
		t.Fatalf("unexpected response: %+v", resp)
	}
	files, _ := os.ReadDir(dest)
	if len(files) != count {
		t.Fatalf("saved files = %d, want %d", len(files), count)
	}
}

func TestBrowseDownloadRejectsEmptySelection(t *testing.T) {
	h := New(Deps{Cfg: &config.Config{Host: "127.0.0.1"}})
	req := httptest.NewRequest(http.MethodPost, "/api/browse/download", strings.NewReader(`{"items":[]}`))
	req.Host = "127.0.0.1:8765"
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Foxmail-Archive", "1")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
}
