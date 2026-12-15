package gauges

// F-16 instruments added after the first set (internal/gauges): standby
// attitude indicator (SAI), EPU fuel, hydraulic pressures, clock, standby
// magnetic compass, CAUTION panel, eyebrow warnings and landing gear lights.
// Lamp names are the keys of bmsdata.Flight.Lights (bits adapted from BMS
// Glass, FuchyBe/BMS-CPD, internal/bms/layout.go).

import (
	"fmt"
	"math"
	"strings"
	"time"

	"glassforge/internal/bmsdata"
)

// ------------------------------------------------------------------ SAI

const (
	saiR     = 372.0 // attitude ball
	saiK     = 7.0   // virtual units per degree of pitch
	saiScale = 448.0 // radius of the fixed bank scale
)

func drawSAI(c *canvas, f bmsdata.Flight, _ time.Time) {
	pitch := clamp(f.Pitch, -90, 90)
	rot, down := -f.Roll, pitch*saiK

	c.fillCircle(vC, vC, saiR, colSky)
	c.clipCircle(vC, vC, saiR)
	c.push()
	c.translate(vC, vC)
	c.rotate(rot)
	c.translate(0, down)
	c.fillRect(-1600, 0, 1600, 1600, colGround)
	c.line(-1600, 0, 1600, 0, 8, colWhite)
	for p := -90; p <= 90; p += 5 {
		if p == 0 {
			continue
		}
		y := -float64(p) * saiK
		if math.Abs(y+down) > saiR+30 {
			continue
		}
		if p%10 == 0 {
			c.line(-95, y, 95, y, 6, colWhite)
		} else {
			c.line(-45, y, 45, y, 5, colWhite)
		}
	}
	c.pop()
	c.clearClip()
	c.ring(vC, vC, saiR, saiR+9, colWhite)

	// fixed aircraft symbol
	c.polyline([]float64{vC - 230, vC, vC - 85, vC, vC - 85, vC + 38}, false, 17, colOrange)
	c.polyline([]float64{vC + 230, vC, vC + 85, vC, vC + 85, vC + 38}, false, 17, colOrange)
	c.fillCircle(vC, vC, 15, colOrange)

	// bank scale (fixed) and roll pointer (turns with the ball)
	c.fillPoly([]float64{vC - 26, vC - saiScale, vC + 26, vC - saiScale, vC, vC - saiScale + 54}, colWhite)
	for _, a := range []float64{10, 20, 30, 45, 60, 90} {
		l, w := 30.0, 8.0
		if a >= 30 {
			l, w = 54, 10
		}
		for _, s := range []float64{-1, 1} {
			x0, y0 := polar(vC, vC, saiScale, s*a)
			x1, y1 := polar(vC, vC, saiScale-l, s*a)
			c.line(x0, y0, x1, y1, w, colWhite)
		}
	}
	c.push()
	c.translate(vC, vC)
	c.rotate(-f.Roll)
	c.fillPoly([]float64{-24, -(saiR + 4), 24, -(saiR + 4), 0, -(saiR + 52)}, colOrange)
	c.pop()

	if f.Flags["BUPADIOff"] || !f.Power {
		c.flag(130, 110, 190, 78, "OFF")
	}
}

// ------------------------------------------------------------------ EPU

var epuDial = &dialSpec{a0: -105, a1: 105, v0: 0, v1: 100, lh: 42,
	ticks: linearTicks(0, 100, 5, 10, 20, itoaLabel(1))}

func drawEPU(c *canvas, f bmsdata.Flight, _ time.Time) {
	d := epuDial
	// red zone under 10 %
	c.sector(vC, vC, 470, 492, d.angle(0), d.angle(10), colRed)
	c.simpleDial(d, clamp(f.EPUFuel, 0, 100), "EPU", "FUEL %", 600, 675)
	if f.Lights["EPUOn"] {
		c.fillRect(vC-170, 770, vC+170, 850, colGreen)
		c.text("EPU RUN", vC, 811, 44, colBlack)
	}
}

// ------------------------------------------------------------------ HYD

var hydDial = &dialSpec{a0: -135, a1: 135, v0: 0, v1: 4000, lh: 62,
	ticks: linearTicks(0, 4000, 250, 1000, 1000, itoaLabel(1000))}

