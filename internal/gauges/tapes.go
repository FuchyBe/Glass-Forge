package gauges

import (
	"fmt"
	"math"
	"time"

	"glassforge/internal/bmsdata"
)

// tapeSpec is a vertical scrolling tape behind a fixed index.
type tapeSpec struct {
	title, unit  string
	vmin, vmax   float64
	span         float64 // values visible in the window
	minor, major float64
	label        func(v float64) string
	band         [2]float64 // coloured band (donut) range, band[1] > band[0]
	hasBand      bool
	updn         bool // UP / DN marks beside the window
}

const (
	tapeX0, tapeX1 = 330.0, 670.0
	tapeY0, tapeY1 = 170.0, 830.0
)

func (c *canvas) tape(sp *tapeSpec, v float64) {
	v = clamp(v, sp.vmin, sp.vmax)
	ppu := (tapeY1 - tapeY0) / sp.span
	cy := (tapeY0 + tapeY1) / 2
	yOf := func(u float64) float64 { return cy - (u-v)*ppu }
	lo := math.Max(sp.vmin, v-sp.span/2-sp.minor)
	hi := math.Min(sp.vmax, v+sp.span/2+sp.minor)

	c.clipRect(tapeX0, tapeY0, tapeX1, tapeY1)
	if sp.hasBand {
		ya, yb := yOf(sp.band[1]), yOf(sp.band[0])
		c.fillRect(tapeX0, ya, tapeX0+34, yb, colGreen)
	}
	for i := int(math.Ceil(lo/sp.minor - 1e-9)); float64(i)*sp.minor <= hi+1e-9; i++ {
		u := float64(i) * sp.minor
		y := yOf(u)
		maj := math.Abs(math.Remainder(u, sp.major)) < 1e-6
		if maj {
			c.line(tapeX1, y, tapeX1-120, y, 10, colWhite)
			c.text(sp.label(u), tapeX1-225, y, 62, colWhite)
		} else {
			c.line(tapeX1, y, tapeX1-60, y, 7, colWhite)
		}
	}
	// ends of the tape
	if e := yOf(sp.vmax); e > tapeY0 {
		c.line(tapeX0, e, tapeX1, e, 8, colWhite)
	}
	if e := yOf(sp.vmin); e < tapeY1 {
		c.line(tapeX0, e, tapeX1, e, 8, colWhite)
	}
	c.clearClip()
	c.frame(tapeX0, tapeY0, tapeX1, tapeY1, 8, colWhite)
	// fixed index: bar inside the window and a pointer outside
	c.line(tapeX0, cy, tapeX0+50, cy, 12, colWhite)
	c.fillPoly([]float64{tapeX0 - 14, cy, tapeX0 - 70, cy - 36, tapeX0 - 70, cy + 36}, colWhite)
	if sp.updn {
		c.text("UP", tapeX1+75, tapeY0+40, 40, colWhite)
		c.text("DN", tapeX1+75, tapeY1-40, 40, colWhite)
	}
	c.text(sp.title, vC, 95, 78, colWhite)
	c.text(sp.unit, vC, 905, 44, colWhite)
}

var vviTape = &tapeSpec{title: "VVI", unit: "x1000 FPM", vmin: -6, vmax: 6, span: 6, minor: 0.5, major: 1, updn: true,
	label: func(u float64) string { return fmt.Sprint(int(math.Abs(math.Round(u)))) }}

func drawVVI(c *canvas, f bmsdata.Flight, _ time.Time) {
	c.tape(vviTape, f.VVI/1000)
}

var aoaTape = &tapeSpec{title: "AOA", unit: "DEGREES", vmin: -5, vmax: 40, span: 20, minor: 1, major: 5,
	label:   func(u float64) string { return fmt.Sprint(int(math.Round(u))) },
	band:    [2]float64{11, 15},
	hasBand: true}

func drawAOA(c *canvas, f bmsdata.Flight, _ time.Time) {
	c.tape(aoaTape, f.AoA)
}
