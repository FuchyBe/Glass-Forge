package bmsdata

import (
	"math"
	"testing"
	"time"
)

func near(a, b float64) bool { return math.Abs(a-b) < 1e-3 }

func TestDecodeFlight(t *testing.T) {
	fd := make([]byte, fdSize)
	putF32(fd, fdRPM, 92.5)
	putF32(fd, fdFTIT, 7.5)
	putF32(fd, fdNozzlePos, 0.2)
	putF32(fd, fdOilPressure, 41)
	putF32(fd, fdFuelFlow, 4200)
	putF32(fd, fdFwd, 3000)
	putF32(fd, fdAft, 3200)
	putF32(fd, fdInternalFuel, 6200)
	putF32(fd, fdExternalFuel, 2000)
	putF32(fd, fdPitch, 10*math.Pi/180)
	putF32(fd, fdRoll, -20*math.Pi/180)
	putF32(fd, fdCurHeading, 365)
	putF32(fd, fdZDot, -50) // climbing 50 ft/s
	putF32(fd, fdCourseDev, 3)
	putF32(fd, fdDesiredCrs, 270)
	putF32(fd, fdDistBeacon, 12.5)
	putU32(fd, fdHsiBits, hsiFromTrue|hsiADIGS)
	putU32(fd, fdLightBits, 0x400000) // FuelLow
	fd2 := synthFD2(true)
	putF32(fd2, fd2AAUZ, -15000)
	putU32(fd2, fd2AltCalReading, 2992)
	putU32(fd2, fd2AltBits, altCalTypeHg)

	f, ok := decodeFlight(fd, fd2)
	if !ok {
		t.Fatal("not ok")
	}
	for _, c := range []struct {
		name      string
		got, want float64
	}{
		{"RPM", f.RPM, 92.5}, {"FTIT", f.FTIT, 750}, {"Nozzle", f.Nozzle, 20}, {"Oil", f.OilPress, 41},
		{"FF", f.FuelFlow, 4200}, {"Fwd", f.FuelFwd, 3000}, {"Aft", f.FuelAft, 3200}, {"Total", f.FuelTotal, 8200},
		{"Pitch", f.Pitch, 10}, {"Roll", f.Roll, -20}, {"Hdg", f.Heading, 5}, {"VVI", f.VVI, 3000},
		{"CDI", f.CourseDev, -3}, {"Crs", f.DesiredCourse, 270}, {"Dist", f.DistToBeacon, 12.5},
		{"Alt", f.BaroAlt, 15000}, {"AltSet", f.AltSetting, 29.92},
	} {
		if !near(c.got, c.want) {
			t.Errorf("%s = %v, want %v", c.name, c.got, c.want)
		}
	}
	if f.ToFrom != 2 || !f.Flags["GS"] || f.Flags["LOC"] || !f.Lights["FuelLow"] || f.AltHPa || !f.Power {
		t.Errorf("flags: tofrom=%d flags=%v lights=%v hpa=%v power=%v", f.ToFrom, f.Flags, f.Lights, f.AltHPa, f.Power)
	}
	if _, ok := decodeFlight(fd[:100], nil); ok {
		t.Error("short buffer accepted")
	}
}

func TestSimFlightMoves(t *testing.T) {
	t0 := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	a, b := simAt(t0).Flight, simAt(t0.Add(7*time.Second)).Flight
	if a.RPM < 60 || a.RPM > 100 || a.FuelTotal <= 0 || !a.Power {
		t.Fatalf("sim flight: %+v", a)
	}
	if a.Heading == b.Heading || a.Roll == b.Roll {
		t.Error("sim flight does not move")
	}
}

// lightWord returns the bit of a named lamp.
func lightBitOf(t *testing.T, name string) lightBit {
	t.Helper()
	for _, l := range lightTable {
		if l.name == name {
			return l
		}
	}
	t.Fatalf("no lamp %q", name)
	return lightBit{}
}

