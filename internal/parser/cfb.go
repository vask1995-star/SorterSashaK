// Package parser extracts well, pad and run identifiers from file names.
// Author: Кокорин Александр
package parser

import (
	"encoding/binary"
	"errors"
	"strings"
	"unicode/utf16"
)

// Minimal MS-CFB (OLE2 compound file) reader: header, FAT, miniFAT, directory.

const (
	cfbSignature     = "\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1"
	maxCFBFATSectors = 4096
	maxCFBFATEntries = 262144
	maxCFBEntries    = 8192
)

var (
	errNotCompoundFile = errors.New("not an OLE2 compound file")
	errMalformedCFB    = errors.New("malformed OLE2 compound file")
)

type cfbEntry struct {
	name  string
	kind  byte // 1 storage, 2 stream, 5 root
	left  uint32
	right uint32
	child uint32
	start uint32
	size  uint64
}

type cfbFile struct {
	sectorSize int
	miniSize   int
	miniCutoff uint32
	fat        []uint32
	miniFat    []uint32
	miniData   []byte
	entries    []cfbEntry
}

func parseCFB(raw []byte) (*cfbFile, error) {
	if len(raw) < 512 || string(raw[:8]) != cfbSignature {
		return nil, errNotCompoundFile
	}
	f := &cfbFile{
		sectorSize: 1 << binary.LittleEndian.Uint16(raw[0x1E:]),
		miniSize:   1 << binary.LittleEndian.Uint16(raw[0x20:]),
		miniCutoff: binary.LittleEndian.Uint32(raw[0x38:]),
	}
	if f.sectorSize < 128 || f.sectorSize > 1<<16 || f.miniSize < 16 || f.miniSize > 1<<15 {
		return nil, errNotCompoundFile
	}
	fat, err := f.loadFAT(raw)
	if err != nil {
		return nil, err
	}
	f.fat = fat
	entries, err := f.loadEntries(raw)
	if err != nil {
		return nil, err
	}
	if len(entries) == 0 {
		return nil, errNotCompoundFile
	}
	f.entries = entries
	if err := f.loadMini(raw); err != nil {
		return nil, err
	}
	return f, nil
}

func (f *cfbFile) sector(raw []byte, id uint32) []byte {
	if id >= 0xFFFFFFFA {
		return nil
	}
	start := (int64(id) + 1) * int64(f.sectorSize)
	if start < 0 || start+int64(f.sectorSize) > int64(len(raw)) {
		return nil
	}
	return raw[start : start+int64(f.sectorSize)]
}

func (f *cfbFile) chain(raw []byte, start uint32, maxBytes int) ([]byte, error) {
	var out []byte
	visited := make(map[uint32]bool)
	maxSteps := min(len(f.fat), maxCFBFATSectors)
	for id, n := start, 0; id < 0xFFFFFFFA; id, n = f.nextFAT(id), n+1 {
		if n > maxSteps || visited[id] {
			return nil, errMalformedCFB
		}
		visited[id] = true
		buf := f.sector(raw, id)
		if buf == nil {
			break
		}
		if len(out)+len(buf) > maxBytes {
			return nil, errMalformedCFB
		}
		out = append(out, buf...)
	}
	return out, nil
}

func (f *cfbFile) nextFAT(id uint32) uint32 {
	if int(id) >= len(f.fat) {
		return 0xFFFFFFFE
	}
	return f.fat[id]
}

// loadFAT walks the header DIFAT plus any extension DIFAT sectors.
func (f *cfbFile) loadFAT(raw []byte) ([]uint32, error) {
	difat := make([]uint32, 0, 120)
	for i := 0; i < 109; i++ {
		difat = append(difat, binary.LittleEndian.Uint32(raw[0x4C+4*i:]))
	}
	numDifat := binary.LittleEndian.Uint32(raw[0x48:])
	maxSectors := uint32(len(raw)/f.sectorSize + 1)
	if numDifat > maxCFBFATSectors || numDifat > maxSectors {
		return nil, errMalformedCFB
	}
	next := binary.LittleEndian.Uint32(raw[0x44:])
	visitedDifat := make(map[uint32]bool)
	for n := uint32(0); n < numDifat && next < 0xFFFFFFFA; n++ {
		if visitedDifat[next] {
			return nil, errMalformedCFB
		}
		visitedDifat[next] = true
		buf := f.sector(raw, next)
		if buf == nil {
			break
		}
		last := len(buf) - 4
		for off := 0; off < last; off += 4 {
			if len(difat) >= maxCFBFATSectors {
				return nil, errMalformedCFB
			}
			difat = append(difat, binary.LittleEndian.Uint32(buf[off:]))
		}
		next = binary.LittleEndian.Uint32(buf[last:])
	}
	var fat []uint32
	visitedFAT := make(map[uint32]bool)
	for _, id := range difat {
		if id >= 0xFFFFFFFA {
			continue
		}
		if visitedFAT[id] {
			return nil, errMalformedCFB
		}
		visitedFAT[id] = true
		buf := f.sector(raw, id)
		if buf == nil {
			continue
		}
		for off := 0; off+4 <= len(buf); off += 4 {
			if len(fat) >= maxCFBFATEntries {
				return nil, errMalformedCFB
			}
			fat = append(fat, binary.LittleEndian.Uint32(buf[off:]))
		}
	}
	return fat, nil
}

func (f *cfbFile) loadEntries(raw []byte) ([]cfbEntry, error) {
	data, err := f.chain(raw, binary.LittleEndian.Uint32(raw[0x30:]), maxOfficeBytes)
	if err != nil {
		return nil, err
	}
	if len(data)/128 > maxCFBEntries {
		return nil, errMalformedCFB
	}
	entries := make([]cfbEntry, 0, len(data)/128)
	for off := 0; off+128 <= len(data); off += 128 {
		e := cfbEntry{kind: data[off+0x42]}
		nameLen := int(binary.LittleEndian.Uint16(data[off+0x40:]))
		if nameLen > 64 {
			nameLen = 64
		}
		if nameLen >= 2 {
			units := make([]uint16, 0, nameLen/2)
			for i := 0; i+1 < nameLen; i += 2 {
				units = append(units, binary.LittleEndian.Uint16(data[off+i:]))
			}
			e.name = strings.TrimRight(string(utf16.Decode(units)), "\x00")
		}
		e.left = binary.LittleEndian.Uint32(data[off+0x44:])
		e.right = binary.LittleEndian.Uint32(data[off+0x48:])
		e.child = binary.LittleEndian.Uint32(data[off+0x4C:])
		e.start = binary.LittleEndian.Uint32(data[off+0x74:])
		e.size = binary.LittleEndian.Uint64(data[off+0x78:])
		entries = append(entries, e)
	}
	return entries, nil
}
