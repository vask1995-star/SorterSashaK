package engine

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// UndoLastRun rolls back recorded operations using roots recorded in the manifest.
func UndoLastRun(manifestPath string) ([]string, error) {
	return UndoLastRunWithRoots(manifestPath)
}

// UndoLastRunWithRoots rolls back every recorded move in reverse order, restricting
// every path to allowedRoots (or manifest roots when none are provided).
// On partial failure, unfinished records stay in last_run.json for safe retry.
func UndoLastRunWithRoots(manifestPath string, allowedRoots ...string) ([]string, error) {
	manifest, err := LoadLastRun(manifestPath)
	if err != nil {
		return nil, err
	}
	if manifest == nil || len(manifest.Records) == 0 {
		return nil, errors.New("нет данных для отката")
	}

	roots := filterNonEmptyRoots(allowedRoots)
	if len(roots) == 0 {
		roots = filterNonEmptyRoots([]string{manifest.BaseRoot, manifest.IncomingDir})
	}
	if len(roots) == 0 {
		return nil, errors.New("откат невозможен: не заданы разрешённые корневые каталоги")
	}

	logs := make([]string, 0, len(manifest.Records))
	var remainingRev []UndoRecord
	for i := len(manifest.Records) - 1; i >= 0; i-- {
		record := manifest.Records[i]
		recLogs, nextRec, recErr := undoOneRecord(record, roots)
		logs = append(logs, recLogs...)
		if recErr != nil {
			logs = append(logs, recErr.Error())
			if nextRec != nil {
				remainingRev = append(remainingRev, *nextRec)
			} else {
				remainingRev = append(remainingRev, record)
			}
		}
	}

	if len(remainingRev) > 0 {
		remaining := make([]UndoRecord, 0, len(remainingRev))
		for i := len(remainingRev) - 1; i >= 0; i-- {
			remaining = append(remaining, remainingRev[i])
		}
		manifest.Records = remaining
		if saveErr := SaveLastRun(manifestPath, *manifest); saveErr != nil {
			return logs, fmt.Errorf("откат выполнен частично (%d ошибок), не удалось обновить журнал: %w", len(remaining), saveErr)
		}
		return logs, fmt.Errorf("откат выполнен частично: не завершено операций: %d", len(remaining))
	}

	if err := os.Remove(manifestPath); err != nil && !os.IsNotExist(err) {
		return logs, err
	}
	return logs, nil
}

func undoOneRecord(record UndoRecord, roots []string) ([]string, *UndoRecord, error) {
	if record.Dst == "" {
		return nil, nil, errors.New("некорректная запись отката: пустой dst")
	}
	dstRoot, err := validatePathInAnyRoot(record.Dst, roots)
	if err != nil {
		return nil, nil, fmt.Errorf("небезопасный путь dst %q: %w", record.Dst, err)
	}

	if record.Action == "restore_backup" {
		if record.BackupPath == "" {
			return nil, nil, fmt.Errorf("отсутствует backup_path для восстановления %s", record.Dst)
		}
		if err := restoreBackupFile(record.BackupPath, record.Dst, dstRoot, roots); err != nil {
			return nil, nil, err
		}
		return []string{"восстановлен заменённый файл: " + record.Dst}, nil, nil
	}

	if record.Src == "" {
		if record.Action != "delete" {
			return nil, nil, fmt.Errorf("неизвестное действие отката %q для %s", record.Action, record.Dst)
		}
		return undoArchiveEntry(record, dstRoot, roots)
	}

	srcRoot, err := validatePathInAnyRoot(record.Src, roots)
	if err != nil {
		return nil, nil, fmt.Errorf("небезопасный путь src %q: %w", record.Src, err)
	}
	if _, err := os.Lstat(record.Dst); err != nil {
		if os.IsNotExist(err) {
			return nil, nil, fmt.Errorf("файл для возврата отсутствует: %s", record.Dst)
		}
		return nil, nil, fmt.Errorf("ошибка доступа к %s: %w", record.Dst, err)
	}
	if err := CheckSourceFileSafe(dstRoot, record.Dst); err != nil {
		return nil, nil, fmt.Errorf("небезопасный dst %s: %w", record.Dst, err)
	}
	if _, err := os.Lstat(record.Src); err == nil {
		return nil, nil, fmt.Errorf("конфликт отката: исходный путь уже занят %s", record.Src)
	} else if !os.IsNotExist(err) {
		return nil, nil, fmt.Errorf("ошибка проверки src %s: %w", record.Src, err)
	}
	if _, err := SafeMkdirAll(srcRoot, filepath.Dir(record.Src)); err != nil {
		return nil, nil, fmt.Errorf("ошибка каталога src %s: %w", record.Src, err)
	}
	if err := moveFile(record.Dst, record.Src); err != nil {
		return nil, nil, fmt.Errorf("ошибка возврата %s: %w", record.Dst, err)
	}

	recLogs := []string{"возвращён: " + record.Dst + " -> " + record.Src}
	if record.BackupPath == "" {
		return recLogs, nil, nil
	}
	if err := restoreBackupFile(record.BackupPath, record.Dst, dstRoot, roots); err != nil {
		retry := &UndoRecord{Dst: record.Dst, BackupPath: record.BackupPath, Action: "restore_backup"}
		return recLogs, retry, err
	}
	return append(recLogs, "восстановлен заменённый файл: "+record.Dst), nil, nil
}

