package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newTestServer(t *testing.T) (*Server, string) {
	t.Helper()
	dir := t.TempDir()
	base := filepath.Join(dir, "wells")
	incoming := filepath.Join(dir, "incoming")
	for _, path := range []string{filepath.Join(base, "well_101"), incoming} {
		if err := os.MkdirAll(path, 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
	}
	if err := os.WriteFile(filepath.Join(incoming, "well_101_act.txt"), []byte("data"), 0o644); err != nil {
		t.Fatalf("write incoming: %v", err)
	}
	rules := `{"active_pads":["101"],"category_rules":[{"name":"Акты","target_subfolder":"Документы","keywords":[],"extensions":["txt"]}]}`
	if err := os.WriteFile(filepath.Join(dir, "rules.json"), []byte(rules), 0o644); err != nil {
		t.Fatalf("write rules: %v", err)
	}
	srv, err := newAt(dir)
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	return srv, dir
}

func doJSON(t *testing.T, srv *Server, path, body string, dst any) int {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1"+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(csrfHeader, srv.csrfToken)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if dst != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), dst); err != nil {
			t.Fatalf("%s decode: %v (%s)", path, err, rec.Body.String())
		}
	}
	return rec.Code
}

func TestStateServeIndex(t *testing.T) {
	srv, _ := newTestServer(t)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1/", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Korin+") {
		t.Fatalf("index: code=%d", rec.Code)
	}

	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/state", nil))
	var state stateResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &state); err != nil {
		t.Fatalf("state decode: %v", err)
	}
	if state.RulesCount != 1 || len(state.ActivePads) != 1 {
		t.Fatalf("unexpected state: %+v", state)
	}
}

func TestScanPadsAndDryRun(t *testing.T) {
	srv, dir := newTestServer(t)

	var scanned stateResponse
	if code := doJSON(t, srv, "/api/scan", `{"base_wells_root":`+quote(filepath.Join(dir, "wells"))+`}`, &scanned); code != http.StatusOK {
		t.Fatalf("scan: %d", code)
	}
	if scanned.WellsCount != 1 || scanned.PadsCount != 1 {
		t.Fatalf("scan counts: %+v", scanned)
	}

	var pads struct {
		ActivePads []string `json:"active_pads"`
	}
	if code := doJSON(t, srv, "/api/pads", `{"active_pads":["101"," 102 "]}`, &pads); code != http.StatusOK {
		t.Fatalf("pads: %d", code)
	}
	if len(pads.ActivePads) != 2 || pads.ActivePads[1] != "102" {
		t.Fatalf("pads normalize: %+v", pads.ActivePads)
	}
}

func TestRunDryRun(t *testing.T) {
	srv, dir := newTestServer(t)
	body := `{"base_wells_root":` + quote(filepath.Join(dir, "wells")) +
		`,"incoming_dir":` + quote(filepath.Join(dir, "incoming")) + `,"dry_run":true}`
	var results []struct {
		FileName string
		Status   string
	}
	if code := doJSON(t, srv, "/api/run", body, &results); code != http.StatusOK {
		t.Fatalf("run: %d", code)
	}
	if len(results) != 1 || results[0].Status != "DRY-RUN" || results[0].FileName != "well_101_act.txt" {
		t.Fatalf("unexpected results: %+v", results)
	}
	if _, err := os.Stat(filepath.Join(dir, "incoming", "well_101_act.txt")); err != nil {
		t.Fatalf("dry run moved file: %v", err)
	}
}

func quote(s string) string {
	data, _ := json.Marshal(s)
	return string(data)
}
