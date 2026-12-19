package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Noodle-face/drumbrain/internal/session"
)

func newTestServer(t *testing.T) *Server {
	t.Helper()
	s, err := session.New("", nil)
	if err != nil {
		t.Fatal(err)
	}
	return New(s, "", "test")
}

func TestDesktopRefusesOtherHosts(t *testing.T) {
	srv := newTestServer(t)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "http://evil.example/api/state", nil)
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("foreign Host: got %d, want 403", rec.Code)
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("POST", "http://127.0.0.1:8000/api/undo", strings.NewReader("{}"))
	req.Header.Set("Origin", "http://evil.example")
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("foreign Origin: got %d, want 403", rec.Code)
	}
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest("GET", "http://127.0.0.1:8000/api/state", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("localhost: got %d", rec.Code)
	}
}

func TestInProcessWebMode(t *testing.T) {
	srv := newTestServer(t)
	srv.NoSongLinks = true
	h := srv.InProcess()
	do := func(method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(method, "https://someone.github.io"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		h.ServeHTTP(rec, req)
		return rec
	}
	if rec := do("GET", "/api/state", ""); rec.Code != http.StatusOK {
		t.Fatalf("state: %d %s", rec.Code, rec.Body)
	}
	rec := do("POST", "/api/chat", `{"text":"like https://www.youtube.com/watch?v=x from 0:00 to 0:30"}`)
	var out replyView
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || out.Reply == nil || out.Reply.Text != NoSongLinksText {
		t.Fatalf("song link in chat: %d %s", rec.Code, rec.Body)
	}
	if rec := do("POST", "/api/reference/link", `{"source":"https://x.example/a","start":0,"end":10}`); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "desktop") {
		t.Fatalf("reference link: %d %s", rec.Code, rec.Body)
	}
	if rec := do("POST", "/api/chat", `{"text":"blast beat at 200"}`); rec.Code != http.StatusOK {
		t.Fatalf("chat: %d %s", rec.Code, rec.Body)
	}
	rec = do("GET", "/api/take/2.mid", "")
	if rec.Code != http.StatusOK || !bytes.HasPrefix(rec.Body.Bytes(), []byte("MThd")) {
		t.Fatalf("MIDI export: %d %q", rec.Code, rec.Body.Bytes()[:min(8, rec.Body.Len())])
	}
}
