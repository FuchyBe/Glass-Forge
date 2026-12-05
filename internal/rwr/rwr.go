// Package rwr draws the F-16 RWR scope (Azimuth Indicator) into an
// *image.RGBA, pure Go: black background, green phosphor strokes, the
// threat symbols placed by bearing and lethality.
//
// Symbology and layout reproduce BMS Glass (FuchyBe/BMS-CPD)
// web/app/js/rwrscope.js (drawRwrScope), in the same 1000 x 1000 virtual
// units as its standalone RWR window (rwrview.js).
package rwr

import (
	"image"
	"math"
	"regexp"
	"strings"
	"time"

	"glassforge/internal/bmsdata"
)

// Options of the drawing.
type Options struct {
	Style      string  // "f16" (default, the only style for now)
	Brightness float64 // 0..1; <= 0 means 1 (full)
	// AlertColors: missile activity in yellow and launches in red, as the
	// BMS Glass CPD page; false (default) keeps everything phosphor green
	// like the real scope.
	AlertColors bool
	// SymbolScale: size of the threat symbols (BMS Glass "symbol size"),
	// <= 0 means 1.
	SymbolScale float64
}

// Colours of BMS Glass (rwrscope.js RWR_COLORS).
var (
	colGreen  = rgb{0x00, 0xff, 0x66}
	colSpike  = rgb{0xff, 0xe1, 0x4d}
	colLaunch = rgb{0xff, 0x3b, 0x3b}
)

// Scope geometry, virtual units (1000 x 1000 square, centre 500, 500).
const (
	vSize = 1000.0
	vC    = vSize / 2
	vR    = 448.0 // outer ring; the 90° ticks reach 472
)

// blinkOn: 250 ms on / 250 ms off, as rwrscope.js ((now / 250 | 0) % 2 === 0).
func blinkOn(t time.Time) bool { return (t.UnixMilli()/250)%2 == 0 }

func scaled(c rgb, k float64) rgb { return rgb{c[0] * k, c[1] * k, c[2] * k} }

var leadingHats = regexp.MustCompile(`^\^+`)

// Draw clears dst to black and, when r.Power is set, draws the scope in
// the largest square centred in dst. t drives the blinking (launch, new
// guy).
func Draw(dst *image.RGBA, r bmsdata.RWR, t time.Time, o Options) {
	b := dst.Rect
	for y := b.Min.Y; y < b.Max.Y; y++ {
		row := dst.Pix[(y-b.Min.Y)*dst.Stride : (y-b.Min.Y)*dst.Stride+b.Dx()*4]
		for i := 0; i < len(row); i += 4 {
			row[i], row[i+1], row[i+2], row[i+3] = 0, 0, 0, 255
		}
	}
	if !r.Power || b.Empty() {
		return
	}
	side := math.Min(float64(b.Dx()), float64(b.Dy()))
	k := side / vSize
	cv := &canvas{
		img:       dst,
		scale:     k,
		ox:        float64(b.Min.X) + (float64(b.Dx())-side)/2,
		oy:        float64(b.Min.Y) + (float64(b.Dy())-side)/2,
		glow:      math.Max(1, 3*k),
		glowLevel: 0.22,
	}
	br := o.Brightness
	if br <= 0 || br > 1 {
		br = 1
	}
	green := scaled(colGreen, br)
	ring2 := scaled(colGreen, 0.6*br)
	spike, launch := green, green
	if o.AlertColors {
		spike, launch = scaled(colSpike, br), scaled(colLaunch, br)
	}
	blink := blinkOn(t)
	cx, cy, R := vC, vC, vR

	// scope rings: outer, 2/3, dashed 1/3
	cv.circle(cx, cy, R, 2.5, green, 0, 0)
	cv.circle(cx, cy, R*0.66, 2, ring2, 0, 0)
	cv.circle(cx, cy, R*0.33, 2, ring2, 6, 8)
	// 30° ticks outside the outer ring, longer at the cardinal points
	for a := 0; a < 360; a += 30 {
		s, c := math.Sin(float64(a)*math.Pi/180), -math.Cos(float64(a)*math.Pi/180)
		l := 14.0
		if a%90 == 0 {
			l = 24
		}
		cv.line(cx+s*R, cy+c*R, cx+s*(R+l), cy+c*(R+l), 3, green)
	}
	// centre aircraft reference
	cv.line(cx-18, cy, cx+18, cy, 3, green)
	cv.line(cx, cy-12, cx, cy+16, 3, green)
	cv.line(cx-7, cy+14, cx+7, cy+14, 3, green)

	sk := o.SymbolScale
	if sk <= 0 {
		sk = 1
	}
	for _, c := range r.Contacts {
		drawContact(cv, c, cx, cy, R, sk, blink, green, spike, launch)
	}
}

