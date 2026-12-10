package gauges

import (
	"image"
	"image/color"
	"math"
	"testing"
	"time"

	"glassforge/internal/bmsdata"
)

func sampleFlight() bmsdata.Flight {
	return bmsdata.Flight{
		RPM: 92, FTIT: 740, Nozzle: 38, OilPress: 62, FuelFlow: 11840,
		FuelFwd: 1850, FuelAft: 2240, FuelTotal: 5612,
		Pitch: 8, Roll: 22, Heading: 70, KIAS: 340, Mach: 0.62,
		BaroAlt: 12460, AltSetting: 29.92, VVI: 1800, AoA: 9.5, Beta: 1.5,
		ILSHor: 0.3, ILSVer: -0.2,
		DesiredCourse: 95, DesiredHeading: 120, CourseDev: 3, DevLimit: 10,
		BearingToBeacon: 105, DistToBeacon: 42, ToFrom: 1,
		Flags:  map[string]bool{"CRS": true, "ADIAUX": true},
		Lights: map[string]bool{"FuelLow": true},
		Power:  true,
	}
}

func lit(img *image.RGBA) int {
	n := 0
	for i := 0; i < len(img.Pix); i += 4 {
		if int(img.Pix[i])+int(img.Pix[i+1])+int(img.Pix[i+2]) > 120 {
			n++
		}
	}
	return n
}

func TestKinds(t *testing.T) {
	want := []string{"adi", "hsi", "asi", "alt", "vvi", "aoa", "rpm", "ftit", "noz", "oil", "fuelqty", "fuelflow"}
	ks := Kinds()
	if len(ks) != len(want) {
		t.Fatalf("%d kinds", len(ks))
	}
	for i, k := range ks {
		if k.ID != want[i] || k.Name == "" {
			t.Errorf("kind %d = %+v, want %s", i, k, want[i])
		}
		if _, ok := drawers[k.ID]; !ok {
			t.Errorf("no drawer for %s", k.ID)
		}
	}
}

func TestDrawNoPanic(t *testing.T) {
	rects := []image.Rectangle{image.Rect(0, 0, 64, 64), image.Rect(0, 0, 200, 200), image.Rect(0, 0, 400, 400),
		image.Rect(0, 0, 300, 200), image.Rect(10, 20, 110, 90), image.Rect(0, 0, 1, 1), image.Rect(0, 0, 0, 0)}
	flights := map[string]bmsdata.Flight{
		"sample": sampleFlight(),
		"zero":   {},
		"off":    func() bmsdata.Flight { f := sampleFlight(); f.Power = false; return f }(),
		"extreme": {Power: true, RPM: 1e9, FTIT: -1e9, Nozzle: 500, OilPress: -5, FuelFlow: 1e9, FuelTotal: 1e12,
			Pitch: 1e6, Roll: -1e6, Heading: -720, KIAS: 1e5, Mach: 99, BaroAlt: -1e7, VVI: 1e9, AoA: -1e9,
			CourseDev: 1e9, DistToBeacon: 1e9, DesiredCourse: 1e7, AltSetting: 1013, AltHPa: true,
			Flags: map[string]bool{"OFF": true, "CRS": true, "ADIOFF": true, "GS": true, "LOC": true}},
		"nan": {Power: true, Pitch: math.NaN(), Roll: math.Inf(1), Heading: math.NaN(), BaroAlt: math.NaN(), KIAS: math.NaN()},
	}
	ids := []string{"nope"}
	for _, k := range Kinds() {
		ids = append(ids, k.ID)
	}
	for _, id := range ids {
		for name, f := range flights {
			for _, r := range rects {
				img := image.NewRGBA(r)
				Draw(img, id, f, time.Unix(5, 0), Options{})
				Draw(img, id, f, time.Unix(5, 0), Options{Brightness: 0.4})
				if id != "nope" && r.Dx() >= 64 && r.Dy() >= 64 && lit(img) == 0 {
					t.Errorf("%s/%s %v: nothing drawn", id, name, r)
				}
			}
		}
	}
}

func TestUnknownIsQuestionMark(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 200, 200))
	Draw(img, "xyz", sampleFlight(), time.Time{}, Options{})
	if n := lit(img); n == 0 || n > 200*200/4 {
		t.Errorf("lit pixels %d", n)
	}
	if img.RGBAAt(5, 5) != (color.RGBA{0, 0, 0, 255}) {
		t.Error("background not black")
	}
}

