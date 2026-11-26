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

const cfbSignature = "\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1"

var errNotCompoundFile = errors.New("not an OLE2 compound file")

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
	f.fat = f.loadFAT(raw)
	f.entries = f.loadEntries(raw)
	if len(f.entries) == 0 {
		return nil, errNotCompoundFile
	}
	f.loadMini(raw)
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

func (f *cfbFile) chain(raw []byte, start uint32) []byte {
	var out []byte
	for id, n := start, 0; id < 0xFFFFFFFA && n <= len(f.fat); id, n = f.nextFAT(id), n+1 {
		buf := f.sector(raw, id)
		if buf == nil {
			break
		}
		out = append(out, buf...)
	}
	return out
}

func (f *cfbFile) nextFAT(id uint32) uint32 {
	if int(id) >= len(f.fat) {
		return 0xFFFFFFFE
	}
	return f.fat[id]
}

// loadFAT walks the header DIFAT plus any extension DIFAT sectors.
func (f *cfbFile) loadFAT(raw []byte) []uint32 {
	difat := make([]uint32, 0, 120)
	for i := 0; i < 109; i++ {
		difat = append(difat, binary.LittleEndian.Uint32(raw[0x4C+4*i:]))
	}
	next := binary.LittleEndian.Uint32(raw[0x44:])
	for n := uint32(0); n < binary.LittleEndian.Uint32(raw[0x48:]) && next < 0xFFFFFFFA; n++ {
		buf := f.sector(raw, next)
		if buf == nil {
			break
		}
		last := len(buf) - 4
		for off := 0; off < last; off += 4 {
			difat = append(difat, binary.LittleEndian.Uint32(buf[off:]))
		}
		next = binary.LittleEndian.Uint32(buf[last:])
	}
	var fat []uint32
	for _, id := range difat {
		buf := f.sector(raw, id)
		if buf == nil {
			continue
		}
		for off := 0; off+4 <= len(buf); off += 4 {
			fat = append(fat, binary.LittleEndian.Uint32(buf[off:]))
		}
	}
	return fat
}

func (f *cfbFile) loadEntries(raw []byte) []cfbEntry {
	data := f.chain(raw, binary.LittleEndian.Uint32(raw[0x30:]))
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
	return entries
}

// loadMini indexes the mini stream, where every stream below the cutoff lives.
func (f *cfbFile) loadMini(raw []byte) {
	mf := f.chain(raw, binary.LittleEndian.Uint32(raw[0x3C:]))
	for off := 0; off+4 <= len(mf); off += 4 {
		f.miniFat = append(f.miniFat, binary.LittleEndian.Uint32(mf[off:]))
	}
	root := f.entries[0]
	mini := f.chain(raw, root.start)
	if uint64(len(mini)) > root.size {
		mini = mini[:root.size]
	}
	f.miniData = mini
}

// stream returns the bytes of a stream entry, from the mini stream or the FAT.
func (f *cfbFile) stream(raw []byte, e cfbEntry) []byte {
	if e.size == 0 || e.size > uint64(maxOfficeBytes) {
		return nil
	}
	if e.size < uint64(f.miniCutoff) && len(f.miniData) > 0 {
		return f.miniStream(e)
	}
	data := f.chain(raw, e.start)
	if uint64(len(data)) > e.size {
		data = data[:e.size]
	}
	return data
}

func (f *cfbFile) miniStream(e cfbEntry) []byte {
	var out []byte
	for id, n := e.start, 0; id < 0xFFFFFFFA && uint64(len(out)) < e.size && n <= len(f.miniFat); id, n = f.nextMini(id), n+1 {
		start := int(id) * f.miniSize
		if start+f.miniSize > len(f.miniData) {
			break
		}
		out = append(out, f.miniData[start:start+f.miniSize]...)
	}
	if uint64(len(out)) > e.size {
		out = out[:e.size]
	}
	return out
}

func (f *cfbFile) nextMini(id uint32) uint32 {
	if int(id) >= len(f.miniFat) {
		return 0xFFFFFFFE
	}
	return f.miniFat[id]
}

// forEachChild visits every directory entry hanging off a storage.
func (f *cfbFile) forEachChild(id uint32, depth int, fn func(*cfbEntry)) {
	if depth > 32 || id >= uint32(len(f.entries)) {
		return
	}
	e := &f.entries[id]
	f.forEachChild(e.left, depth+1, fn)
	fn(e)
	f.forEachChild(e.right, depth+1, fn)
}
