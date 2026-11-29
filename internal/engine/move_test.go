package engine

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOverwriteFilePreservesDstOnReadError(t *testing.T) {
	dir := t.TempDir()
	dst := writeFileForTest(t, dir, "target.xlsx", "precious original")
	missingSrc := filepath.Join(dir, "missing.xlsx")

	if err := overwriteFile(missingSrc, dst); err == nil {
		t.Fatal("expected error for missing src")
	}
	if got := readContent(t, dst); got != "precious original" {
		t.Fatalf("dst content = %q, want precious original", got)
	}
	assertOnlyFiles(t, dir, "target.xlsx")
}

func TestOverwriteFilePreservesDstOnTempCreateAndCopyErrors(t *testing.T) {
	t.Run("createTemp error", func(t *testing.T) {
		dir := t.TempDir()
		src := writeFileForTest(t, dir, "src.txt", "new")
		dst := writeFileForTest(t, dir, "dst.txt", "old")

		ops := defaultMoveOps
		ops.createTemp = func(string, string) (*os.File, error) {
			return nil, errors.New("disk full")
		}
		if err := overwriteFileWithOps(src, dst, ops); err == nil {
			t.Fatal("expected createTemp error")
		}
		if got := readContent(t, dst); got != "old" {
			t.Fatalf("dst = %q, want old", got)
		}
		if got := readContent(t, src); got != "new" {
			t.Fatalf("src = %q, want new", got)
		}
		assertOnlyFiles(t, dir, "src.txt", "dst.txt")
	})

	t.Run("copy error cleans temp", func(t *testing.T) {
		dir := t.TempDir()
		src := writeFileForTest(t, dir, "src.txt", "new payload")
		dst := writeFileForTest(t, dir, "dst.txt", "old payload")

		ops := defaultMoveOps
		ops.copyFn = func(w io.Writer, r io.Reader) (int64, error) {
			_, _ = w.Write([]byte("partial"))
			return 7, errors.New("io failure")
		}
		if err := overwriteFileWithOps(src, dst, ops); err == nil {
			t.Fatal("expected copy error")
		}
		if got := readContent(t, dst); got != "old payload" {
			t.Fatalf("dst = %q, want old payload", got)
		}
		if got := readContent(t, src); got != "new payload" {
			t.Fatalf("src = %q, want new payload", got)
		}
		assertOnlyFiles(t, dir, "src.txt", "dst.txt")
	})
}

func TestOverwriteFileRollsBackDstOnRenameError(t *testing.T) {
	dir := t.TempDir()
	src := writeFileForTest(t, dir, "src.txt", "new data")
	dst := writeFileForTest(t, dir, "dst.txt", "original data")

	ops := defaultMoveOps
	ops.rename = func(oldpath, newpath string) error {
		if strings.Contains(filepath.Base(oldpath), ".tmp-overwrite-") && !strings.HasSuffix(oldpath, ".bak") && newpath == dst {
			return errors.New("rename failed")
		}
		return os.Rename(oldpath, newpath)
	}

	if err := overwriteFileWithOps(src, dst, ops); err == nil {
		t.Fatal("expected rename error")
	}
	if got := readContent(t, dst); got != "original data" {
		t.Fatalf("dst = %q, want original data restored", got)
	}
	if got := readContent(t, src); got != "new data" {
		t.Fatalf("src = %q, want new data", got)
	}
	assertOnlyFiles(t, dir, "src.txt", "dst.txt")
}

func TestOverwriteFileSuccess(t *testing.T) {
	srcDir, dstDir := t.TempDir(), t.TempDir()
	src := writeFileForTest(t, srcDir, "doc.xlsx", "updated content")
	dst := writeFileForTest(t, dstDir, "doc.xlsx", "old content")

	if err := overwriteFile(src, dst); err != nil {
		t.Fatalf("overwriteFile: %v", err)
	}
	if pathExists(src) {
		t.Fatalf("src %q still exists", src)
	}
	if got := readContent(t, dst); got != "updated content" {
		t.Fatalf("dst = %q, want updated content", got)
	}
	assertOnlyFiles(t, dstDir, "doc.xlsx")
}