func TestDeterministic(t *testing.T) {
	for _, k := range Kinds() {
		a := image.NewRGBA(image.Rect(0, 0, 200, 200))
		b := image.NewRGBA(image.Rect(0, 0, 200, 200))
		Draw(a, k.ID, sampleFlight(), time.Unix(1, 0), Options{})
		Draw(b, k.ID, sampleFlight(), time.Unix(1, 0), Options{})
		for i := range a.Pix {
			if a.Pix[i] != b.Pix[i] {
				t.Fatalf("%s: not deterministic", k.ID)
			}
		}
	}
}

func TestBrightness(t *testing.T) {
	full := image.NewRGBA(image.Rect(0, 0, 200, 200))
	dim := image.NewRGBA(image.Rect(0, 0, 200, 200))
	Draw(full, "rpm", sampleFlight(), time.Time{}, Options{})
	Draw(dim, "rpm", sampleFlight(), time.Time{}, Options{Brightness: 0.5})
	var mf, md uint8
	for i := 0; i < len(full.Pix); i += 4 {
		mf, md = max(mf, full.Pix[i]), max(md, dim.Pix[i])
	}
	if mf < 230 || md > 125 || md < 110 {
		t.Errorf("max channel full=%d dim=%d", mf, md)
	}
}

func near(c color.RGBA, want rgb) bool {
	d := func(a uint8, b float64) float64 { return math.Abs(float64(a) - b) }
	return d(c.R, want[0]) < 12 && d(c.G, want[1]) < 12 && d(c.B, want[2]) < 12
}

func adiImg(p, r float64) *image.RGBA {
	f := bmsdata.Flight{Power: true, Pitch: p, Roll: r, Flags: map[string]bool{"LOC": true, "GS": true}}
	img := image.NewRGBA(image.Rect(0, 0, 1000, 1000))
	Draw(img, "adi", f, time.Time{}, Options{})
	return img
}

func TestADIPitchSign(t *testing.T) {
	// nose up: the horizon goes down, the sky fills the centre; sample
	// off the centre column (no ladder, no aircraft symbol) at x = 360
	up := adiImg(20, 0)
	if c := up.RGBAAt(360, 560); !near(c, colSky) {
		t.Errorf("pitch +20: above the horizon should be sky, got %v", c)
	}
	if c := up.RGBAAt(360, 760); !near(c, colGround) {
		t.Errorf("pitch +20: below the horizon should be ground, got %v", c)
	}
	// nose down: the horizon goes up
	dn := adiImg(-20, 0)
	if c := dn.RGBAAt(360, 280); !near(c, colSky) {
		t.Errorf("pitch -20: sky expected high up, got %v", c)
	}
	if c := dn.RGBAAt(360, 400); !near(c, colGround) {
		t.Errorf("pitch -20: ground expected above the centre, got %v", c)
	}
	// level
	lv := adiImg(0, 0)
	if c := lv.RGBAAt(360, 420); !near(c, colSky) {
		t.Errorf("level: sky above, got %v", c)
	}
	if c := lv.RGBAAt(360, 580); !near(c, colGround) {
		t.Errorf("level: ground below, got %v", c)
	}
}

func TestADIRollSign(t *testing.T) {
	// right wing down (+): the horizon tilts counter-clockwise on the screen,
	// its right end goes up: left of centre is sky at the centre height,
	// right of centre is ground
	img := adiImg(0, 45)
	if c := img.RGBAAt(350, 460); !near(c, colSky) {
		t.Errorf("roll +45: sky expected left of the centre, got %v", c)
	}
	if c := img.RGBAAt(650, 540); !near(c, colGround) {
		t.Errorf("roll +45: ground expected right of the centre, got %v", c)
	}
	img = adiImg(0, -45)
	if c := img.RGBAAt(650, 460); !near(c, colSky) {
		t.Errorf("roll -45: sky expected right of the centre, got %v", c)
	}
	if c := img.RGBAAt(350, 540); !near(c, colGround) {
		t.Errorf("roll -45: ground expected left of the centre, got %v", c)
	}
	rot, down := adiHorizon(10, 30)
	if rot != -30 || down <= 0 {
		t.Errorf("adiHorizon(10, 30) = %v, %v", rot, down)
	}
}

