package engine

import (
	"encoding/json"
	"fmt"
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
	Timestamp   string       `json:"timestamp"`
	BaseRoot    string       `json:"base_root,omitempty"`
	IncomingDir string       `json:"incoming_dir,omitempty"`
	Records     []UndoRecord `json:"records"`
}

// UndoRecorder accumulates live moves during one dispatch run.
type UndoRecorder struct {
	BaseRoot    string
	IncomingDir string
	Records     []UndoRecord
}

func NewUndoRecorder() *UndoRecorder { return &UndoRecorder{} }

// SetRoots records the allowed roots used during this dispatch run.
func (r *UndoRecorder) SetRoots(baseRoot, incomingDir string) {
	if r == nil {
		return
	}
	if baseRoot != "" {
		r.BaseRoot = baseRoot
	}
	if incomingDir != "" {
		r.IncomingDir = incomingDir
	}
}

// Backup copies an existing destination into <backupRoot>/_UNDO_BACKUP via temp staging.
func (r *UndoRecorder) Backup(dst, backupRoot string) (string, error) {
	if err := CheckSourceFileSafe("", dst); err != nil {
		return "", err
	}
	dir := filepath.Join(backupRoot, "_UNDO_BACKUP")
	if _, err := SafeMkdirAll(backupRoot, dir); err != nil {
		return "", err
	}
	name := time.Now().Format("20060102_150405_000000000") + "_" + filepath.Base(dst)
	if err := ValidateSafeSegment(filepath.Base(name)); err != nil {
		return "", err
	}
	path := filepath.Join(dir, name)
	if _, err := ValidatePathWithinRoot(backupRoot, path, false); err != nil {
		return "", err
	}
	if err := copyFileAtomic(dst, path); err != nil {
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
		manifest.BaseRoot = r.BaseRoot
		manifest.IncomingDir = r.IncomingDir
		manifest.Records = append([]UndoRecord{}, r.Records...)
	}
	return manifest
}

// SaveLastRun writes the manifest atomically with stable formatting.
func SaveLastRun(path string, manifest LastRunManifest) error {
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-lastrun-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	_, writeErr := tmp.Write(append(data, '\n'))
	closeErr := tmp.Close()
	if writeErr != nil {
		_ = os.Remove(tmpName)
		return writeErr
	}
	if closeErr != nil {
		_ = os.Remove(tmpName)
		return closeErr
	}
	return overwriteFile(tmpName, path)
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

func copyFileAtomic(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	dir := filepath.Dir(dst)
	tmp, err := os.CreateTemp(dir, ".tmp-backup-*")
	if err != nil {
		_ = in.Close()
		return err
	}
	tmpName := tmp.Name()
	_, copyErr := io.Copy(tmp, in)
	closeInErr := in.Close()
	closeTmpErr := tmp.Close()
	if copyErr != nil || closeInErr != nil || closeTmpErr != nil {
		_ = os.Remove(tmpName)
		if copyErr != nil {
			return copyErr
		}
		if closeInErr != nil {
			return closeInErr
		}
		return closeTmpErr
	}
	if err := promoteExclusive(tmpName, dst, defaultMoveOps); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("backup promote %s: %w", dst, err)
	}
	return nil
}
