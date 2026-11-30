package web

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"drilling-dispatcher/internal/engine"
)

func TestSecurityMiddlewareHostOriginAndCSRF(t *testing.T) {
	srv, _ := newTestServer(t)
	h := srv.Handler()

	// Bad Host (DNS rebinding).
	req := httptest.NewRequest(http.MethodGet, "http://evil.com/api/state", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("bad host code = %d, want 403", rec.Code)
	}

	// Cross-origin POST even with application/json and valid CSRF token.
	req = httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8080/api/reload", strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "http://evil.com")
	req.Header.Set(csrfHeader, srv.csrfToken)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cross-origin code = %d, want 403", rec.Code)
	}

	// Missing or invalid CSRF token on POST.
	req = httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8080/api/reload", strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "http://127.0.0.1:8080")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("missing csrf code = %d, want 403", rec.Code)
	}

	// Index injects CSRF meta token and valid POST passes.
	idxRec := httptest.NewRecorder()
	h.ServeHTTP(idxRec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/", nil))
	if !strings.Contains(idxRec.Body.String(), srv.csrfToken) {
		t.Fatal("index.html missing injected csrf token")
	}
	req = httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8080/api/reload", strings.NewReader(`{}`))
	req.Header.Set("Origin", "http://127.0.0.1:8080")
	req.Header.Set(csrfHeader, srv.csrfToken)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("valid csrf POST code = %d, want 200 (%s)", rec.Code, rec.Body.String())
	}
}

func TestQuarantineSecurityDeleteOverwriteAndUndo(t *testing.T) {
	dir := t.TempDir()
	wells := filepath.Join(dir, "wells")
	incoming := filepath.Join(dir, "incoming")
	outside := filepath.Join(dir, "outside.txt")
	_ = os.MkdirAll(filepath.Join(wells, "well_101", "Документы"), 0o755)
	_ = os.MkdirAll(filepath.Join(incoming, "_UNRESOLVED"), 0o755)
	_ = os.WriteFile(outside, []byte("secret"), 0o644)

	rules := `{"active_pads":["101"],"category_rules":[
		{"name":"Docs","target_subfolder":"Документы","keywords":[],"extensions":["txt"],"overwrite":true},
		{"name":"Del","delete":true,"keywords":[],"extensions":["tmp"]}
	]}`
	_ = os.WriteFile(filepath.Join(dir, "rules.json"), []byte(rules), 0o644)
	srv, err := newAt(dir)
	if err != nil {
		t.Fatal(err)
	}
	srv.settings.LastIncomingDir = incoming
	doJSON(t, srv, "/api/scan", `{"base_wells_root":`+quote(wells)+`}`, nil)

	// Reject outside file_path.
	if code := doJSON(t, srv, "/api/quarantine/resolve",
		`{"file_path":`+quote(outside)+`,"well_key":"101","rule_index":0}`, nil); code != http.StatusBadRequest {
		t.Fatalf("outside file_path code = %d, want 400", code)
	}

	// Overwrite + Undo restores previous target and quarantine source.
	existing := filepath.Join(wells, "well_101", "Документы", "doc.txt")
	_ = os.WriteFile(existing, []byte("old"), 0o644)
	qSrc := filepath.Join(incoming, "_UNRESOLVED", "doc.txt")
	_ = os.WriteFile(qSrc, []byte("new"), 0o644)
	if code := doJSON(t, srv, "/api/quarantine/resolve",
		`{"file_path":`+quote(qSrc)+`,"well_key":"101","rule_index":0}`, nil); code != http.StatusOK {
		t.Fatalf("quarantine overwrite failed: %d", code)
	}
	if got, _ := os.ReadFile(existing); string(got) != "new" {
		t.Fatalf("target = %q, want new", got)
	}
	if code := doJSON(t, srv, "/api/undo", `{}`, nil); code != http.StatusOK {
		t.Fatalf("undo failed: %d", code)
	}
	if got, _ := os.ReadFile(existing); string(got) != "old" {
		t.Fatalf("undo did not restore old: %q", got)
	}
	if got, _ := os.ReadFile(qSrc); string(got) != "new" {
		t.Fatalf("undo did not restore qSrc: %q", got)
	}

	// Delete rule removes file inside incoming.
	delSrc := filepath.Join(incoming, "_UNRESOLVED", "old.tmp")
	_ = os.WriteFile(delSrc, []byte("trash"), 0o644)
	if code := doJSON(t, srv, "/api/quarantine/resolve",
		`{"file_path":`+quote(delSrc)+`,"well_key":"101","rule_index":1}`, nil); code != http.StatusOK {
		t.Fatalf("quarantine delete failed: %d", code)
	}
	if _, err := os.Stat(delSrc); !os.IsNotExist(err) {
		t.Fatalf("deleted file still exists")
	}
}

