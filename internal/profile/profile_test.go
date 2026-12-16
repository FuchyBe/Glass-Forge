package profile

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestNewSaveReload(t *testing.T) {
	d := t.TempDir()
	s, err := Open(d, "0.1.0-alpha.2")
	if err != nil {
		t.Fatal(err)
	}
	s.Update(func(p *Profile) bool {
		return p.SetIgnored("BMS - Auto.key", "switch-toggle", "Safety Lever — toggle", true)
	})
	s2, _ := Open(d, "0.1.0-alpha.3")
	p := s2.Get()
	if !p.IsIgnored("bms - auto.key", "switch-toggle", "Safety Lever — toggle") || p.SavedBy != "0.1.0-alpha.2" {
		t.Fatalf("reload: %+v", p)
	}
}

// A file written by a newer version keeps its unknown fields.
func TestNewerFieldsKept(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "profile.json"), []byte(`{"schema":7,"ignored":[],"panels":[{"id":"ICP"}],"hardware":{"x":1}}`), 0o644)
	s, _ := Open(d, "old")
	s.Update(func(p *Profile) bool { return p.SetIgnored("k", "c", "t", true) })
	b, _ := os.ReadFile(filepath.Join(d, "profile.json"))
	if !strings.Contains(string(b), `"panels"`) || !strings.Contains(string(b), `"hardware"`) || !strings.Contains(string(b), `"schema": 7`) {
		t.Fatalf("lost fields: %s", b)
	}
}

// An old file is upgraded, with a copy before.
func TestMigrationCopy(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "profile.json"), []byte(`{"savedBy":"hand"}`), 0o644)
	s, _ := Open(d, "new")
	if s.Notice == "" {
		t.Error("no notice")
	}
	if _, err := os.Stat(filepath.Join(d, "history", "before-schema-1.json")); err != nil {
		t.Error("no copy before upgrade")
	}
	var doc map[string]any
	b, _ := os.ReadFile(filepath.Join(d, "profile.json"))
	json.Unmarshal(b, &doc)
	if doc["schema"].(float64) != Schema {
		t.Errorf("schema %v", doc["schema"])
	}
}

func TestUnreadableKept(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "profile.json"), []byte(`{broken`), 0o644)
	s, _ := Open(d, "v")
	if s.Notice == "" || len(s.History()) != 1 {
		t.Errorf("notice %q history %v", s.Notice, s.History())
	}
}

func TestHistoryPrunedAndRestore(t *testing.T) {
	d := t.TempDir()
	s, _ := Open(d, "v")
	for i := 0; i < KeepHistory+5; i++ {
		n := i
		s.Update(func(p *Profile) bool { return p.SetIgnored("k", "c", string(rune('A'+n)), true) })
	}
	h := s.History()
	if len(h) != KeepHistory {
		t.Fatalf("history %d", len(h))
	}
	if err := s.Restore(h[len(h)-1]); err != nil {
		t.Fatal(err)
	}
	if n := len(s.Get().Ignored); n >= KeepHistory+5 {
		t.Errorf("restore kept %d", n)
	}
}

func TestConflictCopy(t *testing.T) {
	d := t.TempDir()
	s, _ := Open(d, "v")
	s.Update(func(p *Profile) bool { return p.SetIgnored("k", "c", "1", true) })
	// another PC writes the synced file
	os.WriteFile(filepath.Join(d, "profile.json"), []byte(`{"schema":1,"ignored":[]}`), 0o644)
	s.Update(func(p *Profile) bool { return p.SetIgnored("k", "c", "2", true) })
	found := false
	for _, h := range s.History() {
		if strings.HasPrefix(h, "conflict-") {
			found = true
		}
	}
	if !found {
		t.Error("no conflict copy")
	}
}

