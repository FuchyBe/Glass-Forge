package gauges

import (
	"fmt"
	"math"
	"time"

	"glassforge/internal/bmsdata"
)

// ADI geometry, virtual units.
const (
	adiR     = 330.0 // attitude ball
	adiK     = 8.0   // virtual units per degree of pitch
	adiScale = 446.0 // outer radius of the bank scale
)

// adiHorizon returns the rotation (clock degrees, applied to the ball) and
// the vertical offset (virtual units, + = down) of the horizon for an
// attitude: + roll (right wing down) turns the ball counter-clockwise,
// + pitch (nose up) moves the horizon down.
func adiHorizon(pitch, roll float64) (rot, down float64) {
	return -roll, pitch * adiK
}

func drawADI(c *canvas, f bmsdata.Flight, _ time.Time) {
	pitch := clamp(f.Pitch, -90, 90)
	rot, down := adiHorizon(pitch, f.Roll)

	// ball
	c.fillCircle(vC, vC, adiR, colSky)
	c.clipCircle(vC, vC, adiR)
	c.push()
	c.translate(vC, vC)
	c.rotate(rot)
	c.translate(0, down)
	c.fillRect(-1600, 0, 1600, 1600, colGround)
	c.line(-1600, 0, 1600, 0, 7, colWhite)
	for p := -90; p <= 90; p += 5 {
		if p == 0 {
			continue
		}
		y := -float64(p) * adiK
		if math.Abs(y+down) > adiR+30 {
			continue
		}
		if p%10 == 0 {
			c.line(-90, y, 90, y, 5, colWhite)
			s := fmt.Sprint(abs(p))
			c.textA(s, -104, y, 34, alignR, colWhite)
			c.textA(s, 104, y, 34, alignL, colWhite)
		} else {
			c.line(-40, y, 40, y, 5, colWhite)
		}
	}
	c.pop()

	// ILS bars
	if f.Power {
		if !f.Flags["LOC"] {
			x := vC + clamp(f.ILSHor, -1.2, 1.2)*150
			c.line(x, vC-adiR*0.8, x, vC+adiR*0.8, 9, colYellow)
		}
		if !f.Flags["GS"] {
			y := vC - clamp(f.ILSVer, -1.2, 1.2)*150
			c.line(vC-adiR*0.8, y, vC+adiR*0.8, y, 9, colYellow)
		}
	}
	c.clearClip()
	c.ring(vC, vC, adiR, adiR+7, colWhite)

	// fixed aircraft symbol
	c.polyline([]float64{vC - 215, vC, vC - 75, vC, vC - 75, vC + 34}, false, 15, colOrange)
	c.polyline([]float64{vC + 215, vC, vC + 75, vC, vC + 75, vC + 34}, false, 15, colOrange)
	c.fillCircle(vC, vC, 14, colOrange)

	// bank scale (fixed) and roll pointer (moves with the ball)
	c.fillPoly([]float64{vC - 24, vC - adiScale, vC + 24, vC - adiScale, vC, vC - adiScale + 52}, colWhite)
	for _, a := range []float64{10, 20, 30, 60, 90} {
		l, w := 30.0, 8.0
		if a >= 30 {
			l, w = 56, 10
		}
		for _, s := range []float64{-1, 1} {
			x0, y0 := polar(vC, vC, adiScale, s*a)
			x1, y1 := polar(vC, vC, adiScale-l, s*a)
			c.line(x0, y0, x1, y1, w, colWhite)
		}
	}
	c.push()
	c.translate(vC, vC)
	c.rotate(-f.Roll)
	c.fillPoly([]float64{-22, -(adiR + 14), 22, -(adiR + 14), 0, -(adiR + 62)}, colOrange)
	c.pop()

	// slip ball
	const tx0, tx1, ty = 370.0, 630.0, 925.0
	c.frame(tx0, ty-30, tx1, ty+30, 6, colWhite)
	c.line(vC-34, ty-30, vC-34, ty+30, 4, colWhite)
	c.line(vC+34, ty-30, vC+34, ty+30, 4, colWhite)
	c.fillCircle(vC+clamp(f.Beta/8, -1, 1)*95, ty, 22, colWhite)

	// flags
	const fw, fh = 190.0, 78.0
	if f.Flags["ADIOFF"] || !f.Power {
		c.flag(140, 100, fw, fh, "OFF")
	}
	if f.Flags["ADIAUX"] {
		c.flag(860, 100, fw, fh, "AUX")
	}
	if f.Flags["LOC"] {
		c.flag(140, 905, fw, fh, "LOC")
	}
	if f.Flags["GS"] {
		c.flag(860, 905, fw, fh, "GS")
	}
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
