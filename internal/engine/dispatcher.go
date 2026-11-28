package engine

import (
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
	Undo        *UndoRecorder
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
// For field-report archives it returns the summary row; ProcessBatch emits the
// individual per-file rows as well.
func (d *Dispatcher) ProcessFile(filePath, incomingDir string, dryRun bool) models.DispatchResult {
	rows := d.processFileRows(filePath, incomingDir, dryRun, "")
	if len(rows) == 0 {
		return models.DispatchResult{FileName: filepath.Base(filePath), SourcePath: filePath, Status: statusError}
	}
	return rows[len(rows)-1]
}

// processFileRows expands field-report archives into per-file rows plus the
// archive summary, while keeping ordinary files as a single result.
func (d *Dispatcher) processFileRows(filePath, incomingDir string, dryRun bool, inheritName string) []models.DispatchResult {
	name := filepath.Base(filePath)
	if inheritName == "" && parser.IsArchive(name) {
		_, _, _, deleteFile := ClassifyFileRule(name, d.Rules.CategoryRules)
		rule := findRule(name, d.Rules.CategoryRules)
		if !deleteFile && !(rule != nil && rule.ExtractToNamedSubfolder) && !isDedicatedArchiveRule(rule) {
			return d.processArchiveFile(filePath, incomingDir, dryRun)
		}
	}
	return []models.DispatchResult{d.processFile(filePath, incomingDir, dryRun, inheritName)}
}

// processFile routes one file; inheritName carries pad/well/run context from an
// archive filename when the extracted entry itself has no identifiers.
func (d *Dispatcher) processFile(filePath, incomingDir string, dryRun bool, inheritName string) models.DispatchResult {
	fileName := filepath.Base(filePath)
	pad, well := parser.ExtractPadAndWell(fileName, d.Rules.ActivePads)
	runHint := ""
	if inheritName != "" {
		if pad == "" && well == "" {
			pad, well = parser.ExtractPadAndWell(inheritName, d.Rules.ActivePads)
		}
		runHint = parser.ExtractRun(inheritName)
	}
	sub, _, autoNumber, deleteFile := ClassifyFileRuleWithRun(fileName, d.Rules.CategoryRules, runHint)
	rule := findRule(fileName, d.Rules.CategoryRules)
	overwrite := rule != nil && rule.Overwrite
	sub = withSectionSubfolder(sub, filePath, fileName, rule)

	if deleteFile {
		return deleteByRule(filePath, fileName, dryRun)
	}
	if pad == "" && well == "" {
		pad, well = entityFromContent(filePath, d.Rules.ActivePads)
	}
	note := ""
	if pad != "" && well == "" {
		if lastWell := d.lastWellFromFile(filePath, pad); lastWell != "" {
			well = lastWell
			note = "[Куст " + pad + " -> Скв " + lastWell + " из файла]"
		}
	}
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

	res := models.DispatchResult{FileName: fileName, SourcePath: filePath, WellID: displayWellID(pad, well), Message: note}
	destDir, isQuarantine := d.ResolveDestinationDir(incomingDir, pad, wellForLookup, sub)
	if rule != nil && rule.ExtractToNamedSubfolder && inheritName == "" &&
		parser.IsArchive(fileName) && !isQuarantine {
		return d.processNamedArchive(filePath, incomingDir, pad, wellForLookup, sub, dryRun)
	}
	if rule != nil && rule.ExtractMsgAttachments && strings.EqualFold(filepath.Ext(fileName), ".msg") {
		return d.extractMSGAttachments(filePath, destDir, overwrite, dryRun, res)
	}

	if !overwrite {
		duplicate, existing, err := FindDuplicateInDir(filePath, destDir)
		if err != nil {
			res.Status, res.Message = statusError, err.Error()
			return res
		}
		if duplicate {
			handleDuplicate(filePath, incomingDir, existing, note, dryRun, &res)
			return res
		}

		if existing, ok := FindExistingTargetName(fileName, destDir, autoNumber); ok {
			handleDuplicate(filePath, incomingDir, existing, note, dryRun, &res)
			return res
		}
	}

	if overwrite {
		res.TargetPath = filepath.Join(destDir, fileName)
	} else {
		res.TargetPath = ResolveTargetFilename(fileName, destDir, autoNumber)
	}
	replacing := overwrite && pathExists(res.TargetPath)
	backupPath := ""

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
	if replacing && d.Undo != nil {
		backup, err := d.Undo.Backup(res.TargetPath, filepath.Dir(filePath))
		if err != nil {
			res.Status, res.Message = statusError, err.Error()
			return res
		}
		backupPath = backup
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
	if d.Undo != nil {
		d.Undo.Add(UndoRecord{Src: filePath, Dst: res.TargetPath, BackupPath: backupPath, Action: "move"})
	}
	return res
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
		for _, res := range d.processFileRows(file, incomingDir, dryRun, "") {
			results = append(results, res)
			if onProgress != nil {
				onProgress(idx+1, len(files), res)
			}
		}
	}
	return results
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
