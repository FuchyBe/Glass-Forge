package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"glassforge/internal/app"
	"glassforge/internal/bmsdir"
	"glassforge/internal/learn"
	"glassforge/internal/profile"
	"glassforge/internal/safewrite"
)

// cockpitServer: the real BMS files of testdata/bms (local only, read only:
// nothing is written there), "BMS - Auto.key" checked (the default).
func cockpitServer(t *testing.T, key string) (*server, func(path string, body any) *httptest.ResponseRecorder) {
	t.Helper()
	const bms = "../../testdata/bms"
	if _, err := os.Stat(filepath.Join(bms, "User", "Config", "BMS - Auto-F15ABCD.key")); err != nil {
		t.Skip("testdata/bms not available")
	}
	s := newServer(t.TempDir(), "")
	s.set.BMSDir = bms
	var err error
	if s.prof, err = profile.Open(t.TempDir(), "test"); err != nil {
		t.Fatal(err)
	}
	s.in = newInputs(s.prof, true)
	j, err := safewrite.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s.learn = newLearner(s, j)
	s.last = app.Analyze(bms, key)
	if s.last.Error != "" {
		t.Fatal(s.last.Error)
	}
	h := s.routes()
	return s, func(path string, body any) *httptest.ResponseRecorder {
		m, b := http.MethodGet, []byte(nil)
		if body != nil {
			m, b = http.MethodPost, mustJSON(body)
		}
		rw := httptest.NewRecorder()
		h.ServeHTTP(rw, httptest.NewRequest(m, path, bytes.NewReader(b)))
		return rw
	}
}

type cockpitResp struct {
	Aircraft string
	KeyFile  string
	Panels   []lpanel
	Switches []lswitch
	States   map[string]switchState
}

func getCockpit(t *testing.T, call func(string, any) *httptest.ResponseRecorder, layout string) cockpitResp {
	t.Helper()
	rw := call("/api/cockpit?layout="+layout, nil)
	if rw.Code != 200 {
		t.Fatalf("%d %s", rw.Code, rw.Body)
	}
	var c cockpitResp
	if err := json.Unmarshal(rw.Body.Bytes(), &c); err != nil {
		t.Fatal(err)
	}
	return c
}

func cbList(st switchState) string {
	var s []string
	for _, p := range st.Positions {
		s = append(s, p.Callback)
	}
	return st.Kind + ":" + strings.Join(s, ",")
}

// With "BMS - Auto.key" checked (or the F-15C file), every switch of the
// F-15C layout is known; its states come from the F-15C twin.
func TestCockpitF15CNoUnknown(t *testing.T) {
	for _, key := range []string{"", "BMS - Auto-F15ABCD.key", "BMS - Pitbuilder.key"} {
		_, call := cockpitServer(t, key)
		c := getCockpit(t, call, "F-15C_Pit")
		if c.Aircraft != "F-15C" || len(c.States) < 150 {
			t.Fatalf("%q: %s, %d states", key, c.Aircraft, len(c.States))
		}
		var unknown []string
		for id, st := range c.States {
			if st.Status == "unknown" {
				unknown = append(unknown, id)
			}
		}
		if len(unknown) > 0 {
			t.Errorf("%q: %d unknown: %v", key, len(unknown), unknown)
		}
		if key == "" && !strings.EqualFold(c.KeyFile, "BMS - Auto-F15ABCD.key") {
			t.Errorf("F-15C states read from %q", c.KeyFile)
		}
		if st := c.States["MCCP: MASTER CAUTION Button"]; cbList(st) != "momentary:ExtinguishMasterCaution" {
			t.Errorf("%q: master caution %+v", key, st)
		}
	}
}

