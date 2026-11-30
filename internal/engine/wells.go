package engine

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
)

// ResolveDestinationDir maps an entity and category onto a target folder.
func (d *Dispatcher) ResolveDestinationDir(incomingDir, pad, well, targetSubfolder string) (string, bool) {
	dest, isQuarantine, err := d.resolveDestinationDirChecked(incomingDir, pad, well, targetSubfolder)
	if err != nil {
		return "", true
	}
	return dest, isQuarantine
}

func (d *Dispatcher) resolveDestinationDirChecked(incomingDir, pad, well, targetSubfolder string) (string, bool, error) {
	if _, err := ValidatePathWithinRoot(incomingDir, incomingDir, true); err != nil {
		return "", true, fmt.Errorf("небезопасный входящий каталог: %w", err)
	}
	unresolvedRoot := filepath.Join(incomingDir, "_UNRESOLVED")

	if targetSubfolder == "_UNCLASSIFIED" {
		entity := "UNKNOWN_ENTITY"
		if well != "" {
			if err := ValidateSafeSegment(well); err != nil {
				return "", true, err
			}
			entity = well
		} else if pad != "" {
			if err := ValidateSafeSegment("PAD_" + pad); err != nil {
				return "", true, err
			}
			entity = "PAD_" + pad
		}
		dest := filepath.Join(unresolvedRoot, "UNCLASSIFIED_RULES", entity)
		clean, err := ValidatePathWithinRoot(incomingDir, dest, false)
		return clean, true, err
	}

	if targetSubfolder != "" {
		if err := ValidateRelativeSubpath(targetSubfolder); err != nil {
			return "", true, err
		}
	}
	sub := filepath.FromSlash(targetSubfolder)
	if well != "" {
		if wellPath, ok := d.lookupWell(well); ok {
			dest := filepath.Join(wellPath, sub)
			root := d.wellRootFor(wellPath)
			clean, err := ValidatePathWithinRoot(root, dest, true)
			return clean, false, err
		}
		if err := ValidateSafeSegment("WELL_" + well); err != nil {
			return "", true, err
		}
		dest := filepath.Join(unresolvedRoot, "WELL_NOT_FOUND_ON_DISK", "WELL_"+well)
		clean, err := ValidatePathWithinRoot(incomingDir, dest, false)
		return clean, true, err
	}
	if pad != "" {
		if padPath, ok := d.PadsMap[pad]; ok {
			dest := filepath.Join(padPath, sub)
			root := d.wellRootFor(padPath)
			clean, err := ValidatePathWithinRoot(root, dest, true)
			return clean, false, err
		}
		if err := ValidateSafeSegment("PAD_" + pad); err != nil {
			return "", true, err
		}
		dest := filepath.Join(unresolvedRoot, "PAD_NOT_FOUND_ON_DISK", "PAD_"+pad)
		clean, err := ValidatePathWithinRoot(incomingDir, dest, false)
		return clean, true, err
	}
	dest := filepath.Join(unresolvedRoot, "UNKNOWN_PAD_OR_WELL")
	clean, err := ValidatePathWithinRoot(incomingDir, dest, false)
	return clean, true, err
}

func (d *Dispatcher) wellRootFor(wellPath string) string {
	if d.BaseRoot != "" {
		return d.BaseRoot
	}
	return wellPath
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