func undoArchiveEntry(record UndoRecord, dstRoot string, roots []string) ([]string, *UndoRecord, error) {
	if record.BackupPath != "" {
		if err := restoreBackupFile(record.BackupPath, record.Dst, dstRoot, roots); err != nil {
			return nil, nil, err
		}
		return []string{"восстановлен заменённый архивом файл: " + record.Dst}, nil, nil
	}
	if _, err := os.Lstat(record.Dst); err != nil {
		if os.IsNotExist(err) {
			return []string{"пропуск удаления (уже отсутствует): " + record.Dst}, nil, nil
		}
		return nil, nil, fmt.Errorf("ошибка доступа к %s: %w", record.Dst, err)
	}
	if err := CheckSourceFileSafe(dstRoot, record.Dst); err != nil {
		return nil, nil, fmt.Errorf("небезопасный файл для удаления %s: %w", record.Dst, err)
	}
	if err := os.Remove(record.Dst); err != nil {
		return nil, nil, fmt.Errorf("ошибка удаления %s: %w", record.Dst, err)
	}
	return []string{"удалён распакованный файл: " + record.Dst}, nil, nil
}

func restoreBackupFile(backupPath, dst, dstRoot string, roots []string) error {
	bakRoot, err := validatePathInAnyRoot(backupPath, roots)
	if err != nil {
		return fmt.Errorf("небезопасный путь backup %q: %w", backupPath, err)
	}
	if err := CheckSourceFileSafe(bakRoot, backupPath); err != nil {
		return fmt.Errorf("ошибка восстановления замены %s (резервная копия недоступна): %w", dst, err)
	}
	if _, err := SafeMkdirAll(dstRoot, filepath.Dir(dst)); err != nil {
		return fmt.Errorf("ошибка каталога для восстановления %s: %w", dst, err)
	}
	if _, err := os.Lstat(dst); err == nil {
		if err := CheckSourceFileSafe(dstRoot, dst); err != nil {
			return err
		}
		if err := overwriteFile(backupPath, dst); err != nil {
			return fmt.Errorf("ошибка восстановления замены %s: %w", dst, err)
		}
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := moveFile(backupPath, dst); err != nil {
		return fmt.Errorf("ошибка восстановления замены %s: %w", dst, err)
	}
	return nil
}

func validatePathInAnyRoot(target string, roots []string) (string, error) {
	var lastErr error
	for _, root := range roots {
		if _, err := ValidatePathWithinRoot(root, target, false); err == nil {
			return root, nil
		} else {
			lastErr = err
		}
	}
	if lastErr == nil {
		return "", errors.New("нет разрешённых корней")
	}
	return "", lastErr
}

func filterNonEmptyRoots(roots []string) []string {
	out := make([]string, 0, len(roots))
	for _, r := range roots {
		if r != "" {
			out = append(out, r)
		}
	}
	return out
}