// The F-16 layout: no F-15C callback in its families, and the autopilot
// switches keep ALT HOLD / ATT HOLD; display = learning.
func TestCockpitF16Families(t *testing.T) {
	s, call := cockpitServer(t, "")
	c := getCockpit(t, call, "f16a_mlu_be")
	if c.Aircraft != "F-16" || !strings.EqualFold(c.KeyFile, "BMS - Auto.key") {
		t.Fatalf("%s %s", c.Aircraft, c.KeyFile)
	}
	for id, st := range c.States {
		if st.Status == "unknown" {
			t.Errorf("unknown: %s", id)
		}
		for _, p := range st.Positions {
			if strings.HasPrefix(p.Callback, "SimF15") {
				t.Errorf("%s: F-15C callback %s", id, p.Callback)
			}
		}
	}
	for id, want := range map[string]string{
		"MISC: PITCH Switch":         "latching:SimRightAPUp,SimRightAPMid,SimRightAPDown",
		"MISC: ROLL Switch":          "latching:SimLeftAPUp,SimLeftAPMid", // BE: HDG SEL / ATT HOLD
		"STICK: TRIM Left":           "momentary:AFAileronTrimLeft",
		"TEST: MAL & IND LTS Button": "momentary:SimMalIndLights,SimMalIndLightsOFF",
		"TQS: ANT ELEV Knob":         "buttons:SimRadarElevationUp,SimRadarElevationCenter,SimRadarElevationDown",
		"HMCS: HMSC Knob":            "buttons:SimHmsSymWheelUp,SimHmsSymWheelDn",
	} {
		st := c.States[id]
		if got := cbList(st); got != want {
			t.Errorf("%s: %s, want %s", id, got, want)
			continue
		}
		// the learning session asks for the same positions, in the same order
		rw := call("/api/learn", map[string]string{"action": "start", "family": id, "layout": "f16a_mlu_be"})
		if rw.Code != 200 {
			t.Fatalf("%s: %d %s", id, rw.Code, rw.Body)
		}
		var v struct{ Session learnView }
		json.Unmarshal(rw.Body.Bytes(), &v)
		var got []string
		for _, p := range v.Session.Positions {
			got = append(got, p.Callback)
		}
		if strings.Join(got, ",") != want[strings.Index(want, ":")+1:] {
			t.Errorf("%s: learned %v, shown %s", id, got, want)
		}
		call("/api/learn", map[string]string{"action": "cancel"})
	}
	_ = s
}

// Layout entries with "callbacks" are switches like the others: in the
// cockpit API, learnable, and exported.
func TestCockpitCallbacksEntries(t *testing.T) {
	s, call := cockpitServer(t, "")
	c := getCockpit(t, call, "f16a_mlu_be")
	id := "CB: SimSeatUp + SimSeatDown"
	found := false
	for _, x := range c.Switches {
		found = found || x.Family == id
	}
	st, ok := c.States[id]
	if !found || !ok || st.Status == "unknown" || cbList(st) != "buttons:SimSeatUp,SimSeatDown" || st.Label == "" {
		t.Fatalf("SEAT ADJ: in switches %v, state %+v", found, st)
	}
	if st := c.States["CB: SimPickle"]; cbList(st) != "momentary:SimPickle" {
		t.Errorf("ALT REL: %+v", st)
	}
	c15 := getCockpit(t, call, "F-15C_Pit")
	if st := c15.States["CB: SimF15NciNumpad1"]; st.Status == "unknown" || cbList(st) != "momentary:SimF15NciNumpad1" {
		t.Errorf("NCI 1: %+v", st)
	}

	// learn SEAT ADJ (two buttons) and export it
	rw := call("/api/learn", map[string]string{"action": "start", "family": id, "layout": "f16a_mlu_be"})
	if rw.Code != 200 {
		t.Fatalf("%d %s", rw.Code, rw.Body)
	}
	learnButtons(t, s, 700, 701)
	if rw := call("/api/learn", map[string]string{"action": "save"}); rw.Code != 200 {
		t.Fatalf("save: %d %s", rw.Code, rw.Body)
	}
	p := s.prof.Get()
	if len(p.Learned) != 1 || p.Learned[0].Family != id || p.Learned[0].Aircraft != "F-16" {
		t.Fatalf("%+v", p.Learned)
	}
	b, err := s.ownKey()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.Text, "SimSeatUp 700 -1 -2 0 0x0") || !strings.Contains(b.Text, "SimSeatDown 701 -1 -2 0 0x0") || !strings.Contains(b.Text, "# --- Glass Forge: "+id) {
		t.Errorf("export:\n%v", b.Diff)
	}
	if c := getCockpit(t, call, "f16a_mlu_be"); c.States[id].Status != "learned" {
		t.Errorf("not learned: %+v", c.States[id])
	}
}