func TestADIFlagsAndILS(t *testing.T) {
	count := func(img *image.RGBA, want rgb) int {
		n := 0
		for y := 0; y < 1000; y++ {
			for x := 0; x < 1000; x++ {
				if near(img.RGBAAt(x, y), want) {
					n++
				}
			}
		}
		return n
	}
	f := bmsdata.Flight{Power: true, ILSHor: 0.2, ILSVer: 0.2}
	img := image.NewRGBA(image.Rect(0, 0, 1000, 1000))
	Draw(img, "adi", f, time.Time{}, Options{})
	if count(img, colYellow) < 1000 {
		t.Error("ILS bars missing")
	}
	if count(img, colRed) != 0 {
		t.Error("no flag expected")
	}
	f.Flags = map[string]bool{"LOC": true, "GS": true, "ADIOFF": true, "ADIAUX": true}
	Draw(img, "adi", f, time.Time{}, Options{})
	if count(img, colYellow) != 0 {
		t.Error("ILS bars must be hidden when the LOC / GS flags are up")
	}
	if count(img, colRed) < 4*190*78/2 {
		t.Errorf("flags missing: %d red pixels", count(img, colRed))
	}
	f = bmsdata.Flight{} // unpowered
	Draw(img, "adi", f, time.Time{}, Options{})
	if c := img.RGBAAt(140, 85); c.R < 150 || c.G > 50 { // dimmed red flag at the top left
		t.Errorf("OFF flag expected without power, got %v", c)
	}
}

func TestHSIHeading(t *testing.T) {
	yellowIn := func(img *image.RGBA, r image.Rectangle) int {
		n := 0
		for y := r.Min.Y; y < r.Max.Y; y++ {
			for x := r.Min.X; x < r.Max.X; x++ {
				if c := img.RGBAAt(x, y); c.R > 200 && c.G > 170 && c.B < 90 {
					n++
				}
			}
		}
		return n
	}
	top := image.Rect(420, 0, 580, 130)
	right := image.Rect(870, 380, 1000, 620)
	// the bug follows the card: heading 90 and bug 90 → bug at the top;
	// heading 0 and bug 90 → bug at the right (3 o'clock)
	for _, tc := range []struct {
		hdg, bug float64
		inTop    bool
		inRight  bool
	}{{90, 90, true, false}, {0, 90, false, true}, {200, 200, true, false}, {0, 0, true, false}} {
		f := bmsdata.Flight{Power: true, Heading: tc.hdg, DesiredHeading: tc.bug}
		img := image.NewRGBA(image.Rect(0, 0, 1000, 1000))
		Draw(img, "hsi", f, time.Time{}, Options{})
		if got := yellowIn(img, top) > 300; got != tc.inTop {
			t.Errorf("heading %v bug %v: bug at the top = %v, want %v", tc.hdg, tc.bug, got, tc.inTop)
		}
		if got := yellowIn(img, right) > 300; got != tc.inRight {
			t.Errorf("heading %v bug %v: bug at the right = %v, want %v", tc.hdg, tc.bug, got, tc.inRight)
		}
	}
	if hsiCardRotation(90) != -90 {
		t.Error("the card must turn the opposite way to the heading")
	}
}

func TestHSIRotationMovesE(t *testing.T) {
	// the card is drawn rotated: the images at heading 0 and 90 differ and
	// the ink at the top changes
	ink := func(h float64) int {
		img := image.NewRGBA(image.Rect(0, 0, 1000, 1000))
		Draw(img, "hsi", bmsdata.Flight{Power: true, Heading: h}, time.Time{}, Options{})
		n := 0
		for y := 150; y < 260; y++ {
			for x := 440; x < 560; x++ {
				if img.RGBAAt(x, y).R > 128 {
					n++
				}
			}
		}
		return n
	}
	// "N" (heading 0) and "E" (heading 90) at the top have different shapes
	if a, b := ink(0), ink(90); a == b || a == 0 || b == 0 {
		t.Errorf("ink at the top: heading 0 → %d, heading 90 → %d", a, b)
	}
}

// needleAngle returns the clock angle (degrees) of the pixels lit in img
// but not in base (the rest position): the needle, whatever the text around.
func needleAngle(img, base *image.RGBA) float64 {
	var sx, sy, n float64
	for y := 0; y < 1000; y++ {
		for x := 0; x < 1000; x++ {
			dx, dy := float64(x)-500, float64(y)-500
			if r := math.Hypot(dx, dy); r < 90 || r > 380 {
				continue
			}
			if img.RGBAAt(x, y).R > 200 && base.RGBAAt(x, y).R < 60 {
				sx += dx
				sy += dy
				n++
			}
		}
	}
	if n == 0 {
		return math.NaN()
	}
	return math.Atan2(sx, -sy) * 180 / math.Pi
}

