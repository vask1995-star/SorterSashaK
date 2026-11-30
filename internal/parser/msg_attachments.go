// Package parser extracts well, pad and run identifiers from file names.
// Author: Кокорин Александр
package parser

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf16"
)

// MSGAttachment is one file embedded in an Outlook .msg container.
type MSGAttachment struct {
	Name string
	Data []byte
}

const attachStoragePrefix = "__attach_version1.0_#"

// inlineImageExtensions are signature/logo payloads, never real attachments.
var inlineImageExtensions = map[string]bool{
	"png": true, "jpg": true, "jpeg": true, "gif": true, "bmp": true,
	"ico": true, "emf": true, "wmf": true,
}

// ExtractMSGAttachments unpacks non-image attachments from an OLE2 .msg file.
func ExtractMSGAttachments(msgPath string) ([]MSGAttachment, error) {
	info, err := os.Stat(msgPath)
	if err != nil {
		return nil, err
	}
	if info.Size() > maxOfficeBytes {
		return nil, errNotCompoundFile
	}
	raw, err := os.ReadFile(msgPath)
	if err != nil {
		return nil, err
	}
	f, err := parseCFB(raw)
	if err != nil {
		return nil, err
	}
	return f.attachments(raw)
}

// attachments collects every __attach_version1.0_# storage of the root folder.
func (f *cfbFile) attachments(raw []byte) ([]MSGAttachment, error) {
	var out []MSGAttachment
	var firstErr error
	visited := make(map[uint32]bool)
	steps := 0
	f.forEachChild(f.entries[0].child, 0, visited, &steps, func(e *cfbEntry) {
		if firstErr != nil || e.kind != 1 || !strings.HasPrefix(strings.ToLower(e.name), attachStoragePrefix) {
			return
		}
		att, err := f.attachment(raw, e.child)
		if err != nil {
			firstErr = err
			return
		}
		if att != nil {
			out = append(out, *att)
		}
	})
	if firstErr != nil {
		return nil, firstErr
	}
	return out, nil
}

// attachment reads PidTagAttachLongFilename/Filename and PidTagAttachDataBinary.
func (f *cfbFile) attachment(raw []byte, child uint32) (*MSGAttachment, error) {
	var longName, shortName string
	var data []byte
	var streamErr error
	visited := make(map[uint32]bool)
	steps := 0
	f.forEachChild(child, 0, visited, &steps, func(e *cfbEntry) {
		if streamErr != nil {
			return
		}
		switch strings.ToLower(e.name) {
		case "__substg1.0_3707001f":
			b, err := f.stream(raw, *e)
			if err != nil {
				streamErr = err
				return
			}
			longName = decodeWideName(b)
		case "__substg1.0_3704001f":
			b, err := f.stream(raw, *e)
			if err != nil {
				streamErr = err
				return
			}
			shortName = decodeWideName(b)
		case "__substg1.0_3707001e":
			if longName == "" {
				b, err := f.stream(raw, *e)
				if err != nil {
					streamErr = err
					return
				}
				longName = decodeAnsiName(b)
			}
		case "__substg1.0_3704001e":
			if shortName == "" {
				b, err := f.stream(raw, *e)
				if err != nil {
					streamErr = err
					return
				}
				shortName = decodeAnsiName(b)
			}
		case "__substg1.0_37010102":
			b, err := f.stream(raw, *e)
			if err != nil {
				streamErr = err
				return
			}
			data = b
		}
	})
	if streamErr != nil {
		return nil, streamErr
	}
	name := longName
	if name == "" {
		name = shortName
	}
	if len(data) == 0 || isInlineImage(name) {
		return nil, nil
	}
	if name == "" {
		name = "attachment.bin"
	}
	safeName, err := validateAttachmentName(name)
	if err != nil {
		return nil, err
	}
	return &MSGAttachment{Name: safeName, Data: data}, nil
}

func validateAttachmentName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if err := validateSafeFileSegment(name); err != nil {
		return "", fmt.Errorf("небезопасное имя вложения %q: %w", raw, err)
	}
	if _, err := safeArchivePath(".", name); err != nil {
		return "", fmt.Errorf("небезопасное имя вложения %q: %w", raw, err)
	}
	return name, nil
}

func isInlineImage(name string) bool {
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(name)), ".")
	return inlineImageExtensions[ext]
}

func decodeWideName(raw []byte) string {
	units := make([]uint16, 0, len(raw)/2)
	for i := 0; i+1 < len(raw); i += 2 {
		units = append(units, uint16(raw[i])|uint16(raw[i+1])<<8)
	}
	for len(units) > 0 && units[len(units)-1] == 0 {
		units = units[:len(units)-1]
	}
	return strings.TrimSpace(string(utf16.Decode(units)))
}

func decodeAnsiName(raw []byte) string {
	return strings.TrimSpace(strings.Trim(decodeCP1251(trimTailZeros(raw)), "\x00"))
}

func trimTailZeros(raw []byte) []byte {
	for len(raw) > 0 && raw[len(raw)-1] == 0 {
		raw = raw[:len(raw)-1]
	}
	return raw
}
