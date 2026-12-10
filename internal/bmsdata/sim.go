package bmsdata

import (
	"math"
	"time"
)

// Sim returns a demo source: RWR powered, six contacts drifting slowly
// around the scope (search radars, SA-6, SA-10 marked New, SA-15, an
// airborne MiG-29), the SA-6 guiding a missile with a launch for 2.5 s
// every 5 s. Deterministic: the picture depends only on the time.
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
	return Snapshot{Running: true, RWR: r, Time: t}
}
