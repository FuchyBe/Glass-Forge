package main

import (
	"encoding/json"
	"image"
	"os"
	"path/filepath"
	"testing"
	"time"

	"glassforge/internal/bmsdata"
)

// The RWR window of alpha.10/11 ("rwr" in settings.json) becomes the "rwr"
// instrument window, once, and the old key is dropped.
func TestInstrumentsSettingsMigration(t *testing.T) {
	dir := t.TempDir()
	old := `{"bmsDir":"x","rwr":{"on":true,"x":-800,"y":10,"size":512,"bright":0.7}}`
	s := &server{data: dir}
	if err := json.Unmarshal([]byte(old), &s.set); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	cfg := s.instConfigLocked()
	s.mu.Unlock()
	got := cfg["rwr"]
	want := InstWin{On: true, X: -800, Y: 10, W: 512, H: 512, Bright: 0.7}
	if got != want || len(cfg) != 1 {
		t.Fatalf("migrated %+v, want %+v (all %v)", got, want, cfg)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "settings.json"))
	var back map[string]json.RawMessage
	json.Unmarshal(b, &back)
	if _, ok := back["rwr"]; ok {
		t.Error("old rwr key still written")
	}
	if _, ok := back["instruments"]; !ok || string(back["bmsDir"]) != `"x"` {
		t.Errorf("settings written: %s", b)
	}
	// a fresh install: no window
	s2 := &server{data: t.TempDir()}
	s2.mu.Lock()
	if c := s2.instConfigLocked(); len(c) != 0 {
		t.Errorf("fresh settings: %v", c)
	}
	s2.mu.Unlock()
}

// Every instrument draws from the demo data (no panic, not all black), and
// at rest when BMS is not running.
func TestDrawAllInstruments(t *testing.T) {
	snap := bmsdata.Sim().Get()
	now := time.Now()
	for _, k := range instKinds() {
		for _, sn := range []bmsdata.Snapshot{snap, {}} {
			img := image.NewRGBA(image.Rect(0, 0, 160, 120))
			drawInst(img, k.ID, sn, now, 1)
			lit := 0
			for i := 0; i < len(img.Pix); i += 4 {
				if img.Pix[i]|img.Pix[i+1]|img.Pix[i+2] != 0 {
					lit++
				}
			}
			if sn.Running && lit == 0 {
				t.Errorf("%s: nothing drawn", k.ID)
			}
		}
	}
	if !knownInst("rwr") || !knownInst("adi") || knownInst("nope") {
		t.Error("knownInst")
	}
}

// The module in demo mode with two windows asked: off-Windows no window
// opens (an error per window), and turning the module off stops it all.
func TestInstrumentsApplySim(t *testing.T) {
	in := &instruments{sim: true}
	in.apply(true, map[string]InstWin{"adi": {On: true, W: 300}, "rwr": {On: false}})
	time.Sleep(150 * time.Millisecond)
	in.mu.Lock()
	on, running := in.on, in.snap.Running
	in.mu.Unlock()
	if !on || !running {
		t.Fatalf("on=%v bms=%v", on, running)
	}
	in.apply(false, nil)
	if in.running() || in.src != nil {
		t.Error("still running after the module is off")
	}
}
