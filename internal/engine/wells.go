package engine

import (
	"regexp"
	"strconv"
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
