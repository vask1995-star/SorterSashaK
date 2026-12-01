package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"drilling-dispatcher/internal/models"
)

func doMethod(t *testing.T, srv *Server, method, path, body string, dst any) int {
	t.Helper()
	req := httptest.NewRequest(method, "http://127.0.0.1"+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(csrfHeader, srv.csrfToken)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if dst != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), dst); err != nil {
			t.Fatalf("%s %s decode: %v (%s)", method, path, err, rec.Body.String())
		}
	}
	return rec.Code
}

type rulesResponse struct {
	Index      int                   `json:"index"`
	Rules      []models.CategoryRule `json:"rules"`
	RulesCount int                   `json:"rules_count"`
}

func TestRulesCreateTopBottomAndValidate(t *testing.T) {
	srv, dir := newTestServer(t)

	var created rulesResponse
	body := `{"position":"top","rule":{"name":" Новые ","target_subfolder":" Новые ",` +
		`"keywords":[" Важно ","важно"],"extensions":[".TXT","txt"]}}`
	if code := doMethod(t, srv, http.MethodPost, "/api/rules", body, &created); code != http.StatusCreated {
		t.Fatalf("create top: %d", code)
	}
	if created.Index != 0 || created.RulesCount != 2 || created.Rules[0].Name != "Новые" {
		t.Fatalf("unexpected top insert: %+v", created)
	}
	first := created.Rules[0]
	if len(first.Keywords) != 1 || first.Keywords[0] != "важно" || len(first.Extensions) != 1 || first.Extensions[0] != "txt" {
		t.Fatalf("keywords/extensions not normalized: %+v", first)
	}

	var bottom rulesResponse
	if code := doMethod(t, srv, http.MethodPost, "/api/rules",
		`{"rule":{"name":"PDF","target_subfolder":"Файлы","extensions":["pdf"]}}`, &bottom); code != http.StatusCreated {
		t.Fatalf("create bottom: %d", code)
	}
	if bottom.Index != 2 || bottom.RulesCount != 3 || bottom.Rules[2].Name != "PDF" {
		t.Fatalf("unexpected bottom insert: %+v", bottom)
	}

	data, err := os.ReadFile(filepath.Join(dir, "rules.json"))
	if err != nil {
		t.Fatalf("read rules: %v", err)
	}
	var disk models.RulesConfig
	if err := json.Unmarshal(data, &disk); err != nil {
		t.Fatalf("parse rules: %v", err)
	}
	if len(disk.CategoryRules) != 3 || disk.CategoryRules[0].Name != "Новые" {
		t.Fatalf("rules not persisted: %+v", disk.CategoryRules)
	}

	cases := map[string]string{
		"empty name":       `{"rule":{"name":"  ","target_subfolder":"X","extensions":["txt"]}}`,
		"no matchers":      `{"rule":{"name":"X","target_subfolder":"X"}}`,
		"unsafe path":      `{"rule":{"name":"X","target_subfolder":"../escape","extensions":["txt"]}}`,
		"missing target":   `{"rule":{"name":"X","extensions":["txt"]}}`,
		"unclassified dir": `{"rule":{"name":"X","target_subfolder":"_UNCLASSIFIED","extensions":["txt"]}}`,
	}
	for name, payload := range cases {
		if code := doMethod(t, srv, http.MethodPost, "/api/rules", payload, nil); code != http.StatusBadRequest {
			t.Fatalf("%s: code = %d, want 400", name, code)
		}
	}
}

