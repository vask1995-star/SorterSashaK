package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestDuplicateTargetNameSkipped locks that an identical filename already
// present in the destination folder is parked in _DUPLICATES during a live run
// instead of spawning a _copyN sibling, even when payload bytes differ.
func TestDuplicateTargetNameSkipped(t *testing.T) {
	const (
		interfield = "RE_ EMS_Interfield_Русское_25_Русское_25_211126.msg"
		winpul     = "1 Winpul-Russkoe25-25-09-TR-Run200.msg"
	)

	cases := []struct {
		name string
		sub  string
	}{
		{interfield, "300_Mobilize Resourses/02 EMS/Interfield"},
		{winpul, winPulRunDir},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d, incoming, _ := newWinPulTestSetup(t)
			wellPath, ok := d.WellsMap["25-09"]
			if !ok {
				t.Fatalf("well 25-09 not discovered: %v", d.WellsMap)
			}
			destDir := filepath.Join(wellPath, filepath.FromSlash(c.sub))
			if err := os.MkdirAll(destDir, 0o755); err != nil {
				t.Fatal(err)
			}
			writeFileForTest(t, destDir, c.name, "original MAPI payload")
			dupDir := filepath.Join(incoming, "_DUPLICATES")

			src := writeFileForTest(t, incoming, c.name, "different MAPI payload")
			dry := d.ProcessFile(src, incoming, true)
			if dry.Status != statusDryRun || !strings.Contains(dry.Message, "[ПРОПУЩЕН: ДУБЛИКАТ]") {
				t.Fatalf("dry-run = %q / %q", dry.Status, dry.Message)
			}
			if !pathExists(src) {
				t.Errorf("dry-run moved incoming file %q", src)
			}
			if pathExists(dupDir) {
				t.Errorf("dry-run created %q", dupDir)
			}

			res := d.ProcessFile(src, incoming, false)
			if res.Status != statusSkipped {
				t.Fatalf("status = %q, message = %q, want %q", res.Status, res.Message, statusSkipped)
			}
			if !strings.Contains(res.Message, "[ДУБЛИКАТ -> _DUPLICATES]") {
				t.Errorf("message = %q, want duplicate-parking notice", res.Message)
			}
			assertParkedDuplicate(t, src, filepath.Join(dupDir, c.name), "different MAPI payload")

			src = writeFileForTest(t, incoming, c.name, "second duplicate payload")
			if res = d.ProcessFile(src, incoming, false); res.Status != statusSkipped {
				t.Fatalf("second live = %q / %q", res.Status, res.Message)
			}
			ext := filepath.Ext(c.name)
			stem := strings.TrimSuffix(c.name, ext)
			secondParked := filepath.Join(dupDir, stem+"_copy1"+ext)
			assertParkedDuplicate(t, src, secondParked, "second duplicate payload")
			if got := readContent(t, filepath.Join(dupDir, c.name)); got != "different MAPI payload" {
				t.Errorf("first parked duplicate overwritten: %q", got)
			}
			entries, err := os.ReadDir(dupDir)
			if err != nil {
				t.Fatal(err)
			}
			if len(entries) != 2 {
				t.Errorf("_DUPLICATES entries = %v, want 2 preserved duplicates", entryNames(entries))
			}

			destEntries, err := os.ReadDir(destDir)
			if err != nil {
				t.Fatal(err)
			}
			if len(destEntries) != 1 || destEntries[0].Name() != c.name {
				t.Errorf("dest entries = %v, want only %q (no _copyN)", entryNames(destEntries), c.name)
			}
		})
	}
}

// TestContentHashDuplicateMovedToDuplicates covers the hash branch: a different
// filename with identical bytes is parked under its own name in _DUPLICATES.
func TestContentHashDuplicateMovedToDuplicates(t *testing.T) {
	d, incoming, _ := newWinPulTestSetup(t)
	wellPath := d.WellsMap["25-09"]
	destDir := filepath.Join(wellPath, filepath.FromSlash("300_Mobilize Resourses/02 EMS/Interfield"))
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFileForTest(t, destDir, "stored.msg", "same payload")
	const name = "RE_ EMS_Interfield_Русское_25_Русское_25_duplicate.msg"
	src := writeFileForTest(t, incoming, name, "same payload")

	res := d.ProcessFile(src, incoming, false)
	if res.Status != statusSkipped || !strings.Contains(res.Message, "[ДУБЛИКАТ -> _DUPLICATES]") {
		t.Fatalf("got %q / %q, want parked duplicate", res.Status, res.Message)
	}
	assertParkedDuplicate(t, src, filepath.Join(incoming, "_DUPLICATES", name), "same payload")
}

func assertParkedDuplicate(t *testing.T, src, parked, wantContent string) {
	t.Helper()
	if pathExists(src) {
		t.Errorf("incoming file %q was not moved", src)
	}
	if !pathExists(parked) {
		t.Fatalf("parked duplicate %q missing", parked)
	}
	if got := readContent(t, parked); got != wantContent {
		t.Errorf("parked content = %q, want %q", got, wantContent)
	}
}

func entryNames(entries []os.DirEntry) []string {
	names := make([]string, len(entries))
	for i, entry := range entries {
		names[i] = entry.Name()
	}
	return names
}
