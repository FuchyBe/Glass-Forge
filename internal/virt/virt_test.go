package virt

import (
	"os"
	"slices"
	"testing"
	"time"

	"glassforge/internal/vout"
)

func axisVal(x float64) int { return int((x + 1) * 32767.5) }

func TestRangeSteps(t *testing.T) {
	PulseLen = 5 * time.Millisecond
	sim := vout.NewSim()
	sim.Open(1)
	e := New(sim, nil)
	// one step at 0, as Joystick Gremlin's Light Flood: up ("above") -> 121, down ("below") -> 120
	e.SetRules([]Rule{
		{ID: "a", Kind: Range, Board: "b", Input: "axis", Index: 0, Lo: -0.01, Hi: 0.01, From: "above", Out: Output{Button: 121}},
		{ID: "b", Kind: Range, Board: "b", Input: "axis", Index: 0, Lo: -0.01, Hi: 0.01, From: "below", Out: Output{Button: 120}},
	})
	t0 := time.Now()
	e.Axis("b", 0, axisVal(-0.5), t0)
	e.Axis("b", 0, axisVal(0), t0)    // entered from below
	e.Axis("b", 0, axisVal(0.3), t0)  // left
	e.Axis("b", 0, axisVal(-0.3), t0) // jumped over it going down
	time.Sleep(20 * time.Millisecond)
	want := []string{"btn 121 true", "btn 121 false", "btn 120 true", "btn 120 false"}
	if got := sim.Snapshot(); !slices.Equal(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
	// held while inside, entered going down (UHF ON: knob turned fully down)
	e.SetRules([]Rule{{ID: "c", Kind: Range, Board: "b", Input: "axis", Index: 1, Lo: -1, Hi: -0.9, From: "below", Out: Output{Button: 115}}})
	sim.Snapshot()
	e.Axis("b", 1, axisVal(0), t0)
	e.Axis("b", 1, 0, t0)
	if !sim.Btn[115] {
		t.Fatal("not held at the end stop")
	}
	e.Axis("b", 1, axisVal(0), t0)
	if sim.Btn[115] {
		t.Fatal("not released")
	}
	// HMCS: [0.85,1] "below" with swapped limits: reached going up, pressed
	// when the value then moves down a little inside the range
	e.SetRules([]Rule{{ID: "h", Kind: Range, Board: "b", Input: "axis", Index: 2, Lo: 1, Hi: 0.85, From: "below", Out: Output{Button: 112}}})
	e.Axis("b", 2, axisVal(0), t0)
	e.Axis("b", 2, axisVal(1), t0)
	if sim.Btn[112] {
		t.Fatal("pressed while going up")
	}
	e.Axis("b", 2, axisVal(0.97), t0)
	if !sim.Btn[112] {
		t.Fatal("not pressed when moving down inside the range")
	}
	e.Axis("b", 2, axisVal(0.5), t0)
	if sim.Btn[112] {
		t.Fatal("not released below the range")
	}
}

func TestTempoRemapKey(t *testing.T) {
	PulseLen = 5 * time.Millisecond
	sim := vout.NewSim()
	sim.Open(1)
	e := New(sim, nil)
	e.SetRules([]Rule{
		{ID: "t", Kind: Tempo, Board: "b", Input: "button", Index: 12, DelayMs: 1500, Long: []Output{{Button: 126}}},
		{ID: "r", Kind: Remap, Board: "b", Input: "button", Index: 3, Out: Output{Button: 105}},
		{ID: "k", Kind: Key, Board: "b", Input: "button", Index: 0, Out: Output{Scan: 17}},
	})
	t0 := time.Now()
	e.Button("b", 12, true, t0)
	e.Button("b", 12, false, t0.Add(200*time.Millisecond)) // short: nothing (Gremlin's empty first set)
	e.Button("b", 12, true, t0.Add(time.Second))
	e.Button("b", 12, false, t0.Add(3*time.Second)) // long
	e.Button("b", 3, true, t0)
	e.Button("b", 0, true, t0)
	e.Button("b", 0, false, t0)
	e.Button("b", 3, false, t0)
	time.Sleep(20 * time.Millisecond)
	want := []string{"btn 126 true", "btn 105 true", "key 17 true", "key 17 false", "btn 105 false", "btn 126 false"}
	if got := sim.Snapshot(); !slices.Equal(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
	// two rules holding one output do not release each other
	e.SetRules([]Rule{
		{ID: "x", Kind: Remap, Board: "b", Input: "button", Index: 1, Out: Output{Button: 100}},
		{ID: "y", Kind: Remap, Board: "c", Input: "button", Index: 1, Out: Output{Button: 100}},
	})
	sim.Snapshot()
	e.Button("b", 1, true, t0)
	e.Button("c", 1, true, t0)
	e.Button("b", 1, false, t0)
	if !sim.Btn[100] {
		t.Fatal("released while still held by the other rule")
	}
	e.Stop()
	if sim.Btn[100] {
		t.Fatal("Stop must release everything")
	}
}

func TestParseGremlinFuchs(t *testing.T) {
	b, err := os.ReadFile("../../testdata/users/fuchs/Profil_Joystick_Gremlin.xml")
	if err != nil {
		t.Skip("testdata missing")
	}
	im, err := ParseGremlin(b)
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]int{}
	for _, r := range im.Rules {
		kinds[r.Kind]++
	}
	// 90 + 21 + 1 axis ranges, 2 remaps, 2 tempos, 7 keys
	if kinds[Range] != 112 || kinds[Remap] != 2 || kinds[Tempo] != 2 || kinds[Key] != 7 {
		t.Fatalf("kinds %v, skipped %v", kinds, im.Skipped)
	}
	t.Logf("devices %d, skipped %v, vjoy %v", len(im.Devices), im.Skipped, im.VJoy)
}
