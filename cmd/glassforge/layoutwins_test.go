package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"glassforge/internal/profile"
)

type lwAnswer struct {
	Monitors []struct {
		X, Y, W, H int
		Primary    bool
	}
	Modules  map[string]bool
	Windows  []layoutWin
	RTTError string `json:"rttError"`
	RTTPath  string `json:"rttPath"`
}

func lwGet(t *testing.T, s *server) lwAnswer {
	t.Helper()
	rw := httptest.NewRecorder()
	s.routes().ServeHTTP(rw, httptest.NewRequest(http.MethodGet, "/api/layoutwins", nil))
	if rw.Code != 200 {
		t.Fatalf("%d %s", rw.Code, rw.Body.String())
	}
	var a lwAnswer
	if err := json.Unmarshal(rw.Body.Bytes(), &a); err != nil {
		t.Fatal(err)
	}
	return a
}

// The Layout tab reads the instruments, BMS Glass and the RTT displays in
// one answer, according to the modules that are on, and writes nothing.
func TestLayoutWins(t *testing.T) {
	t.Setenv("GLASSFORGE_MONITORS", "0,0,3840,2160;3840,0,1280,1024")
	base := t.TempDir()
	os.MkdirAll(filepath.Join(base, "User", "Config"), 0o755)
	os.MkdirAll(filepath.Join(base, "Tools", "RTTRemote"), 0o755)
	ini := "USE_MFDLEFT = 1\r\nMFDLEFT_X = 100\r\nMFDLEFT_Y = 200\r\nMFDLEFT_W = 600\r\nMFDLEFT_H = 640\r\nMFDLEFT_ONTOP = 1\r\nUSE_HUD = 0\r\n"
	iniPath := filepath.Join(base, "Tools", "RTTRemote", "RTTClient.ini")
	os.WriteFile(iniPath, []byte(ini), 0o644)

	data := t.TempDir()
	s := newServer(data, "")
	var err error
	if s.prof, err = profile.Open(t.TempDir(), "test"); err != nil {
		t.Fatal(err)
	}
	s.set.BMSDir = base
	s.set.Instruments = map[string]InstWin{"adi": {On: true, X: -800, Y: 10, W: 512, H: 512, Bright: 0.7}}
	s.set.Glass = GlassWin{InstWin: InstWin{On: true, X: 3840, Y: 0, W: 1280, H: 1024}}

	// no module: monitors only
	a := lwGet(t, s)
	if len(a.Monitors) != 2 || !a.Monitors[0].Primary || a.Monitors[1].X != 3840 || len(a.Windows) != 0 {
		t.Fatalf("no module: %+v", a)
	}

	// Instruments module: every instrument and BMS Glass, no RTT
	s.prof.Update(func(p *profile.Profile) bool { p.Modules = []string{"core", "instruments"}; return true })
	a = lwGet(t, s)
	kinds := len(instKinds())
	if len(a.Windows) != kinds+1 || !a.Modules["instruments"] || a.Modules["screens"] {
		t.Fatalf("instruments module: %d windows", len(a.Windows))
	}
	var adi, ias, gl *layoutWin
	for i := range a.Windows {
		switch w := &a.Windows[i]; {
		case w.Kind == "inst" && w.ID == "adi":
			adi = w
		case w.Kind == "inst" && w.ID == "rwr":
			ias = w
		case w.Kind == "glass":
			gl = w
		case w.Kind == "rtt":
			t.Error("RTT display without the Screens module")
		}
	}
	if adi == nil || !adi.On || adi.X != -800 || adi.W != 512 || adi.Bright != 0.7 {
		t.Errorf("adi %+v", adi)
	}
	if ias == nil || ias.On || ias.W != 400 || ias.H != 400 || ias.Bright != 1 {
		t.Errorf("an instrument never placed: %+v", ias)
	}
	if gl == nil || !gl.On || gl.W != 1280 || gl.URL != DefaultGlassURL || gl.Zoom != 1 {
		t.Errorf("glass %+v", gl)
	}

	// both modules: the RTT displays too, read from the file
	s.prof.Update(func(p *profile.Profile) bool { p.Modules = []string{"core", "instruments", "screens"}; return true })
	a = lwGet(t, s)
	n, left := 0, (*layoutWin)(nil)
	for i := range a.Windows {
		if w := &a.Windows[i]; w.Kind == "rtt" {
			n++
			if w.ID == "MFDLEFT" {
				left = w
			}
		}
	}
	if n != 7 || left == nil || !left.On || left.X != 100 || left.Y != 200 || left.W != 600 || left.H != 640 || !left.OnTop || a.RTTPath != iniPath {
		t.Errorf("rtt: %d displays, MFDLEFT %+v, path %q", n, left, a.RTTPath)
	}

	// Screens only: no instrument, no Glass
	s.prof.Update(func(p *profile.Profile) bool { p.Modules = []string{"core", "screens"}; return true })
	a = lwGet(t, s)
	if len(a.Windows) != 7 {
		t.Errorf("screens module: %d windows", len(a.Windows))
	}

	// nothing was written
	if b, _ := os.ReadFile(iniPath); string(b) != ini {
		t.Error("RTTClient.ini written by a read")
	}
	if _, err := os.Stat(filepath.Join(data, "settings.json")); err == nil {
		b, _ := os.ReadFile(filepath.Join(data, "settings.json"))
		var m map[string]json.RawMessage
		json.Unmarshal(b, &m)
		var got map[string]InstWin
		json.Unmarshal(m["instruments"], &got)
		if len(got) > 1 {
			t.Errorf("settings changed by a read: %v", got)
		}
	}

	// no BMS folder: the RTT part says why, the rest still answers
	s.set.BMSDir = ""
	a = lwGet(t, s)
	if a.RTTError == "" || len(a.Windows) != 0 {
		t.Errorf("no BMS folder: %+v", a)
	}
}