// An F-15C switch goes into the F-15C twin, never into Glass Forge.key.
func TestF15CLearnedGoesToTwin(t *testing.T) {
	s, call := cockpitServer(t, "")
	id := "MCCP: MASTER CAUTION Button"
	if rw := call("/api/learn", map[string]string{"action": "start", "family": id, "layout": "F-15C_Pit"}); rw.Code != 200 {
		t.Fatalf("%d %s", rw.Code, rw.Body)
	}
	learnButtons(t, s, 702)
	if rw := call("/api/learn", map[string]string{"action": "save"}); rw.Code != 200 {
		t.Fatalf("save: %d %s", rw.Code, rw.Body)
	}
	if l := s.prof.Get().Learned; len(l) != 1 || l[0].Aircraft != "F-15C" {
		t.Fatalf("%+v", l)
	}
	b, err := s.ownKey()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(b.Text, "ExtinguishMasterCaution 702") || b.Twin == nil || !strings.Contains(b.Twin.Text, "ExtinguishMasterCaution 702 -1 -2 0 0x0") {
		t.Fatalf("twin %v\nF-16 diff %v", b.Twin != nil, b.Diff)
	}
	// the F-16 cockpit does not show it as learned
	if c := getCockpit(t, call, "f16a_mlu_be"); c.States["EYE: MASTER CAUTION Button"].Status == "learned" {
		t.Error("F-15C switch shown learned on the F-16")
	}
}

// A layout's "use" and "positions" decide what is shown and learned.
func TestLayoutUse(t *testing.T) {
	s, _ := cockpitServer(t, "")
	cat := s.last.Catalog
	for _, c := range []struct {
		x    lswitch
		want string
	}{
		{lswitch{Family: "TWA: POWER Button", Use: "toggle"}, "momentary:SimRwrPower"},
		{lswitch{Family: "ECM: Mode 1", Use: "toggle"}, "momentary:SimEcmMode1Toggle"},
		{lswitch{Family: "CMDS: CH Switch", Use: "toggle"}, "momentary:SimEWSChaffPower"},
		{lswitch{Family: "CMDS: PRGM Knob", Use: "steps"}, "buttons:SimEWSProgInc,SimEWSProgDec"},
		{lswitch{Family: "CMDS: PRGM Knob"}, "latching:SimEWSProgOne,SimEWSProgTwo,SimEWSProgThree,SimEWSProgFour"},
		{lswitch{Family: "AUDIO1: COMM 1 Knob", Use: "explicit"}, "latching:SimComm1PowerOn,SimComm1PowerOff"},
		{lswitch{Family: "SEAT: EJECT Handle", Positions: []string{"SimEject"}}, "momentary:SimEject"},
		{lswitch{Family: "MPO: MANUAL PITCH Switch"}, "momentary:SimMPO"},
		{lswitch{Family: "EXT: MASTER Switch/Knob", Positions: []string{"SimExtlMasterNorm", "SimExtlMasterOff"}}, "latching:SimExtlMasterNorm,SimExtlMasterOff"},
		{lswitch{Callbacks: []string{"SimF15FCRNctrOn", "SimF15FCRNctrOff"}, Use: "explicit"}, "latching:SimF15FCRNctrOn,SimF15FCRNctrOff"},
	} {
		e := effective(cat, "F-16", c.x)
		got := ""
		if e != nil {
			got = cbList(switchState{Kind: e.Plan.Kind, Positions: posStates(e)})
		}
		if got != c.want {
			t.Errorf("%+v: %s, want %s", c.x, got, c.want)
		}
	}
	// the F-15C engine master: ON from the guard family
	e := effective(cat, "F-15C", lswitch{Family: "ENG: L ENGINE MASTER Switch", Positions: []string{"SimF15EngineMasterSwitchLeftOnGuardClosed", "SimF15EngineMasterSwitchLeftOff"}})
	if e == nil || e.Plan.Kind != "latching" || e.Plan.Positions[0].Label != "Closed" || len(e.Family.Positions) != 4 {
		t.Errorf("%+v", e)
	}
}

