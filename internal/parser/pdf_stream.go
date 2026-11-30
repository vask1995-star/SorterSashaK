// Package parser extracts well, pad and run identifiers from file names.
// Author: Кокорин Александр
package parser

import (
	"bytes"
	"compress/zlib"
	"io"
)

const (
	maxPDFText         = 32 << 10
	maxPDFStreams      = 256
	maxPDFInflateTotal = 2 << 20
)

type pdfStream struct {
	data  []byte
	flate bool
}

// pdfStreams collects up to maxPDFStreams "stream ... endstream" payloads.
func pdfStreams(data []byte) []pdfStream {
	var out []pdfStream
	for offset := 0; offset < len(data) && len(out) < maxPDFStreams; {
		idx := bytes.Index(data[offset:], []byte("stream"))
		if idx < 0 {
			break
		}
		start := offset + idx
		body := start + len("stream")
		if body >= len(data) || (data[body] != '\n' && data[body] != '\r') {
			offset = body
			continue
		}

		dictFrom := start - 512
		if dictFrom < 0 {
			dictFrom = 0
		}
		flate := bytes.Contains(data[dictFrom:start], []byte("/FlateDecode"))
		if data[body] == '\r' {
			body++
		}
		if body < len(data) && data[body] == '\n' {
			body++
		}

		end := bytes.Index(data[body:], []byte("endstream"))
		if end < 0 {
			break
		}
		out = append(out, pdfStream{data: data[body : body+end], flate: flate})
		offset = body + end + len("endstream")
	}
	return out
}

func inflateLimited(data []byte, limit int64) []byte {
	if limit <= 0 {
		return nil
	}
	if limit > maxPDFText {
		limit = maxPDFText
	}
	r, err := zlib.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	defer r.Close()

	var out bytes.Buffer
	_, _ = io.Copy(&out, io.LimitReader(r, limit))
	return out.Bytes()
}
