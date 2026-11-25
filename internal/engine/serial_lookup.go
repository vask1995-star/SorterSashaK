package engine

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"drilling-dispatcher/internal/parser"
)

// mprJPRSubfolder is the archive that keeps MPR/JPR and ВЗД run reports.
const mprJPRSubfolder = "400_Perform Services/01 DD/17 MPR - JPR"

// serialPattern matches equipment serials such as 250-100012241 after "_" is
// normalized to "-", so "250_100012241_" is recognized too.
var serialPattern = regexp.MustCompile(`\b(\d{3})-(\d{6,12})\b`)

// extractSerials returns canonical serial IDs found in a file name.
func extractSerials(name string) []string {
	matches := serialPattern.FindAllStringSubmatch(strings.ReplaceAll(name, "_", "-"), -1)
	serials := make([]string, 0, len(matches))
	for _, match := range matches {
		serials = append(serials, match[1]+"-"+match[2])
	}
	return serials
}

// buildSerialIndex correlates serials with wells from the current incoming
// folder and from existing MPR/JPR archives of every discovered well.
func (d *Dispatcher) buildSerialIndex(incomingDir string) map[string]string {
	index := make(map[string]string)
	if entries, err := os.ReadDir(incomingDir); err == nil {
		for _, entry := range entries {
			if entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
				continue
			}
			d.addSerials(index, entry.Name())
		}
	}
	seen := make(map[string]struct{}, len(d.WellsMap))
	for _, root := range d.WellsMap {
		if _, ok := seen[root]; ok {
			continue
		}
		seen[root] = struct{}{}
		d.addArchiveSerials(index, filepath.Join(root, filepath.FromSlash(mprJPRSubfolder)))
	}
	return index
}

func (d *Dispatcher) addArchiveSerials(index map[string]string, dir string) {
	_ = filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return nil
		}
		d.addSerials(index, entry.Name())
		return nil
	})
}

// addSerials links each serial of a name to the well parsed from that same name.
func (d *Dispatcher) addSerials(index map[string]string, name string) {
	_, well := parser.ExtractPadAndWell(name, d.Rules.ActivePads)
	if well == "" {
		return
	}
	if _, ok := d.lookupWell(well); !ok {
		return
	}
	for _, serial := range extractSerials(name) {
		if _, exists := index[serial]; !exists {
			index[serial] = well
		}
	}
}

// resolveWellBySerial maps the first known serial of a name onto its well.
func (d *Dispatcher) resolveWellBySerial(name, incomingDir string) (string, string) {
	serials := extractSerials(name)
	if len(serials) == 0 {
		return "", ""
	}
	if d.SerialWells == nil {
		d.SerialWells = d.buildSerialIndex(incomingDir)
	}
	for _, serial := range serials {
		if well, ok := d.SerialWells[serial]; ok {
			return well, serial
		}
	}
	return "", ""
}

// withNote prefixes a routing note to a non-empty message.
func withNote(note, msg string) string {
	if note == "" {
		return msg
	}
	if msg == "" {
		return note
	}
	return note + " " + msg
}
