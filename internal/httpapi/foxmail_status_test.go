package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"foxmail-archive/internal/config"
)

func TestFoxmailStatusAPI(t *testing.T) {
	calls := 0
	running := true
	srv := &Server{
		d: Deps{Cfg: &config.Config{Host: "127.0.0.1", AppDir: t.TempDir()}},
		foxmailDetect: func() bool {
			calls++
			return running
		},
	}
	h := http.Handler(srv)

	query := func() bool {
		req := httptest.NewRequest(http.MethodGet, "/api/foxmail/status", nil)
		req.Host = "127.0.0.1:8765"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
		}
		var resp struct {
			OK   bool `json:"ok"`
			Data struct {
				Running bool `json:"running"`
			} `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		if !resp.OK {
			t.Fatalf("response unexpected: %s", rec.Body.String())
		}
		return resp.Data.Running
	}

	if !query() || !query() {
		t.Fatalf("expected running=true")
	}
	if calls != 1 {
		t.Fatalf("detect calls = %d, want 1 within TTL", calls)
	}

	running = false
	srv.resetFoxmailRunningCache()
	if query() {
		t.Fatalf("expected running=false after reset")
	}
	if calls != 2 {
		t.Fatalf("detect calls = %d, want 2 after reset", calls)
	}

	postReq := httptest.NewRequest(http.MethodPost, "/api/foxmail/status", nil)
	postReq.Host = "127.0.0.1:8765"
	postReq.Header.Set("X-Foxmail-Archive", "1")
	postRec := httptest.NewRecorder()
	h.ServeHTTP(postRec, postReq)
	if postRec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("post status=%d body=%s", postRec.Code, postRec.Body.String())
	}

	badReq := httptest.NewRequest(http.MethodGet, "/api/foxmail/other", nil)
	badReq.Host = "127.0.0.1:8765"
	badRec := httptest.NewRecorder()
	h.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusNotFound {
		t.Fatalf("unknown path status=%d body=%s", badRec.Code, badRec.Body.String())
	}
}
