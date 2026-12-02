package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"drilling-dispatcher/internal/engine"
)

// TestAuditRKNBKQuery checks that GET /api/audit honors the rknbk switch.
func TestAuditRKNBKQuery(t *testing.T) {
	srv, dir := newTestServer(t)
	doJSON(t, srv, "/api/scan", `{"base_wells_root":`+quote(filepath.Join(dir, "wells"))+`}`, nil)

	cases := []struct {
		name string
		url  string
		want bool
	}{
		{"default off", "/api/audit", false},
		{"rknbk=1", "/api/audit?rknbk=1", true},
		{"rknbk=true upper", "/api/audit?rknbk=TRUE", true},
		{"rknbk=no", "/api/audit?rknbk=no", false},
	}
	for _, tc := range cases {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1"+tc.url, nil)
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: code = %d, want 200 (%s)", tc.name, rec.Code, rec.Body.String())
		}
		var resp auditResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("%s: decode: %v", tc.name, err)
		}
		if resp.RKNBK != tc.want {
			t.Errorf("%s: rknbk = %v, want %v", tc.name, resp.RKNBK, tc.want)
		}
	}
}

// TestAuditPerRunRKNBK checks per-run РКНБК toggling through the API.
func TestAuditPerRunRKNBK(t *testing.T) {
	srv, dir := newTestServer(t)
	wellDir := filepath.Join(dir, "wells", "Well 101-05")
	write := func(rel string) {
		t.Helper()
		full := filepath.Join(wellDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(full, []byte("payload"), 0o644); err != nil {
			t.Fatalf("write: %v", err)
		}
	}
	const checklist = "400_Perform Services/01 DD/16 Cheklist & HMS"
	write("400_Perform Services/01 DD/04 Actual BHA/КНБК_220.7mm.xlsx")
	write(checklist + "/400/CL-RUS-BUR-SD-DD401.pdf")
	write(checklist + "/500/CL-RUS-BUR-SD-DD401.pdf")

	if code := doJSON(t, srv, "/api/scan",
		`{"base_wells_root":`+quote(filepath.Join(dir, "wells"))+`}`, nil); code != http.StatusOK {
		t.Fatalf("scan: %d", code)
	}

	getAudit := func() auditResponse {
		t.Helper()
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec,
			httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/audit?well=101-05", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("audit: %d (%s)", rec.Code, rec.Body.String())
		}
		var resp auditResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("audit decode: %v", err)
		}
		if len(resp.Wells) != 1 {
			t.Fatalf("wells = %d, want 1", len(resp.Wells))
		}
		return resp
	}

	var saved struct {
		OK    bool   `json:"ok"`
		Well  string `json:"well"`
		Run   string `json:"run"`
		RKNBK bool   `json:"rknbk"`
	}
	if code := doMethod(t, srv, http.MethodPost, "/api/audit/rknbk",
		`{"well":"101-05","run":"400","rknbk":true}`, &saved); code != http.StatusOK {
		t.Fatalf("set rknbk: %d", code)
	}
	if !saved.OK || saved.Well != "101-05" || saved.Run != "400" || !saved.RKNBK {
		t.Fatalf("unexpected save response: %+v", saved)
	}

	cards := getAudit().Wells[0].Cards
	rknbkCard := findRunCard(t, cards, "400")
	fullCard := findRunCard(t, cards, "500")
	if !rknbkCard.RKNBK || fullCard.RKNBK {
		t.Fatalf("rknbk flags: 400=%v 500=%v, want true/false", rknbkCard.RKNBK, fullCard.RKNBK)
	}
	if len(fullCard.Items) <= len(rknbkCard.Items) || fullCard.Required <= rknbkCard.Required {
		t.Errorf("run 500 must keep the full checklist: items=%d/%d required=%d/%d",
			len(fullCard.Items), len(rknbkCard.Items), fullCard.Required, rknbkCard.Required)
	}
	excluded := []string{"performance_report", "deviation", "mwd402", "jsa_003"}
	for _, key := range excluded {
		if hasAuditKey(rknbkCard, key) {
			t.Errorf("%s must be excluded for run 400", key)
		}
		if !hasAuditKey(fullCard, key) {
			t.Errorf("%s must stay for run 500", key)
		}
	}

	if code := doMethod(t, srv, http.MethodPost, "/api/audit/rknbk",
		`{"well":"101-05","run":"400","rknbk":false}`, nil); code != http.StatusOK {
		t.Fatalf("reset rknbk: %d", code)
	}
	resetCard := findRunCard(t, getAudit().Wells[0].Cards, "400")
	if resetCard.RKNBK || len(resetCard.Items) != len(fullCard.Items) {
		t.Fatalf("reset card: rknbk=%v items=%d, want false/%d",
			resetCard.RKNBK, len(resetCard.Items), len(fullCard.Items))
	}
}

func findRunCard(t *testing.T, cards []engine.RunAudit, run string) engine.RunAudit {
	t.Helper()
	for _, card := range cards {
		if card.Run == run {
			return card
		}
	}
	t.Fatalf("run %q not found", run)
	return engine.RunAudit{}
}

func hasAuditKey(card engine.RunAudit, key string) bool {
	for _, item := range card.Items {
		if item.Key == key {
			return true
		}
	}
	return false
}

func TestParseBoolQuery(t *testing.T) {
	for _, value := range []string{"1", "true", "TRUE", "Yes", "on", " ON "} {
		if !parseBoolQuery(value) {
			t.Errorf("parseBoolQuery(%q) = false, want true", value)
		}
	}
	for _, value := range []string{"", "0", "false", "no", "off", "rknbk"} {
		if parseBoolQuery(value) {
			t.Errorf("parseBoolQuery(%q) = true, want false", value)
		}
	}
}
