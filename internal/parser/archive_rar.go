package parser

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

type rarTool struct {
	path  string
	seven bool
}

func extractRARWithLimits(src, destDir string, limits archiveLimits) error {
	tool, err := findRARTool()
	if err != nil {
		return err
	}
	return extractRARWithRunner(src, destDir, tool, limits, runRARCommand)
}

func extractRARWithRunner(src, destDir string, tool rarTool, limits archiveLimits, runner func(rarTool, string, string) error) error {
	stageDir, err := os.MkdirTemp("", "sorter-rar-stage-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stageDir)

	absSrc, err := filepath.Abs(src)
	if err != nil {
		return err
	}
	if err := runner(tool, absSrc, stageDir); err != nil {
		return err
	}
	staged, err := verifyStagedFiles(stageDir, destDir, limits)
	if err != nil {
		return err
	}
	return promoteStagedFiles(staged)
}

type stagedFile struct {
	src string
	dst string
}

func verifyStagedFiles(stageDir, destDir string, limits archiveLimits) ([]stagedFile, error) {
	var items []stagedFile
	var totalBytes int64
	err := filepath.WalkDir(stageDir, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if info.Mode()&(os.ModeSymlink|os.ModeIrregular|os.ModeDevice|os.ModeNamedPipe|os.ModeSocket) != 0 {
			return fmt.Errorf("запрещена ссылка или спецфайл в RAR-архиве: %s", entry.Name())
		}
		if path == stageDir || info.IsDir() {
			return nil
		}
		if len(items)+1 > limits.maxFiles {
			return fmt.Errorf("превышен лимит файлов в RAR-архиве (%d)", limits.maxFiles)
		}
		if info.Size() > limits.maxFileBytes {
			return fmt.Errorf("файл в RAR-архиве превышает лимит размера: %s", entry.Name())
		}
		totalBytes += info.Size()
		if totalBytes > limits.maxTotalBytes {
			return fmt.Errorf("превышен общий лимит распаковки RAR-архива")
		}
		rel, err := filepath.Rel(stageDir, path)
		if err != nil {
			return err
		}
		dst, err := safeArchivePath(destDir, filepath.ToSlash(rel))
		if err != nil {
			return err
		}
		if _, err := os.Lstat(dst); err == nil {
			return fmt.Errorf("файл уже существует, перезапись запрещена: %s", dst)
		} else if !os.IsNotExist(err) {
			return err
		}
		items = append(items, stagedFile{src: path, dst: dst})
		return nil
	})
	return items, err
}

func promoteStagedFiles(items []stagedFile) error {
	for i, item := range items {
		if err := ensureNoSymlinkChain(filepath.Dir(item.dst), item.dst); err != nil {
			rollbackPromoted(items[:i])
			return err
		}
		if err := os.MkdirAll(filepath.Dir(item.dst), 0o755); err != nil {
			rollbackPromoted(items[:i])
			return err
		}
		if err := moveStagedExclusive(item.src, item.dst); err != nil {
			rollbackPromoted(items[:i])
			return err
		}
	}
	return nil
}

func rollbackPromoted(items []stagedFile) {
	for _, item := range items {
		_ = os.Remove(item.dst)
	}
}

func moveStagedExclusive(src, dst string) error {
	if err := os.Link(src, dst); err == nil {
		return os.Remove(src)
	} else if errors.Is(err, os.ErrExist) {
		return fmt.Errorf("файл уже существует: %s: %w", dst, os.ErrExist)
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		_ = os.Remove(dst)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(dst)
		return err
	}
	return os.Remove(src)
}

func buildRARArgs(tool rarTool, absSrc, stageDir string) []string {
	if tool.seven {
		return []string{"x", "-y", "-o" + stageDir, "--", absSrc}
	}
	return []string{"x", "-y", "-o+", "--", absSrc, stageDir + string(os.PathSeparator)}
}

func runRARCommand(tool rarTool, absSrc, stageDir string) error {
	cmd := exec.Command(tool.path, buildRARArgs(tool, absSrc, stageDir)...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s: %v (%s)", filepath.Base(tool.path), err, strings.TrimSpace(string(output)))
	}
	if cmd.ProcessState != nil && cmd.ProcessState.ExitCode() != 0 {
		return fmt.Errorf("%s: exit code %d (%s)", filepath.Base(tool.path), cmd.ProcessState.ExitCode(), strings.TrimSpace(string(output)))
	}
	return nil
}

func findRARTool() (rarTool, error) {
	for _, name := range []string{"WinRAR.exe", "UnRAR.exe", "7z.exe"} {
		if path, err := exec.LookPath(name); err == nil {
			return rarTool{path: path, seven: strings.EqualFold(name, "7z.exe")}, nil
		}
	}
	roots := []string{`C:\Program Files\WinRAR`, `C:\Program Files (x86)\WinRAR`}
	for _, root := range roots {
		for _, name := range []string{"WinRAR.exe", "UnRAR.exe", "7z.exe"} {
			path := filepath.Join(root, name)
			if _, err := os.Stat(path); err == nil {
				return rarTool{path: path, seven: strings.EqualFold(name, "7z.exe")}, nil
			}
		}
	}
	if path, err := exec.LookPath("7z"); err == nil {
		return rarTool{path: path, seven: true}, nil
	}
	return rarTool{}, errors.New("не найден WinRAR.exe / UnRAR.exe / 7z.exe для распаковки .rar")
}
