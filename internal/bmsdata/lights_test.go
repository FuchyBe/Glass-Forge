package bmsdata

import (
	"testing"
	"time"
)

func TestLightNames(t *testing.T) {
	ls := LightNames()
	if len(ls) != len(lightTable) || len(ls) < 70 {
		t.Fatalf("%d lamps", len(ls))
	}
	panels := map[string]bool{"CAUTION": true, "EYEBROW": true, "GLARESHIELD": true, "AOA INDEXER": true,
		"AR/NWS INDEXER": true, "GEAR": true, "RWR": true, "CMDS": true, "ECM": true, "MISC": true}
	colours := map[string]bool{"amber": true, "red": true, "green": true, "white": true}
	names := map[string]bool{}
	bits := map[[2]uint64]string{}
	for _, l := range lightTable {
		i := l.info
		if i.Name != l.name || i.Label == "" || !panels[i.Panel] || !colours[i.Color] {
			t.Errorf("bad lamp %+v", i)
		}
		if names[i.Name] {
			t.Errorf("duplicate name %s", i.Name)
		}
		names[i.Name] = true
		k := [2]uint64{uint64(l.word), uint64(l.bit)}
		if o, dup := bits[k]; dup {
			t.Errorf("%s and %s share word %d bit %#x", o, l.name, l.word, l.bit)
		}
		bits[k] = l.name
		if l.bit == 0 || l.bit&(l.bit-1) != 0 {
			t.Errorf("%s: bit %#x is not a single bit", l.name, l.bit)
		}
	}
	// stable: the first entries and the lamps builders ask for
	if ls[0].Name != "FltControlSys" {
		t.Errorf("first lamp %s", ls[0].Name)
	}
	want := map[string][3]string{
		"AOAAbove":      {"AOA INDEXER", "green"},
		"AOAOn":         {"AOA INDEXER", "amber"},
		"AOABelow":      {"AOA INDEXER", "red"},
		"RefuelRDY":     {"AR/NWS INDEXER", "green"},
		"RefuelAR":      {"AR/NWS INDEXER", "green"},
		"RefuelDSC":     {"AR/NWS INDEXER", "amber"},
		"MasterCaution": {"GLARESHIELD", "amber"},
		"Launch":        {"RWR", "red"},
		"GearHandle":    {"GEAR", "red"},
	}
	for _, l := range ls {
		if w, ok := want[l.Name]; ok {
			if l.Panel != w[0] || l.Color != w[1] {
				t.Errorf("%s = %s/%s", l.Name, l.Panel, l.Color)
			}
			delete(want, l.Name)
		}
	}
	if len(want) != 0 {
		t.Errorf("missing lamps %v", want)
	}
	// the copy is private
	ls[0].Name = "x"
	if LightNames()[0].Name == "x" {
		t.Error("LightNames shares its slice")
	}
}

func TestDecodeIndexerBits(t *testing.T) {
	fd := make([]byte, fdSize)
	putU32(fd, fdLightBits, 0x1000|0x8000|0x20000)
	f, _ := decodeFlight(fd, nil)
	for n, v := range f.Lights {
		want := n == "AOAAbove" || n == "RefuelRDY" || n == "RefuelDSC"
		if v != want {
			t.Errorf("%s = %v", n, v)
		}
	}
}

func TestBlink(t *testing.T) {
	fd := make([]byte, fdSize)
	fd2 := synthFD2(true)
	putU32(fd2, fd2BlinkBits, 0x200|0x400|0x10)
	putU32(fd, fdLightBits2, 0x100000|0x200000|0x2)
	f, ok := decodeFlight(fd, fd2)
	if !ok {
		t.Fatal("not ok")
	}
	if f.Blink["EPUOn"] != 2 || f.Blink["JFSOn"] != 1 || f.Blink["Launch"] != 4 || len(f.Blink) != 3 {
		t.Errorf("blink %v", f.Blink)
	}
	// JFS fast wins over slow
	if m := decodeBlink(0xC00); m["JFSOn"] != 4 {
		t.Errorf("fast+slow %v", m)
	}
	// EPU at 2 Hz: on for 0.25 s, off for 0.25 s
	t0 := time.Unix(1000, 0)
	if !f.LampOn("EPUOn", t0) || f.LampOn("EPUOn", t0.Add(300*time.Millisecond)) || !f.LampOn("EPUOn", t0.Add(500*time.Millisecond)) {
		t.Error("EPU does not flash at 2 Hz")
	}
	// JFS at 1 Hz: on 0.5 s, off 0.5 s
	if !f.LampOn("JFSOn", t0.Add(400*time.Millisecond)) || f.LampOn("JFSOn", t0.Add(600*time.Millisecond)) {
		t.Error("JFS does not flash at 1 Hz")
	}
	// an unlit lamp stays dark, a steady lamp stays lit
	f.Lights["Launch"] = false
	if f.LampOn("Launch", t0) || f.LampOn("Nope", t0) {
		t.Error("dark lamp lit")
	}
	g := Flight{Lights: map[string]bool{"Hook": true}}
	if !g.LampOn("Hook", t0.Add(300*time.Millisecond)) {
		t.Error("steady lamp off")
	}
	// no FlightData2: no blinking, no panic
	if f, _ := decodeFlight(fd, nil); len(f.Blink) != 0 {
		t.Errorf("blink without FlightData2: %v", f.Blink)
	}
}

func TestSimIndexers(t *testing.T) {
	t0 := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	seen := map[string]bool{}
	for s := 0; s < 12; s++ {
		f := simAt(t0.Add(time.Duration(s) * time.Second)).Flight
		for _, n := range []string{"AOAAbove", "AOAOn", "AOABelow", "RefuelRDY", "RefuelAR", "RefuelDSC"} {
			if f.Lights[n] {
				seen[n] = true
			}
		}
	}
	if len(seen) != 6 {
		t.Errorf("demo lights %v", seen)
	}
}
