package rwr

import (
	"image"
	"image/png"
	"os"
	"testing"
	"time"

	"glassforge/internal/bmsdata"
)

func lit(img *image.RGBA, r image.Rectangle) int {
	n := 0
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if img.RGBAAt(x, y).G > 80 {
				n++
			}
		}
	}
	return n
}

func full() bmsdata.RWR {
	var r bmsdata.RWR
	r.Power = true
	for i := 0; i < 40; i++ {
		r.Contacts = append(r.Contacts, bmsdata.Contact{
			Label: bmsdata.RWRLabel(i*3 - 5), Symbol: i, Bearing: float64(i * 9), Lethality: float64(i) / 39,
			Missile: i%5 == 0, Launch: i%10 == 0, Selected: i == 7, New: i%7 == 0,
		})
	}
	r.Contacts = append(r.Contacts, bmsdata.Contact{Label: "SHIP", Bearing: 200}, bmsdata.Contact{Label: "^^"}, bmsdata.Contact{Label: "^"})
	return r
}

func TestDrawNoPanic(t *testing.T) {
	now := time.Unix(1000, 0)
	for _, sz := range []image.Rectangle{image.Rect(0, 0, 600, 600), image.Rect(10, 20, 310, 420), image.Rect(0, 0, 1, 1), image.Rect(0, 0, 0, 0)} {
		for _, r := range []bmsdata.RWR{{}, {Power: true}, full()} {
			img := image.NewRGBA(sz)
			Draw(img, r, now, Options{})
			Draw(img, r, now.Add(250*time.Millisecond), Options{AlertColors: true, Brightness: 0.5, SymbolScale: 1.4})
		}
	}
}

func TestPowerOffIsBlack(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 300, 300))
	r := full()
	r.Power = false
	Draw(img, r, time.Now(), Options{})
	for i := 0; i < len(img.Pix); i += 4 {
		if img.Pix[i] != 0 || img.Pix[i+1] != 0 || img.Pix[i+2] != 0 || img.Pix[i+3] != 255 {
			t.Fatal("power off: not black")
		}
	}
}

// A contact at bearing 90 lights pixels on the right half only (compared
// with the empty scope), around the expected place.
func TestBearing90Right(t *testing.T) {
	const S = 600
	base := image.NewRGBA(image.Rect(0, 0, S, S))
	Draw(base, bmsdata.RWR{Power: true}, time.Unix(0, 0), Options{})
	img := image.NewRGBA(image.Rect(0, 0, S, S))
	r := bmsdata.RWR{Power: true, Contacts: []bmsdata.Contact{{Label: "6", Bearing: 90, Lethality: 0.5, Selected: true}}}
	Draw(img, r, time.Unix(0, 0), Options{})
	// lethality 0.5: radius 0.62 R = 278 units right of centre
	k := float64(S) / 1000
	ex := 500*k + 0.62*448*k
	n, minX, maxX := 0, S, 0
	for y := 0; y < S; y++ {
		for x := 0; x < S; x++ {
			if img.RGBAAt(x, y) != base.RGBAAt(x, y) {
				n++
				minX, maxX = min(minX, x), max(maxX, x)
			}
		}
	}
	if n < 50 {
		t.Fatalf("only %d pixels changed", n)
	}
	if minX < S/2 {
		t.Errorf("contact at 90 lit pixels left of centre (x=%d)", minX)
	}
	if mid := float64(minX+maxX) / 2; mid < ex-3 || mid > ex+3 {
		t.Errorf("contact centred at x=%.1f, want %.1f", mid, ex)
	}
	if lit(img, image.Rect(int(ex)-8, S/2-8, int(ex)+8, S/2+8)) < 10 {
		t.Error("label not drawn at the expected place")
	}
}

// Demo PNG from the simulator: GLASSFORGE_RWR_DEMO=/tmp/rwr_demo.png go test.
func TestDemoPNG(t *testing.T) {
	out := os.Getenv("GLASSFORGE_RWR_DEMO")
	if out == "" {
		t.Skip("set GLASSFORGE_RWR_DEMO to write the demo PNG")
	}
	s := bmsdata.Sim()
	defer s.Close()
	snap := s.Get()
	img := image.NewRGBA(image.Rect(0, 0, 600, 600))
	tm := time.UnixMilli(snap.Time.UnixMilli() / 500 * 500) // blink phase "on"
	Draw(img, snap.RWR, tm, Options{})
	f, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

func BenchmarkDraw600(b *testing.B) {
	img := image.NewRGBA(image.Rect(0, 0, 600, 600))
	r := bmsdata.Sim().Get().RWR
	now := time.UnixMilli(0)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		Draw(img, r, now, Options{})
	}
}

func BenchmarkDraw600Full(b *testing.B) {
	img := image.NewRGBA(image.Rect(0, 0, 600, 600))
	r := full()
	now := time.UnixMilli(0)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		Draw(img, r, now, Options{})
	}
}
