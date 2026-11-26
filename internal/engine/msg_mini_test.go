package engine

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"
)

// TestReliabilityMsgExtractsMiniStreamAttachments verifies the CFB miniFAT
// path used by Outlook for payloads below 4096 bytes.
func TestReliabilityMsgExtractsMiniStreamAttachments(t *testing.T) {
	const wellDir = "7163000882-Russkoe-Pad 34-Well 34-02"
	const name = "RE_ Reliability_Russkoe_Pad 34_Well 34-02 Run 400.msg"
	d, wellsRoot, incoming := newWellSetup(t, wellDir)
	atts := [][2]string{
		{"Reliability_Run400.xlsx", "xlsx payload"},
		{"INSITE_NI-XX-7163000882_Run 400.zip", "zip payload"},
		{"signature.png", "inline signature"},
	}
	payload := buildMiniMsgForTest(t, atts)
	src := writeRawFileForTest(t, incoming, name, payload)
	targetDir := filepath.Join(wellsRoot, wellDir, filepath.FromSlash(reliabilitySub))

	dry := d.ProcessFile(src, incoming, true)
	if dry.TargetPath != targetDir || !strings.Contains(dry.Message, "-> извлечь вложения (2)") {
		t.Fatalf("dry = %q / %q", dry.TargetPath, dry.Message)
	}

	live := d.ProcessFile(src, incoming, false)
	if live.Status != statusMoved {
		t.Fatalf("live = %q / %q", live.Status, live.Message)
	}
	for _, att := range atts[:2] {
		if got := readContent(t, filepath.Join(targetDir, att[0])); got != att[1] {
			t.Errorf("%s content = %q, want %q", att[0], got, att[1])
		}
	}
	if _, err := os.Stat(filepath.Join(targetDir, atts[2][0])); !os.IsNotExist(err) {
		t.Errorf("inline image was extracted")
	}
	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Errorf("source msg still in the incoming folder")
	}
	if got := readContent(t, live.TargetPath); got != string(payload) {
		t.Errorf("archived msg differs from the source")
	}
}