func TestMoveExportImport(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	s, _ := Open(a, "v")
	s.Update(func(p *Profile) bool { return p.SetIgnored("k", "c", "x", true) })
	if adopted, err := s.MoveTo(b); err != nil || adopted {
		t.Fatal(adopted, err)
	}
	if _, err := os.Stat(filepath.Join(b, "profile.json")); err != nil {
		t.Fatal("not moved")
	}
	var buf bytes.Buffer
	s.Export(&buf)
	s.Update(func(p *Profile) bool { return p.SetIgnored("k", "c", "x", false) })
	if err := s.Import(buf.Bytes()); err != nil {
		t.Fatal(err)
	}
	if !s.Get().IsIgnored("k", "c", "x") {
		t.Error("import")
	}
	if err := s.Import([]byte("hello")); err == nil {
		t.Error("garbage accepted")
	}
	// moving onto a folder that already has a profile adopts it
	c := t.TempDir()
	os.WriteFile(filepath.Join(c, "profile.json"), []byte(`{"schema":1,"ignored":[{"keyFile":"other","code":"c","title":"y"}]}`), 0o644)
	if adopted, _ := s.MoveTo(c); !adopted || !s.Get().IsIgnored("other", "c", "y") {
		t.Error("existing profile not adopted")
	}
}

// Every profile saved by a published version must open in this one, with
// nothing lost. Add the file of each new version to testdata.
func TestPreviousVersionsOpen(t *testing.T) {
	files, _ := filepath.Glob("testdata/profile-*.json")
	if len(files) == 0 {
		t.Fatal("no previous profiles in testdata")
	}
	for _, f := range files {
		d := t.TempDir()
		b, _ := os.ReadFile(f)
		os.WriteFile(filepath.Join(d, "profile.json"), b, 0o644)
		s, err := Open(d, "test")
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		p := s.Get()
		if len(p.Ignored) == 0 || !p.IsIgnored("BMS - Auto.key", "switch-toggle", "Safety Lever — toggle command on a button") {
			t.Errorf("%s: reviewed findings lost: %+v", f, p.Ignored)
		}
	}
}

func TestBoards(t *testing.T) {
	d := t.TempDir()
	s, _ := Open(d, "a3")
	now := time.Now()
	s.Update(func(p *Profile) bool {
		return p.SeeBoard(Board{Identity: "231D:0200/sn/X", Product: "ICP", Buttons: 128}, now)
	})
	s.Update(func(p *Profile) bool { return p.SetBoardLabel("231D:0200/sn/X", "Left console") })
	s2, _ := Open(d, "a3")
	if b, ok := s2.Get().Board("231D:0200/sn/X"); !ok || b.Label != "Left console" {
		t.Fatalf("%+v", b)
	}
	// an alpha.2 copy keeps the boards it does not know
	b, _ := os.ReadFile(filepath.Join(d, "profile.json"))
	if !strings.Contains(string(b), `"boards"`) {
		t.Error("boards not written")
	}
}

func TestAlpha3BoardsKept(t *testing.T) {
	d := t.TempDir()
	b, _ := os.ReadFile("testdata/profile-0.1.0-alpha.3.json")
	os.WriteFile(filepath.Join(d, "profile.json"), b, 0o644)
	s, _ := Open(d, "0.1.0-alpha.4")
	if bd, ok := s.Get().Board("4098:BF06/sn/FC6360721426632194666012"); !ok || bd.Label != "ICP" {
		t.Errorf("board lost: %+v", bd)
	}
}

func TestAlpha4LearnedKept(t *testing.T) {
	d := t.TempDir()
	b, _ := os.ReadFile("testdata/profile-0.1.0-alpha.4.json")
	os.WriteFile(filepath.Join(d, "profile.json"), b, 0o644)
	s, _ := Open(d, "0.1.0-alpha.5")
	p := s.Get()
	if len(p.Learned) != 1 || len(p.Learned[0].Bindings) != 2 || p.BaseKey != "BMS - Auto.key" {
		t.Errorf("learned lost: %+v", p.Learned)
	}
}

