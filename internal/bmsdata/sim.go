package bmsdata

import (
	"math"
	"time"
)

// Sim returns a demo source: RWR powered, six contacts drifting slowly
// around the scope (search radars, SA-6, SA-10 marked New, SA-15, an
// airborne MiG-29), the SA-6 guiding a missile with a launch for 2.5 s
// every 5 s, and a gentle demo flight for the instruments. Deterministic: the picture depends only on the time.
func Sim() Source { return simSource{} }

type simSource struct{}

func (simSource) Get() Snapshot { return simAt(time.Now()) }
func (simSource) Close()        {}

type simContact struct {
	sym       int
	brg0, dps float64 // bearing at t=0 (deg) and drift (deg/s, + = clockwise)
	leth      float64
	lethAmp   float64
	new       bool
	missile   bool
}

var simContacts = []simContact{
	{sym: 17, brg0: 20, dps: 1.5, leth: 0.15, lethAmp: 0.05},                 // S: search radar
	{sym: 17, brg0: 235, dps: -1.0, leth: 0.10, lethAmp: 0.04},               // S
	{sym: 11, brg0: 300, dps: 0.8, leth: 0.80, lethAmp: 0.04, missile: true}, // 6: SA-6, guiding
	{sym: 14, brg0: 140, dps: -0.6, leth: 0.55, lethAmp: 0.08, new: true},    // 10: SA-10, new guy
	{sym: 20, brg0: 95, dps: 1.2, leth: 0.40, lethAmp: 0.10},                 // 15: SA-15
	{sym: 46, brg0: 60, dps: -2.0, leth: 0.65, lethAmp: 0.15},                // ^29: MiG-29
}

func simAt(t time.Time) Snapshot {
	sec := float64(t.UnixNano()%int64(24*time.Hour)) / 1e9
	launch := math.Mod(sec, 5) < 2.5
	r := RWR{Power: true, Contacts: make([]Contact, 0, len(simContacts))}
	best, bestL := -1, -1.0
	for i, c := range simContacts {
		l := c.leth + c.lethAmp*math.Sin(sec*2*math.Pi/40+float64(i))
		k := Contact{
			Label:     RWRLabel(c.sym),
			Symbol:    c.sym,
			Bearing:   norm360(c.brg0 + c.dps*sec),
			Lethality: l,
			Missile:   c.missile,
			Launch:    c.missile && launch,
			New:       c.new,
		}
		if l > bestL {
			best, bestL = i, l
		}
		r.Contacts = append(r.Contacts, k)
	}
	r.Contacts[best].Selected = true
	r.Lights = map[string]bool{"AuxPwr": true, "Launch": launch, "PriMode": false, "Handoff": false}
	return Snapshot{Running: true, RWR: r, Flight: simFlight(sec), Time: t}
}

// simFlight: a gentle demo flight (deterministic, depends on the time
// only). A 60 s cycle of turns and climbs, the engine following the
// throttle, fuel going down, an ILS approach every other minute.
func simFlight(sec float64) Flight {
	ph := sec * 2 * math.Pi / 60
	thr := 0.5 + 0.5*math.Sin(ph/2) // 0..1 throttle
	f := Flight{
		RPM:      70 + 30*thr,
		FTIT:     500 + 300*thr,
		Nozzle:   math.Max(0, 100*(thr-0.85)/0.15),
		OilPress: 30 + 15*thr,
		FuelFlow: 2500 + 9000*thr*thr,
		EPUFuel:  100 - 45*(0.5+0.5*math.Sin(ph/2-math.Pi/2)), // 100 -> 55 -> 100 %
		HydA:     3000 + 120*math.Sin(ph*3),
		HydB:     3000 - 1700*math.Max(0, math.Sin(ph*1.2)), // dips every 50 s
		SimTime:  math.Mod(10*3600+8*60+sec, 86400),
		Pitch:    8 * math.Sin(ph),
		Roll:     30 * math.Sin(ph*1.5),
		KIAS:     300 + 80*math.Sin(ph/3),
		VVI:      2500 * math.Sin(ph),
		AoA:      4 + 2*math.Sin(ph),
		G:        1 + 0.5*math.Sin(ph*1.5),
		Power:    true,
	}
	f.Mach = f.KIAS / 600
	f.BaroAlt = 12000 + 3000*math.Sin(ph/2)
	f.AltSetting = 29.92
	f.Heading = norm360(sec * 3)
	f.DesiredHeading = norm360(f.Heading + 40*math.Sin(ph/4))
	f.DesiredCourse = 270
	f.CourseDev = 8 * math.Sin(ph/2)
	f.DevLimit = 10
	f.BearingToBeacon = norm360(250 + 20*math.Sin(ph/5))
	f.DistToBeacon = 25 + 20*math.Cos(ph/6)
	f.ToFrom = 1
	left := 7000 - math.Mod(sec, 600)*5 // 3000 lb burnt in 10 min, then refuel
	f.FuelFwd, f.FuelAft = left*0.42, left*0.58
	f.FuelInt, f.FuelExt = left, 0
	f.FuelTotal = left
	ils := math.Mod(sec, 120) >= 60
	if ils {
		f.ILSHor = 0.6 * math.Sin(ph*2)
		f.ILSVer = 0.4 * math.Cos(ph*2)
	}
	f.Flags = map[string]bool{"GS": !ils, "LOC": !ils, "ILS": !ils}
	f.Lights = make(map[string]bool, len(lightTable))
	f.Flags["BUPADIOff"] = math.Mod(sec, 60) >= 56 // the SAI shows its OFF flag for 4 s
	// a moving group of three lamps through the caution panel and the
	// warnings, a step every 1.4 s: each lamp lights once a minute
	step := int(math.Mod(sec, 60) * float64(len(lightTable)) / 60)
	for i, l := range lightTable {
		switch l.name {
		case "FuelLow", "NoseGearDown", "LeftGearDown", "RightGearDown", "GearHandle", "EPUOn", "OnGround",
			"AOAAbove", "AOAOn", "AOABelow", "RefuelRDY", "RefuelAR", "RefuelDSC":
			continue
		}
		f.Lights[l.name] = ((step-i)%len(lightTable)+len(lightTable))%len(lightTable) < 3
	}
	// AOA indexer: 3 s high, on speed, low, off; AR/NWS indexer: a refuelling
	// sequence (ready, in contact, disconnect) every 12 s
	m4 := int(math.Mod(sec, 12)) / 3
	f.Lights["AOAAbove"], f.Lights["AOAOn"], f.Lights["AOABelow"] = m4 == 0, m4 == 1, m4 == 2
	f.Lights["RefuelRDY"] = m4 == 0
	f.Lights["RefuelAR"] = m4 == 1
	f.Lights["RefuelDSC"] = m4 == 2
	f.Lights["FuelLow"] = left < 2500
	f.Lights["EPUOn"] = f.EPUFuel < 90
	// gear: down at the start and at the end of the minute, in transit
	// (handle light red, wheels dark) for 4 s each way, up in between
	m := math.Mod(sec, 60)
	down := m < 20 || m >= 54
	transit := (m >= 20 && m < 24) || (m >= 50 && m < 54)
	f.Lights["NoseGearDown"], f.Lights["LeftGearDown"], f.Lights["RightGearDown"] = down, down, down
	f.Lights["GearHandle"] = transit
	return f
}