var allLayouts = []string{"f16a_mlu", "f16a_mlu_be", "f16c_b30", "f16c_b30_gr", "f16c_b40", "f16c_b40o", "f16c_b50", "f16c_b50o", "F-15C_Pit"}

// The ACES II seat is a panel with its own drawing ("art") and three
// switches on both aircraft; each of its commands is in that one place.
func TestCockpitSeatPanel(t *testing.T) {
	_, call := cockpitServer(t, "")
	want := map[string]string{
		"EJECTION SAFETY LEVER": "latching:SimSeatOn,SimSeatOff",
		"EJECTION HANDLE":       "momentary:SimEject",
		"SEAT ADJ":              "buttons:SimSeatUp,SimSeatDown",
	}
	for _, lay := range allLayouts {
		c := getCockpit(t, call, lay)
		var panel *lpanel
		for i := range c.Panels {
			if c.Panels[i].ID == "seat_aces" {
				panel = &c.Panels[i]
			}
			if c.Panels[i].ID == "seatadj" || c.Panels[i].ID == "seat" {
				t.Errorf("%s: old seat panel %q still there", lay, c.Panels[i].ID)
			}
		}
		if panel == nil || panel.Name != "EJECTION SEAT (ACES II)" || panel.Art != "art/seat-aces2.svg" || len(panel.Rect) != 4 || panel.Rect[2] != 620 || panel.Rect[3] != 640 {
			t.Fatalf("%s: seat panel %+v", lay, panel)
		}
		got, owner := map[string]string{}, map[string][]string{}
		for _, x := range c.Switches {
			st := c.States[x.Family]
			if x.Panel == "seat_aces" {
				if x.Rect[0] < 0 || x.Rect[1] < 0 || x.Rect[0]+x.Rect[2] > 620 || x.Rect[1]+x.Rect[3] > 640 {
					t.Errorf("%s: %s outside the drawing: %v", lay, x.Family, x.Rect)
				}
				got[st.Label] = cbList(st)
			}
			for _, p := range st.Positions {
				switch p.Callback {
				case "SimSeatOn", "SimSeatOff", "SimSeatArm", "SimEject", "SimEjectNoDelay", "SimSeatUp", "SimSeatDown":
					owner[p.Callback] = append(owner[p.Callback], x.Panel+"/"+x.Family)
				}
			}
		}
		if len(got) != 3 {
			t.Errorf("%s: %d seat switches: %v", lay, len(got), got)
		}
		for name, w := range want {
			if got[name] != w {
				t.Errorf("%s: %s = %q, want %q", lay, name, got[name], w)
			}
		}
		for cb, o := range owner {
			if len(o) != 1 || !strings.HasPrefix(o[0], "seat_aces/") {
				t.Errorf("%s: %s is in %v", lay, cb, o)
			}
		}
	}
	// the drawing is served with the app
	rw := call("/layouts/art/seat-aces2.svg", nil)
	if rw.Code != 200 || !strings.HasPrefix(rw.Header().Get("Content-Type"), "image/svg+xml") || !strings.Contains(rw.Body.String(), "<svg") {
		t.Errorf("svg: %d %q", rw.Code, rw.Header().Get("Content-Type"))
	}
	if rw := call("/layouts/f16.json", nil); rw.Code != 404 {
		t.Errorf("layout data served: %d", rw.Code)
	}
}

