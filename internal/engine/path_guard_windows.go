//go:build windows

package engine

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

const (
	ioReparseTagMountPoint = 0xA0000003
	ioReparseTagSymlink    = 0xA000000C
)

func isReparseOrSymlink(path string, info os.FileInfo) (bool, error) {
	if info.Mode()&os.ModeSymlink != 0 {
		return true, nil
	}
	if attrs, ok := info.Sys().(*syscall.Win32FileAttributeData); ok {
		if attrs.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
			return checkReparseTag(path)
		}
		if info.Mode()&os.ModeIrregular != 0 {
			return true, nil
		}
		return false, nil
	}
	if info.Mode()&os.ModeIrregular != 0 {
		return checkReparseTag(path)
	}
	return false, nil
}

func checkReparseTag(path string) (bool, error) {
	clean := filepath.Clean(path)
	if len(clean) <= 3 && strings.HasSuffix(clean, `\`) {
		return false, nil
	}
	ptr, err := syscall.UTF16PtrFromString(clean)
	if err != nil {
		return true, err
	}
	var data syscall.Win32finddata
	handle, err := syscall.FindFirstFile(ptr, &data)
	if err != nil {
		return true, err
	}
	_ = syscall.FindClose(handle)
	if data.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT == 0 {
		return false, nil
	}
	tag := data.Reserved0
	if tag == ioReparseTagSymlink || tag == ioReparseTagMountPoint {
		return true, nil
	}
	// Allow Nextcloud / Cloud Filter placeholder reparse points (0x9000xxxx).
	if (tag & 0xF0000000) == 0x90000000 {
		return false, nil
	}
	return true, nil
}
