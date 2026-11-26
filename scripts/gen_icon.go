// Command gen_icon renders the Korin+ K+ mark as PNG sizes and a Windows .ico.
package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"runtime"
)

type point struct{ x, y float64 }

var kPolygon = []point{
	{160, 168}, {204, 168}, {204, 248}, {228, 248}, {266, 202}, {314, 202},
	{262, 266}, {332, 356}, {282, 356}, {228, 286}, {204, 286}, {204, 356}, {160, 356},
}

var plusPolygon = []point{
	{325, 130}, {347, 130}, {347, 165}, {382, 165}, {382, 187}, {347, 187},
	{347, 222}, {325, 222}, {325, 187}, {290, 187}, {290, 165}, {325, 165},
}

func main() {
	root := repoRoot()
	assets := filepath.Join(root, "assets")
	winres := filepath.Join(assets, "winres")
	if err := os.MkdirAll(winres, 0o755); err != nil {
		fail(err)
	}

	sizes := []int{256, 64, 48, 32, 16}
	images := make(map[int]*image.NRGBA, len(sizes))
	for _, size := range sizes {
		img := render(size)
		images[size] = img
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			fail(err)
		}
		path := filepath.Join(winres, fmt.Sprintf("icon_%d.png", size))
		if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
			fail(err)
		}
	}

	ico := buildICO(images, []int{16, 32, 48, 64, 256})
	if err := os.WriteFile(filepath.Join(assets, "korin_plus.ico"), ico, 0o644); err != nil {
		fail(err)
	}
	fmt.Println("wrote assets/korin_plus.ico and assets/winres/icon_*.png")
}

func repoRoot() string {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		wd, _ := os.Getwd()
		return wd
	}
	return filepath.Dir(filepath.Dir(file))
}

func render(size int) *image.NRGBA {
	const samples = 8
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for py := 0; py < size; py++ {
		for px := 0; px < size; px++ {
			var sr, sg, sb, sa float64
			for sy := 0; sy < samples; sy++ {
				for sx := 0; sx < samples; sx++ {
					u := (float64(px) + (float64(sx)+0.5)/samples) / float64(size) * 512
					v := (float64(py) + (float64(sy)+0.5)/samples) / float64(size) * 512
					r, g, b, a := sample(u, v)
					sr += r * a
					sg += g * a
					sb += b * a
					sa += a
				}
			}
			if sa == 0 {
				continue
			}
			alpha := sa / (samples * samples)
			img.SetNRGBA(px, py, color.NRGBA{
				R: uint8(sr/sa + 0.5),
				G: uint8(sg/sa + 0.5),
				B: uint8(sb/sa + 0.5),
				A: uint8(alpha*255 + 0.5),
			})
		}
	}
	return img
}

func sample(x, y float64) (float64, float64, float64, float64) {
	if insidePolygon(kPolygon, x, y) || insidePolygon(plusPolygon, x, y) {
		return 255, 255, 255, 1
	}
	if !insideSquircle(x, y) {
		return 0, 0, 0, 0
	}
	t := clamp((y-64)/384, 0, 1)
	return 10 + (0-10)*t, 132 + (90-132)*t, 255 + (214-255)*t, 1
}

func insideSquircle(x, y float64) bool {
	const half, radius = 192.0, 96.0
	qx := math.Abs(x-256) - (half - radius)
	qy := math.Abs(y-256) - (half - radius)
	dist := math.Hypot(math.Max(qx, 0), math.Max(qy, 0)) + math.Min(math.Max(qx, qy), 0) - radius
	return dist <= 0
}

func insidePolygon(poly []point, x, y float64) bool {
	inside := false
	j := len(poly) - 1
	for i := range poly {
		yi, yj := poly[i].y, poly[j].y
		if (yi > y) != (yj > y) && x < (poly[j].x-poly[i].x)*(y-yi)/(yj-yi)+poly[i].x {
			inside = !inside
		}
		j = i
	}
	return inside
}

func buildICO(images map[int]*image.NRGBA, sizes []int) []byte {
	var payloads [][]byte
	for _, size := range sizes {
		var buf bytes.Buffer
		if size >= 256 {
			if err := png.Encode(&buf, images[size]); err != nil {
				fail(err)
			}
		} else {
			buf.Write(dibEntry(images[size]))
		}
		payloads = append(payloads, buf.Bytes())
	}

	var out bytes.Buffer
	binary.Write(&out, binary.LittleEndian, uint16(0))
	binary.Write(&out, binary.LittleEndian, uint16(1))
	binary.Write(&out, binary.LittleEndian, uint16(len(sizes)))
	offset := 6 + 16*len(sizes)
	for i, size := range sizes {
		dim := byte(size)
		if size >= 256 {
			dim = 0
		}
		out.Write([]byte{dim, dim, 0, 0})
		binary.Write(&out, binary.LittleEndian, uint16(1))
		binary.Write(&out, binary.LittleEndian, uint16(32))
		binary.Write(&out, binary.LittleEndian, uint32(len(payloads[i])))
		binary.Write(&out, binary.LittleEndian, uint32(offset))
		offset += len(payloads[i])
	}
	for _, payload := range payloads {
		out.Write(payload)
	}
	return out.Bytes()
}

func dibEntry(img *image.NRGBA) []byte {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	xorStride := w * 4
	andStride := ((w + 31) / 32) * 4
	var buf bytes.Buffer
	binary.Write(&buf, binary.LittleEndian, uint32(40))
	binary.Write(&buf, binary.LittleEndian, int32(w))
	binary.Write(&buf, binary.LittleEndian, int32(h*2))
	binary.Write(&buf, binary.LittleEndian, uint16(1))
	binary.Write(&buf, binary.LittleEndian, uint16(32))
	binary.Write(&buf, binary.LittleEndian, uint32(0))
	binary.Write(&buf, binary.LittleEndian, uint32(xorStride*h+andStride*h))
	for i := 0; i < 4; i++ {
		binary.Write(&buf, binary.LittleEndian, uint32(0))
	}
	for y := h - 1; y >= 0; y-- {
		for x := 0; x < w; x++ {
			c := img.NRGBAAt(x, y)
			buf.Write([]byte{c.B, c.G, c.R, c.A})
		}
	}
	buf.Write(make([]byte, andStride*h))
	return buf.Bytes()
}

func clamp(v, lo, hi float64) float64 {
	return math.Min(math.Max(v, lo), hi)
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
