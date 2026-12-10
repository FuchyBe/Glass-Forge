package gauges

import (
	"fmt"
	"math"
	"time"

	"glassforge/internal/bmsdata"
)

func itoaLabel(div float64) func(v float64) string {
	return func(v float64) string { return fmt.Sprintf("%d", int(math.Round(v/div))) }
}

// simpleDial draws a one needle gauge: face, title, unit, needle.
func (c *canvas) simpleDial(d *dialSpec, v float64, title, unit string, ty, uy float64) {
	c.face(d)
	c.text(title, vC, ty, 60, colWhite)
	c.text(unit, vC, uy, 38, colWhite)
	c.needle(vC, vC, d.angle(v), rNeedle, 70, 34, 12, colWhite)
	c.hub(vC, vC)
}

var rpmDial = &dialSpec{a0: -150, a1: 150, v0: 0, v1: 110, lh: 58,
	ticks: linearTicks(0, 110, 5, 10, 10, func(v float64) string {
		if v > 100 {
			return ""
		}
		return itoaLabel(10)(v)
	})}

func drawRPM(c *canvas, f bmsdata.Flight, _ time.Time) {
	c.simpleDial(rpmDial, f.RPM, "RPM", "PERCENT", 610, 685)
}

var ftitDial = &dialSpec{a0: -135, a1: 135, v0: 200, v1: 1200, lh: 58,
	ticks: linearTicks(200, 1200, 50, 100, 100, itoaLabel(100))}

func drawFTIT(c *canvas, f bmsdata.Flight, _ time.Time) {
	c.simpleDial(ftitDial, f.FTIT, "FTIT", "°C x100", 610, 685)
}

var nozDial = &dialSpec{a0: -135, a1: 135, v0: 0, v1: 100, lh: 58,
	ticks: linearTicks(0, 100, 5, 10, 20, itoaLabel(1))}

func drawNOZ(c *canvas, f bmsdata.Flight, _ time.Time) {
	c.simpleDial(nozDial, f.Nozzle, "NOZ POS", "% OPEN", 610, 685)
}

var oilDial = &dialSpec{a0: -135, a1: 135, v0: 0, v1: 100, lh: 58,
	ticks: linearTicks(0, 100, 5, 10, 20, itoaLabel(1))}

func drawOIL(c *canvas, f bmsdata.Flight, _ time.Time) {
	c.simpleDial(oilDial, f.OilPress, "OIL", "PSI", 610, 685)
}

// ------------------------------------------------------------- fuel qty

var fuelDial = &dialSpec{a0: -135, a1: 135, v0: 0, v1: 42, lh: 52,
	ticks: func() []tick {
		ts := linearTicks(0, 42, 1, 5, 5, itoaLabel(1))
		return ts
	}()}

func (c *canvas) tag(ang, r float64, s string) {
	x, y := polar(vC, vC, r, ang)
	c.fillRect(x-48, y-30, x+48, y+30, colWhite)
	c.text(s, x, y+1, 40, colBlack)
}

func drawFuelQty(c *canvas, f bmsdata.Flight, _ time.Time) {
	d := fuelDial
	c.face(d)
	c.text("FUEL QTY", vC, 600, 50, colWhite)
	c.text("LBS x100", vC, 655, 32, colWhite)
	// total window
	c.text("TOTAL LBS", vC, 715, 30, colWhite)
	tot := int(math.Round(clamp(f.FuelTotal, 0, 99990)/10)) * 10
	c.window(vC, 790, 300, 80, digits(tot, 5), 62)
	if f.Lights["FuelLow"] {
		c.fillCircle(790, 190, 20, colAmber)
		c.text("LOW", 790, 245, 36, colAmber)
	}
	aa := d.angle(f.FuelAft / 100)
	fa := d.angle(f.FuelFwd / 100)
	c.needle(vC, vC, fa, rNeedle-60, 60, 28, 10, colWhite)
	c.needle(vC, vC, aa, rNeedle, 60, 28, 10, colWhite)
	c.tag(fa, 250, "FR")
	c.tag(aa, 330, "AL")
	c.hub(vC, vC)
}

// ------------------------------------------------------------ fuel flow

// drum draws one rolling digit drum in the window (x0,y0)-(x1,y1); pos is
// the continuous position 0..10 of the drum.
func (c *canvas) drum(x0, y0, x1, y1, pos float64) {
	pos = math.Mod(pos+10, 10)
	d := math.Floor(pos)
	fr := pos - d
	const pitch = 175.0
	h := y1 - y0
	cy := (y0+y1)/2 - fr*pitch
	c.clipRect(x0, y0, x1, y1)
	c.text(fmt.Sprint(int(d)%10), (x0+x1)/2, cy, 118, colWhite)
	if fr > 0.002 {
		c.text(fmt.Sprint((int(d)+1)%10), (x0+x1)/2, cy+pitch, 118, colWhite)
	}
	// shading of the drum
	c.alpha = 0.6
	c.fillRect(x0, y0, x1, y0+h*0.14, colBlack)
	c.fillRect(x0, y1-h*0.14, x1, y1, colBlack)
	c.alpha = 1
	c.clearClip()
}