func TestAlpha72OpensAndKeepsFreeJoy(t *testing.T) {
	d := t.TempDir()
	b, _ := os.ReadFile("testdata/profile-0.1.0-alpha.7.2.json")
	os.WriteFile(filepath.Join(d, "profile.json"), b, 0o644)
	s, err := Open(d, "0.1.0-alpha.8")
	if err != nil {
		t.Fatal(err)
	}
	p := s.Get()
	if p.Virtual == nil || len(p.Virtual.Rules) != 1 || len(p.Boards) != 1 || len(p.Learned) != 1 {
		t.Fatalf("alpha.7.2 work lost: %+v", p)
	}
	s.Update(func(p *Profile) bool {
		p.FreeJoy = append(p.FreeJoy, FreeJoyConfig{Board: p.Boards[0].Identity, VID: 0x0483, PID: 0x5765, Name: "STM32Card_11", File: "STM32Card_11.cfg", Text: "[DeviceUsbConfig]\n"})
		return true
	})
	s2, _ := Open(d, "0.1.0-alpha.8")
	if f := s2.Get().FreeJoy; len(f) != 1 || f[0].PID != 0x5765 || f[0].Text == "" {
		t.Fatalf("freejoy not kept: %+v", f)
	}
}

// An alpha.13 profile (modules, keySources, keyLearned, a field of a newer
// version) opens unchanged; the BMS Glass commands are an additive field:
// the schema stays and nothing of the older work is lost.
func TestAlpha13OpensAndKeepsGlassCmds(t *testing.T) {
	d := t.TempDir()
	b, err := os.ReadFile("testdata/profile-0.1.0-alpha.13.json")
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(d, "profile.json"), b, 0o644)
	s, err := Open(d, "0.1.0-alpha.14")
	if err != nil {
		t.Fatal(err)
	}
	p := s.Get()
	if p.Schema != 1 || p.GlassCmds != nil || len(p.Learned) != 2 || len(p.Boards) != 2 || len(p.FreeJoy) != 1 ||
		len(p.Modules) != 5 || len(p.KeySources) != 1 || len(p.KeyLearned) != 1 || p.Virtual == nil || p.BaseKey != "BMS - Auto.key" || len(p.Ignored) != 1 {
		t.Fatalf("alpha.13 work lost: %+v", p)
	}
	at := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	s.Update(func(p *Profile) bool {
		p.GlassCmds = &GlassCmds{F16: []string{"SimICPTILS", "SimICPILS"}, F15: []string{"SimICPILS"}, From: "http://localhost:8740/", At: at}
		return true
	})
	s2, _ := Open(d, "0.1.0-alpha.14")
	p = s2.Get()
	g := p.GlassCmds
	if g == nil || len(g.F16) != 2 || len(g.F15) != 1 || g.From != "http://localhost:8740/" || !g.At.Equal(at) {
		t.Fatalf("glass commands not kept: %+v", g)
	}
	if len(p.Learned) != 2 || len(p.KeySources) != 1 || len(p.KeyLearned) != 1 || len(p.Modules) != 5 {
		t.Fatalf("older work lost after the save: %+v", p)
	}
	out, _ := os.ReadFile(filepath.Join(d, "profile.json"))
	if !strings.Contains(string(out), `"futureField"`) || !strings.Contains(string(out), `"glassCmds"`) || !strings.Contains(string(out), `"schema": 1`) {
		t.Errorf("fields not kept:\n%s", out)
	}
	var doc map[string]json.RawMessage
	json.Unmarshal(out, &doc)
	if _, ok := doc["glassCmds"]; !ok {
		t.Error("glassCmds missing")
	}
}

