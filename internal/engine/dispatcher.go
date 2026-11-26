package engine

import (
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"drilling-dispatcher/internal/models"
	"drilling-dispatcher/internal/parser"
)

const (
	statusMoved      = "MOVED"
	statusQuarantine = "QUARANTINE"
	statusSkipped    = "SKIPPED"
	statusDryRun     = "DRY-RUN"
	statusDeleted    = "DELETED"
	statusError      = "ERROR"
)

var fallbackWellPattern = regexp.MustCompile(`(?i)well[._\s-]+([0-9]{1,4}(?:[-_][0-9]{1,3}[A-ZА-Я]?)?)`)

// Dispatcher routes incoming files into well folders discovered on disk.
type Dispatcher struct {
	Rules       *models.RulesConfig
	WellsMap    map[string]string
	PadsMap     map[string]string
	SerialWells map[string]string
}

func NewDispatcher(rules *models.RulesConfig) *Dispatcher {
	if rules == nil {
		rules = &models.RulesConfig{}
	}
	return &Dispatcher{Rules: rules, WellsMap: make(map[string]string), PadsMap: make(map[string]string)}
}

// DiscoverWells indexes well directories directly under baseRoot.
func (d *Dispatcher) DiscoverWells(baseRoot string) (int, int, error) {
	entries, err := os.ReadDir(baseRoot)
	if err != nil {
		return 0, 0, err
	}
	d.WellsMap = make(map[string]string)
	d.PadsMap = make(map[string]string)
	d.SerialWells = nil

	padWells := make(map[string][]wellEntry)
	wellsCount := 0
	for _, entry := range entries {
		if !entry.IsDir() || !strings.Contains(strings.ToLower(entry.Name()), "well") {
			continue
		}
		pad, well := parser.ExtractPadAndWell(entry.Name(), d.Rules.ActivePads)
		if match := fallbackWellPattern.FindStringSubmatch(entry.Name()); well == "" && match != nil {
			well = normalizeWellID(match[1])
		}
		if well == "" {
			continue
		}
		wellPath := filepath.Join(baseRoot, entry.Name())
		wellsCount++
		d.WellsMap[well] = wellPath
		d.WellsMap[strings.ReplaceAll(well, "-", "")] = wellPath
		if pad == "" {
			pad = strings.Split(well, "-")[0]
		}
		padWells[pad] = append(padWells[pad], wellEntry{well: well, zspo: parseZSPO(entry.Name())})
	}
	for pad, wells := range padWells {
		d.PadsMap[pad] = d.WellsMap[latestWell(wells).well]
	}
	return wellsCount, len(padWells), nil
}

// ProcessFile classifies, resolves and (unless dryRun) moves a single file.
func (d *Dispatcher) ProcessFile(filePath, incomingDir string, dryRun bool) models.DispatchResult {
	fileName := filepath.Base(filePath)
	pad, well := parser.ExtractPadAndWell(fileName, d.Rules.ActivePads)
	sub, _, autoNumber, deleteFile := ClassifyFileRule(fileName, d.Rules.CategoryRules)
	rule := findRule(fileName, d.Rules.CategoryRules)
	overwrite := rule != nil && rule.Overwrite

	if deleteFile {
		return deleteByRule(filePath, fileName, dryRun)
	}
	if pad == "" && well == "" {
		pad, well = entityFromPDF(filePath, d.Rules.ActivePads)
	}
	note := ""
	if pad == "" && well == "" {
		if serialWell, serial := d.resolveWellBySerial(fileName, incomingDir); serialWell != "" {
			well = serialWell
			note = "[Серийник " + serial + " -> Скв " + well + "]"
		}
	}

	wellForLookup := well
	if well != "" {
		if _, resolved, wellNote, ok := d.ResolveWell(pad, well); ok {
			wellForLookup, note = resolved, withNote(note, wellNote)
		}
	}

	res := models.DispatchResult{FileName: fileName, WellID: displayWellID(pad, well), Message: note}
	destDir, isQuarantine := d.ResolveDestinationDir(incomingDir, pad, wellForLookup, sub)

	if !overwrite {
		duplicate, existing, err := FindDuplicateInDir(filePath, destDir)
		if err != nil {
			res.Status, res.Message = statusError, err.Error()
			return res
		}
		if duplicate {
			res.Status, res.Message = statusSkipped, withNote(note, "Дубликат: "+existing)
			if dryRun {
				res.Status, res.Message = statusDryRun, withNote(note, "[ПРОПУЩЕН: ДУБЛИКАТ] "+existing)
			}
			return res
		}

		if existing, ok := FindExistingTargetName(fileName, destDir, autoNumber); ok {
			res.Status, res.Message = statusSkipped, withNote(note, "Дубликат (имя уже существует): "+existing)
			if dryRun {
				res.Status, res.Message = statusDryRun, withNote(note, "[ПРОПУЩЕН: ДУБЛИКАТ] "+existing)
			}
			return res
		}
	}

	if overwrite {
		res.TargetPath = filepath.Join(destDir, fileName)
	} else {
		res.TargetPath = ResolveTargetFilename(fileName, destDir, autoNumber)
	}
	replacing := overwrite && pathExists(res.TargetPath)

	if dryRun {
		res.Status = statusDryRun
		if replacing {
			res.Message = withNote(note, "[ЗАМЕНА СУЩЕСТВУЮЩЕГО] -> "+res.TargetPath)
		}
		return res
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		res.Status, res.Message = statusError, err.Error()
		return res
	}
	if replacing {
		if err := overwriteFile(filePath, res.TargetPath); err != nil {
			res.Status, res.Message = statusError, err.Error()
			return res
		}
		res.Message = withNote(note, "[ЗАМЕНЁН] "+res.TargetPath)
	} else if err := moveFile(filePath, res.TargetPath); err != nil {
		res.Status, res.Message = statusError, err.Error()
		return res
	}
	res.Status = statusMoved
	if isQuarantine {
		res.Status = statusQuarantine
	}
	return res
}

// overwriteFile replaces dst with src, removing the old file first on Windows
// where rename cannot clobber an existing target.
func overwriteFile(src, dst string) error {
	if err := os.Remove(dst); err != nil && !os.IsNotExist(err) {
		return err
	}
	return moveFile(src, dst)
}

// ProcessBatch dispatches every visible regular file in incomingDir.
func (d *Dispatcher) ProcessBatch(incomingDir string, dryRun bool, onProgress func(int, int, models.DispatchResult)) []models.DispatchResult {
	entries, err := os.ReadDir(incomingDir)
	if err != nil {
		return nil
	}
	files := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() && !strings.HasPrefix(entry.Name(), ".") {
			files = append(files, filepath.Join(incomingDir, entry.Name()))
		}
	}

	d.SerialWells = d.buildSerialIndex(incomingDir)

	results := make([]models.DispatchResult, 0, len(files))
	for idx, file := range files {
		res := d.ProcessFile(file, incomingDir, dryRun)
		results = append(results, res)
		if onProgress != nil {
			onProgress(idx+1, len(files), res)
		}
	}
	return results
}

// moveFile renames src to dst, falling back to copy+remove across volumes.
func moveFile(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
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
	if err = out.Close(); err != nil {
		return err
	}
	return os.Remove(src)
}

func displayWellID(pad, well string) string {
	if well != "" {
		return well
	}
	if pad != "" {
		return "Куст " + pad + " -> Последняя скв"
	}
	return "Unknown"
}

func normalizeWellID(raw string) string {
	return strings.Trim(strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(raw), "_", "-")), "-")
}