func TestRPMNeedleMonotonic(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 1000, 1000))
	// the needle angle function itself
	prev := -1000.0
	for v := 0.0; v <= 110; v += 5 {
		a := rpmDial.angle(v)
		if a <= prev {
			t.Fatalf("angle(%v) = %v not above %v", v, a, prev)
		}
		prev = a
	}
	if rpmDial.angle(-10) != rpmDial.angle(0) || rpmDial.angle(200) != rpmDial.angle(110) {
		t.Error("needle not clamped")
	}
	// and what is drawn: rendered needle direction increases with RPM
	// (clockwise) and matches the scale
	base := image.NewRGBA(image.Rect(0, 0, 1000, 1000))
	Draw(base, "rpm", bmsdata.Flight{Power: true, RPM: 0}, time.Time{}, Options{})
	last := math.Inf(-1)
	for _, v := range []float64{30, 55, 80, 95, 108} {
		Draw(img, "rpm", bmsdata.Flight{Power: true, RPM: v}, time.Time{}, Options{})
		a := needleAngle(img, base)
		if math.IsNaN(a) || math.Abs(a-rpmDial.angle(v)) > 6 {
			t.Errorf("rpm %v: drawn angle %v, scale angle %v", v, a, rpmDial.angle(v))
		}
		if a <= last {
			t.Errorf("rpm %v: drawn angle %v not above %v", v, a, last)
		}
		last = a
	}
}

func TestPowerOffAtRest(t *testing.T) {
	f := sampleFlight()
	f.Power = false
	for _, id := range []string{"rpm", "ftit", "noz", "oil", "asi"} {
		a := image.NewRGBA(image.Rect(0, 0, 300, 300))
		b := image.NewRGBA(image.Rect(0, 0, 300, 300))
		Draw(a, id, f, time.Time{}, Options{})
		Draw(b, id, bmsdata.Flight{}, time.Time{}, Options{})
		for i := range a.Pix {
			if a.Pix[i] != b.Pix[i] {
				t.Fatalf("%s: powered off must draw the same as the rest position", id)
			}
		}
	}
}

func TestFuelFlowDigits(t *testing.T) {
	// 11840 and 12000 differ; the drum between rolls
	a := image.NewRGBA(image.Rect(0, 0, 300, 300))
	b := image.NewRGBA(image.Rect(0, 0, 300, 300))
	Draw(a, "fuelflow", bmsdata.Flight{Power: true, FuelFlow: 11840}, time.Time{}, Options{})
	Draw(b, "fuelflow", bmsdata.Flight{Power: true, FuelFlow: 11850}, time.Time{}, Options{})
	same := true
	for i := range a.Pix {
		if a.Pix[i] != b.Pix[i] {
			same = false
			break
		}
	}
	if same {
		t.Error("the drum must scroll between 11840 and 11850")
	}
}

func TestRasterCoverage(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 40, 40))
	c := newCanvas()
	c.reset(img, 0, 0, 1, 1)
	// a half pixel offset rectangle: exact partial coverage
	c.fillRect(10.5, 10, 20, 20, rgb{255, 255, 255})
	if v := img.RGBAAt(10, 15).R; v < 125 || v > 130 {
		t.Errorf("half covered pixel = %d", v)
	}
	if v := img.RGBAAt(15, 15).R; v != 255 {
		t.Errorf("inside = %d", v)
	}
	if v := img.RGBAAt(25, 15).R; v != 0 {
		t.Errorf("outside = %d", v)
	}
	// a hole (ring) stays empty
	c.ring(30, 30, 4, 8, rgb{255, 0, 0})
	if img.RGBAAt(30, 30).R != 0 || img.RGBAAt(36, 30).R != 255 {
		t.Error("ring")
	}
	// shapes beyond the image do not crash
	c.fillRect(-1e6, -1e6, 1e6, 1e6, rgb{1, 1, 1})
}

func benchDraw(b *testing.B, id string) {
	img := image.NewRGBA(image.Rect(0, 0, 400, 400))
	f := sampleFlight()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		Draw(img, id, f, time.Time{}, Options{})
	}
}

func BenchmarkDraw400(b *testing.B) {
	for _, id := range []string{"adi", "hsi", "rpm"} {
		b.Run(id, func(b *testing.B) { benchDraw(b, id) })
	}
}

func BenchmarkDraw400All(b *testing.B) {
	for _, k := range Kinds() {
		b.Run(k.ID, func(b *testing.B) { benchDraw(b, k.ID) })
	}
}
