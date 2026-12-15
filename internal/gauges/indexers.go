package gauges

import (
	"time"

	"glassforge/internal/bmsdata"
)

// ------------------------------------------------------- AOA indexer

// F-16 AOA indexer (left glareshield): above = green chevron pointing down
// (slow, high AOA), on speed = amber donut, below = red chevron pointing up
// (fast, low AOA). Unlit = dark outline. Lamp keys: AOAAbove, AOAOn,
// AOABelow.
const (
	aoaCX         = vC
	aoaW          = 250.0 // chevron width
	aoaH          = 120.0 // chevron depth (tip to the arms' end)
	aoaT          = 100.0 // chevron band thickness (vertical)
	aoaTopY       = 110.0 // top of the upper chevron box
	aoaBotY       = 890.0 // bottom of the lower chevron box
	aoaDonutY     = vC
	aoaDonutR     = 125.0
	aoaDonutHole  = 62.0
	outlineW      = 5.0
	indexerHouseX = 300.0
)

// chevron draws a V-band of horizontal extent w and depth h (without the
// band thickness t), its bounding box starting at yTop (pointing down) or
// ending at yTop (pointing up: yTop is then the bottom edge).
func (c *canvas) chevron(cx, yTop, w, h, t float64, down, on bool, col rgb) {
	s := w / 2
	var pts []float64
	if down {
		// arms at the top, tip at the bottom
		y := yTop + t
		pts = []float64{cx - s, y - t, cx - s, y, cx, y + h, cx + s, y, cx + s, y - t, cx, y + h - t}
	} else {
		y := yTop - t
		pts = []float64{cx - s, y + t, cx - s, y, cx, y - h, cx + s, y, cx + s, y + t, cx, y - h + t}
	}
	if on {
		c.fillPoly(pts, col)
	} else {
		c.polyline(pts, true, outlineW, colDimBox)
	}
}

func drawAOAIdx(c *canvas, f bmsdata.Flight, _ time.Time) {
	c.frame(indexerHouseX, 60, vSize-indexerHouseX, 940, outlineW, colDimBox)
	c.chevron(aoaCX, aoaTopY, aoaW, aoaH, aoaT, true, f.Lights["AOAAbove"], colGreen)
	if f.Lights["AOAOn"] {
		c.ring(aoaCX, aoaDonutY, aoaDonutHole, aoaDonutR, colAmber)
	} else {
		c.ring(aoaCX, aoaDonutY, aoaDonutR-outlineW, aoaDonutR, colDimBox)
		c.ring(aoaCX, aoaDonutY, aoaDonutHole, aoaDonutHole+outlineW, colDimBox)
	}
	c.chevron(aoaCX, aoaBotY, aoaW, aoaH, aoaT, false, f.Lights["AOABelow"], colRed)
}

// ----------------------------------------------------- AR/NWS indexer

// arnwsLamps: top to bottom, keys of bmsdata.Flight.Lights.
var arnwsLamps = []lampSpec{
	{"RefuelRDY", "RDY", colGreen, colBlack},
	{"RefuelAR", "AR/NWS", colGreen, colBlack},
	{"RefuelDSC", "DISC", colAmber, colBlack},
}

const (
	arM, arG = 70.0, 40.0
	arX0     = 270.0
	arX1     = vSize - arX0
)

// arnwsRect is the box of lamp i of the AR/NWS indexer.
func arnwsRect(i int) (x0, y0, x1, y1 float64) {
	h := (vSize - 2*arM - float64(len(arnwsLamps)-1)*arG) / float64(len(arnwsLamps))
	y0 = arM + float64(i)*(h+arG)
	return arX0, y0, arX1, y0 + h
}

var arnwsH = func() float64 {
	return fitText(lampLabels(arnwsLamps), (arX1-arX0)*0.8, 90)
}()

func drawARNWS(c *canvas, f bmsdata.Flight, _ time.Time) {
	for i, l := range arnwsLamps {
		x0, y0, x1, y1 := arnwsRect(i)
		c.lampCell(x0, y0, x1, y1, l.label, arnwsH, f.Lights[l.key], l.col, l.ink)
	}
}
