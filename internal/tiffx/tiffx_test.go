package tiffx

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSynthetic(t *testing.T) {
	b, err := os.ReadFile("fixtures/expected.json")
	if err != nil {
		t.Fatal(err)
	}
	var exp map[string]struct {
		W, H int
		RGBA string
	}
	if err := json.Unmarshal([]byte(strings.ReplaceAll(string(b), `"rgba"`, `"RGBA"`)), &exp); err != nil {
		t.Fatal(err)
	}
	if len(exp) < 5 {
		t.Fatalf("expected.json has %d entries", len(exp))
	}
	for name, e := range exp {
		t.Run(name, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join("fixtures", name))
			if err != nil {
				t.Fatal(err)
			}
			img, err := Decode(data)
			if err != nil {
				t.Fatal(err)
			}
			rgba, ok := img.(*image.RGBA)
			if !ok {
				t.Fatalf("got %T", img)
			}
			if rgba.Bounds().Dx() != e.W || rgba.Bounds().Dy() != e.H {
				t.Fatalf("size %v, want %dx%d", rgba.Bounds(), e.W, e.H)
			}
			want, _ := hex.DecodeString(e.RGBA)
			var got []byte
			for y := 0; y < e.H; y++ {
				got = append(got, rgba.Pix[y*rgba.Stride:y*rgba.Stride+e.W*4]...)
			}
			for i := range want {
				if got[i] != want[i] {
					p := i / 4
					t.Fatalf("pixel (%d,%d) channel %d: got %d want %d", p%e.W, p/e.W, i%4, got[i], want[i])
				}
			}
		})
	}
}

func TestHeaderAndErrors(t *testing.T) {
	data, _ := os.ReadFile("fixtures/lzw_pred_le.tif")
	h, err := ReadHeader(bytesReaderAt(data))
	if err != nil || h.Width != 37 || h.Height != 23 || h.Compression != 5 || h.Predictor != 2 {
		t.Fatalf("%+v %v", h, err)
	}
	if _, err := Decode(data[:len(data)/2]); err == nil {
		t.Error("truncated file: expected an error")
	}
	if _, err := Decode([]byte("not a tiff at all")); err == nil {
		t.Error("garbage: expected an error")
	}
}

type bytesReaderAt []byte

func (b bytesReaderAt) ReadAt(p []byte, off int64) (int, error) {
	if off >= int64(len(b)) {
		return 0, os.ErrClosed
	}
	return copy(p, b[off:]), nil
}

// BMS cockpit layout: 4220x5200, RGB, LZW + predictor, one row per strip.
// Reference values from Pillow.
func TestBMSLayout(t *testing.T) {
	p := filepath.Join("..", "..", "testdata", "bms", "Docs", "02 Aircraft Manuals & Checklists", "01 F-16", "F-16 Cockpit Layouts", "f16a_mlu_be.tif")
	f, err := os.Open(p)
	if err != nil {
		t.Skip("testdata/bms not available: ", err)
	}
	defer f.Close()

	hd, err := ReadHeader(f)
	if err != nil || hd.Width != 4220 || hd.Height != 5200 || hd.Compression != 5 || hd.Predictor != 2 {
		t.Fatalf("header %+v %v", hd, err)
	}
	start := time.Now()
	img, err := DecodeReaderAt(f)
	el := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("decode %v", el)
	if el > 2*time.Second && !raceOn {
		t.Errorf("decode took %v (> 2 s)", el)
	}
	rgba := img.(*image.RGBA)
	if rgba.Bounds().Dx() != 4220 || rgba.Bounds().Dy() != 5200 {
		t.Fatalf("size %v", rgba.Bounds())
	}
	spots := []struct {
		x, y    int
		r, g, b uint8
	}{
		{0, 0, 255, 255, 255}, {4219, 5199, 255, 255, 255}, {1234, 4321, 133, 133, 133},
		{1068, 3030, 22, 22, 22}, {536, 4961, 45, 45, 45}, {2124, 4512, 33, 48, 239},
		{1919, 1570, 41, 39, 40}, {1233, 1899, 3, 60, 4}, {1242, 4285, 84, 84, 84},
		{3175, 3497, 21, 21, 21}, {3235, 4726, 20, 20, 20}, {2874, 4375, 29, 27, 19},
	}
	for _, s := range spots {
		c := rgba.RGBAAt(s.x, s.y)
		if c != (color.RGBA{s.r, s.g, s.b, 255}) {
			t.Errorf("(%d,%d) = %v, want %d,%d,%d", s.x, s.y, c, s.r, s.g, s.b)
		}
	}
	h := sha256.New()
	for y := 0; y < 5200; y++ {
		row := rgba.Pix[y*rgba.Stride : y*rgba.Stride+4220*4]
		for i := 0; i < len(row); i += 4 {
			h.Write(row[i : i+3])
		}
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != "9b727b74b130ab04660ce8cfc681dfb6618637e580e37acecaa0e7c467f3330b" {
		t.Errorf("whole-image sha256 differs from Pillow's: %s", got)
	}
}

func BenchmarkBMSLayout(b *testing.B) {
	p := filepath.Join("..", "..", "testdata", "bms", "Docs", "02 Aircraft Manuals & Checklists", "01 F-16", "F-16 Cockpit Layouts", "f16a_mlu_be.tif")
	f, err := os.Open(p)
	if err != nil {
		b.Skip()
	}
	defer f.Close()
	for i := 0; i < b.N; i++ {
		if _, err := DecodeReaderAt(f); err != nil {
			b.Fatal(err)
		}
	}
}

// Damaged files must give errors (or garbage), never panics.
func TestCorruptNoPanic(t *testing.T) {
	orig, _ := os.ReadFile("fixtures/lzw_pred_le.tif")
	for i := 0; i < len(orig); i += 3 {
		d := append([]byte(nil), orig...)
		d[i] ^= 0xA5
		Decode(d)
	}
}