// radius of a contact: higher lethality = nearer the centre, the most
// lethal ones inside the inner ring (rwrscope.js).
func radius(leth, R float64) float64 {
	leth = math.Max(0, math.Min(1, leth))
	if leth >= 0.9 {
		return R * (0.22 + (1-leth)*1.0)
	}
	return R * (0.92 - leth*0.6)
}

func drawContact(cv *canvas, c bmsdata.Contact, cx, cy, R, k float64, blink bool, green, spike, launch rgb) {
	r := radius(c.Lethality, R)
	a := c.Bearing * math.Pi / 180
	x, y := cx+math.Sin(a)*r, cy-math.Cos(a)*r
	col := green
	switch {
	case c.Launch:
		col = launch
	case c.Missile:
		col = spike
	}
	// label convention: leading "^" = airborne hat, "^^" = advanced
	// interceptor, "SHIP" = naval symbol
	raw := c.Label
	if raw == "" {
		raw = "U"
	}
	air := strings.HasPrefix(raw, "^")
	adv := strings.HasPrefix(raw, "^^")
	ship := strings.EqualFold(raw, "SHIP")
	label := ""
	if !ship {
		label = leadingHats.ReplaceAllString(raw, "")
		if rs := []rune(label); len(rs) > 4 {
			label = string(rs[:4])
		}
	}
	const w = 3.0
	if label != "" {
		// cap height of a bold 32 px (26 px for 3-4 characters) font
		h, tw := 23.0, 3.6
		if len([]rune(label)) > 2 {
			h, tw = 19, 3.2
		}
		cv.text(label, x, y, h*k, tw, col)
	}
	if air { // airborne hat above the label (bare "^": hat alone)
		hy := y + 4*k
		if label != "" {
			hy = y - 18*k
		}
		cv.poly([]float64{x - 18*k, hy, x - 9*k, hy - 10*k, x + 9*k, hy - 10*k, x + 18*k, hy}, false, w, col)
		if adv {
			cv.line(x-12*k, hy-16*k, x+12*k, hy-16*k, w, col)
		}
	}
	if ship { // boat hull and mast
		cv.poly([]float64{x - 20*k, y - 4*k, x + 20*k, y - 4*k, x + 12*k, y + 8*k, x - 12*k, y + 8*k}, true, w, col)
		cv.line(x, y-4*k, x, y-18*k, w, col)
	}
	if c.Selected { // priority / selected: diamond
		d := 36 * k
		cv.poly([]float64{x, y - d, x + d, y, x, y + d, x - d, y}, true, w, col)
	}
	if c.New && blink { // new guy: flashing chevron under the symbol
		cv.poly([]float64{x - 20*k, y + 22*k, x, y + 32*k, x + 20*k, y + 22*k}, false, w, col)
	}
	if c.Missile || c.Launch { // missile: circle, flashing on launch
		if !c.Launch || blink {
			cv.circle(x, y, 30*k, w, col, 0, 0)
		}
	}
}
