package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestDuplicateTargetNameSkipped locks that an identical filename already
// present in the destination folder is reported as SKIPPED instead of spawning
// a _copyN sibling, even when the payload bytes differ (MAPI headers etc.).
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
			src := writeFileForTest(t, incoming, c.name, "different MAPI payload")

			res := d.ProcessFile(src, incoming, false)
			if res.Status != statusSkipped {
				t.Fatalf("status = %q, message = %q, want %q", res.Status, res.Message, statusSkipped)
			}
			if !strings.Contains(res.Message, "Дубликат") {
				t.Errorf("message = %q, want duplicate notice", res.Message)
			}
			if !pathExists(src) {
				t.Errorf("incoming file %q was moved, want it left in place", src)
			}
			entries, err := os.ReadDir(destDir)
			if err != nil {
				t.Fatal(err)
			}
			if len(entries) != 1 {
				t.Errorf("dest dir holds %d entries, want 1 (no _copyN)", len(entries))
			}
			if entries[0].Name() != c.name {
				t.Errorf("dest entry = %q, want %q", entries[0].Name(), c.name)
			}
		})
	}
}
