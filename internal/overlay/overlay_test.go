package overlay

import (
	"image"
	"image/color"
	"runtime"
	"testing"
)

func px(b []byte, w, x, y int) [4]byte {
	i := (y*w + x) * 4
	return [4]byte{b[i], b[i+1], b[i+2], b[i+3]}
}

func TestScaleSameSizeSwizzles(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 2, 2))
	src.Set(1, 0, color.RGBA{10, 20, 30, 255})
	dst := make([]byte, 2*2*4)
	scaleBGRA(dst, 2, 2, src)
	if got := px(dst, 2, 1, 0); got != [4]byte{30, 20, 10, 255} {
		t.Fatalf("BGRA pixel = %v", got)
	}
	if got := px(dst, 2, 0, 0); got != [4]byte{} {
		t.Fatalf("untouched pixel = %v", got)
	}
}

func TestScaleUpIsNearest(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 2, 1))
	src.Set(0, 0, color.RGBA{255, 0, 0, 255})
	src.Set(1, 0, color.RGBA{0, 0, 255, 255})
	dst := make([]byte, 4*2*4)
	scaleBGRA(dst, 4, 2, src)
	for y := 0; y < 2; y++ {
		for x := 0; x < 4; x++ {
			want := [4]byte{0, 0, 255, 255} // red in BGRA
			if x >= 2 {
				want = [4]byte{255, 0, 0, 255}
			}
			if got := px(dst, 4, x, y); got != want {
				t.Errorf("(%d,%d) = %v, want %v", x, y, got, want)
			}
		}
	}
}

func TestScaleDownAverages(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 4, 2))
	// Left 2×2 block: two white, two black pixels → mid grey.
	src.Set(0, 0, color.RGBA{255, 255, 255, 255})
	src.Set(1, 1, color.RGBA{255, 255, 255, 255})
	src.Set(0, 1, color.RGBA{0, 0, 0, 255})
	src.Set(1, 0, color.RGBA{0, 0, 0, 255})
	// Right block: all green.
	for y := 0; y < 2; y++ {
		for x := 2; x < 4; x++ {
			src.Set(x, y, color.RGBA{0, 200, 0, 255})
		}
	}
	dst := make([]byte, 2*1*4)
	scaleBGRA(dst, 2, 1, src)
	if got := px(dst, 2, 0, 0); got != [4]byte{128, 128, 128, 255} {
		t.Errorf("left = %v", got)
	}
	if got := px(dst, 2, 1, 0); got != [4]byte{0, 200, 0, 255} {
		t.Errorf("right = %v", got)
	}
}

func TestScaleSubImage(t *testing.T) {
	big := image.NewRGBA(image.Rect(0, 0, 8, 8))
	big.Set(5, 6, color.RGBA{1, 2, 3, 4})
	sub := big.SubImage(image.Rect(5, 6, 7, 8)).(*image.RGBA)
	for _, size := range [][2]int{{2, 2}, {4, 4}, {1, 1}} {
		dst := make([]byte, size[0]*size[1]*4)
		scaleBGRA(dst, size[0], size[1], sub)
		got := px(dst, size[0], 0, 0)
		if size[0] >= 2 && got != [4]byte{3, 2, 1, 4} {
			t.Errorf("%v: top-left = %v", size, got)
		}
	}
}

func TestScaleOddSizesStayInBounds(t *testing.T) {
	for _, c := range [][4]int{{3, 7, 5, 2}, {7, 3, 2, 5}, {1, 1, 9, 9}, {9, 9, 1, 1}, {640, 480, 333, 211}} {
		src := image.NewRGBA(image.Rect(0, 0, c[0], c[1]))
		dst := make([]byte, c[2]*c[3]*4)
		scaleBGRA(dst, c[2], c[3], src) // must not panic
	}
	dst := []byte{9, 9, 9, 9}
	scaleBGRA(dst, 1, 1, image.NewRGBA(image.Rect(0, 0, 0, 0)))
	if dst[0] != 0 {
		t.Errorf("empty source should clear, got %v", dst)
	}
}

func TestFit(t *testing.T) {
	if got := fit(image.Rect(10, 10, 10, 10)); got.Dx() != 1 || got.Dy() != 1 {
		t.Errorf("fit empty = %v", got)
	}
	if got := fit(image.Rect(-1920, 0, -1000, 500)); got != image.Rect(-1920, 0, -1000, 500) {
		t.Errorf("fit kept %v", got)
	}
}

func TestOtherOS(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows")
	}
	if _, err := New("x", image.Rect(0, 0, 10, 10)); err == nil {
		t.Error("New should fail outside Windows")
	}
	if Monitors() != nil {
		t.Error("Monitors should be nil outside Windows")
	}
}