// What the layouts of the audit of 12/12/2026 now show and learn, per
// layout, and the invariants: nothing unknown, a switch once per layout.
func TestLayoutsAuditFixes(t *testing.T) {
	_, call := cockpitServer(t, "")
	be := []string{"f16a_mlu", "f16a_mlu_be"}
	b50 := []string{"f16c_b50", "f16c_b50o", "f16c_b40"}
	b30 := []string{"f16c_b30", "f16c_b30_gr", "f16c_b40o"}
	type chk struct {
		layouts []string
		id      string
		want    string
	}
	var checks []chk
	add := func(ls []string, id, want string) { checks = append(checks, chk{ls, id, want}) }
	all16 := append(append(append([]string(nil), be...), b50...), b30...)
	add(all16, "MISC: PITCH Switch", "latching:SimRightAPUp,SimRightAPMid,SimRightAPDown")
	add(append(append([]string(nil), be...), b30...), "MISC: ROLL Switch", "latching:SimLeftAPUp,SimLeftAPMid")
	add(b50, "MISC: ROLL Switch", "latching:SimLeftAPUp,SimLeftAPMid,SimLeftAPDown")
	add(all16, "STICK: TRIM Left", "momentary:AFAileronTrimLeft")
	add(all16, "EXT: MASTER Switch/Knob", "latching:SimExtlMasterNorm,SimExtlMasterOff")
	add([]string{"f16a_mlu_be", "f16c_b50", "f16c_b30", "f16c_b30_gr"}, "TWA: POWER Button", "momentary:SimRwrPower")
	add([]string{"f16a_mlu", "f16c_b50", "f16c_b40o"}, "ECM: Mode 3", "momentary:SimEcmMode3Toggle")
	add(be, "CMDS: FL Switch", "momentary:SimEWSFlarePower")
	add(be, "CMDS: PRGM Knob", "buttons:SimEWSProgInc,SimEWSProgDec")
	add([]string{"f16c_b50"}, "CMDS: FL Switch", "latching:SimEWSFlareOn,SimEWSFlareOff")
	add([]string{"f16c_b50o", "f16c_b40"}, "AVIONICS: MAP Switch", "latching:SimMAPOn,SimMAPOff")
	add(b30, "AVIONICS: MAP Switch", "latching:SimMAPOn,SimMAPOff")
	add(all16, "MAIN: HSI HDG Knob", "buttons:SimHsiHeadingInc,SimHsiHeadingDec")
	add(b50, "CB: SimXBandAuxComDigit + SimYBandAuxComDigit", "latching:SimXBandAuxComDigit,SimYBandAuxComDigit")
	add(b50, "CB: SimCycleCenterAuxComDigit + SimDecCenterAuxComDigit", "buttons:SimCycleCenterAuxComDigit,SimDecCenterAuxComDigit")
	add(all16, "LEFT WALL: CANOPY", "latching:AFCanopyInc,AFCanopyStop,AFCanopyDec")
	add(all16, "LEFT WALL: SPIDER", "latching:AFCanopyLock,AFCanopyUnlock")
	f15 := []string{"F-15C_Pit"}
	add(f15, "SEAT: EJECT Handle", "momentary:SimEject")
	add(f15, "ENG: L ENGINE MASTER Switch", "latching:SimF15EngineMasterSwitchLeftOnGuardClosed,SimF15EngineMasterSwitchLeftOff")
	add(f15, "ENG: R ENGINE MASTER Switch", "latching:SimF15EngineMasterSwitchRightOnGuardClosed,SimF15EngineMasterSwitchRightOff")
	add(f15, "CB: SimF15NciNumpad3", "momentary:SimF15NciNumpad3")
	add(f15, "MISC: LDG LIGHT Switch", "latching:SimLandingLightUp,SimLandingLightMid,SimLandingLightDown")
	add(f15, "MIP: HSI CRS Knob", "buttons:SimHsiCourseInc,SimHsiCourseDec")
	add(f15, "TEWS: Left EWWS Switch", "latching:SimF15TEWSEwwsTone,SimF15TEWSEwwsDefeat")
	for _, c := range checks {
		for _, lay := range c.layouts {
			if got := cbList(getCockpit(t, call, lay).States[c.id]); got != c.want {
				t.Errorf("%s: %s = %s, want %s", lay, c.id, got, c.want)
			}
		}
	}
	// GPS, DL and MAP are three separate rects (DL used to sit on MAP)
	for _, lay := range append([]string{"f16c_b50o", "f16c_b40"}, b30...) {
		r := map[string][]int{}
		for _, x := range getCockpit(t, call, lay).Switches {
			r[x.Family] = x.Rect
		}
		for _, p := range [][2]string{{"AVIONICS: GPS Switch", "AVIONICS: DL Switch"}, {"AVIONICS: DL Switch", "AVIONICS: MAP Switch"}} {
			a, b := r[p[0]], r[p[1]]
			if a == nil || b == nil || a[1]+a[3] > b[1] {
				t.Errorf("%s: %s %v and %s %v overlap", lay, p[0], a, p[1], b)
			}
		}
	}
	// labels: TEWS (the key file has them swapped) and the engine master ON
	c15 := getCockpit(t, call, "F-15C_Pit")
	if st := c15.States["TEWS: Left EWWS Switch"]; st.Positions[0].Label != "TONE" || st.Positions[1].Label != "DEFEAT" {
		t.Errorf("TEWS: %+v", st.Positions)
	}
	if st := c15.States["ENG: L ENGINE MASTER Switch"]; st.Positions[0].Label != "ON" {
		t.Errorf("engine master: %+v", st.Positions)
	}
	// the F-15C duplicate of the ILS volume is gone
	if _, ok := c15.States["AUDIO2: ILS Knob"]; ok {
		t.Error("AUDIO2: ILS Knob is still on the F-15C layout")
	}
	for _, lay := range allLayouts {
		c := getCockpit(t, call, lay)
		seen := map[string]bool{}
		for _, x := range c.Switches {
			if seen[x.Family] {
				t.Errorf("%s: %s twice", lay, x.Family)
			}
			seen[x.Family] = true
		}
		for id, st := range c.States {
			if st.Status == "unknown" {
				t.Errorf("%s: unknown %s", lay, id)
			}
		}
	}
}

