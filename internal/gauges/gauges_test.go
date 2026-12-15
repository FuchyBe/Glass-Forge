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
		Flags:   map[string]bool{"CRS": true, "ADIAUX": true},
		Lights:  map[string]bool{"FuelLow": true, "SeatArm": true, "EngFire": true, "NoseGearDown": true},
		EPUFuel: 70, HydA: 3000, HydB: 2800, SimTime: 15*3600 + 20*60 + 10,
		Power: true,
	}
}

func lit(img *image.RGBA) int {
	n := 0
	for i := 0; i < len(img.Pix); i += 4 {
		if int(img.Pix[i])+int(img.Pix[i+1])+int(img.Pix[i+2]) > 60 {
			n++
		}
	}
	return n
}

func TestKinds(t *testing.T) {
	want := []string{"adi", "hsi", "asi", "alt", "vvi", "aoa", "rpm", "ftit", "noz", "oil", "fuelqty", "fuelflow",
		"sai", "epu", "hyd", "clock", "compass", "caution", "warn", "gear",
		"aoaidx", "arnws"}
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
				// the indexers are dark outlines without a lamp: too dim at 40 %
				// brightness for lit(); TestIndexersDrawn covers them
				if id != "nope" && id != "aoaidx" && id != "arnws" && r.Dx() >= 64 && r.Dy() >= 64 && lit(img) == 0 {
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

// ---------------------------------------------------------------- F-16 set

func full(id string, f bmsdata.Flight) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, 1000, 1000))
	Draw(img, id, f, time.Time{}, Options{})
	return img
}

// countIn counts the pixels of img near want inside r (virtual = pixels, the
// image is 1000 x 1000).
func countIn(img *image.RGBA, r image.Rectangle, want rgb) int {
	n := 0
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if near(img.RGBAAt(x, y), want) {
				n++
			}
		}
	}
	return n
}

func cellRect(x0, y0, x1, y1 float64) image.Rectangle {
	return image.Rect(int(x0)+8, int(y0)+8, int(x1)-8, int(y1)-8)
}

func same(a, b *image.RGBA) bool {
	for i := range a.Pix {
		if a.Pix[i] != b.Pix[i] {
			return false
		}
	}
	return true
}

func TestF16KindsDrawAtAllSizes(t *testing.T) {
	rects := []image.Rectangle{image.Rect(0, 0, 64, 64), image.Rect(0, 0, 200, 200), image.Rect(0, 0, 400, 400), image.Rect(0, 0, 300, 200)}
	off := sampleFlight()
	off.Power = false
	for _, id := range []string{"sai", "epu", "hyd", "clock", "compass", "caution", "warn", "gear", "aoaidx", "arnws"} {
		for _, f := range []bmsdata.Flight{sampleFlight(), off, {}} {
			for _, r := range rects {
				img := image.NewRGBA(r)
				Draw(img, id, f, time.Time{}, Options{})
				if lit(img) == 0 {
					t.Errorf("%s power=%v %v: nothing drawn", id, f.Power, r)
				}
			}
		}
	}
}

func TestCautionAmberWhereLit(t *testing.T) {
	for i, l := range cautionLamps {
		if l.key == "Nuclear" || l.key == "EEC" {
			continue
		}
		f := bmsdata.Flight{Power: true, Lights: map[string]bool{l.key: true}}
		img := full("caution", f)
		x0, y0, x1, y1 := cautionRect(i)
		r := cellRect(x0, y0, x1, y1)
		if n := countIn(img, r, colAmber); n < r.Dx()*r.Dy()/2 {
			t.Errorf("%s lit: %d amber pixels in its cell (%d px)", l.key, n, r.Dx()*r.Dy())
		}
		// the neighbour cells stay dark
		j := (i + 1) % len(cautionLamps)
		x0, y0, x1, y1 = cautionRect(j)
		if n := countIn(img, cellRect(x0, y0, x1, y1), colAmber); n != 0 {
			t.Errorf("%s lit: %d amber pixels in cell %d", l.key, n, j)
		}
	}
	// nothing lit: no amber at all; the legends are dark grey, still visible
	img := full("caution", bmsdata.Flight{Power: true})
	if n := countIn(img, image.Rect(0, 0, 1000, 1000), colAmber); n != 0 {
		t.Errorf("%d amber pixels with nothing lit", n)
	}
	if lit(img) == 0 {
		t.Error("unlit legends invisible")
	}
	// no power: the panel is dark whatever BMS says
	img = full("caution", bmsdata.Flight{Lights: map[string]bool{"SeatArm": true}})
	if n := countIn(img, image.Rect(0, 0, 1000, 1000), colAmber); n != 0 {
		t.Errorf("%d amber pixels without power", n)
	}
	// every lamp key is a known light and the 27 lamps fit the 28 cells
	if len(cautionLamps) != 27 {
		t.Errorf("%d caution lamps", len(cautionLamps))
	}
	for _, l := range cautionLamps {
		if l.key == "Nuclear" || l.key == "EEC" {
			continue
		}
		if !bmsdataHasLight(l.key) {
			t.Errorf("caution lamp %s is not a bmsdata light", l.key)
		}
	}
}