// buildMiniMsgForTest writes a minimal MS-CFB container whose streams live in
// the mini stream, matching Outlook payloads smaller than 4096 bytes.
func buildMiniMsgForTest(t *testing.T, atts [][2]string) []byte {
	t.Helper()
	const (
		sec        = 512
		miniSec    = 64
		noStream   = 0xFFFFFFFF
		endOfChain = 0xFFFFFFFE
	)
	type entry struct {
		name                      string
		kind                      byte
		left, right, child, start uint32
		size                      uint64
	}
	newEntry := func(name string, kind byte) entry {
		return entry{name: name, kind: kind, left: noStream, right: noStream, child: noStream, start: endOfChain}
	}
	type stream struct {
		idx   int
		raw   []byte
		start uint32
	}
	ents := []entry{newEntry("Root Entry", 5)}
	var streams []stream
	prevStore := -1
	for i, att := range atts {
		store := len(ents)
		ents = append(ents, newEntry(fmt.Sprintf("__attach_version1.0_#%08d", i), 1))
		if prevStore >= 0 {
			ents[prevStore].right = uint32(store)
		}
		prevStore = store
		nameIdx := len(ents)
		ents = append(ents, newEntry("__substg1.0_3707001F", 2))
		dataIdx := len(ents)
		ents = append(ents, newEntry("__substg1.0_37010102", 2))
		nameRaw := utf16LE(att[0] + "\x00")
		ents[store].child, ents[nameIdx].right = uint32(nameIdx), uint32(dataIdx)
		streams = append(streams,
			stream{idx: nameIdx, raw: nameRaw},
			stream{idx: dataIdx, raw: []byte(att[1])})
	}
	ents[0].child = 1

	var miniData []byte
	miniFat := make([]uint32, sec/4)
	for i := range miniFat {
		miniFat[i] = 0xFFFFFFFF
	}
	for i := range streams {
		count := (len(streams[i].raw) + miniSec - 1) / miniSec
		if count == 0 {
			count = 1
		}
		start := len(miniData) / miniSec
		streams[i].start = uint32(start)
		ents[streams[i].idx].start = uint32(start)
		ents[streams[i].idx].size = uint64(len(streams[i].raw))
		for k := 0; k < count; k++ {
			if k+1 < count {
				miniFat[start+k] = uint32(start + k + 1)
			} else {
				miniFat[start+k] = endOfChain
			}
			chunk := make([]byte, miniSec)
			if k*miniSec < len(streams[i].raw) {
				copy(chunk, streams[i].raw[k*miniSec:])
			}
			miniData = append(miniData, chunk...)
		}
	}

	dirSectors := (len(ents)*128 + sec - 1) / sec
	miniFatSector := uint32(1 + dirSectors)
	miniStreamSectors := (len(miniData) + sec - 1) / sec
	if miniStreamSectors == 0 {
		miniStreamSectors = 1
	}
	miniStreamStart := miniFatSector + 1
	img := make([]byte, (int(miniStreamStart)+miniStreamSectors+1)*sec)
	copy(img, "\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1")
	binary.LittleEndian.PutUint16(img[0x1E:], 9)
	binary.LittleEndian.PutUint16(img[0x20:], 6)
	binary.LittleEndian.PutUint32(img[0x2C:], 1)
	binary.LittleEndian.PutUint32(img[0x30:], 1)
	binary.LittleEndian.PutUint32(img[0x38:], 4096)
	binary.LittleEndian.PutUint32(img[0x3C:], miniFatSector)
	binary.LittleEndian.PutUint32(img[0x40:], 1)
	binary.LittleEndian.PutUint32(img[0x44:], endOfChain)
	binary.LittleEndian.PutUint32(img[0x48:], 0)
	for i := 0; i < 109; i++ {
		binary.LittleEndian.PutUint32(img[0x4C+4*i:], 0xFFFFFFFF)
	}
	binary.LittleEndian.PutUint32(img[0x4C:], 0)

	fat := img[sec : 2*sec]
	for i := range fat {
		fat[i] = 0xFF
	}
	putFat := func(sector, value uint32) { binary.LittleEndian.PutUint32(fat[4*sector:], value) }
	putFat(0, endOfChain)
	for s := uint32(1); s < uint32(1+dirSectors); s++ {
		if s+1 < uint32(1+dirSectors) {
			putFat(s, s+1)
		} else {
			putFat(s, endOfChain)
		}
	}
	putFat(miniFatSector, endOfChain)
	for s := uint32(0); s < uint32(miniStreamSectors); s++ {
		if s+1 < uint32(miniStreamSectors) {
			putFat(miniStreamStart+s, miniStreamStart+s+1)
		} else {
			putFat(miniStreamStart+s, endOfChain)
		}
	}

	ents[0].start, ents[0].size = miniStreamStart, uint64(len(miniData))
	dirBase := 2 * sec
	for i, e := range ents {
		off := dirBase + i*128
		units := utf16.Encode([]rune(e.name))
		for j, u := range units {
			binary.LittleEndian.PutUint16(img[off+2*j:], u)
		}
		binary.LittleEndian.PutUint16(img[off+0x40:], uint16((len(units)+1)*2))
		img[off+0x42] = e.kind
		binary.LittleEndian.PutUint32(img[off+0x44:], e.left)
		binary.LittleEndian.PutUint32(img[off+0x48:], e.right)
		binary.LittleEndian.PutUint32(img[off+0x4C:], e.child)
		binary.LittleEndian.PutUint32(img[off+0x74:], e.start)
		binary.LittleEndian.PutUint64(img[off+0x78:], e.size)
	}

	miniFatBase := (int(miniFatSector) + 1) * sec
	for i, v := range miniFat {
		binary.LittleEndian.PutUint32(img[miniFatBase+4*i:], v)
	}
	copy(img[(int(miniStreamStart)+1)*sec:], miniData)
	return img
}
