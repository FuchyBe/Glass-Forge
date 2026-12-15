package bmsdata

import "math"

// Flight is what the instruments of Glass Forge read: engine, fuel,
// attitude, HSI and air data. Units are the ones the gauges show.
//
// Adapted from BMS Glass (FuchyBe/BMS-CPD) internal/bms/decode.go
// ("--- ownship ---", "--- HSI ---" and "--- instruments ---" blocks), same
// units and sign conventions.
type Flight struct {
	// Engine (F-16: engine 1 only; F-15C: RPM2… from FlightData2).
	RPM                                        float64 // %
	FTIT                                       float64 // °C (BMS exports hundreds: 7.5 = 750)
	Nozzle                                     float64 // % open, 0..100
	OilPress                                   float64 // psi
	FuelFlow                                   float64 // lb/h
	RPM2, FTIT2, Nozzle2, OilPress2, FuelFlow2 float64
	HydA, HydB                                 float64 // psi (FlightData2)
	EPUFuel                                    float64 // %

	// Fuel, lb.
	FuelFwd, FuelAft float64 // F-16 FUEL QTY needles (FR / AL)
	FuelInt, FuelExt float64
	FuelTotal        float64 // totalizer (internal + external)

	// SimTime is the BMS clock, seconds of the day (FlightData2.currentTime,
	// 0 when the area is absent).
	SimTime float64

	// Attitude and air data.
	Pitch, Roll float64 // degrees, + = nose up / right wing down
	Heading     float64 // degrees magnetic as shown on the HSI
	KIAS, Mach  float64
	BaroAlt     float64 // ft
	AltSetting  float64 // 29.92 (inHg) or 1013 (hPa)
	AltHPa      bool
	VVI         float64 // ft/min
	AoA         float64 // degrees
	Beta        float64 // sideslip, degrees
	G           float64

	// ADI ILS bars, -1..1 (full scale), + = bar right / up (fly-to).
	ILSHor, ILSVer float64

	// HSI.
	DesiredCourse   float64 // degrees
	DesiredHeading  float64 // heading bug, degrees
	CourseDev       float64 // degrees, + = bar right of the arrow (fly-to)
	DevLimit        float64 // degrees at full deflection (0 = 10)
	BearingToBeacon float64 // degrees
	DistToBeacon    float64 // NM
	ToFrom          int     // 0 none, 1 TO, 2 FROM

	// Flags of the HSI and ADI (true = flag shown): "OFF" (HSI), "CRS",
	// "ILS", "INIT", "ADIOFF", "ADIAUX", "BUPADIOff" (standby attitude
	// indicator OFF), "GS", "LOC", "OM", "MM".
	Flags map[string]bool
	// Lights, true = lit, keyed by the BMS name (see lightTable): the caution
	// panel (FLCS FAULT, ENGINE FAULT…), the eyebrow warnings, the gear.
	Lights map[string]bool

	Power bool // main power on (battery or more)
}

const ftsToMin = 60

// HsiBits (FlightData.h).
const (
	hsiToTrue       = 0x01
	hsiIlsWarning   = 0x02
	hsiCourseWarn   = 0x04
	hsiInit         = 0x08
	hsiADIOff       = 0x20
	hsiADIAux       = 0x40
	hsiADIGS        = 0x80
	hsiADILOC       = 0x100
	hsiHSIOff       = 0x200
	hsiBUPADIOff    = 0x400
	hsiOuterMarker  = 0x4000
	hsiMiddleMarker = 0x8000
	hsiFromTrue     = 0x10000
)

// lightBit is one lamp: the bit it is in (word 1 = LightBits, 2 =
// LightBits2, 3 = LightBits3) and its name in Flight.Lights. Values from
// FlightData.h (BMS 4.37/4.38), adapted from BMS Glass (FuchyBe/BMS-CPD)
// internal/bms/layout.go.
type lightBit struct {
	name string
	word int
	bit  uint32
}

