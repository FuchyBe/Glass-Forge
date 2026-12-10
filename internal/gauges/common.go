package gauges

import (
	"fmt"
	"math"
)

func clamp(v, lo, hi float64) float64 { return math.Max(lo, math.Min(hi, v)) }

// ---------------------------------------------------------------- dials

type tick struct {
	v     float64
	major bool
	label string
}

// dialSpec is a round scale: the angle of a value (clock degrees, 0 = up,
// clockwise) and its ticks.
type dialSpec struct {
	a0, a1 float64 // angle at v0 and at v1
	v0, v1 float64
	frac   func(v float64) float64 // optional non linear 0..1 mapping
	ticks  []tick
	lh     float64 // numeral height
}

func (d *dialSpec) angle(v float64) float64 {
	var fr float64
	if d.frac != nil {
		fr = d.frac(v)
	} else {
		fr = (v - d.v0) / (d.v1 - d.v0)
	}
	return d.a0 + clamp(fr, 0, 1)*(d.a1-d.a0)
}

// linearTicks: a tick every minor from v0 to v1, major every major, with
// numerals every labelStep (label returns "" for none).
func linearTicks(v0, v1, minor, major, labelStep float64, label func(v float64) string) []tick {
	var ts []tick
	n := int(math.Round((v1 - v0) / minor))
	for i := 0; i <= n; i++ {
		v := v0 + float64(i)*minor
		t := tick{v: v, major: math.Abs(math.Remainder(v-v0, major)) < 1e-6}
		if labelStep > 0 && math.Abs(math.Remainder(v-v0, labelStep)) < 1e-6 {
			t.label = label(v)
		}
		ts = append(ts, t)
	}
	return ts
}

const (
	rTick   = 462.0 // outer end of the ticks
	lenMaj  = 64.0
	lenMin  = 36.0
	wMaj    = 11.0
	wMin    = 7.0
	rNeedle = 398.0
)

// face draws the ticks and numerals of d.
func (c *canvas) face(d *dialSpec) {
	rl := rTick - lenMaj - 14 - d.lh*0.82
	for _, t := range d.ticks {
		a := d.angle(t.v)
		l, w := lenMin, wMin
		if t.major {
			l, w = lenMaj, wMaj
		}
		x0, y0 := polar(vC, vC, rTick, a)
		x1, y1 := polar(vC, vC, rTick-l, a)
		c.line(x0, y0, x1, y1, w, colWhite)
		if t.label != "" {
			lx, ly := polar(vC, vC, rl, a)
			c.text(t.label, lx, ly, d.lh, colWhite)
		}
	}
}

// needle draws a tapered pointer from the centre (cx, cy) at clock angle
// ang, tip at length, with a short tail.
func (c *canvas) needle(cx, cy, ang, length, tail, wBase, wTip float64, col rgb) {
	c.push()
	c.translate(cx, cy)
	c.rotate(ang)
	c.fillPoly([]float64{
		-wTip / 2, -length, wTip / 2, -length,
		wBase / 2, 0, wBase * 0.4, tail, -wBase * 0.4, tail, -wBase / 2, 0,
	}, col)
	c.pop()
}

func (c *canvas) hub(cx, cy float64) {
	c.fillCircle(cx, cy, 36, colWhite)
	c.fillCircle(cx, cy, 14, colBlack)
}

// ------------------------------------------------------------ counters

type cell struct {
	w, h float64 // cell width, digit height
	s    string
}

// counter draws a row of cells centred on (cx, cy), cell boxes boxH tall.
func (c *canvas) counter(cx, cy, boxH float64, cells []cell) {
	tw := 0.0
	for _, ce := range cells {
		tw += ce.w
	}
	x := cx - tw/2
	x0, y0, y1 := x, cy-boxH/2, cy+boxH/2
	for i, ce := range cells {
		if i > 0 {
			c.line(x, y0, x, y1, 3, colGrey)
		}
		c.text(ce.s, x+ce.w/2, cy+ce.h*0.02, ce.h, colWhite)
		x += ce.w
	}
	c.frame(x0, y0, x0+tw, y1, 6, colWhite)
}

// window draws one framed text of height h centred on (cx, cy).
func (c *canvas) window(cx, cy, w, hbox float64, s string, h float64) {
	c.text(s, cx, cy+h*0.02, h, colWhite)
	c.frame(cx-w/2, cy-hbox/2, cx+w/2, cy+hbox/2, 6, colWhite)
}

// flag draws a red warning flag with white text.
func (c *canvas) flag(cx, cy, w, h float64, s string) {
	c.fillRect(cx-w/2, cy-h/2, cx+w/2, cy+h/2, colRed)
	c.text(s, cx, cy+h*0.02, h*0.55, colWhite)
}

func digits(n, width int) string {
	if n < 0 {
		n = 0
	}
	s := fmt.Sprintf("%0*d", width, n)
	if len(s) > width {
		s = s[len(s)-width:]
	}
	return s
}