func drawFuelFlow(c *canvas, f bmsdata.Flight, _ time.Time) {
	const cw, gap, ch = 122.0, 8.0, 210.0
	total := 5*cw + 4*gap
	x0 := vC - total/2
	y0, y1 := vC-ch/2, vC+ch/2
	v := clamp(f.FuelFlow/100, 0, 999.99)
	d3 := math.Mod(v, 10)
	d2 := math.Mod(math.Floor(v/10), 10)
	d1 := math.Floor(v / 100)
	p2 := d2 + math.Max(0, d3-9)
	p1 := d1 + math.Max(0, p2-9)
	pos := []float64{p1, p2, d3, 0, 0}
	for i := 0; i < 5; i++ {
		xa := x0 + float64(i)*(cw+gap)
		c.drum(xa, y0, xa+cw, y1, pos[i])
		c.frame(xa, y0, xa+cw, y1, 4, colGrey)
	}
	c.frame(x0-14, y0-14, x0+total+14, y1+14, 8, colWhite)
	c.text("FUEL FLOW", vC, 270, 74, colWhite)
	c.text("PPH", vC, 740, 62, colWhite)
}

// -------------------------------------------------------------- airspeed

var asiKnots = [][2]float64{{0, 0}, {100, 0.10}, {250, 0.52}, {850, 1}}

func asiFrac(v float64) float64 {
	v = clamp(v, 0, 850)
	for i := 1; i < len(asiKnots); i++ {
		a, b := asiKnots[i-1], asiKnots[i]
		if v <= b[0] {
			return a[1] + (v-a[0])/(b[0]-a[0])*(b[1]-a[1])
		}
	}
	return 1
}

var asiDial = func() *dialSpec {
	d := &dialSpec{a0: -150, a1: 150, v0: 0, v1: 850, frac: asiFrac, lh: 50}
	add := func(v float64, major bool, lab string) { d.ticks = append(d.ticks, tick{v, major, lab}) }
	for v := 100; v <= 250; v += 10 {
		switch {
		case v%50 == 0 && v <= 200:
			add(float64(v), true, fmt.Sprint(v))
		case v == 250:
			add(float64(v), true, "")
		default:
			add(float64(v), false, "")
		}
	}
	for v := 260; v <= 840; v += 20 {
		if v%100 == 0 {
			add(float64(v), true, fmt.Sprint(v))
		} else {
			add(float64(v), false, "")
		}
	}
	add(850, false, "")
	return d
}()

func drawASI(c *canvas, f bmsdata.Flight, _ time.Time) {
	d := asiDial
	c.face(d)
	c.text("KNOTS", vC, 340, 44, colWhite)
	// mach window
	c.text("M", 392, 700, 46, colWhite)
	c.text(fmt.Sprintf("%.2f", clamp(f.Mach, 0, 9.99)), 530, 700, 52, colWhite)
	c.frame(340, 645, 640, 755, 6, colWhite)
	c.needle(vC, vC, d.angle(f.KIAS), rNeedle, 70, 34, 12, colWhite)
	c.hub(vC, vC)
}

// ------------------------------------------------------------- altimeter

var altDial = &dialSpec{a0: 0, a1: 360, v0: 0, v1: 1000, lh: 62,
	ticks: func() []tick {
		ts := linearTicks(0, 980, 20, 100, 100, itoaLabel(100))
		return ts
	}()}

func drawALT(c *canvas, f bmsdata.Flight, _ time.Time) {
	d := altDial
	c.face(d)
	alt := f.BaroAlt
	if !finite(alt) {
		alt = 0
	}
	// counter: 10 000 and 1 000 ft large, then hundreds / tens (20 ft steps)
	n := int(math.Floor(clamp(alt, 0, 99999)/20)) * 20
	s := digits(n, 5)
	c.counter(vC, 310, 100, []cell{{70, 66, s[0:1]}, {70, 66, s[1:2]}, {56, 46, s[2:3]}, {56, 46, s[3:4]}, {56, 46, s[4:5]}})
	// baro window
	bs := fmt.Sprintf("%.2f", f.AltSetting)
	unit := "IN HG"
	if f.AltHPa {
		bs = fmt.Sprintf("%d", int(math.Round(f.AltSetting)))
		unit = "HPA"
	}
	c.window(vC, 690, 290, 84, bs, 54)
	c.text(unit, vC, 770, 32, colWhite)
	ang := math.Mod(math.Mod(alt, 1000)+1000, 1000) / 1000 * 360
	c.needle(vC, vC, ang, rNeedle, 70, 34, 12, colWhite)
	c.hub(vC, vC)
}
