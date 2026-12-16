package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"glassforge/internal/avrflash"
	"glassforge/internal/bmsdata"
	"glassforge/internal/ledout"
	"glassforge/internal/profile"
	"glassforge/internal/serialport"
)

var fastLed = ledout.Timing{Ask: 100 * time.Millisecond, Retry: 100 * time.Millisecond, Total: 400 * time.Millisecond}

func ledFake() (*serialport.Fake, *ledout.FakeBoard) {
	f := &serialport.Fake{}
	b := ledout.NewFakeBoard(ledout.KindUno, 0xA1)
	b.BootDelay = 10 * time.Millisecond
	b.Attach(f, "COM3")
	f.Add(serialport.Info{Name: "COM4"}, func(int) (serialport.Port, error) { return nil, serialport.ErrBusy })
	return f, b
}

// Module off: no port is ever opened, nothing runs.
func TestOutputsModuleOffOpensNothing(t *testing.T) {
	f, _ := ledFake()
	o := &outputs{prov: f, timing: fastLed, knownPorts: func() []string { return []string{"COM3"} }, boards: func() []profile.LedBoard { return nil }}
	o.apply(false)
	time.Sleep(200 * time.Millisecond)
	if f.Opens("COM3")+f.Opens("COM4") != 0 || o.manager() != nil || o.running() {
		t.Fatalf("opened with the module off: COM3 %d COM4 %d", f.Opens("COM3"), f.Opens("COM4"))
	}
	o.apply(true)
	defer o.shutdown()
	waitTrue(t, func() bool { m := o.manager(); return m != nil && len(m.Connected()) == 1 }, "board not found")
	o.apply(false)
	if o.manager() != nil {
		t.Fatal("still on")
	}
	n := f.Opens("COM3")
	time.Sleep(300 * time.Millisecond)
	if f.Opens("COM3") != n {
		t.Error("ports opened after the module was turned off")
	}
}

// The loop lights the mapped outputs from the lamps of BMS (demo data).
func TestOutputsLoopDrivesBoard(t *testing.T) {
	f, fb := ledFake()
	board := profile.LedBoard{Serial: "00000000000000A1", Kind: "uno", Direct: []profile.LedPin{{Pin: 2}, {Pin: 3}, {Pin: 4}},
		Map: map[string]int{"NoseGearDown": 0, "LeftGearDown": 1, "RightGearDown": 2}}
	o := &outputs{sim: true, prov: f, timing: fastLed, knownPorts: func() []string { return []string{"COM3"} }, flashFn: func(string, string, avrflash.Progress) (string, error) { return "", nil },
		boards: func() []profile.LedBoard { return []profile.LedBoard{board} }}
	o.apply(true)
	defer o.shutdown()
	// the demo gear is down in the first 20 s of each minute and up from 24 to 50 s
	want := func() []bool {
		snap := bmsdata.Sim().Get()
		d := snap.Flight.Lights["NoseGearDown"]
		return []bool{d, d, d}
	}
	waitTrue(t, func() bool { return reflect.DeepEqual(fb.Outputs(), want()) }, "board does not follow the gear lights")
	if c := fb.Config(); len(c.Direct) != 3 || c.Direct[2].Pin != 4 {
		t.Errorf("config %+v", c)
	}
}

func TestBoardStates(t *testing.T) {
	b := profile.LedBoard{Map: map[string]int{"MasterCaution": 0, "FLCS": 1, "EngineFault": 65, "Hook": 99}, Invert: map[string]bool{"FLCS": true}}
	cfg := ledout.Config{Direct: []ledout.Pin{{Pin: 2}, {Pin: 3}}, MaxCount: 1}
	snap := bmsdata.Snapshot{Running: true, Flight: bmsdata.Flight{Power: true, Lights: map[string]bool{"MasterCaution": true, "EngineFault": true, "Hook": true}}}
	st := boardStates(b, cfg, snap, time.Now())
	if len(st) != 66 || !st[0] || !st[1] || st[64] || !st[65] {
		t.Fatalf("%v", st)
	}
	if st := boardStates(b, cfg, bmsdata.Snapshot{}, time.Now()); st[0] || st[1] || st[65] {
		t.Fatal("lit while BMS is not running")
	}
}