// An alpha.14 profile opens unchanged; its learned switches have no
// aircraft (F-16 file, shown on every cockpit), and a switch learned on the
// F-15C now keeps its aircraft without replacing the F-16 one.
func TestAlpha14LearnedAircraft(t *testing.T) {
	d := t.TempDir()
	b, err := os.ReadFile("testdata/profile-0.1.0-alpha.14.json")
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(d, "profile.json"), b, 0o644)
	s, err := Open(d, "0.1.0-alpha.15")
	if err != nil {
		t.Fatal(err)
	}
	p := s.Get()
	if p.Schema != 1 || len(p.Learned) != 2 || p.GlassCmds == nil || len(p.KeyLearned) != 1 || p.Learned[0].Aircraft != "" || p.Learned[0].Plane() != "F-16" {
		t.Fatalf("alpha.14 work lost: %+v", p)
	}
	if !Shows(p.Learned[0].Aircraft, "F-15C") || !Shows(p.Learned[0].Aircraft, "F-16") || Shows("F-15C", "F-16") {
		t.Error("Shows")
	}
	park := p.Learned[0].Family
	s.Update(func(p *Profile) bool {
		p.SetLearned(LearnedSwitch{Family: park, Aircraft: "F-16", Bindings: []LearnedInput{{Position: "ON", Callback: "SimParkingBrakeUp", BMS: 5}}})
		p.SetLearned(LearnedSwitch{Family: "MCCP: MASTER CAUTION Button", Aircraft: "F-15C", Bindings: []LearnedInput{{Position: "Push", Callback: "ExtinguishMasterCaution", BMS: 6}}})
		p.SetLearned(LearnedSwitch{Family: park, Aircraft: "F-15C", Bindings: []LearnedInput{{Position: "ON", Callback: "SimParkingBrakeUp", BMS: 7}}})
		return true
	})
	s2, _ := Open(d, "0.1.0-alpha.15")
	p = s2.Get()
	if len(p.Learned) != 4 || p.Learned[0].Aircraft != "F-16" || p.Learned[0].Bindings[0].BMS != 5 || p.Learned[2].Aircraft != "F-15C" || p.Learned[3].Bindings[0].BMS != 7 {
		t.Fatalf("%+v", p.Learned)
	}
	out, _ := os.ReadFile(filepath.Join(d, "profile.json"))
	if !strings.Contains(string(out), `"aircraft": "F-15C"`) || !strings.Contains(string(out), `"futureField"`) || !strings.Contains(string(out), `"glassCmds"`) {
		t.Errorf("not kept:\n%s", out)
	}
	s2.Update(func(p *Profile) bool { return p.ForgetLearned(park, "F-15C") })
	if l := s2.Get().Learned; len(l) != 3 || l[0].Family != park || l[0].Aircraft != "F-16" {
		t.Fatalf("forget F-15C: %+v", l)
	}
	s2.Update(func(p *Profile) bool { return p.ForgetLearned(park, "") })
	if l := s2.Get().Learned; len(l) != 2 {
		t.Fatalf("forget all: %+v", l)
	}
}

// A switch learned under an id that a layout no longer gives keeps its work
// under the new id; one learned under both keeps the new one.
func TestRenamedFamilies(t *testing.T) {
	old := `{"schema":` + strconv.Itoa(Schema) + `,"learned":[
 {"family":"CB: AFCanopyLock + AFCanopyUnlock","aircraft":"F-16","bindings":[{"position":"LOCK","callback":"AFCanopyLock","bms":10}]},
 {"family":"CB: AFCanopyLock + AFCanopyUnlock","aircraft":"F-15C","bindings":[{"position":"LOCK","callback":"AFCanopyLock","bms":11}]},
 {"family":"LEFT WALL: SPIDER","aircraft":"F-15C","bindings":[{"position":"LOCK","callback":"AFCanopyLock","bms":12}]}]}`
	p, _, err := decode([]byte(old))
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Learned) != 2 || p.Learned[0].Family != "LEFT WALL: SPIDER" || p.Learned[0].Bindings[0].BMS != 10 || p.Learned[1].Bindings[0].BMS != 12 {
		t.Fatalf("%+v", p.Learned)
	}
}

