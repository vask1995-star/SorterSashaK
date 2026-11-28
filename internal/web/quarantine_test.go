package web

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"drilling-dispatcher/internal/models"
)

func TestQuarantineResolveMovesFileAndSavesKeyword(t *testing.T) {
	srv, dir := newTestServer(t)

	var scanned stateResponse
	if code := doJSON(t, srv, "/api/scan", `{"base_wells_root":`+quote(filepath.Join(dir, "wells"))+`}`, &scanned); code != http.StatusOK {
		t.Fatalf("scan: %d", code)
	}

	quarantineDir := filepath.Join(dir, "incoming", "_UNRESOLVED", "UNKNOWN")
	if err := os.MkdirAll(quarantineDir, 0o755); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(quarantineDir, "mystery_doc.txt")
	if err := os.WriteFile(src, []byte("payload"), 0o644); err != nil {
		t.Fatal(err)
	}

	body := `{"file_path":` + quote(src) + `,"well_key":"101","rule_index":0,"add_keyword":"Новый"}`
	var response struct {
		TargetPath string `json:"target_path"`
		RulesCount int    `json:"rules_count"`
	}
	if code := doJSON(t, srv, "/api/quarantine/resolve", body, &response); code != http.StatusOK {
		t.Fatalf("resolve: %d", code)
	}

	expected := filepath.Join(dir, "wells", "well_101", "Документы", "mystery_doc.txt")
	if response.TargetPath != expected {
		t.Fatalf("target = %q, want %q", response.TargetPath, expected)
	}
	if _, err := os.Stat(expected); err != nil {
		t.Fatalf("resolved file missing: %v", err)
	}
	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Fatalf("quarantined file still present: %v", err)
	}

	data, err := os.ReadFile(filepath.Join(dir, "rules.json"))
	if err != nil {
		t.Fatalf("read rules: %v", err)
	}
	var rules models.RulesConfig
	if err := json.Unmarshal(data, &rules); err != nil {
		t.Fatalf("parse rules: %v", err)
	}
	if len(rules.CategoryRules) != 1 || !hasKeyword(rules.CategoryRules[0].Keywords, "новый") {
		t.Fatalf("keyword not persisted: %+v", rules.CategoryRules)
	}
	if !hasKeyword(srv.dispatcher.Rules.CategoryRules[0].Keywords, "новый") {
		t.Fatal("rules were not reloaded in memory")
	}
}

func hasKeyword(keywords []string, want string) bool {
	for _, keyword := range keywords {
		if keyword == want {
			return true
		}
	}
	return false
}
