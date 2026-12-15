// Package gauges draws the F-16 cockpit instruments (ADI, HSI, airspeed,
// altimeter, VVI, AOA, engine and fuel gauges) in vector style into an
// *image.RGBA, pure Go: black faces, white markings, the data coming from
// bmsdata.Flight. Cockpit builders put each instrument on a small LCD
// behind their panel.
//
// The rasteriser and the stroke font are adapted from internal/rwr, with
// filled polygons, clipping and transforms added (raster.go, font.go).
package gauges

import (
	"image"
	"sync"
	"time"

	"glassforge/internal/bmsdata"
)

// Kind is one instrument.
type Kind struct{ ID, Name string }

var kinds = []Kind{
	{"adi", "ADI"},
	{"hsi", "HSI"},
	{"asi", "Airspeed"},
	{"alt", "Altimeter"},
	{"vvi", "VVI"},
	{"aoa", "AOA"},
	{"rpm", "RPM"},
	{"ftit", "FTIT"},
	{"noz", "NOZ POS"},
	{"oil", "OIL"},
	{"fuelqty", "FUEL QTY"},
	{"fuelflow", "FUEL FLOW"},
	{"sai", "SAI"},
	{"epu", "EPU FUEL"},
	{"hyd", "HYD PRESS"},
	{"clock", "Clock"},
	{"compass", "Compass"},
	{"caution", "CAUTION"},
	{"warn", "Warnings"},
	{"gear", "Gear"},
	{"aoaidx", "AOA indexer"},
	{"arnws", "AR/NWS indexer"},
}

// Kinds lists the instruments, in display order.
func Kinds() []Kind { return append([]Kind(nil), kinds...) }

// Options of the drawing.
type Options struct {
	Brightness float64 // 0..1, <= 0 means 1 (scales every colour: backlight dimming)
	Style      string  // "vector" (default, the only style for now)
}

// Colours.
var (
	colWhite  = rgb{0xF0, 0xF0, 0xF0}
	colBlack  = rgb{0, 0, 0}
	colGrey   = rgb{0x70, 0x70, 0x70}
	colOrange = rgb{0xFF, 0x9A, 0x1F}
	colYellow = rgb{0xFF, 0xD8, 0x2A}
	colRed    = rgb{0xD0, 0x20, 0x20}
	colAmber  = rgb{0xFF, 0xB0, 0x00}
	colGreen  = rgb{0x30, 0xC8, 0x60}
	colCyan   = rgb{0x4D, 0xD2, 0xFF}
	colSky    = rgb{0xA6, 0xAC, 0xB4}
	colGround = rgb{0x1E, 0x1E, 0x22}
	colDim    = rgb{0x58, 0x58, 0x58} // legend of an unlit lamp
	colDimBox = rgb{0x2C, 0x2C, 0x2C} // outline of an unlit lamp
)

const (
	vSize = 1000.0
	vC    = vSize / 2
)

type drawer func(c *canvas, f bmsdata.Flight, t time.Time)

var drawers = map[string]drawer{
	"adi":      drawADI,
	"hsi":      drawHSI,
	"asi":      drawASI,
	"alt":      drawALT,
	"vvi":      drawVVI,
	"aoa":      drawAOA,
	"rpm":      drawRPM,
	"ftit":     drawFTIT,
	"noz":      drawNOZ,
	"oil":      drawOIL,
	"fuelqty":  drawFuelQty,
	"fuelflow": drawFuelFlow,
	"sai":      drawSAI,
	"epu":      drawEPU,
	"hyd":      drawHYD,
	"clock":    drawClock,
	"compass":  drawCompass,
	"caution":  drawCaution,
	"warn":     drawWarn,
	"gear":     drawGear,
	"aoaidx":   drawAOAIdx,
	"arnws":    drawARNWS,
}

// independent lists the instruments that do not depend on the aircraft
// power: the wet compass and the clock keep their reading (and their
// brightness) when the main power is off.
var independent = map[string]bool{"clock": true, "compass": true}

var pool = sync.Pool{New: func() any { return newCanvas() }}

// rest is the flight data of an unpowered aircraft: every needle at its
// stop. The barometric setting is a mechanical setting and stays.
func rest(f bmsdata.Flight) bmsdata.Flight {
	return bmsdata.Flight{AltSetting: f.AltSetting, AltHPa: f.AltHPa}
}

// Draw clears dst to black and draws instrument id in the largest square
// centred in dst. An unknown id gives black and a "?". With f.Power false
// the instrument is drawn at rest (needles at their stop, flags shown on the
// ADI and HSI), slightly dimmed: it stays visible, it is a mechanical gauge.
// t drives nothing but optional flag animation; the result is deterministic
// for a given input.
func Draw(dst *image.RGBA, id string, f bmsdata.Flight, t time.Time, o Options) {
	b := dst.Rect
	for y := b.Min.Y; y < b.Max.Y; y++ {
		row := dst.Pix[(y-b.Min.Y)*dst.Stride : (y-b.Min.Y)*dst.Stride+b.Dx()*4]
		for i := 0; i < len(row); i += 4 {
			row[i], row[i+1], row[i+2], row[i+3] = 0, 0, 0, 255
		}
	}
	if b.Empty() {
		return
	}
	br := o.Brightness
	if br <= 0 || br > 1 {
		br = 1
	}
	if !f.Power && !independent[id] {
		f = rest(f)
		br *= 0.85
	}
	side := float64(min(b.Dx(), b.Dy()))
	ox := float64(b.Min.X) + (float64(b.Dx())-side)/2
	oy := float64(b.Min.Y) + (float64(b.Dy())-side)/2
	c := pool.Get().(*canvas)
	defer func() { c.img = nil; pool.Put(c) }()
	c.reset(dst, ox, oy, side/vSize, br)
	d, ok := drawers[id]
	if !ok {
		c.text("?", vC, vC, 400, colWhite)
		return
	}
	d(c, f, t)
}