func TestDecodeFlightLights(t *testing.T) {
	// every lamp alone: only that lamp is lit, in the right word
	for _, l := range lightTable {
		fd := make([]byte, fdSize)
		switch l.word {
		case 1:
			putU32(fd, fdLightBits, l.bit)
		case 2:
			putU32(fd, fdLightBits2, l.bit)
		case 3:
			putU32(fd, fdLightBits3, l.bit)
		}
		f, ok := decodeFlight(fd, nil)
		if !ok {
			t.Fatal("not ok")
		}
		for n, v := range f.Lights {
			if v != (n == l.name) {
				t.Errorf("lamp %s alone: %s = %v", l.name, n, v)
			}
		}
	}
	// bits taken from FlightData.h
	for _, c := range []struct {
		name string
		word int
		bit  uint32
	}{
		{"EngineFault", 1, 0x100000}, {"Avionics", 1, 0x800000}, {"SeatArm", 2, 0x2000000}, {"ElecFault", 3, 0x400},
		{"ATFNotEngaged", 3, 0x10000000}, {"InletIcing", 3, 0x20000000}, {"CADC", 3, 0x400000},
		{"GearHandle", 2, 0x40000000}, {"Engine", 2, 0x80000000}, {"DbuWarn", 3, 0x8000},
	} {
		if l := lightBitOf(t, c.name); l.word != c.word || l.bit != c.bit {
			t.Errorf("%s = word %d bit %#x, want word %d bit %#x", c.name, l.word, l.bit, c.word, c.bit)
		}
	}
	// the NUCLEAR and EEC cautions have no BMS bit
	f, _ := decodeFlight(make([]byte, fdSize), nil)
	for _, n := range []string{"Nuclear", "EEC"} {
		if f.Lights[n] {
			t.Errorf("%s lit", n)
		}
	}
}

func TestDecodeFlightNewFields(t *testing.T) {
	fd := make([]byte, fdSize)
	putU32(fd, fdHsiBits, hsiBUPADIOff)
	putF32(fd, fdEPUFuel, 83.5)
	fd2 := synthFD2(true)
	putF32(fd2, fd2HydA, 3050)
	putF32(fd2, fd2HydB, 1200)
	putU32(fd2, fd2CurrentTime, 13*3600+45*60+30)
	f, ok := decodeFlight(fd, fd2)
	if !ok {
		t.Fatal("not ok")
	}
	if !near(f.EPUFuel, 83.5) || !near(f.HydA, 3050) || !near(f.HydB, 1200) || f.SimTime != 13*3600+45*60+30 {
		t.Errorf("epu %v hyd %v/%v time %v", f.EPUFuel, f.HydA, f.HydB, f.SimTime)
	}
	if !f.Flags["BUPADIOff"] || f.Flags["ADIOFF"] {
		t.Errorf("flags %v", f.Flags)
	}
	// without FlightData2 the clock stays at 0; a time beyond two days is refused
	if f, _ := decodeFlight(fd, nil); f.SimTime != 0 {
		t.Errorf("time without FlightData2: %v", f.SimTime)
	}
	putU32(fd2, fd2CurrentTime, 86400*3)
	if f, _ := decodeFlight(fd, fd2); f.SimTime != 0 {
		t.Errorf("absurd time: %v", f.SimTime)
	}
	putU32(fd2, fd2CurrentTime, 86400+60) // past midnight wraps
	if f, _ := decodeFlight(fd, fd2); f.SimTime != 60 {
		t.Errorf("wrap: %v", f.SimTime)
	}
}

func TestSimFlightNewGauges(t *testing.T) {
	t0 := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	lit := map[string]bool{}
	var epuMin, epuMax, hydMin = 1e9, -1.0, 1e9
	var times = map[float64]bool{}
	for s := 0; s < 60; s++ {
		f := simAt(t0.Add(time.Duration(s) * time.Second)).Flight
		for n, v := range f.Lights {
			if v {
				lit[n] = true
			}
		}
		epuMin, epuMax = math.Min(epuMin, f.EPUFuel), math.Max(epuMax, f.EPUFuel)
		hydMin = math.Min(hydMin, f.HydB)
		times[f.SimTime] = true
	}
	for _, l := range lightTable {
		if l.name == "OnGround" || l.name == "FuelLow" { // not in the first minute
			continue
		}
		if !lit[l.name] {
			t.Errorf("lamp %s never lit in a minute of the demo", l.name)
		}
	}
	if epuMax-epuMin < 30 || hydMin > 2000 || len(times) < 59 {
		t.Errorf("epu %v..%v hydB min %v clock steps %d", epuMin, epuMax, hydMin, len(times))
	}
}
