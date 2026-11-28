package engine

import (
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var zspoPrefixPattern = regexp.MustCompile(`^(\d{6,12})-`)

// wellEntry pairs a well ID with the leading ZSPO number of its directory.
type wellEntry struct {
	well string
	zspo int64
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

// ResolveDestinationDir maps an entity and category onto a target folder.
func (d *Dispatcher) ResolveDestinationDir(incomingDir, pad, well, targetSubfolder string) (string, bool) {
	unresolvedRoot := filepath.Join(incomingDir, "_UNRESOLVED")

	if targetSubfolder == "_UNCLASSIFIED" {
		entity := "UNKNOWN_ENTITY"
		if well != "" {
			entity = well
		} else if pad != "" {
			entity = "PAD_" + pad
		}
		return filepath.Join(unresolvedRoot, "UNCLASSIFIED_RULES", entity), true
	}

	sub := filepath.FromSlash(targetSubfolder)
	if well != "" {
		if wellPath, ok := d.lookupWell(well); ok {
			return filepath.Join(wellPath, sub), false
		}
		return filepath.Join(unresolvedRoot, "WELL_NOT_FOUND_ON_DISK", "WELL_"+well), true
	}
	if pad != "" {
		if padPath, ok := d.PadsMap[pad]; ok {
			return filepath.Join(padPath, sub), false
		}
		return filepath.Join(unresolvedRoot, "PAD_NOT_FOUND_ON_DISK", "PAD_"+pad), true
	}
	return filepath.Join(unresolvedRoot, "UNKNOWN_PAD_OR_WELL"), true
}

func (d *Dispatcher) lookupWell(well string) (string, bool) {
	if wellPath, ok := d.WellsMap[well]; ok {
		return wellPath, true
	}
	wellPath, ok := d.WellsMap[strings.ReplaceAll(well, "-", "")]
	return wellPath, ok
}

// WellPath exposes well lookup for interactive quarantine resolution.
func (d *Dispatcher) WellPath(well string) (string, bool) { return d.lookupWell(well) }

// WellIDs lists unique scanned wells using their dashed display form.
func (d *Dispatcher) WellIDs() []string {
	byPath := make(map[string]string, len(d.WellsMap))
	for id, path := range d.WellsMap {
		current, ok := byPath[path]
		if !ok || (!strings.Contains(current, "-") && strings.Contains(id, "-")) {
			byPath[path] = id
		}
	}
	ids := make([]string, 0, len(byPath))
	for _, id := range byPath {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// ResolveWell resolves a well to its on-disk directory. When the exact well is
// absent it falls back to a letter-suffixed sibling ("166-07" -> "166-07Б"),
// preferring the newest ZSPO, and reports the substitution as a note.
func (d *Dispatcher) ResolveWell(pad, well string) (path, resolvedWell, note string, ok bool) {
	if wellPath, found := d.lookupWell(well); found {
		return wellPath, well, "", true
	}
	if cand, candPath, found := d.findSuffixedWell(well); found {
		return candPath, cand, "[Скв " + well + " -> " + cand + "]", true
	}
	return "", "", "", false
}

func (d *Dispatcher) findSuffixedWell(well string) (string, string, bool) {
	var best wellEntry
	bestPath := ""
	found := false
	for key, path := range d.WellsMap {
		if !strings.Contains(key, "-") {
			continue
		}
		suffix := strings.TrimPrefix(key, well)
		if suffix == key || !isWellLetterSuffix(suffix) {
			continue
		}
		entry := wellEntry{well: key, zspo: parseZSPO(filepath.Base(path))}
		if !found || isNewerWell(entry, best) {
			best, bestPath, found = entry, path, true
		}
	}
	return best.well, bestPath, found
}

func isWellLetterSuffix(s string) bool {
	runes := []rune(s)
	if len(runes) != 1 {
		return false
	}
	r := runes[0]
	return (r >= 'А' && r <= 'Я') || (r >= 'а' && r <= 'я') ||
		(r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z')
}