var lightTable = []lightBit{
	// LightBits
	{"MasterCaution", 1, 0x1},
	{"TF", 1, 0x2}, // TF FAIL
	{"OxyBrow", 1, 0x4},
	{"EquipHot", 1, 0x8},
	{"OnGround", 1, 0x10},
	{"EngFire", 1, 0x20},
	{"StoresConfig", 1, 0x40}, // CONFIG: STORES CONFIG caution
	{"Hyd", 1, 0x80},          // HYD / OIL PRESS
	{"FLCS", 1, 0x200},        // FLCS warning (eyebrow)
	{"Canopy", 1, 0x400},
	{"TLConfig", 1, 0x800}, // TO / LDG CONFIG
	{"FltControlSys", 1, 0x40000},
	{"EngineFault", 1, 0x100000},
	{"Overheat", 1, 0x200000},
	{"FuelLow", 1, 0x400000},
	{"Avionics", 1, 0x800000}, // AVIONICS FAULT
	{"RadarAlt", 1, 0x1000000},
	{"IFF", 1, 0x2000000},
	{"ECM", 1, 0x4000000},
	{"Hook", 1, 0x8000000},
	{"NWSFail", 1, 0x10000000},
	{"CabinPress", 1, 0x20000000},
	// LightBits2
	{"FwdFuelLow", 2, 0x40000},
	{"AftFuelLow", 2, 0x80000},
	{"EPUOn", 2, 0x100000},
	{"JFSOn", 2, 0x200000},
	{"SEC", 2, 0x400000},
	{"OxyLow", 2, 0x800000},
	{"ProbeHeat", 2, 0x1000000},
	{"SeatArm", 2, 0x2000000}, // SEAT NOT ARMED
	{"BUC", 2, 0x4000000},
	{"FuelOilHot", 2, 0x8000000},
	{"AntiSkid", 2, 0x10000000},
	{"GearHandle", 2, 0x40000000}, // red WHEELS light of the handle
	{"Engine", 2, 0x80000000},     // ENGINE warning (eyebrow)
	// LightBits3
	{"ElecFault", 3, 0x400}, // ELEC SYS
	{"DbuWarn", 3, 0x8000},  // DBU ON
	{"NoseGearDown", 3, 0x10000},
	{"LeftGearDown", 3, 0x20000},
	{"RightGearDown", 3, 0x40000},
	{"CADC", 3, 0x400000},
	{"ATFNotEngaged", 3, 0x10000000},
	{"InletIcing", 3, 0x20000000},
}

// LightNames lists the keys of Flight.Lights that decodeFlight sets.
func LightNames() []string {
	out := make([]string, len(lightTable))
	for i, l := range lightTable {
		out[i] = l.name
	}
	return out
}

// Not exported by BMS (no bit): the NUCLEAR and EEC cautions. They stay
// false in Flight.Lights.

const (
	lb3PowerOff = 0x200000
)

// FlightData offsets used here only (the others are in layout.go).
const (
	fdPitch        = 36
	fdRoll         = 40
	fdMach         = 48
	fdKIAS         = 52
	fdGs           = 60
	fdZ            = 8
	fdZDot         = 20
	fdAlpha        = 24
	fdBeta         = 28
	fdNozzlePos    = 68
	fdInternalFuel = 72
	fdExternalFuel = 76
	fdFuelFlow     = 80
	fdRPM          = 84
	fdFTIT         = 88
	fdEPUFuel      = 100
	fdOilPressure  = 104
	fdLightBits    = 108
	fdAdiIlsHor    = 152
	fdAdiIlsVer    = 156
	fdCourseDev    = 172
	fdDesiredCrs   = 176
	fdDistBeacon   = 180
	fdBrgBeacon    = 184
	fdCurHeading   = 188
	fdDesiredHdg   = 192
	fdDevLimit     = 196
	fdHsiBits      = 232
	fdFwd          = 1888
	fdAft          = 1892
)

// FlightData2 offsets used here only.
const (
	fd2NozzlePos2    = 0
	fd2RPM2          = 4
	fd2FTIT2         = 8
	fd2OilPressure2  = 12
	fd2AAUZ          = 20
	fd2AltCalReading = 28
	fd2AltBits       = 32
	fd2HydA          = 60
	fd2HydB          = 64
	fd2CurrentTime   = 68
	fd2FuelFlow2     = 80
	altCalTypeHg     = 0x01
)

func clamp(v, lo, hi float64) float64 { return math.Max(lo, math.Min(hi, v)) }