// bmsdataHasLight reports whether decodeFlight names the light key.
func bmsdataHasLight(key string) bool {
	for _, n := range bmsdata.LightNames() {
		if n.Name == key {
			return true
		}
	}
	return false
}

func TestWarnAndGearColours(t *testing.T) {
	for i, l := range warnLamps {
		f := bmsdata.Flight{Power: true, Lights: map[string]bool{l.key: true}}
		img := full("warn", f)
		x0, y0, x1, y1 := warnRect(i)
		r := cellRect(x0, y0, x1, y1)
		if n := countIn(img, r, l.col); n < r.Dx()*r.Dy()/2 {
			t.Errorf("%s lit: %d pixels of its colour", l.key, n)
		}
		if !bmsdataHasLight(l.key) {
			t.Errorf("warning %s is not a bmsdata light", l.key)
		}
	}
	f := bmsdata.Flight{Power: true, Lights: map[string]bool{"NoseGearDown": true, "LeftGearDown": true, "RightGearDown": true}}
	img := full("gear", f)
	for i := 0; i < 3; i++ {
		b := gearBoxes[i]
		if n := countIn(img, cellRect(b[0], b[1], b[2], b[3]), colGreen); n < 10000 {
			t.Errorf("gear light %d: %d green pixels", i, n)
		}
	}
	b := gearBoxes[3]
	if countIn(img, cellRect(b[0], b[1], b[2], b[3]), colRed) != 0 {
		t.Error("handle light lit with the gear down")
	}
	f.Lights = map[string]bool{"GearHandle": true}
	img = full("gear", f)
	if countIn(img, cellRect(b[0], b[1], b[2], b[3]), colRed) < 10000 {
		t.Error("handle light not red")
	}
	if countIn(img, image.Rect(0, 0, 1000, 1000), colGreen) != 0 {
		t.Error("wheel lights lit with the gear up")
	}
}

func TestClockAngles(t *testing.T) {
	for _, c := range []struct{ sec, h, m, s float64 }{
		{0, 0, 0, 0}, {3 * 3600, 90, 0, 0}, {6*3600 + 30*60, 195, 180, 0}, {12*3600 + 15, 0, 1.5, 90},
		{14*3600 + 32*60 + 41, 76.3417, 32*6 + 41.0/10, 41 * 6},
		{86400 + 3600, 30, 0, 0}, {-3600, 330, 0, 0},
	} {
		h, m, s := clockAngles(c.sec)
		if math.Abs(h-c.h) > 0.5 || math.Abs(m-c.m) > 0.1 || math.Abs(s-c.s) > 0.01 {
			t.Errorf("clockAngles(%v) = %v %v %v, want %v %v %v", c.sec, h, m, s, c.h, c.m, c.s)
		}
	}
	// the hands move on the picture, power or not (the clock keeps running)
	a := full("clock", bmsdata.Flight{Power: true, SimTime: 3600})
	b := full("clock", bmsdata.Flight{Power: true, SimTime: 3601})
	if same(a, b) {
		t.Error("the second hand does not move")
	}
	off := full("clock", bmsdata.Flight{SimTime: 3600})
	if !same(a, off) {
		t.Error("the clock must not depend on the power")
	}
}

func TestCompassFollowsHeading(t *testing.T) {
	a := full("compass", bmsdata.Flight{Power: true, Heading: 90})
	b := full("compass", bmsdata.Flight{Power: true, Heading: 100})
	if same(a, b) {
		t.Error("the card does not move")
	}
	if !same(a, full("compass", bmsdata.Flight{Heading: 90})) {
		t.Error("the wet compass must not depend on the power")
	}
	if !same(full("compass", bmsdata.Flight{Power: true, Heading: 10}), full("compass", bmsdata.Flight{Power: true, Heading: 370})) {
		t.Error("heading must wrap")
	}
	// the card slides left when the heading grows: card angle 100 is right
	// of the lubber line at heading 90 and on it at heading 100
	if x := compassX(100, 90); x <= vC {
		t.Errorf("compassX(100, 90) = %v", x)
	}
	if x := compassX(100, 100); x != vC {
		t.Errorf("compassX(100, 100) = %v", x)
	}
}

