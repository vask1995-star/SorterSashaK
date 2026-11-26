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

const reliabilitySub = "400_Perform Services/02 MWD/08 Reliability Export & Sheet"

// TestInsiteReliabilityZipsRouteToReliability files INSITE_NI archives by the
// well embedded in their entries instead of leaving them unclassified.
func TestInsiteReliabilityZipsRouteToReliability(t *testing.T) {
	const wellDir = "7163000882-Russkoe-Pad 34-Well 34-02"
	d, wellsRoot, incoming := newWellSetup(t, wellDir)
	for _, name := range []string{
		"INSITE_NI-XX-7163000882_Run 400.zip",
		"INSITE_NI-XX-7163000882_Run 500.zip",
	} {
		src := writeZipForTest(t, incoming, name, map[string]string{"34-02_INSITE_Run400.pdf": "pdf"})
		res := d.ProcessFile(src, incoming, true)
		want := filepath.Join(wellsRoot, wellDir, filepath.FromSlash(reliabilitySub), name)
		if res.TargetPath != want {
			t.Errorf("%s: target = %q, want %q (%s)", name, res.TargetPath, want, res.Message)
		}
	}
}

// TestReliabilityMsgExtractsAttachments unpacks a synthetic OLE2 mail and
// archives the message instead of filing it as a document.
func TestReliabilityMsgExtractsAttachments(t *testing.T) {
	const wellDir = "7163000882-Russkoe-Pad 34-Well 34-02"
	const name = "RE_ Reliability_Russkoe_Pad 34_Well 34-02 Run 400.msg"
	d, wellsRoot, incoming := newWellSetup(t, wellDir)
	atts := [][2]string{
		{"Reliability_Run400.xlsx", "xlsx payload"},
		{"INSITE_NI-XX-7163000882_Run 400.zip", "zip payload"},
	}
	payload := buildMsgForTest(t, atts)
	src := writeRawFileForTest(t, incoming, name, payload)
	targetDir := filepath.Join(wellsRoot, wellDir, filepath.FromSlash(reliabilitySub))

	dry := d.ProcessFile(src, incoming, true)
	if dry.TargetPath != targetDir || !strings.Contains(dry.Message, "-> извлечь вложения (2)") {
		t.Fatalf("dry = %q / %q", dry.TargetPath, dry.Message)
	}

	live := d.ProcessFile(src, incoming, false)
	if live.Status != statusMoved || !strings.Contains(live.Message, "[вложения извлечены (2)") {
		t.Fatalf("live = %q / %q", live.Status, live.Message)
	}
	for _, att := range atts {
		if got := readContent(t, filepath.Join(targetDir, att[0])); got != att[1] {
			t.Errorf("%s content = %q, want %q", att[0], got, att[1])
		}
	}
	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Errorf("source msg still in the incoming folder")
	}
	if got := readContent(t, live.TargetPath); got != string(payload) {
		t.Errorf("archived msg differs from the source")
	}
	if base := filepath.Dir(live.TargetPath); base != filepath.Join(incoming, processedMSGDir) {
		t.Errorf("archive dir = %q, want %s", base, processedMSGDir)
	}
}

// TestReliabilityMsgAttachmentOverwrite verifies an overwrite rule replaces an
// existing attachment instead of creating a numbered copy.
func TestReliabilityMsgAttachmentOverwrite(t *testing.T) {
	const wellDir = "7163000882-Russkoe-Pad 34-Well 34-02"
	const name = "RE_ Reliability_Russkoe_Pad 34_Well 34-02 Run 400.msg"
	d, wellsRoot, incoming := newWellSetup(t, wellDir)
	for i := range d.Rules.CategoryRules {
		if d.Rules.CategoryRules[i].Name == "Reliability Export & Sheet" {
			d.Rules.CategoryRules[i].Overwrite = true
		}
	}
	src := writeRawFileForTest(t, incoming, name,
		buildMsgForTest(t, [][2]string{{"Reliability_Run400.xlsx", "new payload"}}))
	targetDir := filepath.Join(wellsRoot, wellDir, filepath.FromSlash(reliabilitySub))
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(targetDir, "Reliability_Run400.xlsx")
	if err := os.WriteFile(target, []byte("old payload"), 0o644); err != nil {
		t.Fatal(err)
	}

	if live := d.ProcessFile(src, incoming, false); live.Status != statusMoved {
		t.Fatalf("live = %q / %q", live.Status, live.Message)
	}
	if got := readContent(t, target); got != "new payload" {
		t.Errorf("attachment content = %q, want overwritten payload", got)
	}
}

// buildMsgForTest writes a minimal MS-CFB container: one storage per
// attachment with long-filename and binary-payload streams. The mini-stream
// cutoff is zero so every payload rides the regular FAT.
func buildMsgForTest(t *testing.T, atts [][2]string) []byte {
	t.Helper()
	const sec = 512
	const noStream = 0xFFFFFFFF
	type entry struct {
		name                      string
		kind                      byte
		left, right, child, start uint32
		size                      uint32
	}
	newEntry := func(name string, kind byte) entry {
		return entry{name: name, kind: kind, left: noStream, right: noStream, child: noStream, start: 0xFFFFFFFE}
	}
	type stream struct {
		idx int
		raw []byte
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
		ents[nameIdx].size = uint32(len([]rune(att[0]))*2 + 2)
		ents[dataIdx].size = uint32(len(att[1]))
		ents[store].child, ents[nameIdx].right = uint32(nameIdx), uint32(dataIdx)
		streams = append(streams, stream{nameIdx, utf16LE(att[0] + "\x00")}, stream{dataIdx, []byte(att[1])})
	}
	ents[0].child = 1

	dirSectors := (len(ents)*128 + sec - 1) / sec
	next := uint32(1 + dirSectors)
	for _, st := range streams {
		ents[st.idx].start = next
		next += uint32(max((len(st.raw)+sec-1)/sec, 1))
	}
	img := make([]byte, (int(next)+1)*sec)
	copy(img, "\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1")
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
	putFat := func(sector, value uint32) { binary.LittleEndian.PutUint32(fat[4*sector:], value) }
	putFat(0, 0xFFFFFFFD)
	for s := uint32(1); s < uint32(1+dirSectors); s++ {
		if s+1 < uint32(1+dirSectors) {
			putFat(s, s+1)
		} else {
			putFat(s, 0xFFFFFFFE)
		}
	}
	start := uint32(1 + dirSectors)
	for _, st := range streams {
		count := uint32(max((len(st.raw)+sec-1)/sec, 1))
		for k := uint32(0); k < count; k++ {
			if k+1 < count {
				putFat(start+k, start+k+1)
			} else {
				putFat(start+k, 0xFFFFFFFE)
			}
		}
		copy(img[(int(start)+1)*sec:], st.raw)
		start += count
	}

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
		binary.LittleEndian.PutUint32(img[off+0x78:], e.size)
	}
	return img
}
