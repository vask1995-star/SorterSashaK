//go:build !windows

package engine

import "os"

func isReparseOrSymlink(_ string, info os.FileInfo) (bool, error) {
	return info.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0, nil
}
