package web

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestOutlookFetchRejectsInvalidIncomingDir(t *testing.T) {
	srv, _ := newTestServer(t)

	body := `{"outlook_folder":"Входящие","days_back":3,"only_unread":true,"incoming_dir":""}`
	if code := doJSON(t, srv, "/api/outlook/fetch", body, nil); code != http.StatusBadRequest {
		t.Fatalf("empty incoming dir: code=%d, want 400", code)
	}

	missing := filepath.Join(t.TempDir(), "missing")
	if code := doJSON(t, srv, "/api/outlook/fetch", `{"incoming_dir":`+quote(missing)+`}`, nil); code != http.StatusBadRequest {
		t.Fatalf("missing incoming dir: code=%d, want 400", code)
	}
}

func TestOutlookFetchRequiresPost(t *testing.T) {
	srv, _ := newTestServer(t)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/outlook/fetch", nil)
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET: code=%d, want 405", rec.Code)
	}
}