func TestHandleUndoPartialFailureReturnsConflictWithLogs(t *testing.T) {
	srv, dir := newTestServer(t)
	wells := filepath.Join(dir, "wells")
	incoming := filepath.Join(dir, "incoming")
	srv.settings.BaseWellsRoot = wells
	srv.settings.LastIncomingDir = incoming

	dst := filepath.Join(wells, "well_101", "a.txt")
	src := filepath.Join(incoming, "a.txt")
	_ = os.WriteFile(dst, []byte("moved"), 0o644)
	_ = os.WriteFile(src, []byte("conflict"), 0o644)
	_ = engine.SaveLastRun(srv.lastRunPath, engine.LastRunManifest{
		Timestamp: "2026-11-30T00:00:00Z", BaseRoot: wells, IncomingDir: incoming,
		Records: []engine.UndoRecord{{Src: src, Dst: dst, Action: "move"}},
	})

	var resp map[string]any
	code := doJSON(t, srv, "/api/undo", `{}`, &resp)
	if code != http.StatusConflict {
		t.Fatalf("partial undo code = %d, want 409 (%v)", code, resp)
	}
	if ok, _ := resp["ok"].(bool); ok || resp["log"] == nil {
		t.Fatalf("expected ok=false with partial log: %v", resp)
	}
}

func TestAuditCancellationAndZipLimitsAndConcurrency(t *testing.T) {
	srv, dir := newTestServer(t)
	incoming := filepath.Join(dir, "incoming")
	doJSON(t, srv, "/api/scan", `{"base_wells_root":`+quote(filepath.Join(dir, "wells"))+`}`, nil)
	srv.settings.LastIncomingDir = incoming

	// Oversized entry count ZIP is skipped cleanly in CollectIncomingFilesContext.
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for i := 0; i < 2050; i++ {
		w, _ := zw.Create("f" + string(rune('a'+(i%26))) + ".txt")
		_, _ = w.Write([]byte("x"))
	}
	_ = zw.Close()
	_ = os.WriteFile(filepath.Join(incoming, "many.zip"), buf.Bytes(), 0o644)
	files := engine.CollectIncomingFilesContext(context.Background(), incoming)
	for _, f := range files {
		if strings.HasPrefix(f, "many.zip/") {
			t.Fatalf("oversized zip entries should be skipped, got %q", f)
		}
	}

	// Cancelled audit context returns 504 without leaking goroutines.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/audit", nil).WithContext(ctx)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusGatewayTimeout {
		t.Fatalf("cancelled audit code = %d, want 504", rec.Code)
	}

	// Concurrent handlers under -race.
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(3)
		go func() {
			defer wg.Done()
			r := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/audit", nil)
			srv.Handler().ServeHTTP(httptest.NewRecorder(), r)
		}()
		go func() {
			defer wg.Done()
			r := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/state", nil)
			srv.Handler().ServeHTTP(httptest.NewRecorder(), r)
		}()
		go func() {
			defer wg.Done()
			doJSON(t, srv, "/api/outlook/fetch", `{"incoming_dir":`+quote(filepath.Join(dir, "missing"))+`}`, nil)
		}()
	}
	wg.Wait()
	_ = json.Marshal
}

func TestHandleRunDoesNotCorruptSettingsOnDiscoverError(t *testing.T) {
	srv, dir := newTestServer(t)
	validWells := filepath.Join(dir, "wells")
	doJSON(t, srv, "/api/scan", `{"base_wells_root":`+quote(validWells)+`}`, nil)

	missingWells := filepath.Join(dir, "missing_wells")
	incoming := filepath.Join(dir, "incoming")
	code := doJSON(t, srv, "/api/run", `{"base_wells_root":`+quote(missingWells)+`,"incoming_dir":`+quote(incoming)+`,"dry_run":true}`, nil)
	if code != http.StatusBadRequest {
		t.Fatalf("expected 400 on missing wells root, got %d", code)
	}
	if srv.settings.BaseWellsRoot != validWells {
		t.Fatalf("settings.BaseWellsRoot corrupted to %q, want %q", srv.settings.BaseWellsRoot, validWells)
	}
}
