package parser

import "encoding/binary"

// loadMini indexes the mini stream, where every stream below the cutoff lives.
func (f *cfbFile) loadMini(raw []byte) error {
	mf, err := f.chain(raw, binary.LittleEndian.Uint32(raw[0x3C:]), maxOfficeBytes)
	if err != nil {
		return err
	}
	for off := 0; off+4 <= len(mf); off += 4 {
		if len(f.miniFat) >= maxCFBFATEntries {
			return errMalformedCFB
		}
		f.miniFat = append(f.miniFat, binary.LittleEndian.Uint32(mf[off:]))
	}
	root := f.entries[0]
	mini, err := f.chain(raw, root.start, maxOfficeBytes)
	if err != nil {
		return err
	}
	if uint64(len(mini)) > root.size {
		mini = mini[:root.size]
	}
	f.miniData = mini
	return nil
}

// stream returns the bytes of a stream entry, from the mini stream or the FAT.
func (f *cfbFile) stream(raw []byte, e cfbEntry) ([]byte, error) {
	if e.size == 0 {
		return nil, nil
	}
	if e.size > uint64(maxOfficeBytes) {
		return nil, errMalformedCFB
	}
	if e.size < uint64(f.miniCutoff) && len(f.miniData) > 0 {
		return f.miniStream(e)
	}
	data, err := f.chain(raw, e.start, maxOfficeBytes)
	if err != nil {
		return nil, err
	}
	if uint64(len(data)) > e.size {
		data = data[:e.size]
	}
	return data, nil
}

func (f *cfbFile) miniStream(e cfbEntry) ([]byte, error) {
	var out []byte
	visited := make(map[uint32]bool)
	maxSteps := min(len(f.miniFat), maxCFBFATEntries)
	for id, n := e.start, 0; id < 0xFFFFFFFA && uint64(len(out)) < e.size; id, n = f.nextMini(id), n+1 {
		if n > maxSteps || visited[id] {
			return nil, errMalformedCFB
		}
		visited[id] = true
		start := int(id) * f.miniSize
		if start < 0 || start+f.miniSize > len(f.miniData) {
			break
		}
		if len(out)+f.miniSize > maxOfficeBytes {
			return nil, errMalformedCFB
		}
		out = append(out, f.miniData[start:start+f.miniSize]...)
	}
	if uint64(len(out)) > e.size {
		out = out[:e.size]
	}
	return out, nil
}

func (f *cfbFile) nextMini(id uint32) uint32 {
	if int(id) >= len(f.miniFat) {
		return 0xFFFFFFFE
	}
	return f.miniFat[id]
}

// forEachChild visits every directory entry hanging off a storage once (DAG/cycle-safe).
func (f *cfbFile) forEachChild(id uint32, depth int, visited map[uint32]bool, steps *int, fn func(*cfbEntry)) {
	if depth > 64 || id >= uint32(len(f.entries)) || *steps >= len(f.entries) || visited[id] {
		return
	}
	visited[id] = true
	*steps++
	e := &f.entries[id]
	f.forEachChild(e.left, depth+1, visited, steps, fn)
	fn(e)
	f.forEachChild(e.right, depth+1, visited, steps, fn)
}
