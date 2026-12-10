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
	putU32(fd, fdLightBits, lbFuelLow)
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