func TestRulesUpdateDeleteAndReorder(t *testing.T) {
	srv, _ := newTestServer(t)

	var updated rulesResponse
	body := `{"rule":{"name":"Акты 2","target_subfolder":"Документы 2","keywords":["акт"],"extensions":["docx"]}}`
	if code := doMethod(t, srv, http.MethodPut, "/api/rules/0", body, &updated); code != http.StatusOK {
		t.Fatalf("update: %d", code)
	}
	if updated.RulesCount != 1 || updated.Rules[0].Name != "Акты 2" {
		t.Fatalf("unexpected update: %+v", updated)
	}
	if code := doMethod(t, srv, http.MethodPut, "/api/rules/abc", body, nil); code != http.StatusBadRequest {
		t.Fatalf("non numeric index: %d", code)
	}
	if code := doMethod(t, srv, http.MethodPut, "/api/rules/7", body, nil); code != http.StatusNotFound {
		t.Fatalf("out of range index: %d", code)
	}

	var added rulesResponse
	if code := doMethod(t, srv, http.MethodPost, "/api/rules",
		`{"rule":{"name":"PDF","target_subfolder":"Файлы","extensions":["pdf"]}}`, &added); code != http.StatusCreated {
		t.Fatalf("add rule: %d", code)
	}

	var reordered rulesResponse
	if code := doMethod(t, srv, http.MethodPost, "/api/rules/reorder", `{"from":1,"to":0}`, &reordered); code != http.StatusOK {
		t.Fatalf("reorder: %d", code)
	}
	if len(reordered.Rules) != 2 || reordered.Rules[0].Name != "PDF" {
		t.Fatalf("unexpected order: %+v", reordered.Rules)
	}
	if code := doMethod(t, srv, http.MethodPost, "/api/rules/reorder", `{"from":0,"to":9}`, nil); code != http.StatusBadRequest {
		t.Fatalf("invalid reorder: %d", code)
	}

	var deleted rulesResponse
	if code := doMethod(t, srv, http.MethodDelete, "/api/rules/0", "", &deleted); code != http.StatusOK {
		t.Fatalf("delete: %d", code)
	}
	if deleted.RulesCount != 1 || len(srv.dispatcher.Rules.CategoryRules) != 1 {
		t.Fatalf("rule not deleted: %+v", deleted)
	}
	if code := doMethod(t, srv, http.MethodDelete, "/api/rules/0", "", nil); code != http.StatusOK {
		t.Fatalf("second delete: %d", code)
	}
	if code := doMethod(t, srv, http.MethodDelete, "/api/rules/0", "", nil); code != http.StatusNotFound {
		t.Fatalf("missing rule delete: %d", code)
	}
}

func TestQuarantineNewRuleIsUsedByClassifier(t *testing.T) {
	srv, dir := newTestServer(t)

	var scanned stateResponse
	if code := doJSON(t, srv, "/api/scan", `{"base_wells_root":`+quote(filepath.Join(dir, "wells"))+`}`, &scanned); code != http.StatusOK {
		t.Fatalf("scan: %d", code)
	}

	quarantineDir := filepath.Join(dir, "incoming", "_UNRESOLVED", "UNKNOWN")
	if err := os.MkdirAll(quarantineDir, 0o755); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(quarantineDir, "mystery.txt")
	if err := os.WriteFile(src, []byte("payload"), 0o644); err != nil {
		t.Fatal(err)
	}

	body := `{"file_path":` + quote(src) + `,"well_key":"101","position":"top","new_rule":{` +
		`"name":"Тайны","target_subfolder":"Тайны","keywords":["mystery"],"extensions":["txt"]}}`
	var resolved struct {
		TargetPath string `json:"target_path"`
		RuleIndex  int    `json:"rule_index"`
		RulesCount int    `json:"rules_count"`
	}
	if code := doMethod(t, srv, http.MethodPost, "/api/quarantine/resolve", body, &resolved); code != http.StatusOK {
		t.Fatalf("resolve: %d", code)
	}
	expected := filepath.Join(dir, "wells", "well_101", "Тайны", "mystery.txt")
	if resolved.TargetPath != expected || resolved.RuleIndex != 0 || resolved.RulesCount != 2 {
		t.Fatalf("unexpected resolve response: %+v", resolved)
	}
	if _, err := os.Stat(expected); err != nil {
		t.Fatalf("resolved file missing: %v", err)
	}

	incomingFile := filepath.Join(dir, "incoming", "101_mystery.txt")
	if err := os.WriteFile(incomingFile, []byte("different payload"), 0o644); err != nil {
		t.Fatal(err)
	}
	runBody := `{"base_wells_root":` + quote(filepath.Join(dir, "wells")) +
		`,"incoming_dir":` + quote(filepath.Join(dir, "incoming")) + `,"dry_run":true}`
	var results []models.DispatchResult
	if code := doMethod(t, srv, http.MethodPost, "/api/run", runBody, &results); code != http.StatusOK {
		t.Fatalf("run: %d", code)
	}
	var found bool
	for _, res := range results {
		if res.FileName != "101_mystery.txt" {
			continue
		}
		found = true
		if res.Status != "DRY-RUN" || res.TargetPath != filepath.Join(dir, "wells", "well_101", "Тайны", "101_mystery.txt") {
			t.Fatalf("new rule not applied: %+v", res)
		}
	}
	if !found {
		t.Fatalf("file not processed: %+v", results)
	}
	if len(srv.dispatcher.Rules.CategoryRules) != 2 || srv.dispatcher.Rules.CategoryRules[0].Name != "Тайны" {
		t.Fatalf("rules not reloaded: %+v", srv.dispatcher.Rules.CategoryRules)
	}
}
