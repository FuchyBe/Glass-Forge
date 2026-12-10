package bmsdata

import (
	"encoding/binary"
	"errors"
	"math"
	"testing"
	"time"
)

func putU32(b []byte, off int, v uint32) { binary.LittleEndian.PutUint32(b[off:], v) }
func putF32(b []byte, off int, v float64) {
	binary.LittleEndian.PutUint32(b[off:], math.Float32bits(float32(v)))
}

// synthFD builds a FlightData area: heading 30°, RWR powered (AUX PWR), two
// contacts at absolute bearings 120° (SA-6, selected, launch) and 10° (^29,
// new).
func synthFD() []byte {
	fd := make([]byte, fdSize)
	putF32(fd, fdYaw, 30*math.Pi/180)
	putU32(fd, fdLightBits2, lb2AuxPwr|lb2Launch|lb2PriMode)
	putU32(fd, fdRwrCount, 2)
	putU32(fd, fdRWRSymbol, 11)
	putF32(fd, fdRWRBearing, 120*math.Pi/180)
	putF32(fd, fdRWRLethality, 0.8)
	putU32(fd, fdRWRMslAct, 1)
	putU32(fd, fdRWRMslLaunch, 1)
	putU32(fd, fdRWRSelected, 1)
	putU32(fd, fdRWRSymbol+4, 46)
	putF32(fd, fdRWRBearing+4, 10*math.Pi/180)
	putF32(fd, fdRWRLethality+4, 0.3)
	putU32(fd, fdRWRNew+4, 1)
	return fd
}

func synthFD2(nonEssential bool) []byte {
	fd2 := make([]byte, 1300)
	putU32(fd2, fd2VersionNum2, 23)
	if nonEssential {
		putU32(fd2, fd2PowerBits, pwrBusNonEssential|0x10)
	}
	return fd2
}

func TestDecodeRWR(t *testing.T) {
	r, ok := decodeRWR(synthFD(), synthFD2(true))
	if !ok || !r.Power {
		t.Fatalf("ok=%v power=%v", ok, r.Power)
	}
	if len(r.Contacts) != 2 {
		t.Fatalf("contacts %d", len(r.Contacts))
	}
	a, b := r.Contacts[0], r.Contacts[1]
	if a.Label != "6" || math.Abs(a.Bearing-90) > 1e-3 || !a.Missile || !a.Launch || !a.Selected || a.New || math.Abs(a.Lethality-0.8) > 1e-6 {
		t.Errorf("contact 0: %+v", a)
	}
	if b.Label != "^29" || math.Abs(b.Bearing-340) > 1e-3 || !b.New || b.Launch || b.Selected {
		t.Errorf("contact 1: %+v", b)
	}
	if !r.Lights["Launch"] || !r.Lights["PriMode"] || !r.Lights["AuxPwr"] || r.Lights["Handoff"] {
		t.Errorf("lights %v", r.Lights)
	}
}

func TestDecodeRWRPower(t *testing.T) {
	if r, _ := decodeRWR(synthFD(), synthFD2(false)); r.Power {
		t.Error("non-essential bus off: RWR must be off")
	}
	if r, _ := decodeRWR(synthFD(), nil); !r.Power {
		t.Error("no FlightData2: AUX PWR alone decides")
	}
	fd := synthFD()
	putU32(fd, fdLightBits2, 0)
	if r, _ := decodeRWR(fd, synthFD2(true)); r.Power {
		t.Error("AUX PWR off: RWR must be off")
	}
	if _, ok := decodeRWR(make([]byte, 100), nil); ok {
		t.Error("short area accepted")
	}
	fd = synthFD()
	putU32(fd, fdRwrCount, 9999)
	if r, _ := decodeRWR(fd, nil); len(r.Contacts) != maxRWRObjects {
		t.Errorf("count not clamped: %d", len(r.Contacts))
	}
}

func TestRWRLabel(t *testing.T) {
	for id, want := range map[int]string{11: "6", 46: "^29", 18: "SHIP", 115: "15", 70: "F", -3: "U", 99999: "99899"} {
		if got := RWRLabel(id); got != want {
			t.Errorf("RWRLabel(%d)=%q want %q", id, got, want)
		}
	}
}

// fake shared memory for the poller
type fakeArea struct{ b []byte }

func (a *fakeArea) Bytes() []byte { return a.b }
func (a *fakeArea) Close()        {}

func TestPollerRunningFrozenAbsent(t *testing.T) {
	present := true
	fd := synthFD()
	p := newPoller(func(name string) (shmArea, error) {
		if !present {
			return nil, errors.New("absent")
		}
		if name == areaFlightData {
			return &fakeArea{fd}, nil
		}
		return &fakeArea{synthFD2(true)}, nil
	})
	t0 := time.Unix(1000, 0)
	p.poll(t0)
	if s := p.Get(); !s.Running || !s.RWR.Power || len(s.RWR.Contacts) != 2 {
		t.Fatalf("first poll: %+v", s)
	}
	p.poll(t0.Add(2 * time.Second)) // unchanged for 2 s: still alive
	if !p.Get().Running {
		t.Fatal("2 s unchanged: should still run")
	}
	p.poll(t0.Add(4 * time.Second)) // frozen > 3 s
	if s := p.Get(); s.Running || s.RWR.Power || len(s.RWR.Contacts) != 0 {
		t.Fatalf("frozen: %+v", s)
	}
	fd[0]++ // BMS moves again (same mapping)
	p.poll(t0.Add(5 * time.Second))
	if !p.Get().Running {
		t.Fatal("changed again: should run")
	}
	present = false
	p.closeAreas()
	p.poll(t0.Add(6 * time.Second))
	if p.Get().Running {
		t.Fatal("absent: should not run")
	}
}

func TestOpenClose(t *testing.T) {
	s := Open(60)
	_ = s.Get()
	s.Close()
}

func TestSimMoves(t *testing.T) {
	t0 := time.Unix(1_700_000_000, 0)
	a, b := simAt(t0), simAt(t0.Add(10*time.Second))
	if !a.Running || !a.RWR.Power || len(a.RWR.Contacts) < 4 || len(a.RWR.Contacts) > 6 {
		t.Fatalf("sim: %+v", a)
	}
	moved, sel, nw := false, 0, 0
	for i := range a.RWR.Contacts {
		if a.RWR.Contacts[i].Bearing != b.RWR.Contacts[i].Bearing {
			moved = true
		}
		if a.RWR.Contacts[i].Selected {
			sel++
		}
		if a.RWR.Contacts[i].New {
			nw++
		}
	}
	if !moved || sel != 1 || nw != 1 {
		t.Errorf("moved=%v selected=%d new=%d", moved, sel, nw)
	}
	launches := map[bool]bool{}
	for i := 0; i < 10; i++ {
		s := simAt(t0.Add(time.Duration(i) * 500 * time.Millisecond))
		for _, c := range s.RWR.Contacts {
			if c.Missile {
				launches[c.Launch] = true
			}
		}
	}
	if !launches[true] || !launches[false] {
		t.Error("launch should come and go within 5 s")
	}
	if c := simAt(t0); c.RWR.Contacts[0].Bearing != simAt(t0).RWR.Contacts[0].Bearing {
		t.Error("not deterministic")
	}
}
