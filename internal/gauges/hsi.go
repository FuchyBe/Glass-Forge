package gauges

import (
	"math"
	"time"

	"glassforge/internal/bmsdata"
)

const hsiR = 400.0 // compass card

var hsiLabels = map[int]string{0: "N", 30: "3", 60: "6", 90: "E", 120: "12", 150: "15",
	180: "S", 210: "21", 240: "24", 270: "W", 300: "30", 330: "33"}

// hsiCardRotation is the rotation (clock degrees) of the compass card for a
// heading: the card turns the opposite way so that the heading is at the
// lubber line, at the top.
func hsiCardRotation(heading float64) float64 { return -heading }

func drawHSI(c *canvas, f bmsdata.Flight, _ time.Time) {
	// compass card
	c.push()
	c.translate(vC, vC)
	c.rotate(hsiCardRotation(f.Heading))
	c.ring(0, 0, hsiR-3, hsiR, colWhite)
	for a := 0; a < 360; a += 5 {
		l, w := 24.0, 6.0
		switch {
		case a%30 == 0:
			l, w = 62, 10
		case a%10 == 0:
			l, w = 42, 8
		}
		x0, y0 := polar(0, 0, hsiR, float64(a))
		x1, y1 := polar(0, 0, hsiR-l, float64(a))
		c.line(x0, y0, x1, y1, w, colWhite)
	}
	for a := 0; a < 360; a += 30 {
		s := hsiLabels[a]
		h := 54.0
		if a%90 == 0 {
			h = 66
		}
		x, y := polar(0, 0, hsiR-62-14-h*0.62, float64(a))
		c.push()
		c.translate(x, y)
		c.rotate(float64(a))
		c.text(s, 0, 0, h, colWhite)
		c.pop()
	}
	// heading bug
	c.push()
	c.rotate(f.DesiredHeading)
	c.fillPoly([]float64{-36, -(hsiR + 58), 36, -(hsiR + 58), 36, -(hsiR + 6), 14, -(hsiR + 6), 14, -(hsiR + 32), -14, -(hsiR + 32), -14, -(hsiR + 6), -36, -(hsiR + 6)}, colYellow)
	c.pop()
	// bearing pointer
	c.push()
	c.rotate(f.BearingToBeacon)
	c.polyline([]float64{0, -330, 0, -110}, false, 8, colCyan)
	c.polyline([]float64{-30, -285, 0, -335, 30, -285}, false, 8, colCyan)
	c.polyline([]float64{0, 110, 0, 330}, false, 8, colCyan)
	c.polyline([]float64{-30, 370, 0, 325, 30, 370}, false, 8, colCyan)
	c.pop()
	// course arrow, CDI bar, dots, TO / FROM
	lim := f.DevLimit
	if lim <= 0 {
		lim = 10
	}
	dev := clamp(f.CourseDev/lim, -1.15, 1.15) * 150
	c.push()
	c.rotate(f.DesiredCourse)
	c.fillPoly([]float64{0, -335, -40, -265, 40, -265}, colWhite)
	c.line(0, -270, 0, -150, 12, colWhite)
	c.line(0, 150, 0, 330, 12, colWhite)
	for _, x := range []float64{-150, -75, 75, 150} {
		c.fillCircle(x, 0, 10, colWhite)
	}
	c.line(dev, -135, dev, 135, 16, colWhite)
	switch f.ToFrom {
	case 1:
		c.fillPoly([]float64{75, -250, 45, -195, 105, -195}, colWhite)
	case 2:
		c.fillPoly([]float64{75, 250, 45, 195, 105, 195}, colWhite)
	}
	c.pop()
	c.pop()

	// lubber line (fixed)
	c.fillPoly([]float64{vC - 26, vC - hsiR - 62, vC + 26, vC - hsiR - 62, vC, vC - hsiR - 4}, colWhite)

	// fixed aircraft symbol
	c.line(vC, vC-80, vC, vC+85, 14, colOrange)
	c.line(vC-82, vC+5, vC+82, vC+5, 14, colOrange)
	c.line(vC-32, vC+70, vC+32, vC+70, 14, colOrange)

	// range and course counters
	nm := int(math.Round(clamp(f.DistToBeacon, 0, 999)))
	crs := int(math.Round(f.DesiredCourse))
	crs = ((crs % 360) + 360) % 360
	c.counter(110, 100, 80, []cell{{54, 60, digits(nm, 3)[0:1]}, {54, 60, digits(nm, 3)[1:2]}, {54, 60, digits(nm, 3)[2:3]}})
	c.text("NM", 110, 175, 36, colWhite)
	c.counter(890, 100, 80, []cell{{54, 60, digits(crs, 3)[0:1]}, {54, 60, digits(crs, 3)[1:2]}, {54, 60, digits(crs, 3)[2:3]}})
	c.text("CRS", 890, 175, 36, colWhite)

	// flags
	if f.Flags["OFF"] || !f.Power {
		c.flag(120, 905, 170, 76, "OFF")
	}
	if f.Flags["CRS"] {
		c.flag(880, 905, 170, 76, "CRS")
	}
}
