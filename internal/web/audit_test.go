package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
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
