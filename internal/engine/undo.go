package engine

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"
)

// UndoRecord remembers one moved file for the last-run rollback.
type UndoRecord struct {
	Src        string `json:"src"`
	Dst        string `json:"dst"`
	BackupPath string `json:"backup_path,omitempty"`
	Action     string `json:"action,omitempty"`
}

// LastRunManifest is persisted to last_run.json next to rules.json.
type LastRunManifest struct {
	Timestamp string       `json:"timestamp"`
	Records   []UndoRecord `json:"records"`
}

// UndoRecorder accumulates live moves during one dispatch run.
type UndoRecorder struct {
	Records []UndoRecord
}

func NewUndoRecorder() *UndoRecorder { return &UndoRecorder{} }

// Backup copies an existing destination into <srcDir>/_UNDO_BACKUP.
func (r *UndoRecorder) Backup(dst, srcDir string) (string, error) {
	dir := filepath.Join(srcDir, "_UNDO_BACKUP")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	name := time.Now().Format("20060102_150405_000000000") + "_" + filepath.Base(dst)
	path := filepath.Join(dir, name)
	if err := copyFile(dst, path); err != nil {
		return "", err
	}
	return path, nil
}

// Add appends a successful live move.
func (r *UndoRecorder) Add(record UndoRecord) {
	if r == nil {
		return
	}
	r.Records = append(r.Records, record)
}

// Manifest snapshots the recorder for last_run.json.
func (r *UndoRecorder) Manifest() LastRunManifest {
	manifest := LastRunManifest{Timestamp: time.Now().Format(time.RFC3339)}
	if r != nil {
		manifest.Records = append([]UndoRecord{}, r.Records...)
	}
	return manifest
}

// SaveLastRun writes the manifest with stable formatting.
func SaveLastRun(path string, manifest LastRunManifest) error {
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}

// LoadLastRun reads last_run.json; a missing file returns (nil, nil).
func LoadLastRun(path string) (*LastRunManifest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var manifest LastRunManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return nil, err
	}
	return &manifest, nil
}

// UndoLastRun rolls back every recorded move in reverse order.
func UndoLastRun(manifestPath string) ([]string, error) {
	manifest, err := LoadLastRun(manifestPath)
	if err != nil {
		return nil, err
	}
	if manifest == nil || len(manifest.Records) == 0 {
		return nil, errors.New("нет данных для отката")
	}

	logs := make([]string, 0, len(manifest.Records))
	for i := len(manifest.Records) - 1; i >= 0; i-- {
		record := manifest.Records[i]
		if record.Dst == "" {
			continue
		}
		if record.Src == "" {
			if record.Action != "delete" {
				continue
			}
			if err := os.Remove(record.Dst); err == nil {
				logs = append(logs, "удалён распакованный файл: "+record.Dst)
			} else if !os.IsNotExist(err) {
				logs = append(logs, "ошибка удаления: "+record.Dst+": "+err.Error())
			}
			continue
		}
		if _, err := os.Stat(record.Dst); err != nil {
			if os.IsNotExist(err) {
				logs = append(logs, "пропуск (файл уже отсутствует): "+record.Dst)
				continue
			}
			logs = append(logs, "ошибка доступа: "+record.Dst+": "+err.Error())
			continue
		}
		if err := os.MkdirAll(filepath.Dir(record.Src), 0o755); err != nil {
			logs = append(logs, "ошибка каталога: "+err.Error())
			continue
		}
		if err := moveFile(record.Dst, record.Src); err != nil {
			logs = append(logs, "ошибка возврата: "+record.Dst+": "+err.Error())
			continue
		}
		logs = append(logs, "возвращён: "+record.Dst+" -> "+record.Src)
		if record.BackupPath == "" {
			continue
		}
		if _, err := os.Stat(record.BackupPath); err != nil {
			continue
		}
		if err := moveFile(record.BackupPath, record.Dst); err != nil {
			logs = append(logs, "ошибка восстановления замены: "+record.Dst+": "+err.Error())
			continue
		}
		logs = append(logs, "восстановлен заменённый файл: "+record.Dst)
	}

	if err := os.Remove(manifestPath); err != nil && !os.IsNotExist(err) {
		return logs, err
	}
	return logs, nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err = io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