// hydSub draws one of the two small dials (virtual 1000 unit dial scaled by
// s around (cx, cy)).
func (c *canvas) hydSub(cx, cy, s, v float64, letter string) {
	c.push()
	c.translate(cx-vC*s, cy-vC*s)
	c.scale(s)
	c.face(hydDial)
	// low pressure zone, under 1000 psi
	c.sector(vC, vC, 470, 492, hydDial.angle(0), hydDial.angle(1000), colRed)
	c.text(letter, vC, 690, 150, colWhite)
	c.needle(vC, vC, hydDial.angle(v), rNeedle, 70, 40, 14, colWhite)
	c.hub(vC, vC)
	c.pop()
}

func drawHYD(c *canvas, f bmsdata.Flight, _ time.Time) {
	c.text("HYD PRESS", vC, 175, 84, colWhite)
	c.text("PSI x1000", vC, 282, 46, colWhite)
	c.hydSub(262, 600, 0.46, clamp(f.HydA, 0, 4000), "A")
	c.hydSub(738, 600, 0.46, clamp(f.HydB, 0, 4000), "B")
}

// ---------------------------------------------------------------- clock

var clockDial = &dialSpec{a0: 0, a1: 360, v0: 0, v1: 60, lh: 64,
	ticks: linearTicks(0, 59, 1, 5, 5, func(v float64) string {
		h := int(math.Round(v / 5))
		if h == 0 {
			h = 12
		}
		return fmt.Sprint(h)
	})}

// clockAngles returns the clock angle (degrees) of the hour, minute and
// second hands for a time of day in seconds.
func clockAngles(sec float64) (h, m, s float64) {
	if !finite(sec) {
		sec = 0
	}
	sec = math.Mod(math.Mod(sec, 86400)+86400, 86400)
	return math.Mod(sec/3600, 12) * 30, math.Mod(sec/60, 60) * 6, math.Mod(sec, 60) * 6
}

func drawClock(c *canvas, f bmsdata.Flight, _ time.Time) {
	ha, ma, sa := clockAngles(f.SimTime)
	c.face(clockDial)
	c.needle(vC, vC, ha, 230, 40, 46, 30, colWhite)
	c.needle(vC, vC, ma, 372, 50, 34, 16, colWhite)
	c.hub(vC, vC)
	x0, y0 := polar(vC, vC, -95, sa)
	x1, y1 := polar(vC, vC, 410, sa)
	c.line(x0, y0, x1, y1, 10, colOrange)
	c.fillCircle(vC, vC, 22, colOrange)
	c.fillCircle(vC, vC, 8, colBlack)
}

// -------------------------------------------------------------- compass

// colCard is the card of the compass, a little lighter than the black face.
var colCard = rgb{0x26, 0x28, 0x30}

const (
	cmpX0, cmpX1 = 90.0, 910.0
	cmpY0, cmpY1 = 390.0, 610.0
	cmpPPD       = 11.0 // virtual units per degree of the card
)

var cmpLabels = map[int]string{0: "N", 30: "3", 60: "6", 90: "E", 120: "12", 150: "15",
	180: "S", 210: "21", 240: "24", 270: "W", 300: "30", 330: "33"}

// compassX is the x of card angle a (degrees) when the heading is hdg:
// the card slides to the left when the heading increases.
func compassX(a, hdg float64) float64 { return vC + (a-hdg)*cmpPPD }

func drawCompass(c *canvas, f bmsdata.Flight, _ time.Time) {
	hdg := f.Heading
	if !finite(hdg) {
		hdg = 0
	}
	hdg = math.Mod(math.Mod(hdg, 360)+360, 360)
	half := (cmpX1 - cmpX0) / 2 / cmpPPD
	c.text("COMPASS", vC, 175, 84, colWhite)
	c.text("STANDBY MAGNETIC", vC, 262, 40, colGrey)

	c.fillRect(cmpX0, cmpY0, cmpX1, cmpY1, colCard)
	c.clipRect(cmpX0, cmpY0, cmpX1, cmpY1)
	lo := int(math.Floor((hdg-half)/5)) * 5
	for a := lo; float64(a) <= hdg+half+5; a += 5 {
		n := ((a % 360) + 360) % 360
		x := compassX(float64(a), hdg)
		switch {
		case n%30 == 0:
			c.line(x, cmpY0, x, cmpY0+58, 10, colWhite)
			s := cmpLabels[n]
			c.text(s, x, cmpY0+135, 84, colWhite)
		case n%10 == 0:
			c.line(x, cmpY0, x, cmpY0+40, 8, colWhite)
		default:
			c.line(x, cmpY0, x, cmpY0+24, 6, colWhite)
		}
	}
	// the card curves away at both ends of the window
	for i := 0; i < 8; i++ {
		w := 30.0 * float64(i)
		c.alpha = 0.13
		c.fillRect(cmpX0, cmpY0, cmpX0+240-w, cmpY1, colBlack)
		c.fillRect(cmpX1-240+w, cmpY0, cmpX1, cmpY1, colBlack)
	}
	c.alpha = 1
	c.clearClip()
	c.frame(cmpX0, cmpY0, cmpX1, cmpY1, 12, colWhite)
	// lubber line and index
	c.line(vC, cmpY0-6, vC, cmpY1+6, 8, colOrange)
	c.fillPoly([]float64{vC - 28, cmpY0 - 60, vC + 28, cmpY0 - 60, vC, cmpY0 - 12}, colOrange)
	c.window(vC, 760, 250, 100, digits(int(math.Round(hdg))%360, 3), 66)
	c.text("MAG HDG", vC, 850, 36, colGrey)
}

