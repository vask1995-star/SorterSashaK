package parser

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
	"unicode/utf16"
)

func minimalCFBImage(sectors int) []byte {
	const sec = 512
	img := make([]byte, (sectors+1)*sec)
	copy(img, cfbSignature)
	binary.LittleEndian.PutUint16(img[0x1E:], 9)
	binary.LittleEndian.PutUint16(img[0x20:], 6)
	binary.LittleEndian.PutUint32(img[0x30:], 1)
	binary.LittleEndian.PutUint32(img[0x38:], 4096)
	binary.LittleEndian.PutUint32(img[0x3C:], 0xFFFFFFFE)
	binary.LittleEndian.PutUint32(img[0x44:], 0xFFFFFFFE)
	for i := 0; i < 109; i++ {
		binary.LittleEndian.PutUint32(img[0x4C+4*i:], 0xFFFFFFFF)
	}
	binary.LittleEndian.PutUint32(img[0x4C:], 0)
	return img
}

func TestParseCFBRejectsDIFATCycleAndRepeatedFATSector(t *testing.T) {
	// DIFAT cycle: next DIFAT sector points back to itself (sector 2).
	img := minimalCFBImage(4)
	binary.LittleEndian.PutUint32(img[0x44:], 2)
	binary.LittleEndian.PutUint32(img[0x48:], 3)
	difatSec := img[3*512 : 4*512]
	binary.LittleEndian.PutUint32(difatSec[508:], 2) // cycle to sector 2

	if _, err := parseCFB(img); err == nil {
		t.Fatal("parseCFB accepted DIFAT cycle")
	}

	// Repeated FAT sector ID in header DIFAT.
	img2 := minimalCFBImage(3)
	binary.LittleEndian.PutUint32(img2[0x4C:], 0)
	binary.LittleEndian.PutUint32(img2[0x50:], 0) // duplicate sector 0
	if _, err := parseCFB(img2); err == nil {
		t.Fatal("parseCFB accepted duplicate FAT sector")
	}
}

func TestParseCFBRejectsFATCycle(t *testing.T) {
	img := minimalCFBImage(4)
	fat := img[512 : 2*512]
	for i := range fat {
		fat[i] = 0xFF
	}
	// Directory chain at sector 1 -> 2 -> 1 (cycle).
	binary.LittleEndian.PutUint32(fat[0:], 0xFFFFFFFD)
	binary.LittleEndian.PutUint32(fat[4*1:], 2)
	binary.LittleEndian.PutUint32(fat[4*2:], 1)
	if _, err := parseCFB(img); err == nil {
		t.Fatal("parseCFB accepted FAT cycle")
	}
}

func TestCFBForEachChildHandlesDAGWithoutExponentialBlowup(t *testing.T) {
	// Binary DAG of depth 32: without visited tracking this does ~2^32 calls.
	entries := make([]cfbEntry, 33)
	for i := 0; i < 32; i++ {
		entries[i] = cfbEntry{left: uint32(i + 1), right: uint32(i + 1)}
	}
	entries[32] = cfbEntry{left: 0xFFFFFFFF, right: 0xFFFFFFFF}
	f := &cfbFile{entries: entries}

	visited := make(map[uint32]bool)
	steps := 0
	count := 0
	f.forEachChild(0, 0, visited, &steps, func(*cfbEntry) {
		count++
	})
	if count != 33 {
		t.Fatalf("visited nodes = %d, want 33", count)
	}
}

func buildTestMSG(t *testing.T, attachName string, payload []byte) string {
	t.Helper()
	const sec = 512
	const noStream = 0xFFFFFFFF
	type entry struct {
		name                      string
		kind                      byte
		left, right, child, start uint32
		size                      uint32
	}
	newE := func(name string, kind byte) entry {
		return entry{name: name, kind: kind, left: noStream, right: noStream, child: noStream, start: 0xFFFFFFFE}
	}
	units := utf16.Encode([]rune(attachName + "\x00"))
	nameRaw := make([]byte, len(units)*2)
	for i, u := range units {
		binary.LittleEndian.PutUint16(nameRaw[2*i:], u)
	}

	ents := []entry{
		newE("Root Entry", 5),
		newE("__attach_version1.0_#00000000", 1),
		newE("__substg1.0_3707001F", 2),
		newE("__substg1.0_37010102", 2),
	}
	ents[0].child = 1
	ents[1].child = 2
	ents[2].right = 3
	ents[2].start, ents[2].size = 2, uint32(len(nameRaw))
	ents[3].start, ents[3].size = 3, uint32(len(payload))

	img := make([]byte, 5*sec)
	copy(img, cfbSignature)
	binary.LittleEndian.PutUint16(img[0x1E:], 9)
	binary.LittleEndian.PutUint16(img[0x20:], 6)
	binary.LittleEndian.PutUint32(img[0x2C:], 1)
	binary.LittleEndian.PutUint32(img[0x30:], 1)
	binary.LittleEndian.PutUint32(img[0x3C:], 0xFFFFFFFE)
	binary.LittleEndian.PutUint32(img[0x44:], 0xFFFFFFFE)
	for i := 0; i < 109; i++ {
		binary.LittleEndian.PutUint32(img[0x4C+4*i:], 0xFFFFFFFF)
	}
	binary.LittleEndian.PutUint32(img[0x4C:], 0)

	fat := img[sec : 2*sec]
	for i := range fat {
		fat[i] = 0xFF
	}
	binary.LittleEndian.PutUint32(fat[0:], 0xFFFFFFFD)
	binary.LittleEndian.PutUint32(fat[4*1:], 0xFFFFFFFE)
	binary.LittleEndian.PutUint32(fat[4*2:], 0xFFFFFFFE)
	binary.LittleEndian.PutUint32(fat[4*3:], 0xFFFFFFFE)

	for i, e := range ents {
		off := 2*sec + i*128
		u := utf16.Encode([]rune(e.name))
		for j, ch := range u {
			binary.LittleEndian.PutUint16(img[off+2*j:], ch)
		}
		binary.LittleEndian.PutUint16(img[off+0x40:], uint16((len(u)+1)*2))
		img[off+0x42] = e.kind
		binary.LittleEndian.PutUint32(img[off+0x44:], e.left)
		binary.LittleEndian.PutUint32(img[off+0x48:], e.right)
		binary.LittleEndian.PutUint32(img[off+0x4C:], e.child)
		binary.LittleEndian.PutUint32(img[off+0x74:], e.start)
		binary.LittleEndian.PutUint32(img[off+0x78:], e.size)
	}
	copy(img[3*sec:], nameRaw)
	copy(img[4*sec:], payload)

	p := filepath.Join(t.TempDir(), "test.msg")
	if err := os.WriteFile(p, img, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestExtractMSGAttachmentsRejectsUnsafeNamesAndAcceptsValid(t *testing.T) {
	for _, bad := range []string{"..", ".", "CON", "nul.pdf", "../evil.txt", "file:ads"} {
		t.Run(bad, func(t *testing.T) {
			msg := buildTestMSG(t, bad, []byte("payload"))
			if _, err := ExtractMSGAttachments(msg); err == nil {
				t.Fatalf("ExtractMSGAttachments accepted unsafe name %q", bad)
			}
		})
	}

	valid := buildTestMSG(t, "Reliability_Run400.xlsx", []byte("good"))
	atts, err := ExtractMSGAttachments(valid)
	if err != nil {
		t.Fatalf("valid msg failed: %v", err)
	}
	if len(atts) != 1 || atts[0].Name != "Reliability_Run400.xlsx" {
		t.Fatalf("atts = %+v", atts)
	}
}
