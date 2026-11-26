package engine

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"drilling-dispatcher/internal/models"
)

func loadRulesForTest(t *testing.T) *models.RulesConfig {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "rules.json"))
	if err != nil {
		t.Fatalf("read rules.json: %v", err)
	}
	var rules models.RulesConfig
	if err := json.Unmarshal(data, &rules); err != nil {
		t.Fatalf("parse rules.json: %v", err)
	}
	return &rules
}

func writeFileForTest(t *testing.T, dir, name, content string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
	return path
}

func TestDiscoverWells(t *testing.T) {
	root := t.TempDir()
	for _, dir := range []string{"Well 217-03", "Well 217-04", "Well 146-03"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	d := NewDispatcher(loadRulesForTest(t))
	wells, pads, err := d.DiscoverWells(root)
	if err != nil {
		t.Fatalf("DiscoverWells: %v", err)
	}
	if wells != 3 || pads != 2 {
		t.Fatalf("counts = %d wells / %d pads, want 3 / 2", wells, pads)
	}

	latest := filepath.Join(root, "Well 217-04")
	for _, key := range []string{"217-04", "21704"} {
		if got := d.WellsMap[key]; got != latest {
			t.Errorf("WellsMap[%q] = %q, want %q", key, got, latest)
		}
	}
	if got := d.PadsMap["217"]; got != latest {
		t.Errorf("PadsMap[217] = %q, want %q", got, latest)
	}
}

func TestDiscoverWellsPrefersLatestZSPO(t *testing.T) {
	root := t.TempDir()
	const (
		older = "7163000888-Russkoe-Pad 25-Well 25-10Б"
		newer = "7163000905-Russkoe-Pad 25-Well 25-09"
	)
	for _, dir := range []string{older, newer} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	d := NewDispatcher(loadRulesForTest(t))
	wells, pads, err := d.DiscoverWells(root)
	if err != nil {
		t.Fatalf("DiscoverWells: %v", err)
	}
	if wells != 2 || pads != 1 {
		t.Fatalf("counts = %d wells / %d pads, want 2 / 1", wells, pads)
	}
	latestDir := filepath.Join(root, newer)
	if got := d.PadsMap["25"]; got != latestDir {
		t.Fatalf("PadsMap[25] = %q, want %q", got, latestDir)
	}

	incoming := filepath.Join(root, "incoming")
	cases := map[string]string{
		"Assets_Русское_25_25.Nov.26.xlsx":            filepath.Join("400_Perform Services", "01 DD", "11 Assets"),
		"EMS_Backload_Русское_25_База НУР_241126.msg": filepath.Join("300_Mobilize Resourses", "02 EMS", "Backload"),
	}
	for name, sub := range cases {
		src := writeFileForTest(t, incoming, name, name)
		res := d.ProcessFile(src, incoming, true)
		if res.Status != statusDryRun {
			t.Errorf("%s status = %q, want %q (%s)", name, res.Status, statusDryRun, res.Message)
			continue
		}
		if res.WellID != "Куст 25 -> Последняя скв" {
			t.Errorf("%s WellID = %q, want latest pad well", name, res.WellID)
		}
		if got, want := filepath.Dir(res.TargetPath), filepath.Join(latestDir, sub); got != want {
			t.Errorf("%s dir = %q, want %q", name, got, want)
		}
	}
}

func TestProcessBatchRoutesFiles(t *testing.T) {
	root := t.TempDir()
	wellsRoot := filepath.Join(root, "wells")
	incoming := filepath.Join(root, "incoming")
	for _, dir := range []string{"Well 146-03", "Well 217-03", "Well 217-04"} {
		if err := os.MkdirAll(filepath.Join(wellsRoot, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(incoming, 0o755); err != nil {
		t.Fatal(err)
	}

	d := NewDispatcher(loadRulesForTest(t))
	if _, _, err := d.DiscoverWells(wellsRoot); err != nil {
		t.Fatalf("DiscoverWells: %v", err)
	}

	const (
		wellName = "RUSS_146_146-03_HOR_RT_MD_2065.msg"
		padName  = "RE_ Русское 217_Доступ партии ННБ к ИС КИУСС - Well online.msg"
		rawName  = "scan_007.txt"
	)
	wellSrc := writeFileForTest(t, incoming, wellName, "hor payload")
	writeFileForTest(t, incoming, padName, "sibintek payload")
	writeFileForTest(t, incoming, rawName, "unclassified payload")

	results := d.ProcessBatch(incoming, false, nil)
	if len(results) != 3 {
		t.Fatalf("results = %d, want 3", len(results))
	}
	byName := make(map[string]models.DispatchResult, len(results))
	for _, res := range results {
		byName[res.FileName] = res
	}

	wellRes := byName[wellName]
	wellDest := filepath.Join(wellsRoot, "Well 146-03", "400_Perform Services", "02 MWD", "14 E-mails", "ИГиРГИ", "HOR", wellName)
	if wellRes.Status != statusMoved {
		t.Errorf("well file status = %q, want %q", wellRes.Status, statusMoved)
	}
	if wellRes.WellID != "146-03" {
		t.Errorf("well file WellID = %q, want 146-03", wellRes.WellID)
	}
	if wellRes.TargetPath != wellDest || !pathExists(wellDest) {
		t.Errorf("well file target = %q (exists=%v), want %q", wellRes.TargetPath, pathExists(wellDest), wellDest)
	}
	if pathExists(wellSrc) {
		t.Errorf("well source %q was not moved", wellSrc)
	}

	padRes := byName[padName]
	padDir := filepath.Join(wellsRoot, "Well 217-04", "400_Perform Services", "02 MWD", "14 E-mails", "СИБИНТЕК")
	if padRes.Status != statusMoved {
		t.Errorf("pad file status = %q, want %q", padRes.Status, statusMoved)
	}
	if filepath.Dir(padRes.TargetPath) != padDir {
		t.Errorf("pad file dir = %q, want %q", filepath.Dir(padRes.TargetPath), padDir)
	}
	if !strings.HasPrefix(filepath.Base(padRes.TargetPath), "1_") {
		t.Errorf("pad file name = %q, want auto-numbered prefix", filepath.Base(padRes.TargetPath))
	}
	if !pathExists(padRes.TargetPath) {
		t.Errorf("pad file %q was not moved", padRes.TargetPath)
	}

	rawRes := byName[rawName]
	rawDir := filepath.Join(incoming, "_UNRESOLVED", "UNCLASSIFIED_RULES", "UNKNOWN_ENTITY")
	if rawRes.Status != statusQuarantine {
		t.Errorf("raw file status = %q, want %q", rawRes.Status, statusQuarantine)
	}
	if filepath.Dir(rawRes.TargetPath) != rawDir {
		t.Errorf("raw file dir = %q, want %q", filepath.Dir(rawRes.TargetPath), rawDir)
	}
	if !pathExists(rawRes.TargetPath) {
		t.Errorf("raw file %q was not moved", rawRes.TargetPath)
	}

	repeat := writeFileForTest(t, incoming, wellName, "hor payload")
	dup := d.ProcessFile(repeat, incoming, false)
	if dup.Status != statusSkipped {
		t.Errorf("duplicate status = %q, want %q", dup.Status, statusSkipped)
	}
	if pathExists(repeat) {
		t.Errorf("duplicate source %q should be moved out of incoming", repeat)
	}
	if !pathExists(filepath.Join(incoming, "_DUPLICATES", wellName)) {
		t.Errorf("duplicate %q was not parked in _DUPLICATES", wellName)
	}
}
