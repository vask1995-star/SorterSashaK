package parser

import (
	"archive/zip"
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func buildSyntheticZip(t *testing.T, fn func(*zip.Writer)) string {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	fn(zw)
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "test.zip")
	if err := os.WriteFile(p, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestExtractZipBlocksZipBombWithoutExhaustingDisk(t *testing.T) {
	// 128 KiB compressed zeros (~200 bytes compressed) tested against a 32 KiB limit.
	payload := bytes.Repeat([]byte("A"), 128*1024)
	zipPath := buildSyntheticZip(t, func(zw *zip.Writer) {
		w, err := zw.Create("bomb.txt")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(payload); err != nil {
			t.Fatal(err)
		}
	})
	dest := t.TempDir()
	limits := archiveLimits{maxFiles: 10, maxFileBytes: 32 * 1024, maxTotalBytes: 64 * 1024}
	if err := extractZipWithLimits(zipPath, dest, limits); err == nil {
		t.Fatal("extractZipWithLimits allowed zip bomb")
	}
	if entries, err := os.ReadDir(dest); err != nil || len(entries) != 0 {
		t.Fatalf("partial bomb file left in %s: %v (err=%v)", dest, entries, err)
	}
}

func TestExtractZipBlocksTotalSizeAndEntryCountLimits(t *testing.T) {
	manyZip := buildSyntheticZip(t, func(zw *zip.Writer) {
		for i := 0; i < 6; i++ {
			w, _ := zw.Create("f" + string(rune('a'+i)) + ".txt")
			_, _ = w.Write([]byte("ok"))
		}
	})
	limits := archiveLimits{maxFiles: 5, maxFileBytes: 1024, maxTotalBytes: 4096}
	if err := extractZipWithLimits(manyZip, t.TempDir(), limits); err == nil {
		t.Fatal("expected file count limit error")
	}
	if _, err := listArchiveEntriesWithLimit(manyZip, 5); err == nil {
		t.Fatal("expected list entry limit error")
	}

	totalZip := buildSyntheticZip(t, func(zw *zip.Writer) {
		for _, name := range []string{"a.txt", "b.txt"} {
			w, _ := zw.Create(name)
			_, _ = w.Write(bytes.Repeat([]byte("x"), 600))
		}
	})
	totalLimits := archiveLimits{maxFiles: 10, maxFileBytes: 800, maxTotalBytes: 1000}
	if err := extractZipWithLimits(totalZip, t.TempDir(), totalLimits); err == nil {
		t.Fatal("expected total bytes limit error")
	}
}

func TestExtractZipBlocksUnsafePathsAndSymlinkEntry(t *testing.T) {
	unsafeNames := []string{
		"C:evil.txt",
		"/etc/passwd",
		`C:\Windows\evil.txt`,
		`\\server\share\evil.txt`,
		"../outside.txt",
		"sub/../../outside.txt",
		"file.txt:ads",
		"CON",
		"sub/nul.pdf",
	}
	for _, entryName := range unsafeNames {
		t.Run(entryName, func(t *testing.T) {
			zipPath := buildSyntheticZip(t, func(zw *zip.Writer) {
				h := &zip.FileHeader{Name: entryName, Method: zip.Deflate}
				w, err := zw.CreateHeader(h)
				if err != nil {
					t.Fatal(err)
				}
				_, _ = w.Write([]byte("evil"))
			})
			dest := t.TempDir()
			if _, err := ExtractArchive(zipPath, dest); err == nil {
				t.Fatalf("ExtractArchive allowed unsafe entry %q", entryName)
			}
		})
	}

	symZip := buildSyntheticZip(t, func(zw *zip.Writer) {
		h := &zip.FileHeader{Name: "link.txt", Method: zip.Deflate}
		h.SetMode(os.ModeSymlink | 0o777)
		w, err := zw.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte("../secret"))
	})
	if _, err := ExtractArchive(symZip, t.TempDir()); err == nil {
		t.Fatal("ExtractArchive allowed symlink entry")
	}
	if _, err := ListArchiveEntries(symZip); err == nil {
		t.Fatal("ListArchiveEntries allowed symlink entry")
	}
}

func TestExtractZipValidArchiveSuccess(t *testing.T) {
	zipPath := buildSyntheticZip(t, func(zw *zip.Writer) {
		w, _ := zw.Create("dir/report.txt")
		_, _ = w.Write([]byte("clean report"))
	})
	dest := t.TempDir()
	files, err := ExtractArchive(zipPath, dest)
	if err != nil {
		t.Fatalf("ExtractArchive valid: %v", err)
	}
	if len(files) != 1 || filepath.Base(files[0]) != "report.txt" {
		t.Fatalf("extracted = %v", files)
	}
}

func TestExtractRARStagingAndNoOverwrite(t *testing.T) {
	dest := t.TempDir()
	existing := filepath.Join(dest, "report.txt")
	if err := os.WriteFile(existing, []byte("keep original"), 0o644); err != nil {
		t.Fatal(err)
	}
	fakeRAR := filepath.Join(t.TempDir(), "test.rar")
	_ = os.WriteFile(fakeRAR, []byte("rar"), 0o644)

	// Fake runner extracts a colliding file into stageDir, NOT dest directly.
	runner := func(_ rarTool, _ string, stageDir string) error {
		if stageDir == dest {
			return errors.New("extracted directly to dest")
		}
		return os.WriteFile(filepath.Join(stageDir, "report.txt"), []byte("malicious overwrite"), 0o644)
	}
	err := extractRARWithRunner(fakeRAR, dest, rarTool{path: "UnRAR.exe"}, defaultArchiveLimits, runner)
	if err == nil {
		t.Fatal("expected overwrite refusal")
	}
	got, _ := os.ReadFile(existing)
	if string(got) != "keep original" {
		t.Fatalf("existing file overwritten: %q", string(got))
	}

	// Valid staged RAR extraction succeeds cleanly.
	dest2 := t.TempDir()
	validRunner := func(_ rarTool, _ string, stageDir string) error {
		return os.WriteFile(filepath.Join(stageDir, "clean.pdf"), []byte("ok"), 0o644)
	}
	if err := extractRARWithRunner(fakeRAR, dest2, rarTool{path: "7z.exe", seven: true}, defaultArchiveLimits, validRunner); err != nil {
		t.Fatalf("valid RAR runner failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest2, "clean.pdf")); err != nil {
		t.Fatalf("expected staged file in dest2: %v", err)
	}

	args := buildRARArgs(rarTool{path: "7z.exe", seven: true}, `C:\in\-evil.rar`, `C:\stage`)
	if strings.Join(args, " ") != `x -y -oC:\stage -- C:\in\-evil.rar` {
		t.Fatalf("unexpected 7z args: %v", args)
	}
}