// An alpha.16 profile (no LED outputs) opens unchanged; LED boards added by
// alpha.17 are saved next to the older work and to fields of a newer
// version, and read back.
func TestAlpha16OpensAndKeepsOutputs(t *testing.T) {
	d := t.TempDir()
	b, err := os.ReadFile("testdata/profile-0.1.0-alpha.16.json")
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(d, "profile.json"), b, 0o644)
	s, err := Open(d, "0.1.0-alpha.17")
	if err != nil {
		t.Fatal(err)
	}
	p := s.Get()
	if p.Schema != Schema || len(p.Learned) != 2 || p.GlassCmds == nil || len(p.Outputs) != 0 || len(p.Modules) != 5 {
		t.Fatalf("alpha.16 work lost: %+v", p)
	}
	err = s.Update(func(p *Profile) bool {
		p.SetLedBoard(LedBoard{Serial: "A1B2C3D4E5F60718", Name: "Caution panel", Kind: "uno",
			Direct: []LedPin{{Pin: 2}, {Pin: 3, Low: true}}, MaxCount: 1, MaxDIN: 10, MaxCLK: 11, MaxCS: 12, Intensity: 8,
			Map: map[string]int{"MasterCaution": 0, "FLCS": 2, "EngineFault": 65}, Invert: map[string]bool{"FLCS": true}})
		p.SetLedBoard(LedBoard{Serial: "0000000000000002", Kind: "mega2560"})
		return true
	})
	if err != nil {
		t.Fatal(err)
	}
	s2, _ := Open(d, "0.1.0-alpha.17")
	p = s2.Get()
	lb, ok := p.LedBoard("A1B2C3D4E5F60718")
	if !ok || lb.Name != "Caution panel" || len(lb.Direct) != 2 || !lb.Direct[1].Low || lb.MaxCount != 1 || lb.MaxCS != 12 || lb.Map["EngineFault"] != 65 || !lb.Invert["FLCS"] || len(p.Outputs) != 2 {
		t.Fatalf("outputs not read back: %+v", p.Outputs)
	}
	if len(p.Learned) != 2 || p.Learned[0].Aircraft != "F-16" || p.GlassCmds == nil {
		t.Fatalf("older work lost: %+v", p)
	}
	out, _ := os.ReadFile(filepath.Join(d, "profile.json"))
	if !strings.Contains(string(out), `"futureField"`) || !strings.Contains(string(out), `"outputs"`) {
		t.Errorf("not kept:\n%s", out)
	}
	s2.Update(func(p *Profile) bool { return p.ForgetLedBoard("0000000000000002") })
	if l := s2.Get().Outputs; len(l) != 1 || l[0].Serial != "A1B2C3D4E5F60718" {
		t.Fatalf("forget: %+v", l)
	}
}

// An alpha.17 profile (LED boards without panels) opens unchanged; the
// panels of alpha.18 are saved and read back with the rest of the board.
func TestAlpha17OpensAndKeepsPanels(t *testing.T) {
	d := t.TempDir()
	b, err := os.ReadFile("testdata/profile-0.1.0-alpha.17.json")
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(d, "profile.json"), b, 0o644)
	s, err := Open(d, "0.1.0-alpha.18")
	if err != nil {
		t.Fatal(err)
	}
	lb, ok := s.Get().LedBoard("5EED00C0FFEE0017")
	if !ok || lb.Name != "Caution panel" || lb.MaxCount != 1 || !lb.Direct[1].Low || lb.Map["EngineFault"] != 9 || !lb.Invert["FLCS"] || len(lb.Panels) != 0 {
		t.Fatalf("alpha.17 board lost: %+v", lb)
	}
	err = s.Update(func(p *Profile) bool {
		lb.Panels = []string{"CAUTION", "GLARESHIELD"}
		p.SetLedBoard(lb)
		return true
	})
	if err != nil {
		t.Fatal(err)
	}
	s2, _ := Open(d, "0.1.0-alpha.18")
	lb2, _ := s2.Get().LedBoard("5EED00C0FFEE0017")
	if !reflect.DeepEqual(lb2.Panels, []string{"CAUTION", "GLARESHIELD"}) || lb2.Map["MasterCaution"] != 0 || len(s2.Get().Modules) == 0 {
		t.Fatalf("panels not read back: %+v", lb2)
	}
}
