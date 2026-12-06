package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"glassforge/internal/devsort"
	"glassforge/internal/hwinput"
	"glassforge/internal/keyfile"
	"glassforge/internal/live"
	"glassforge/internal/profile"
)

// A tester's FreeJoy .cfg is matched to its board (VID/PID) and the pin of
// each button shows in live events and for BMS numbers.
func TestFreeJoyImportAndPins(t *testing.T) {
	const u = "../../testdata/users/fuchs/"
	cfg, err := os.ReadFile(u + "configs_Freejoy/STM32Card_10.cfg")
	if err != nil {
		t.Skip("testdata missing")
	}
	srt, _ := devsort.Read(u + "BMS/DeviceSorting.txt")
	st, _ := profile.Open(t.TempDir(), "test")
	in := newInputs(st, true)
	in.mon.SetConfig(live.Config{Sorting: srt, ButtonsPerDev: 128, ShiftMagnitude: 1664})
	in.plugSimFrom(srt, 128)
	in.start()

	rec := httptest.NewRecorder()
	in.apiFreeJoyImport(rec, httptest.NewRequest("POST", "/api/freejoy/import?name=STM32Card_10.cfg", bytes.NewReader(cfg)))
	var r struct {
		Board   string
		Buttons int
	}
	json.Unmarshal(rec.Body.Bytes(), &r)
	if !strings.HasPrefix(r.Board, "0483:5764/") || r.Buttons != 67 {
		t.Fatalf("import: %s", rec.Body)
	}
	slot := -1
	for i, d := range srt {
		if _, p := d.VIDPID(); p == "5764" {
			slot = i
		}
	}
	sl, v, p, ident, dx := in.mon.Locate(slot * 128)
	t.Logf("locate %d %s %s %q %d", sl, v, p, ident, dx)
	if pin := in.pinOfBMS(slot*128 + 0); !strings.Contains(pin, "shift register 1, input 1") {
		t.Fatalf("BMS %d: %q", slot*128, pin)
	}
	if pin := in.pinOfBMS(1664 + slot*128 + 0); pin == "" {
		t.Fatal("shifted layer: no pin")
	}
	id := ""
	for _, d := range in.joys() {
		if d.PID == 0x5764 {
			id = d.ID
		}
	}
	in.sim.Press(id, 49) // first single pin after 48 shift-register inputs
	time.Sleep(200 * time.Millisecond)
	in.mu.Lock()
	last := in.recent[len(in.recent)-1]
	in.mu.Unlock()
	if last.Pin != "pin A9 (to GND)" {
		t.Fatalf("hit pin: %+v", last)
	}
	t.Logf("button 50: %s", last.Pin)

	// re-import replaces, delete removes
	in.apiFreeJoyImport(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/freejoy/import?name=STM32Card_10.cfg", bytes.NewReader(cfg)))
	if n := len(st.Get().FreeJoy); n != 1 {
		t.Fatalf("re-import: %d configs", n)
	}
	in.apiFreeJoySet(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/freejoy/set", strings.NewReader(`{"index":0,"delete":true}`)))
	if n := len(st.Get().FreeJoy); n != 0 || in.pinOfBMS(slot*128) != "" {
		t.Fatalf("delete: %d", n)
	}
}

// The home screen: a profile that never chose gets suggestions from what it
// uses; a choice is kept; turning off virtual controls stops them.
func TestModules(t *testing.T) {
	st, _ := profile.Open(t.TempDir(), "test")
	st.Update(func(p *profile.Profile) bool {
		p.FreeJoy = []profile.FreeJoyConfig{{Name: "x"}}
		p.Virtual = &profile.Virtual{Enabled: true, VJoy: 1}
		return true
	})
	s := &server{prof: st, in: newInputs(st, true)}
	rec := httptest.NewRecorder()
	s.apiModules(rec, httptest.NewRequest("GET", "/api/modules", nil))
	if !strings.Contains(rec.Body.String(), `"modules":null`) || !strings.Contains(rec.Body.String(), `"freejoy"`) {
		t.Fatalf("first: %s", rec.Body)
	}
	s.apiModules(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/modules", strings.NewReader(`{"modules":["axes","bogus"]}`)))
	p := st.Get()
	if strings.Join(p.Modules, ",") != "core,axes" || p.Virtual.Enabled {
		t.Fatalf("after: %v enabled %v", p.Modules, p.Virtual.Enabled)
	}
}

// Keyboard-type boards: a SIOC script is imported, a keystroke is explained
// with the command of the key file and the SIOC input that sends it, and a
// switch is learned from keystrokes.
func TestKeyboardBoards(t *testing.T) {
	const u = "../../testdata/users/nic/"
	sioc, err := os.ReadFile(u + "Fichier SIOC carte open cockpit/Falcon.txt")
	if err != nil {
		t.Skip("testdata missing")
	}
	kf, err := keyfile.ReadFile(u + "BMS - Auto.key")
	if err != nil {
		t.Skip("testdata missing")
	}
	st, _ := profile.Open(t.TempDir(), "test")
	in := newInputs(st, true)
	in.mon.SetConfig(live.Config{Key: kf, ButtonsPerDev: 128})
	in.sim.Plug(hwinput.SimPoKeys57U())
	in.start()
	rec := httptest.NewRecorder()
	in.apiKeySourceImport(rec, httptest.NewRequest("POST", "/api/keysources/import?name=Falcon.txt", bytes.NewReader(sioc)))
	if !strings.Contains(rec.Body.String(), `"sioc"`) {
		t.Fatalf("import: %s", rec.Body)
	}
	v := in.keySourceViews()
	if len(v) != 1 || v[0].Counts["ok"] < 40 || v[0].Counts["problem"] == 0 {
		t.Fatalf("views: %+v", v[0].Counts)
	}
	// Ctrl+Alt+A = CMDS MODE MAN, sent by SIOC input 5
	for _, k := range []int{0x1D, 0x38, 0x1E} {
		in.sim.Key("sim-pokeys57u", k, true)
	}
	for _, k := range []int{0x1E, 0x38, 0x1D} {
		in.sim.Key("sim-pokeys57u", k, false)
	}
	time.Sleep(200 * time.Millisecond)
	in.mu.Lock()
	last := in.recent[len(in.recent)-1]
	in.mu.Unlock()
	if last.Kind != "key" || last.Key != "Ctrl+Alt+A" || len(last.Commands) != 1 || last.Commands[0].Callback != "SimEWSModeMan" || !strings.Contains(last.Pin, "SIOC input 5") {
		t.Fatalf("key hit: %+v", last)
	}
}