func TestSAIAttitudeAndFlag(t *testing.T) {
	sai := func(p, r float64, power bool, flags map[string]bool) *image.RGBA {
		return full("sai", bmsdata.Flight{Power: power, Pitch: p, Roll: r, Flags: flags})
	}
	up := sai(20, 0, true, nil)
	if c := up.RGBAAt(360, 560); !near(c, colSky) {
		t.Errorf("nose up: sky expected above the centre, got %v", c)
	}
	if c := up.RGBAAt(360, 760); !near(c, colGround) {
		t.Errorf("nose up: ground expected below, got %v", c)
	}
	rl := sai(0, 45, true, nil)
	if c := rl.RGBAAt(350, 460); !near(c, colSky) {
		t.Errorf("roll +45: sky left of the centre, got %v", c)
	}
	if c := rl.RGBAAt(650, 540); !near(c, colGround) {
		t.Errorf("roll +45: ground right of the centre, got %v", c)
	}
	redIn := func(img *image.RGBA) int { return countIn(img, image.Rect(0, 0, 400, 250), colRed) }
	if n := redIn(sai(5, 5, true, nil)); n != 0 {
		t.Errorf("OFF flag with power: %d", n)
	}
	if n := redIn(sai(5, 5, true, map[string]bool{"BUPADIOff": true})); n < 5000 {
		t.Errorf("no OFF flag with BUPADIOff: %d", n)
	}
	// without power the attitude is gone and the flag shows (dimmed red)
	dark := sai(30, 30, false, nil)
	dimRed := rgb{0xD0 * 0.85, 0x20 * 0.85, 0x20 * 0.85}
	if n := countIn(dark, image.Rect(0, 0, 400, 250), dimRed); n < 5000 {
		t.Errorf("no OFF flag without power: %d", n)
	}
	if !same(dark, sai(0, 0, false, nil)) {
		t.Error("an unpowered SAI must be at rest")
	}
}

func TestHydNeedlesIndependent(t *testing.T) {
	base := full("hyd", bmsdata.Flight{Power: true, HydA: 3000, HydB: 3000})
	onlyA := full("hyd", bmsdata.Flight{Power: true, HydA: 1000, HydB: 3000})
	onlyB := full("hyd", bmsdata.Flight{Power: true, HydA: 3000, HydB: 1000})
	diff := func(a, b *image.RGBA, x0, x1 int) int {
		n := 0
		for y := 0; y < 1000; y++ {
			for x := x0; x < x1; x++ {
				if a.RGBAAt(x, y) != b.RGBAAt(x, y) {
					n++
				}
			}
		}
		return n
	}
	if diff(base, onlyA, 0, 500) < 200 || diff(base, onlyA, 500, 1000) != 0 {
		t.Errorf("HYD A must move only the left dial: %d / %d", diff(base, onlyA, 0, 500), diff(base, onlyA, 500, 1000))
	}
	if diff(base, onlyB, 500, 1000) < 200 || diff(base, onlyB, 0, 500) != 0 {
		t.Errorf("HYD B must move only the right dial: %d / %d", diff(base, onlyB, 500, 1000), diff(base, onlyB, 0, 500))
	}
}

func TestEPUNeedle(t *testing.T) {
	a := full("epu", bmsdata.Flight{Power: true, EPUFuel: 20})
	b := full("epu", bmsdata.Flight{Power: true, EPUFuel: 80})
	if same(a, b) {
		t.Error("the EPU needle does not move")
	}
	if n := countIn(full("epu", bmsdata.Flight{Power: true, Lights: map[string]bool{"EPUOn": true}}), image.Rect(300, 750, 700, 870), colGreen); n < 5000 {
		t.Errorf("EPU RUN lamp: %d green pixels", n)
	}
	if n := countIn(full("epu", bmsdata.Flight{Power: true}), image.Rect(300, 750, 700, 870), colGreen); n != 0 {
		t.Error("EPU RUN lamp lit")
	}
}

// ------------------------------------------------------------ indexers

func lampsFlight(keys ...string) bmsdata.Flight {
	f := bmsdata.Flight{Power: true, Lights: map[string]bool{}}
	for _, k := range keys {
		f.Lights[k] = true
	}
	return f
}