// learnButtons presses and releases each button in turn, one per position.
func learnButtons(t *testing.T, s *server, bms ...int) {
	t.Helper()
	s.learn.mu.Lock()
	defer s.learn.mu.Unlock()
	at := time.Now()
	for _, b := range bms {
		s.learn.sess.Feed(b, true, at)
		at = at.Add(200 * time.Millisecond)
		s.learn.sess.Feed(b, false, at)
		at = at.Add(800 * time.Millisecond)
	}
	if s.learn.sess.Phase() != learn.Done {
		t.Fatalf("not done: %v %v", s.learn.sess.Phase(), s.learn.sess.Err())
	}
}

func posStates(e *effSwitch) []positionState {
	var out []positionState
	for _, p := range e.Plan.Positions {
		out = append(out, positionState{Label: p.Label, Callback: p.Callback})
	}
	return out
}

// A switch learned by an earlier version (no aircraft) is still shown and
// written into Glass Forge.key.
func TestLegacyLearnedSwitch(t *testing.T) {
	s, call := cockpitServer(t, "")
	s.prof.Update(func(p *profile.Profile) bool {
		p.SetLearned(profile.LearnedSwitch{Family: "GEAR: PARKING BRAKE Switch", Bindings: []profile.LearnedInput{
			{Position: "ON", Callback: "SimParkingBrakeUp", BMS: 572},
			{Position: "ANTI SKID", Callback: "SimParkingBrakeMid", BMS: 572, Release: true},
		}})
		return true
	})
	c := getCockpit(t, call, "f16a_mlu_be")
	st := c.States["GEAR: PARKING BRAKE Switch"]
	if st.Status != "learned" || len(st.Positions) != 3 || len(st.Positions[0].Buttons) != 1 || st.Positions[0].Buttons[0] != 572 {
		t.Fatalf("%+v", st)
	}
	b, err := s.ownKey()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.Text, "SimParkingBrakeUp 572 -1 -2 0 0x0") || b.Twin != nil {
		t.Errorf("export: twin %v, diff %v", b.Twin != nil, b.Diff)
	}
}