func TestMoveFileRefusesExistingDstAndConcurrentAppearance(t *testing.T) {
	t.Run("existing dst", func(t *testing.T) {
		dir := t.TempDir()
		src := writeFileForTest(t, dir, "src.txt", "incoming")
		dst := writeFileForTest(t, dir, "dst.txt", "existing")

		if err := moveFile(src, dst); !errors.Is(err, os.ErrExist) {
			t.Fatalf("err = %v, want ErrExist", err)
		}
		if err := MoveFile(src, dst); !errors.Is(err, os.ErrExist) {
			t.Fatalf("MoveFile err = %v, want ErrExist", err)
		}
		if got := readContent(t, dst); got != "existing" {
			t.Fatalf("dst overwritten: %q", got)
		}
		if got := readContent(t, src); got != "incoming" {
			t.Fatalf("src lost: %q", got)
		}
	})

	t.Run("dst appears during cross-volume move", func(t *testing.T) {
		srcDir, dstDir := t.TempDir(), t.TempDir()
		src := writeFileForTest(t, srcDir, "src.txt", "incoming")
		dst := filepath.Join(dstDir, "dst.txt")

		ops := defaultMoveOps
		ops.link = func(oldname, newname string) error {
			if oldname == src {
				return errors.New("cross-device link")
			}
			// Simulate concurrent creation of dst right before promoteExclusive.
			_ = os.WriteFile(dst, []byte("raced dst"), 0o644)
			return os.Link(oldname, newname)
		}

		if err := moveFileWithOps(src, dst, ops); !errors.Is(err, os.ErrExist) {
			t.Fatalf("err = %v, want ErrExist", err)
		}
		if got := readContent(t, dst); got != "raced dst" {
			t.Fatalf("raced dst overwritten: %q", got)
		}
		if got := readContent(t, src); got != "incoming" {
			t.Fatalf("src lost: %q", got)
		}
		assertOnlyFiles(t, dstDir, "dst.txt")
	})
}

func TestOverwriteFileHandlesDstAppearingMidOperation(t *testing.T) {
	srcDir, dstDir := t.TempDir(), t.TempDir()
	src := writeFileForTest(t, srcDir, "src.txt", "incoming")
	dst := filepath.Join(dstDir, "dst.txt")

	ops := defaultMoveOps
	ops.link = func(oldname, newname string) error {
		_ = os.WriteFile(dst, []byte("appeared"), 0o644)
		return os.Link(oldname, newname)
	}
	ops.rename = func(oldpath, newpath string) error {
		if strings.Contains(filepath.Base(oldpath), ".tmp-overwrite-") && !strings.HasSuffix(oldpath, ".bak") && newpath == dst {
			return errors.New("simulated swap failure")
		}
		return os.Rename(oldpath, newpath)
	}

	if err := overwriteFileWithOps(src, dst, ops); err == nil {
		t.Fatal("expected swap error")
	}
	if got := readContent(t, dst); got != "appeared" {
		t.Fatalf("raced dst = %q, want appeared preserved", got)
	}
	assertOnlyFiles(t, dstDir, "dst.txt")
}

func TestMoveFileCrossVolumeFallbackClosesSrcBeforeRemove(t *testing.T) {
	srcDir, dstDir := t.TempDir(), t.TempDir()
	src := writeFileForTest(t, srcDir, "src.txt", "cross volume payload")
	dst := filepath.Join(dstDir, "dst.txt")

	var events []string
	ops := defaultMoveOps
	ops.link = func(oldname, newname string) error {
		if oldname == src {
			return errors.New("EXDEV")
		}
		return os.Link(oldname, newname)
	}
	ops.copyFn = func(w io.Writer, r io.Reader) (int64, error) {
		events = append(events, "copy")
		return io.Copy(w, r)
	}
	ops.remove = func(name string) error {
		if name == src {
			events = append(events, "remove-src")
		}
		return os.Remove(name)
	}

	if err := moveFileWithOps(src, dst, ops); err != nil {
		t.Fatalf("moveFileWithOps: %v", err)
	}
	if pathExists(src) {
		t.Fatalf("src still exists")
	}
	if got := readContent(t, dst); got != "cross volume payload" {
		t.Fatalf("dst = %q", got)
	}
	if len(events) != 2 || events[0] != "copy" || events[1] != "remove-src" {
		t.Fatalf("events = %v", events)
	}
}

func assertOnlyFiles(t *testing.T, dir string, want ...string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("readdir %s: %v", dir, err)
	}
	wantSet := make(map[string]bool, len(want))
	for _, w := range want {
		wantSet[w] = true
	}
	if len(entries) != len(want) {
		t.Fatalf("dir %s entries = %v, want %v", dir, entryNames(entries), want)
	}
	for _, entry := range entries {
		if !wantSet[entry.Name()] {
			t.Fatalf("unexpected file %q in %s", entry.Name(), dir)
		}
	}
}