func TestAOAIndexer(t *testing.T) {
	all := image.Rect(0, 0, 1000, 1000)
	top := image.Rect(300, 100, 700, 400)
	mid := image.Rect(300, 360, 700, 640)
	bot := image.Rect(300, 600, 700, 900)
	// off: only dark outlines, no coloured pixel
	img := full("aoaidx", lampsFlight())
	for _, c := range []rgb{colGreen, colAmber, colRed} {
		if n := countIn(img, all, c); n != 0 {
			t.Errorf("unlit: %d pixels of %v", n, c)
		}
	}
	if countIn(img, all, colDimBox) < 1000 {
		t.Error("unlit outline invisible")
	}
	// each lamp alone: its colour, in its place, and nothing else
	for _, c := range []struct {
		key       string
		r         image.Rectangle
		col       rgb
		other     []rgb
		minPixels int
	}{
		{"AOAAbove", top, colGreen, []rgb{colAmber, colRed}, 8000},
		{"AOAOn", mid, colAmber, []rgb{colGreen, colRed}, 8000},
		{"AOABelow", bot, colRed, []rgb{colGreen, colAmber}, 8000},
	} {
		img := full("aoaidx", lampsFlight(c.key))
		if n := countIn(img, c.r, c.col); n < c.minPixels {
			t.Errorf("%s: %d pixels of its colour in its place", c.key, n)
		}
		if n := countIn(img, all, c.col) - countIn(img, c.r, c.col); n != 0 {
			t.Errorf("%s: %d pixels of its colour elsewhere", c.key, n)
		}
		for _, o := range c.other {
			if n := countIn(img, all, o); n != 0 {
				t.Errorf("%s: %d pixels of %v", c.key, n, o)
			}
		}
	}
	// the chevrons point the right way: the green one is wider at the top
	// (a V), the red one wider at the bottom (a caret)
	// span: the horizontal extent of the colour on row y (0 = none)
	span := func(img *image.RGBA, col rgb, y int) int {
		lo, hi := -1, -1
		for x := 0; x < 1000; x++ {
			if near(img.RGBAAt(x, y), col) {
				if lo < 0 {
					lo = x
				}
				hi = x
			}
		}
		return hi - lo + 1
	}
	g := full("aoaidx", lampsFlight("AOAAbove"))
	if a, b := span(g, colGreen, 120), span(g, colGreen, 320); a < 200 || b > 60 {
		t.Errorf("above is not a V: span %d at the top, %d near the tip", a, b)
	}
	r := full("aoaidx", lampsFlight("AOABelow"))
	if a, b := span(r, colRed, 880), span(r, colRed, 680); a < 200 || b > 60 {
		t.Errorf("below is not a caret: span %d at the bottom, %d near the tip", a, b)
	}
	// the donut has a hole
	d := full("aoaidx", lampsFlight("AOAOn"))
	if near(d.RGBAAt(500, 500), colAmber) || !near(d.RGBAAt(500, 500-95), colAmber) {
		t.Error("on speed is not a donut")
	}
	// no power: dark
	f := lampsFlight("AOAAbove", "AOAOn", "AOABelow")
	f.Power = false
	if n := countIn(full("aoaidx", f), all, colAmber); n != 0 {
		t.Errorf("%d amber pixels without power", n)
	}
}

func TestARNWSIndexer(t *testing.T) {
	all := image.Rect(0, 0, 1000, 1000)
	img := full("arnws", lampsFlight())
	for _, c := range []rgb{colGreen, colAmber, colRed} {
		if n := countIn(img, all, c); n != 0 {
			t.Errorf("unlit: %d pixels of %v", n, c)
		}
	}
	for i, l := range arnwsLamps {
		img := full("arnws", lampsFlight(l.key))
		x0, y0, x1, y1 := arnwsRect(i)
		r := cellRect(x0, y0, x1, y1)
		if n := countIn(img, r, l.col); n < r.Dx()*r.Dy()/2 {
			t.Errorf("%s lit: %d pixels of its colour", l.key, n)
		}
		if n := countIn(img, all, l.col); n > (r.Dx()+16)*(r.Dy()+16) {
			t.Errorf("%s: colour outside its cell (%d)", l.key, n)
		}
		if !bmsdataHasLight(l.key) {
			t.Errorf("%s is not a bmsdata light", l.key)
		}
	}
	// vertical: RDY above AR/NWS above DISC
	_, a, _, _ := arnwsRect(0)
	_, b, _, _ := arnwsRect(1)
	_, c, _, _ := arnwsRect(2)
	if !(a < b && b < c) {
		t.Error("lamps not stacked")
	}
	if countIn(full("arnws", lampsFlight("RefuelDSC")), all, colAmber) == 0 {
		t.Error("DISC not amber")
	}
}

func TestIndexersDrawn(t *testing.T) {
	for _, id := range []string{"aoaidx", "arnws"} {
		for _, r := range []image.Rectangle{image.Rect(0, 0, 64, 64), image.Rect(0, 0, 200, 200), image.Rect(0, 0, 300, 200), image.Rect(10, 20, 110, 90)} {
			for _, f := range []bmsdata.Flight{{}, lampsFlight(), lampsFlight("AOAAbove", "AOAOn", "AOABelow", "RefuelRDY", "RefuelAR", "RefuelDSC")} {
				img := image.NewRGBA(r)
				Draw(img, id, f, time.Time{}, Options{})
				if lit(img) == 0 {
					t.Errorf("%s power=%v %v: nothing drawn", id, f.Power, r)
				}
			}
		}
	}
}