// ----------------------------------------------------------------- lamps

// lampCell draws one lamp in the box: lit = colour fill with the legend in
// ink, unlit = dark outline and dark grey legend. Two-line legends use "\n".
func (c *canvas) lampCell(x0, y0, x1, y1 float64, label string, h float64, on bool, col, ink rgb) {
	lines := strings.Split(label, "\n")
	cy := (y0 + y1) / 2
	cx := (x0 + x1) / 2
	if on {
		c.fillRect(x0, y0, x1, y1, col)
	} else {
		c.frame(x0, y0, x1, y1, 5, colDimBox)
	}
	tc := colDim
	if on {
		tc = ink
	}
	gap := h * 1.6
	top := cy - gap*float64(len(lines)-1)/2
	for i, l := range lines {
		c.text(l, cx, top+float64(i)*gap, h, tc)
	}
}

// fitText returns the cap height at which the widest line of the labels
// fits in w (virtual units), at most hmax.
func fitText(labels []string, w, hmax float64) float64 {
	n := 1
	for _, l := range labels {
		for _, s := range strings.Split(l, "\n") {
			n = max(n, len([]rune(s)))
		}
	}
	return math.Min(hmax, w*6/float64(6*n-2))
}

// lampSpec is one lamp of a panel: the key of Flight.Lights, the legend
// and the colour when lit.
type lampSpec struct {
	key, label string
	col, ink   rgb
}

func amberLamp(key, label string) lampSpec { return lampSpec{key, label, colAmber, colBlack} }
func redLamp(key, label string) lampSpec   { return lampSpec{key, label, colRed, colWhite} }

// CAUTION panel: 4 columns x 7 rows (the last cell stays empty), keys of
// bmsdata.Flight.Lights. NUCLEAR and EEC are not exported by BMS: they
// never light.
var cautionLamps = []lampSpec{
	amberLamp("FltControlSys", "FLCS\nFAULT"), amberLamp("EngineFault", "ENGINE\nFAULT"),
	amberLamp("Avionics", "AVIONICS\nFAULT"), amberLamp("SeatArm", "SEAT NOT\nARMED"),
	amberLamp("ElecFault", "ELEC\nSYS"), amberLamp("SEC", "SEC"),
	amberLamp("EquipHot", "EQUIP\nHOT"), amberLamp("NWSFail", "NWS\nFAIL"),
	amberLamp("ProbeHeat", "PROBE\nHEAT"), amberLamp("FuelOilHot", "FUEL/OIL\nHOT"),
	amberLamp("RadarAlt", "RADAR\nALT"), amberLamp("AntiSkid", "ANTI\nSKID"),
	amberLamp("CADC", "CADC"), amberLamp("InletIcing", "INLET\nICING"),
	amberLamp("IFF", "IFF"), amberLamp("Hook", "HOOK"),
	amberLamp("StoresConfig", "STORES\nCONFIG"), amberLamp("Overheat", "OVERHEAT"),
	amberLamp("Nuclear", "NUCLEAR"), amberLamp("OxyLow", "OXY\nLOW"),
	amberLamp("ATFNotEngaged", "ATF NOT\nENGAGED"), amberLamp("EEC", "EEC"),
	amberLamp("ECM", "ECM"), amberLamp("CabinPress", "CABIN\nPRESS"),
	amberLamp("FwdFuelLow", "FWD FUEL\nLOW"), amberLamp("BUC", "BUC"),
	amberLamp("AftFuelLow", "AFT FUEL\nLOW"),
}