func TestCheckLedBoard(t *testing.T) {
	b := profile.LedBoard{Serial: "00000000000000a1", Kind: "uno", Direct: []profile.LedPin{{Pin: 2}},
		Map: map[string]int{"MasterCaution": 0, "FLCS": 5}, Invert: map[string]bool{"FLCS": true, "MasterCaution": false}}
	if err := checkLedBoard(&b, nil); err != nil {
		t.Fatal(err)
	}
	if b.Serial != "00000000000000A1" || len(b.Map) != 1 || len(b.Invert) != 0 {
		t.Fatalf("%+v", b)
	}
	for _, bad := range []profile.LedBoard{
		{Serial: "xyz", Kind: "uno"},
		{Serial: "00000000000000A1", Kind: "uno", Direct: []profile.LedPin{{Pin: 1}}},
		{Serial: "00000000000000A1", Kind: "uno", Direct: []profile.LedPin{{Pin: 20}}},
		{Serial: "00000000000000A1", Kind: "uno", MaxCount: 1, MaxDIN: 2, MaxCLK: 2, MaxCS: 3},
	} {
		if err := checkLedBoard(&bad, nil); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
	mega := profile.LedBoard{Serial: "00000000000000A1", Kind: "mega2560", Direct: []profile.LedPin{{Pin: 53}}}
	if err := checkLedBoard(&mega, nil); err != nil {
		t.Error(err)
	}
}

// The page: GET lists ports and lamps, Apply saves, Test lights one output
// of the draft wiring without saving, Forget removes.
func TestOutputsAPI(t *testing.T) {
	f, fb := ledFake()
	st, err := profile.Open(t.TempDir(), "test")
	if err != nil {
		t.Fatal(err)
	}
	s := &server{data: t.TempDir(), prof: st, quit: make(chan struct{})}
	s.prof.Update(func(p *profile.Profile) bool { p.Modules = []string{"core", "outputs"}; return true })
	s.outs = outputs{prov: f, timing: fastLed}
	s.set.LedPorts = []string{"COM3"}
	s.applyOutputs()
	defer s.outs.shutdown()
	h := s.routes()
	call := func(method, path string, body any) (int, map[string]any) {
		var rd *bytes.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rd = bytes.NewReader(b)
		} else {
			rd = bytes.NewReader(nil)
		}
		req := httptest.NewRequest(method, "http://127.0.0.1"+path, rd)
		req.Host = "127.0.0.1"
		w := httptest.NewRecorder()
		localOnly(h).ServeHTTP(w, req)
		var m map[string]any
		json.Unmarshal(w.Body.Bytes(), &m)
		return w.Code, m
	}
	waitTrue(t, func() bool {
		_, m := call("GET", "/api/outputs", nil)
		ps, _ := m["ports"].([]any) // null until the first scan has listed the ports
		for _, p := range ps {
			if p.(map[string]any)["status"] == "board" {
				return true
			}
		}
		return false
	}, "board not listed")
	_, m := call("GET", "/api/outputs", nil)
	if m["module"] != true || len(m["lamps"].([]any)) < 30 {
		t.Fatalf("%v", m)
	}
	draft := profile.LedBoard{Serial: "00000000000000A1", Kind: "uno", Name: "Caution", Direct: []profile.LedPin{{Pin: 2}, {Pin: 3}}, Map: map[string]int{"MasterCaution": 1}}
	if code, m := call("POST", "/api/outputs/test", map[string]any{"board": draft, "index": 1, "ms": 500}); code != 200 {
		t.Fatalf("test %d %v", code, m)
	}
	waitTrue(t, func() bool { o := fb.Outputs(); return len(o) == 2 && o[1] && !o[0] }, "test output not lit")
	if len(s.prof.Get().Outputs) != 0 {
		t.Fatal("Test saved the board")
	}
	if code, _ := call("POST", "/api/outputs/apply", map[string]any{"board": profile.LedBoard{Serial: "00000000000000A1", Kind: "uno", Direct: []profile.LedPin{{Pin: 0}}}}); code == 200 {
		t.Fatal("bad wiring saved")
	}
	if code, m := call("POST", "/api/outputs/apply", map[string]any{"board": draft}); code != 200 {
		t.Fatalf("apply %d %v", code, m)
	}
	if b, ok := s.prof.Get().LedBoard("00000000000000A1"); !ok || b.Name != "Caution" || b.Map["MasterCaution"] != 1 {
		t.Fatalf("not saved: %+v", s.prof.Get().Outputs)
	}
	if code, m := call("POST", "/api/outputs/flash", map[string]any{"port": "COM4", "kind": "uno"}); code == 200 || !strings.Contains(m["error"].(string), "in use") {
		t.Fatalf("flash of a busy port: %d %v", code, m)
	}
	if code, _ := call("POST", "/api/outputs/apply", map[string]any{"forget": "00000000000000A1"}); code != 200 || len(s.prof.Get().Outputs) != 0 {
		t.Fatal("forget")
	}
	// module off: the actions refuse, nothing is opened
	s.prof.Update(func(p *profile.Profile) bool { p.Modules = []string{"core"}; return true })
	s.applyOutputs()
	if code, _ := call("POST", "/api/outputs/scan", map[string]any{}); code == 200 {
		t.Fatal("scan with the module off")
	}
}

