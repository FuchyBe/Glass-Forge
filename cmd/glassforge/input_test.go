package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"glassforge/internal/profile"
)

// Boards send the position of latched switches as soon as they are opened,
// before the BMS side is loaded: those first events must still be explained
// (alpha.3 showed them as "not known to BMS").
func TestEventsBeforeConfigure(t *testing.T) {
	const base = "../../testdata/bms"
	if _, err := os.Stat(base); err != nil {
		t.Skip("testdata missing")
	}
	st, _ := profile.Open(t.TempDir(), "test")
	in := newInputs(st, true)
	in.configure(base, "BMS - Auto.key") // plugs one simulated board per DeviceSorting line
	in.sim.Press("sim4", 10)             // a latched switch on the throttle, reported at once
	in.start()
	time.Sleep(200 * time.Millisecond)
	in.mu.Lock()
	defer in.mu.Unlock()
	found := false
	for _, h := range in.recent {
		if h.Kind == "button" {
			found = true
			if h.BMS != 4*128+10 {
				t.Errorf("first event: BMS %d", h.BMS)
			}
		}
	}
	if !found {
		t.Error("first event lost")
	}
	if is := in.mon.Issues(); len(is) != 0 {
		t.Errorf("issues at start: %+v", is)
	}
}

// The axes page names each axis as BMS uses it (axismapping.dat) and reads
// the launcher's Invert boxes; moving an axis is tracked.
func TestAxesAPI(t *testing.T) {
	const base = "../../testdata/bms"
	if _, err := os.Stat(base + "/User/Config/axismapping.dat"); err != nil {
		t.Skip("testdata missing")
	}
	st, _ := profile.Open(t.TempDir(), "test")
	in := newInputs(st, true)
	in.configure(base, "BMS - Auto.key")
	in.start()
	in.sim.SetAxis("sim4", 3, 0) // throttle Rx
	time.Sleep(200 * time.Millisecond)
	rec := httptest.NewRecorder()
	in.apiAxes(rec, httptest.NewRequest("GET", "/api/input/axes", nil))
	var res struct {
		Devices []axisDevice
		Names   []string
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	name := func(dev string, i int) (string, *axisView) {
		for _, d := range res.Devices {
			if d.ID == dev {
				a := &d.Axes[i]
				if len(a.BMS) == 0 {
					return "", a
				}
				return res.Names[a.BMS[0]], a
			}
		}
		return "?", nil
	}
	for _, c := range []struct {
		dev  string
		i    int
		want string
	}{{"sim1", 1, "Pitch"}, {"sim4", 3, "Throttle"}, {"sim0", 4, "HMS Brightness"}, {"sim3", 2, "Yaw"}, {"sim1", 5, ""}} {
		if got, _ := name(c.dev, c.i); got != c.want {
			t.Errorf("%s axis %d: %q want %q", c.dev, c.i, got, c.want)
		}
	}
	if _, a := name("sim1", 0); a == nil || a.Invert == nil || *a.Invert {
		t.Errorf("stick launcher invert not read: %+v", a)
	}
	if _, a := name("sim4", 3); a == nil || a.Stat.Value != 0 || a.Stat.Max != 65535/2 {
		t.Errorf("throttle stat %+v", a)
	}
}
