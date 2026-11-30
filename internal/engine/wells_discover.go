package engine

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"drilling-dispatcher/internal/parser"
)

var (
	zspoPrefixPattern   = regexp.MustCompile(`^(\d{6,12})-`)
	fallbackWellPattern = regexp.MustCompile(`(?i)well[._\s-]+([0-9]{1,4}(?:[-_][0-9]{1,3}[A-ZА-Я]?)?)`)
)

// wellEntry pairs a well ID with the leading ZSPO number of its directory.
type wellEntry struct {
	well string
	zspo int64
}

// DiscoverWells indexes well directories directly under baseRoot.
func (d *Dispatcher) DiscoverWells(baseRoot string) (int, int, error) {
	if isUNCOrDevicePath(baseRoot) || hasControlChars(baseRoot) {
		return 0, 0, fmt.Errorf("небезопасный корневой путь скважин: %q", baseRoot)
	}
	absRoot, err := filepath.Abs(baseRoot)
	if err != nil {
		return 0, 0, err
	}
	if err := checkExistingDirNotReparse(absRoot); err != nil {
		return 0, 0, err
	}
	entries, err := os.ReadDir(absRoot)
	if err != nil {
		return 0, 0, err
	}
	d.BaseRoot = absRoot
	d.WellsMap = make(map[string]string)
	d.PadsMap = make(map[string]string)
	d.SerialWells = nil
	d.WellConflicts = nil

	padWells := make(map[string][]wellEntry)
	wellsCount := 0
	for _, entry := range entries {
		if !entry.IsDir() || !strings.Contains(strings.ToLower(entry.Name()), "well") {
			continue
		}
		wellPath := filepath.Join(absRoot, entry.Name())
		if _, err := ValidatePathWithinRoot(absRoot, wellPath, false); err != nil {
			continue
		}
		pad, well := parser.ExtractPadAndWell(entry.Name(), d.Rules.ActivePads)
		if match := fallbackWellPattern.FindStringSubmatch(entry.Name()); well == "" && match != nil {
			well = normalizeWellID(match[1])
		}
		if well == "" || ValidateSafeSegment(well) != nil {
			continue
		}
		if prev, exists := d.WellsMap[well]; exists && prev != wellPath {
			conflict := fmt.Sprintf("конфликт Well ID %s: %s и %s", well, prev, wellPath)
			log.Printf("WARN DiscoverWells: %s", conflict)
			d.WellConflicts = append(d.WellConflicts, conflict)
		}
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

func parseZSPO(dirName string) int64 {
	match := zspoPrefixPattern.FindStringSubmatch(dirName)
	if match == nil {
		return 0
	}
	n, err := strconv.ParseInt(match[1], 10, 64)
	if err != nil {
		return 0
	}
	return n
}

// isNewerWell reports whether cand is a later well than best: by ZSPO when both
// carry one, otherwise lexicographically to preserve plain "Well W-NN" order.
func isNewerWell(cand, best wellEntry) bool {
	if cand.zspo > 0 && best.zspo > 0 && cand.zspo != best.zspo {
		return cand.zspo > best.zspo
	}
	if (cand.zspo > 0) != (best.zspo > 0) {
		return cand.zspo > 0
	}
	return cand.well > best.well
}

func latestWell(wells []wellEntry) wellEntry {
	best := wells[0]
	for _, cand := range wells[1:] {
		if isNewerWell(cand, best) {
			best = cand
		}
	}
	return best
}