func waitTrue(t *testing.T, ok func() bool, msg string) {
	t.Helper()
	for i := 0; i < 300; i++ {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal(msg)
}

func TestLedFindings(t *testing.T) {
	has := func(f []ledFinding, level, title string) bool {
		for _, x := range f {
			if x.Level == level && strings.Contains(x.Title, title) {
				return true
			}
		}
		return false
	}
	b := profile.LedBoard{Serial: "00000000000000A1", Kind: "uno", Direct: []profile.LedPin{{Pin: 2}, {Pin: 3}}}
	if f := ledFindings(b, nil, ledout.Health{}, nil); !has(f, "err", "not connected") {
		t.Errorf("not connected: %+v", f)
	}
	hl := &ledout.Hello{Kind: ledout.KindUno, Board: "uno", Firmware: ledout.FirmwareVersion, DigitalPin: 20, MaxDirect: 18, MaxChain: 4, Caps: 3}
	port := &ledout.PortState{Name: "COM3", Status: ledout.StatusBoard, Hello: hl}
	if f := ledFindings(b, port, ledout.Health{Uptime: 50, Open: 50}, nil); len(f) != 1 || f[0].Level != "ok" {
		t.Errorf("clean board: %+v", f)
	}
	f := ledFindings(b, port, ledout.Health{Uptime: 2, Open: 50, Restarted: true, CRCErrors: 4}, nil)
	if !has(f, "err", "restarted") || !has(f, "warn", "damaged") {
		t.Errorf("restart + crc: %+v", f)
	}
	b2 := b
	b2.Kind = "mega2560"
	if f := ledFindings(b2, port, ledout.Health{}, nil); !has(f, "err", "not the board type") {
		t.Errorf("kind: %+v", f)
	}
	b3 := b
	b3.MaxCount, b3.MaxDIN, b3.MaxCLK, b3.MaxCS, b3.Intensity = 2, 12, 11, 10, 15
	if f := ledFindings(b3, port, ledout.Health{}, nil); !has(f, "warn", "MAX7219") {
		t.Errorf("power: %+v", f)
	}
	old := *hl
	old.Firmware = "0.9.0"
	if f := ledFindings(b, &ledout.PortState{Status: ledout.StatusBoard, Hello: &old}, ledout.Health{}, nil); !has(f, "warn", "Old firmware") {
		t.Errorf("firmware: %+v", f)
	}
}

func TestLedBoardPanels(t *testing.T) {
	b := profile.LedBoard{Serial: "00000000000000a1", Kind: "uno", Direct: []profile.LedPin{{Pin: 2}},
		Panels: []string{"CAUTION", "NOPE", "GLARESHIELD", "CAUTION"}}
	if err := checkLedBoard(&b, nil); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(b.Panels, []string{"CAUTION", "GLARESHIELD"}) {
		t.Errorf("panels %v", b.Panels)
	}
}