// decodeFlight reads the instruments from raw FlightData / FlightData2.
func decodeFlight(fd, fd2 []byte) (f Flight, ok bool) {
	if len(fd) < fdSize-4 {
		return Flight{}, false
	}
	hasFD2 := len(fd2) >= fd2VersionNum2+4 && i32(fd2, fd2VersionNum2) > 0
	lb := u32(fd, fdLightBits)
	lb2 := u32(fd, fdLightBits2)
	lb3 := u32(fd, fdLightBits3)
	hsi := u32(fd, fdHsiBits)

	f.RPM = f32(fd, fdRPM)
	f.FTIT = f32(fd, fdFTIT) * 100
	f.Nozzle = f32(fd, fdNozzlePos) * 100
	f.OilPress = f32(fd, fdOilPressure)
	f.FuelFlow = f32(fd, fdFuelFlow)
	f.EPUFuel = f32(fd, fdEPUFuel)
	f.FuelFwd = f32(fd, fdFwd)
	f.FuelAft = f32(fd, fdAft)
	f.FuelInt = f32(fd, fdInternalFuel)
	f.FuelExt = f32(fd, fdExternalFuel)
	f.FuelTotal = f.FuelInt + f.FuelExt

	f.Pitch = f32(fd, fdPitch) * radToDeg
	f.Roll = f32(fd, fdRoll) * radToDeg
	f.Heading = norm360(f32(fd, fdCurHeading))
	f.KIAS = f32(fd, fdKIAS)
	f.Mach = f32(fd, fdMach)
	f.BaroAlt = -f32(fd, fdZ)
	f.VVI = -f32(fd, fdZDot) * ftsToMin
	f.AoA = f32(fd, fdAlpha)
	f.Beta = f32(fd, fdBeta)
	f.G = f32(fd, fdGs)
	f.AltSetting = 29.92

	f.ILSHor = clamp(f32(fd, fdAdiIlsHor), -1.2, 1.2)
	f.ILSVer = clamp(f32(fd, fdAdiIlsVer), -1.2, 1.2)

	f.DesiredCourse = norm360(f32(fd, fdDesiredCrs))
	f.DesiredHeading = norm360(f32(fd, fdDesiredHdg))
	// BMS exports the deviation with the opposite sign to the display
	// (BMS Glass, report of 21/11): negate so + = bar right (fly-to).
	f.CourseDev = -f32(fd, fdCourseDev)
	f.DevLimit = f32(fd, fdDevLimit)
	f.BearingToBeacon = norm360(f32(fd, fdBrgBeacon))
	f.DistToBeacon = f32(fd, fdDistBeacon)
	switch {
	case hsi&hsiToTrue != 0:
		f.ToFrom = 1
	case hsi&hsiFromTrue != 0:
		f.ToFrom = 2
	}
	f.Flags = map[string]bool{
		"OFF":       hsi&hsiHSIOff != 0,
		"CRS":       hsi&hsiCourseWarn != 0,
		"ILS":       hsi&hsiIlsWarning != 0,
		"INIT":      hsi&hsiInit != 0,
		"ADIOFF":    hsi&hsiADIOff != 0,
		"ADIAUX":    hsi&hsiADIAux != 0,
		"BUPADIOff": hsi&hsiBUPADIOff != 0,
		"GS":        hsi&hsiADIGS != 0,
		"LOC":       hsi&hsiADILOC != 0,
		"OM":        hsi&hsiOuterMarker != 0,
		"MM":        hsi&hsiMiddleMarker != 0,
	}
	f.Lights = make(map[string]bool, len(lightTable))
	for _, l := range lightTable {
		w := lb
		switch l.word {
		case 2:
			w = lb2
		case 3:
			w = lb3
		}
		f.Lights[l.name] = w&l.bit != 0
	}
	f.Power = lb3&lb3PowerOff == 0 || (len(fd) >= fdMainPower+4 && i32(fd, fdMainPower) > 0)

	if hasFD2 {
		f.RPM2 = f32(fd2, fd2RPM2)
		f.FTIT2 = f32(fd2, fd2FTIT2) * 100
		f.Nozzle2 = f32(fd2, fd2NozzlePos2) * 100
		f.OilPress2 = f32(fd2, fd2OilPressure2)
		f.FuelFlow2 = f32(fd2, fd2FuelFlow2)
		f.HydA = f32(fd2, fd2HydA)
		f.HydB = f32(fd2, fd2HydB)
		// seconds of the day (BMS Glass decodeState: kept in 0..86399)
		if sec := int64(u32(fd2, fd2CurrentTime)); sec >= 0 && sec < 86400*2 {
			f.SimTime = float64(sec % 86400)
		}
		f.BaroAlt = -f32(fd2, fd2AAUZ)
		cal := float64(i32(fd2, fd2AltCalReading))
		if u32(fd2, fd2AltBits)&altCalTypeHg != 0 {
			f.AltSetting = cal / 100
		} else if cal > 0 {
			f.AltSetting, f.AltHPa = cal, true
		}
	}
	return f, true
}