// copyConfig copies the files of a folder (not the sub folders) into another.
func copyConfig(t *testing.T, from, to string) {
	t.Helper()
	ents, err := os.ReadDir(from)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(to, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		if e.IsDir() {
			continue
		}
		b, err := os.ReadFile(filepath.Join(from, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(to, e.Name()), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// N1: ENGINE MASTER ON borrows the Closed callback of the guard family. The
// builder's own DX line of that callback (his guard micro-switch) must stay
// when the switch is learned, and the other way round.
func TestSharedCallbackKeepsBaseLine(t *testing.T) {
	s, call := cockpitServer(t, "")
	shared := s.sharedCallbacks(s.last, "F-15C")
	for _, cb := range []string{"SimF15EngineMasterSwitchLeftOnGuardClosed", "SimF15EngineMasterSwitchRightOnGuardClosed"} {
		if !shared[cb] {
			t.Fatalf("%s should be shared: %v", cb, shared)
		}
	}
	if shared["SimF15EngineMasterSwitchLeftOff"] {
		t.Error("Off is not shared")
	}
	// the builder's key files, with a DX line for the guard
	root := t.TempDir()
	cfg := bmsdir.ConfigDir(s.set.BMSDir)
	newCfg := filepath.Join(root, "User", "Config")
	copyConfig(t, cfg, newCfg)
	twin := filepath.Join(newCfg, "BMS - Auto-F15ABCD.key")
	data, err := os.ReadFile(twin)
	if err != nil {
		t.Fatal(err)
	}
	const mine = "SimF15EngineMasterSwitchLeftOnGuardClosed 300 -1 -2 0 0x0 0"
	if err := os.WriteFile(twin, append(data, []byte("\r\n"+mine+"\r\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, fam := range []string{"ENG: L ENGINE MASTER Switch", "ENG: L ENGINE MASTER Guard"} {
		s.prof.Update(func(p *profile.Profile) bool { p.Learned = nil; return true })
		if rw := call("/api/learn", map[string]string{"action": "start", "family": fam, "layout": "F-15C_Pit"}); rw.Code != 200 {
			t.Fatalf("%s: %d %s", fam, rw.Code, rw.Body)
		}
		learnButtons(t, s, 301, 302)
		if rw := call("/api/learn", map[string]string{"action": "save"}); rw.Code != 200 {
			t.Fatalf("save: %d %s", rw.Code, rw.Body)
		}
		orig := s.set.BMSDir
		s.set.BMSDir = root
		b, err := s.ownKey()
		s.set.BMSDir = orig
		if err != nil {
			t.Fatal(err)
		}
		if b.Twin == nil {
			t.Fatalf("%s: no twin", fam)
		}
		for _, d := range b.Twin.Diff {
			if d.Op == "-" && strings.Contains(d.Text, "OnGuardClosed 300") {
				t.Errorf("%s: base line purged: %+v", fam, d)
			}
		}
		if !strings.Contains(b.Twin.Text, mine) {
			t.Errorf("%s: the builder's line is gone", fam)
		}
		if !strings.Contains(b.Twin.Text, "SimF15EngineMasterSwitchLeftOnGuardClosed 301 -1 -2 0 0x0") &&
			!strings.Contains(b.Twin.Text, "SimF15EngineMasterSwitchLeftOnGuardClosed 302 -1 -2 0 0x0") {
			t.Errorf("%s: the learned line is missing\n%v", fam, b.Twin.Diff)
		}
	}
}

// bmsWithKey: a BMS folder made of the test one (Data, Docs, Tools linked)
// whose "BMS - Auto.key" is changed by edit.
func bmsWithKey(t *testing.T, edit func(string) string) string {
	t.Helper()
	const src = "../../testdata/bms"
	abs, err := filepath.Abs(src)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	for _, d := range []string{"Data", "Docs", "Tools"} {
		if err := os.Symlink(filepath.Join(abs, d), filepath.Join(root, d)); err != nil {
			t.Skip("no symlinks: ", err)
		}
	}
	cfg := filepath.Join(root, "User", "Config")
	copyConfig(t, filepath.Join(abs, "User", "Config"), cfg)
	p := filepath.Join(cfg, "BMS - Auto.key")
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(edit(string(b))), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

func findingsOf(t *testing.T, call func(string, any) *httptest.ResponseRecorder, path string) map[string]string {
	t.Helper()
	rw := call(path, nil)
	if rw.Code != 200 {
		t.Fatalf("%d %s", rw.Code, rw.Body)
	}
	var r struct {
		Report struct {
			Findings []struct{ Code, Title, Family string }
		}
	}
	if err := json.Unmarshal(rw.Body.Bytes(), &r); err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, f := range r.Report.Findings {
		if f.Family != "" {
			out[f.Family] += f.Code + ";"
		}
	}
	return out
}

// N2 and N3: a finding that the sheet makes moot is neither on the cockpit
// page nor in Troubleshoot (asked with the sheet), but stays for the sheets
// it applies to.
func TestFindingsFollowTheSheet(t *testing.T) {
	s, call := cockpitServer(t, "")
	root := bmsWithKey(t, func(k string) string {
		var out []string
		for _, l := range strings.Split(k, "\n") {
			if strings.HasPrefix(l, "SimLeftAPDown 599 -1 -2") {
				continue // ROLL: no STRG SEL, as on a B30
			}
			out = append(out, l)
		}
		return strings.Join(out, "\n") + "\r\nSimEWSChaffPower 600 -1 -2 0 0x0 0\r\n"
	})
	s.set.BMSDir = root
	rw := call("/api/report", nil)
	if rw.Code != 200 {
		t.Fatalf("%d %s", rw.Code, rw.Body)
	}
	all := findingsOf(t, call, "/api/report")
	if !strings.Contains(all["MISC: ROLL Switch"], "switch-incomplete") || !strings.Contains(all["CMDS: CH Switch"], "switch-toggle") {
		t.Fatalf("the test key does not make the findings: %v", all)
	}
	for _, c := range []struct {
		layout      string
		roll, chaff string // finding wanted, or "no"
	}{
		{"f16c_b30", "no", "switch-toggle"}, // B30: ROLL has 2 positions; CH is not "toggle" there
		{"f16a_mlu_be", "no", "no"},         // BE: ROLL 2 positions, CH toggle
		{"f16c_b50", "switch-incomplete", "switch-toggle"},
	} {
		got := findingsOf(t, call, "/api/report?layout="+c.layout)
		for fam, want := range map[string]string{"MISC: ROLL Switch": c.roll, "CMDS: CH Switch": c.chaff} {
			has := got[fam] != ""
			if (want == "no") == has || (has && !strings.Contains(got[fam], want)) {
				t.Errorf("%s %s: findings %q, want %s", c.layout, fam, got[fam], want)
			}
		}
		// the cockpit page agrees
		cp := getCockpit(t, call, c.layout)
		if st := cp.States["MISC: ROLL Switch"]; c.roll == "no" && (st.Status == "partial" || st.Finding != "") {
			t.Errorf("%s: ROLL %+v", c.layout, st)
		} else if c.roll != "no" && st.Status != "partial" {
			t.Errorf("%s: ROLL %+v", c.layout, st)
		}
	}
	// the result kept for the other sheets is whole
	if f := findingsOf(t, call, "/api/report"); !strings.Contains(f["MISC: ROLL Switch"], "switch-incomplete") {
		t.Errorf("findings lost: %v", f)
	}
}

// N4: the canopy spider is the family LEFT WALL: SPIDER (LOCK / UNLOCK), not a
// "callbacks" entry; its Toggle line is purged when it is learned, and a
// profile that learned it under the old id keeps it.
func TestSpiderIsAFamily(t *testing.T) {
	s, call := cockpitServer(t, "")
	c := getCockpit(t, call, "f16a_mlu_be")
	n := 0
	for _, x := range c.Switches {
		if strings.Contains(x.Name, "spider") {
			n++
			if x.Family != "LEFT WALL: SPIDER" || len(x.Callbacks) != 0 {
				t.Errorf("%+v", x)
			}
		}
		if strings.HasPrefix(x.Family, "CB: AFCanopy") {
			t.Errorf("old entry %+v", x)
		}
	}
	if n != 1 {
		t.Fatalf("%d spider switches", n)
	}
	st := c.States["LEFT WALL: SPIDER"]
	if st.Kind != "latching" || cbList(st) != "latching:AFCanopyLock,AFCanopyUnlock" || st.Positions[0].Label != "LOCK" || st.Positions[1].Label != "UNLOCK" {
		t.Fatalf("%+v", st)
	}
	if p := s.purgeOf(s.last, profile.LearnedSwitch{Family: "LEFT WALL: SPIDER", Aircraft: "F-16"}); !contains(p, "AFCanopyLockToggle") {
		t.Errorf("purge %v", p)
	}
}
