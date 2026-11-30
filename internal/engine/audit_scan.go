package engine

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type wellFile struct {
	rel   string
	base  string
	lower string
	run   string
}

var (
	sectionPattern  = regexp.MustCompile(`(295[.,]3|220[.,]7|155[.,]6)`)
	auditRunPattern = regexp.MustCompile(`(?i)(?:run|рейс)[._\s-]+(\d{2,4})`)
	folderRunToken  = regexp.MustCompile(`(?:^|[^\d])([1-9]\d{2})(?:$|[^\d])`)
)

const auditPerformRoot = "400_Perform Services/01 DD"

// auditScanDirs lists the only folders the checklist reads. Everything else is
// ignored so Nextcloud Virtual Files never starts a full well-tree download.
var auditScanDirs = []string{
	auditPerformRoot + "/02 ADI",
	auditPerformRoot + "/04 Actual BHA",
	auditPerformRoot + "/05 BHA reports",
	auditPerformRoot + "/03 Survey",
	auditPerformRoot + "/09 Bit Reports",
	auditPerformRoot + "/10 Drilling parameters & Slide Sheet",
	auditPerformRoot + "/13 Fishing diagrams",
	auditPerformRoot + "/16 Cheklist & HMS",
	auditPerformRoot + "/17 MPR - JPR/JPR",
	auditPerformRoot + "/17 MPR - JPR/MPR",
	"600_Complete Reports/02 EOWR/2 - FINAL REPORT",
}

// scanWellFiles lists files in the canonical audit subfolders, including any
// named run subfolder (numeric, "Run 100", "Рейс 100", "Чек-листы 100") up to
// two levels deep. os.ReadDir reads directory entries only, so it stays fast on
// Nextcloud virtual folders and never walks the whole well tree.
func scanWellFiles(root string) []wellFile {
	return scanWellFilesContext(context.Background(), root)
}

func scanWellFilesContext(ctx context.Context, root string) []wellFile {
	files := make([]wellFile, 0, 64)
	for _, rel := range auditScanDirs {
		if ctx.Err() != nil {
			break
		}
		files = append(files, readAuditDir(root, rel)...)
	}
	return files
}

func readAuditDir(root, rel string) []wellFile {
	entries, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		return nil
	}
	files := make([]wellFile, 0, len(entries))
	for _, entry := range entries {
		child := rel + "/" + entry.Name()
		if !entry.IsDir() {
			files = append(files, newWellFile(child, entry.Name(), ""))
			continue
		}
		files = append(files, readRunDir(root, child, entry.Name(), 1)...)
	}
	return files
}

// readRunDir collects files from a run-named subfolder and, one level deeper,
// from nested folders that inherit the run token.
func readRunDir(root, rel, folder string, depth int) []wellFile {
	run := runFromFolder(folder)
	entries, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		return nil
	}
	files := make([]wellFile, 0, len(entries))
	for _, entry := range entries {
		child := rel + "/" + entry.Name()
		if !entry.IsDir() {
			if run != "" {
				files = append(files, newWellFile(child, entry.Name(), run))
			}
			continue
		}
		if depth == 0 {
			continue
		}
		childRun := runFromFolder(entry.Name())
		if childRun == "" {
			childRun = run
		}
		if childRun != "" {
			files = append(files, readRunDir(root, child, entry.Name(), depth-1)...)
		}
	}
	return files
}

func newWellFile(rel, base, run string) wellFile {
	return wellFile{rel: rel, base: base, lower: strings.ToLower(rel), run: run}
}

// runFromFolder extracts a run from folder names like "100", "Run 100",
// "Рейс-300" or "Чек-листы 400".
func runFromFolder(name string) string {
	lower := strings.ToLower(strings.TrimSpace(name))
	if match := auditRunPattern.FindStringSubmatch(lower); match != nil {
		return match[1]
	}
	if match := gluedRunPattern.FindStringSubmatch(lower); match != nil {
		return match[1]
	}
	if match := folderRunToken.FindStringSubmatch(name); match != nil {
		return match[1]
	}
	if numericRunFolder(name) {
		return name
	}
	return ""
}

// numericRunFolder accepts "5"/"99"/"400" but rejects 4-digit years like 2026.
func numericRunFolder(name string) bool {
	if len(name) < 2 || len(name) > 4 {
		return false
	}
	if _, err := strconv.Atoi(name); err != nil {
		return false
	}
	return len(name) < 4 || (!strings.HasPrefix(name, "19") && !strings.HasPrefix(name, "20"))
}

func detectSection(files []wellFile) string {
	counts := map[string]int{}
	for _, file := range files {
		for _, match := range sectionPattern.FindAllString(file.lower, -1) {
			counts[strings.ReplaceAll(match, ",", ".")]++
		}
	}
	best, bestCount := "", 0
	for section, count := range counts {
		if count > bestCount || (count == bestCount && section > best) {
			best, bestCount = section, count
		}
	}
	return best
}

func detectRuns(files []wellFile) []string {
	seen := map[string]struct{}{}
	for _, file := range files {
		if file.run != "" {
			seen[file.run] = struct{}{}
		}
		if run := runOfName(file.base); run != "" {
			seen[run] = struct{}{}
		}
	}
	runs := make([]string, 0, len(seen))
	for run := range seen {
		runs = append(runs, run)
	}
	sort.Slice(runs, func(i, j int) bool {
		left, leftErr := strconv.Atoi(runs[i])
		right, rightErr := strconv.Atoi(runs[j])
		if leftErr == nil && rightErr == nil {
			return left < right
		}
		return runs[i] < runs[j]
	})
	return runs
}

func isRunFolder(name string) bool {
	if len(name) < 2 || len(name) > 4 {
		return false
	}
	_, err := strconv.Atoi(name)
	return err == nil
}

func padOfWell(well string) string {
	if idx := strings.Index(well, "-"); idx > 0 {
		return well[:idx]
	}
	return ""
}

// AuditTargets resolves a pad/well filter against discovered well directories.
func (d *Dispatcher) AuditTargets(pad, well string) []AuditTarget {
	active := make(map[string]struct{}, len(d.Rules.ActivePads))
	for _, p := range d.Rules.ActivePads {
		active[p] = struct{}{}
	}
	byDir := map[string]AuditTarget{}
	for key, dir := range d.WellsMap {
		targetPad := padOfWell(key)
		if targetPad == "" {
			continue
		}
		if well != "" && !sameWell(key, well) {
			continue
		}
		if pad != "" && targetPad != pad {
			continue
		}
		if pad == "" && well == "" {
			if _, ok := active[targetPad]; !ok {
				continue
			}
		}
		existing, found := byDir[dir]
		if !found || (strings.Contains(key, "-") && !strings.Contains(existing.Well, "-")) {
			byDir[dir] = AuditTarget{Pad: targetPad, Well: strings.ToUpper(key), Dir: dir}
		}
	}
	targets := make([]AuditTarget, 0, len(byDir))
	for _, target := range byDir {
		targets = append(targets, target)
	}
	sort.Slice(targets, func(i, j int) bool {
		if targets[i].Pad == targets[j].Pad {
			return targets[i].Well < targets[j].Well
		}
		return targets[i].Pad < targets[j].Pad
	})
	return targets
}

func sameWell(left, right string) bool {
	return strings.EqualFold(left, right) ||
		strings.EqualFold(strings.ReplaceAll(left, "-", ""), strings.ReplaceAll(right, "-", ""))
}
