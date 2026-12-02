package main

import (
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