const (
	cauCols, cauRows = 4, 7
	cauM, cauG       = 22.0, 10.0
)

// cautionRect is the box of lamp i of the CAUTION panel.
func cautionRect(i int) (x0, y0, x1, y1 float64) {
	cw := (vSize - 2*cauM - (cauCols-1)*cauG) / cauCols
	ch := (vSize - 2*cauM - (cauRows-1)*cauG) / cauRows
	col, row := i%cauCols, i/cauCols
	x0 = cauM + float64(col)*(cw+cauG)
	y0 = cauM + float64(row)*(ch+cauG)
	return x0, y0, x0 + cw, y0 + ch
}

func lampLabels(ls []lampSpec) []string {
	out := make([]string, len(ls))
	for i, l := range ls {
		out[i] = l.label
	}
	return out
}

var cautionH = func() float64 {
	x0, _, x1, _ := cautionRect(0)
	return fitText(lampLabels(cautionLamps), (x1-x0)*0.82, 40)
}()

func drawCaution(c *canvas, f bmsdata.Flight, _ time.Time) {
	for i, l := range cautionLamps {
		x0, y0, x1, y1 := cautionRect(i)
		c.lampCell(x0, y0, x1, y1, l.label, cautionH, f.Lights[l.key], l.col, l.ink)
	}
}

// Eyebrow and glareshield warnings: 2 columns x 5 rows.
var warnLamps = []lampSpec{
	amberLamp("MasterCaution", "MASTER\nCAUTION"), amberLamp("TF", "TF\nFAIL"),
	redLamp("EngFire", "ENG\nFIRE"), redLamp("Engine", "ENGINE"),
	redLamp("Hyd", "HYD/OIL\nPRESS"), redLamp("FLCS", "FLCS"),
	amberLamp("DbuWarn", "DBU\nON"), redLamp("TLConfig", "TO/LDG\nCONFIG"),
	redLamp("Canopy", "CANOPY"), redLamp("OxyBrow", "OXY\nLOW"),
}

const (
	warnM, warnG = 36.0, 18.0
	warnCols     = 2
	warnRows     = 5
)

// warnRect is the box of lamp i of the warnings panel.
func warnRect(i int) (x0, y0, x1, y1 float64) {
	cw := (vSize - 2*warnM - (warnCols-1)*warnG) / warnCols
	ch := (vSize - 2*warnM - (warnRows-1)*warnG) / warnRows
	col, row := i%warnCols, i/warnCols
	x0 = warnM + float64(col)*(cw+warnG)
	y0 = warnM + float64(row)*(ch+warnG)
	return x0, y0, x0 + cw, y0 + ch
}

var warnH = func() float64 {
	x0, _, x1, _ := warnRect(0)
	return fitText(lampLabels(warnLamps), (x1-x0)*0.8, 46)
}()

func drawWarn(c *canvas, f bmsdata.Flight, _ time.Time) {
	for i, l := range warnLamps {
		x0, y0, x1, y1 := warnRect(i)
		c.lampCell(x0, y0, x1, y1, l.label, warnH, f.Lights[l.key], l.col, l.ink)
	}
}

// ------------------------------------------------------------------ gear

// gearBoxes are the boxes of the gear panel: NOSE on top, LEFT and RIGHT
// below it, then the handle (red WHEELS light).
var gearBoxes = [4][4]float64{
	{350, 90, 650, 290},
	{110, 360, 410, 560},
	{590, 360, 890, 560},
	{270, 700, 730, 900},
}

func drawGear(c *canvas, f bmsdata.Flight, _ time.Time) {
	keys := [3]string{"NoseGearDown", "LeftGearDown", "RightGearDown"}
	names := [3]string{"NOSE", "LEFT", "RIGHT"}
	for i := 0; i < 3; i++ {
		b := gearBoxes[i]
		c.lampCell(b[0], b[1], b[2], b[3], names[i], 50, f.Lights[keys[i]], colGreen, colBlack)
	}
	b := gearBoxes[3]
	c.lampCell(b[0], b[1], b[2], b[3], "WHEELS", 56, f.Lights["GearHandle"], colRed, colWhite)
	c.text("LANDING GEAR", vC, 640, 40, colGrey)
}
