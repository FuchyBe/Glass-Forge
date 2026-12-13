package catalog

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"glassforge/internal/keyfile"
)

// Real labels of the BMS key files named in the audit of 12/12/2026.
func TestClassifyRealLabels(t *testing.T) {
	for _, c := range []struct {
		family, label string
		want          PosKind
	}{
		{"MISC: PITCH Switch", "ALT HOLD", Explicit},
		{"MISC: PITCH Switch", "ATT HOLD", Explicit},
		{"MISC: PITCH Switch", "A/P OFF", Explicit},
		{"MISC: ROLL Switch", "ATT HOLD", Explicit},
		{"MISC: ROLL Switch", "HDG SEL", Explicit},
		{"CAS: ALT HOLD Switch", "ON", Explicit},
		{"MISC: PITCH Switch", "Cycle (also Combat AP)", Relative},
		{"TEST: MAL & IND LTS Button", "Hold", Momentary},
		{"TEST: MAL & IND LTS Button", "Release", Release},
		{"SEAT: EJECT Handle", "Hold For Eject", Momentary},
		{"SEAT: EJECT Handle", "No Delay", Explicit},
		{"AUX: M-4 CODE Switch", "HOLD", Momentary},
		{"AUX: M-4 CODE Switch", "ZERO", Explicit},
		{"TQS: Left Throttle", "CUTOFF (hold)", Momentary},
		{"THR: Left Throttle", "OFF (hold)", Momentary},
		{"MCCP: MASTER CAUTION Button", "Push", Momentary},
		{"NCI: MARK Btn", "Press", Momentary},
		{"THR: SPEEDBRAKE Switch", "Fwd (Latched Closed)", Momentary},
		{"THR: SPEEDBRAKE Switch", "Fwd (Simulate Middle Position)", Momentary},
		{"TQS: MAN RANGE Knob", "UNCAGE", Momentary},
		{"TQS: MAN RANGE Knob", "Up", Relative},
		{"GEAR: HOOK Switch", "UP", Explicit},
		{"AUX: CHANNEL", "Toggle Band X/Y", Relative},
		{"HUD: DED Data Switch", "Step Dn", Relative},
		{"AUDIO1: COMM 1 Knob", "Volume Incr", Relative},
		{"AUDIO1: COMM 1 Knob", "Power On", Explicit},
		{"HMCS: HMSC Knob", "Brightness Decr", Relative},
		{"TQS: ANT ELEV Knob", "Tilt Up", Relative},
		{"TQS: ANT ELEV Knob", "Center", Explicit},
		{"ICP: FLIR Rocker", "Level Down", Relative},
		{"MAIN: Altimeter Pressure Knob", "Decr. 1 degree", Relative},
		{"FCTRL: ENGINE", "Togg. Thrust Reverser", Relative},
		{"AVTR: AVTR Switch", "Toggle ON / OFF", Relative},
		{"CKPIT: NAVOPS", "Release Catapult Trigger", Explicit},
		{"TWA: POWER Button", "On", Explicit},
	} {
		if got := classify(c.family, c.label); got != c.want {
			t.Errorf("%s - %s: %d, want %d", c.family, c.label, got, c.want)
		}
	}
}

func TestToggleAndDirection(t *testing.T) {
	for _, l := range []string{"Toggle", "Cycle", "Toggle Band X/Y", "Toggle Power", "Toggle IDLE/OFF", "Cycle  1 / OFF / 2", "Toggle 4x"} {
		if !IsToggle(l) || Direction(l) != 0 {
			t.Errorf("%q: toggle %v direction %d", l, IsToggle(l), Direction(l))
		}
	}
	for l, d := range map[string]int{"Step Up": 1, "Step Dn": -1, "Volume Incr": 1, "Brightness Decr": -1, "Cycle Up": 1, "Cycle Down Center Dig": -1, "Increase 1-5 degrees": 1, "Tilt Down": -1, "Level Up": 1} {
		if Direction(l) != d || IsToggle(l) {
			t.Errorf("%q: direction %d toggle %v", l, Direction(l), IsToggle(l))
		}
	}
}

func parse(t *testing.T, path, text string) *keyfile.File {
	t.Helper()
	kf, err := keyfile.Parse(strings.NewReader(text))
	if err != nil {
		t.Fatal(err)
	}
	kf.Path = path
	return kf
}

const key16 = `ExtinguishMasterCaution 127 0 0x1C 0 0 0 1 "EYE: MASTER CAUTION Button - Push"
AFAileronTrimLeft -1 0 0xCB 2 0 0 1 "STICK: TRIM Left - Roll Left"
SimXBandAuxComDigit -1 0 0xFFFFFFFF 0 0 0 1 "AUX: CHANNEL - Toggle Band X"
SimCycleBandAuxComDigit -1 0 0xFFFFFFFF 0 0 0 1 "AUX: CHANNEL - Toggle Band X/Y"
SimYBandAuxComDigit -1 0 0xFFFFFFFF 0 0 0 1 "AUX: CHANNEL - Toggle Band Y"
`

const key15 = `ExtinguishMasterCaution 127 0 0x1C 0 0 0 1 "MCCP: MASTER CAUTION Button - Push"
SimF15TrimLeft -1 0 0xCB 2 0 0 1 "STICK: TRIM Left - Roll Left"
AFAileronTrimLeft -1 0 0xCB 2 0 0 1 "STICK: TRIM Left - Roll Left"
`

// A callback belongs to a family of each aircraft, whatever file is read
// first, and the F-15C families never leak into the F-16 ones.
func TestFamiliesPerAircraft(t *testing.T) {
	for _, first16 := range []bool{true, false} {
		c := New()
		a := parse(t, `C:\BMS\User\Config\BMS - Auto.key`, key16)
		b := parse(t, `C:\BMS\User\Config\BMS - Auto-F15ABCD.key`, key15)
		if first16 {
			c.AddKeyFile(a)
			c.AddKeyFile(b)
		} else {
			c.AddKeyFile(b)
			c.AddKeyFile(a)
		}
		if f := c.Lookup(F15C, "MCCP: MASTER CAUTION Button"); f == nil || f.Positions[0].Callback != "ExtinguishMasterCaution" {
			t.Fatalf("first16 %v: F-15C master caution %+v", first16, f)
		}
		if f := c.Lookup(F16, "EYE: MASTER CAUTION Button"); f == nil || f.Positions[0].Callback != "ExtinguishMasterCaution" {
			t.Fatalf("first16 %v: F-16 master caution %+v", first16, f)
		}
		if f := c.Lookup(F16, "STICK: TRIM Left"); f == nil || len(f.Positions) != 1 || f.Positions[0].Callback != "AFAileronTrimLeft" {
			t.Fatalf("first16 %v: F-16 trim %+v", first16, f)
		}
		if f := c.Lookup(F15C, "STICK: TRIM Left"); f == nil || len(f.Positions) != 2 || f.Positions[0].Callback != "SimF15TrimLeft" {
			t.Fatalf("first16 %v: F-15C trim %+v", first16, f)
		}
		// the union: one family per name, one family per callback
		names := map[string]bool{}
		for _, f := range c.Families {
			if names[f.Name] {
				t.Errorf("union: %s twice", f.Name)
			}
			names[f.Name] = true
			for _, p := range f.Positions {
				if c.ByCB[p.Callback] != f {
					t.Errorf("union: %s not owned by %s", p.Callback, f.Name)
				}
			}
		}
		if c.FamilyOf(F15C, "ExtinguishMasterCaution").Name != "MCCP: MASTER CAUTION Button" || c.FamilyOf(F16, "ExtinguishMasterCaution").Name != "EYE: MASTER CAUTION Button" {
			t.Error("FamilyOf")
		}
	}
	c := New()
	c.AddKeyFile(parse(t, "BMS - Auto.key", key16))
	f := c.Lookup(F16, "AUX: CHANNEL")
	if len(f.Explicit()) != 2 || f.Positions[1].Kind != Relative {
		t.Errorf("Toggle Band X / Y are band positions: %+v", f.Positions)
	}
}

func fam(name string, pos ...string) *Family { return NewFamily(name, pos...) }

func cbs(p Plan) string {
	var s []string
	for _, x := range p.Positions {
		s = append(s, x.Callback)
	}
	return p.Kind + ":" + strings.Join(s, ",")
}

func TestPlanDefaults(t *testing.T) {
	for _, c := range []struct {
		f    *Family
		want string
	}{
		{fam("MISC: PITCH Switch", "Cycle (also Combat AP)", "SimRightAPSwitch", "Step Up", "SimRightAPInc", "Step Down", "SimRightAPDec", "ALT HOLD", "SimRightAPUp", "A/P OFF", "SimRightAPMid", "ATT HOLD", "SimRightAPDown"),
			"latching:SimRightAPUp,SimRightAPMid,SimRightAPDown"},
		{fam("MISC: ROLL Switch", "Cycle", "SimLeftAPSwitch", "Step Up", "SimLeftAPInc", "Step Down", "SimLeftAPDec", "HDG SEL", "SimLeftAPUp", "ATT HOLD", "SimLeftAPMid", "STRG SEL", "SimLeftAPDown"),
			"latching:SimLeftAPUp,SimLeftAPMid,SimLeftAPDown"},
		{fam("TEST: MAL & IND LTS Button", "Hold", "SimMalIndLights", "Release", "SimMalIndLightsOFF"), "momentary:SimMalIndLights,SimMalIndLightsOFF"},
		{fam("TQS: ANT ELEV Knob", "Tilt Up", "SimRadarElevationUp", "Center", "SimRadarElevationCenter", "Tilt Down", "SimRadarElevationDown"), "buttons:SimRadarElevationUp,SimRadarElevationCenter,SimRadarElevationDown"},
		{fam("AUX: M-4 CODE Switch", "ZERO", "SimIFFCodeSwitchZero", "HOLD", "SimIFFCodeSwitchHold"), "buttons:SimIFFCodeSwitchZero,SimIFFCodeSwitchHold"},
		{fam("SEAT: EJECT Handle", "Hold For Eject", "SimEject", "No Delay", "SimEjectNoDelay"), "buttons:SimEject,SimEjectNoDelay"},
		{fam("ENG: L ENGINE MASTER Switch", "Step Up", "SimF15EngineMasterSwitchLeftIncrease", "Step Down", "SimF15EngineMasterSwitchLeftDecrease", "OFF", "SimF15EngineMasterSwitchLeftOff"),
			"buttons:SimF15EngineMasterSwitchLeftIncrease,SimF15EngineMasterSwitchLeftDecrease,SimF15EngineMasterSwitchLeftOff"},
		// Incr / Decr pairs: two buttons
		{fam("AUDIO1: COMM 1 Knob", "Volume Incr", "SimStepComm1VolumeUp", "Volume Decr", "SimStepComm1VolumeDown", "Power On", "SimComm1PowerOn", "Power Off", "SimComm1PowerOff"), "buttons:SimStepComm1VolumeUp,SimStepComm1VolumeDown"},
		{fam("HMCS: HMSC Knob", "Brightness Incr", "SimHmsSymWheelUp", "Brightness Decr", "SimHmsSymWheelDn", "ON", "SimHmsOn", "OFF", "SimHmsOff"), "buttons:SimHmsSymWheelUp,SimHmsSymWheelDn"},
		{fam("LIGHT: CONSOLES Knob (Primary)", "Cycle", "SimPrimaryConsoleLight", "Step Up", "SimPrimaryConsoleLightCW", "Step Down", "SimPrimaryConsoleLightCCW"), "buttons:SimPrimaryConsoleLightCW,SimPrimaryConsoleLightCCW"},
		{fam("MISC: LDG LIGHT Switch", "Cycle", "SimLandingLightCycle", "Step Up", "SimLandingLightInc", "Step Down", "SimLandingLightDec"), "buttons:SimLandingLightInc,SimLandingLightDec"},
		{fam("ICP: FLIR Rocker", "Level Up", "SimFlirLevelUp", "Level Down", "SimFlirLevelDown"), "buttons:SimFlirLevelUp,SimFlirLevelDown"},
		{fam("TQS: MAN RANGE Knob", "Up", "SimRangeKnobUp", "Down", "SimRangeKnobDown", "UNCAGE", "SimToggleMissileCage"), "buttons:SimRangeKnobUp,SimRangeKnobDown,SimToggleMissileCage"},
		// a switch with steps keeps its explicit positions
		{fam("EXT: WING/TAIL Switch", "Cycle", "SimWingLightCycle", "Step Up", "SimWingLightInc", "Step Down", "SimWingLightDec", "BRT", "SimWingLightUp", "OFF", "SimWingLightMid", "DIM", "SimWingLightDown"), "latching:SimWingLightUp,SimWingLightMid,SimWingLightDown"},
		{fam("TWA: POWER Button", "Toggle", "SimRwrPower", "On", "SimRwrPowerOn", "Off", "SimRwrPowerOff"), "latching:SimRwrPowerOn,SimRwrPowerOff"},
		// push buttons
		{fam("EXT: MASTER Switch", "Toggle", "SimExtlPower"), "momentary:SimExtlPower"},
		{fam("MPO: MANUAL PITCH Switch", "Toggle", "SimMPOToggle", "Hold", "SimMPO"), "momentary:SimMPO"},
		{fam("MCCP: MASTER CAUTION Button", "Push", "ExtinguishMasterCaution"), "momentary:ExtinguishMasterCaution"},
		{fam("STICK: TRIM Left", "Roll Left", "AFAileronTrimLeft"), "momentary:AFAileronTrimLeft"},
	} {
		if got := cbs(c.f.Plan("", nil, nil)); got != c.want {
			t.Errorf("%s: %s, want %s", c.f.Name, got, c.want)
		}
	}
}

func TestPlanUse(t *testing.T) {
	twa := fam("TWA: POWER Button", "Toggle", "SimRwrPower", "On", "SimRwrPowerOn", "Off", "SimRwrPowerOff")
	if got := cbs(twa.Plan(UseToggle, nil, nil)); got != "momentary:SimRwrPower" {
		t.Error(got)
	}
	ch := fam("CMDS: CH Switch", "Toggle Power", "SimEWSChaffPower", "Power ON", "SimEWSChaffOn", "Power OFF", "SimEWSChaffOff")
	if got := cbs(ch.Plan(UseToggle, nil, nil)); got != "momentary:SimEWSChaffPower" {
		t.Error(got)
	}
	prgm := fam("CMDS: PRGM Knob", "Step Up", "SimEWSProgInc", "Step Down", "SimEWSProgDec", "1", "SimEWSProgOne", "2", "SimEWSProgTwo", "3", "SimEWSProgThree", "4", "SimEWSProgFour")
	if got := cbs(prgm.Plan(UseSteps, nil, nil)); got != "buttons:SimEWSProgInc,SimEWSProgDec" {
		t.Error(got)
	}
	if got := cbs(prgm.Plan(UseExplicit, nil, nil)); got != "latching:SimEWSProgOne,SimEWSProgTwo,SimEWSProgThree,SimEWSProgFour" {
		t.Error(got)
	}
	comm := fam("AUDIO1: COMM 1 Knob", "Volume Incr", "SimStepComm1VolumeUp", "Volume Decr", "SimStepComm1VolumeDown", "Power On", "SimComm1PowerOn", "Power Off", "SimComm1PowerOff")
	if got := cbs(comm.Plan(UseExplicit, nil, nil)); got != "latching:SimComm1PowerOn,SimComm1PowerOff" {
		t.Error(got)
	}
	// impossible use: the default, with a note
	if p := twa.Plan(UseSteps, nil, nil); cbs(p) != "latching:SimRwrPowerOn,SimRwrPowerOff" || p.Note == "" {
		t.Errorf("%+v", p)
	}
	if p := twa.Plan("rotary", nil, nil); p.Note == "" {
		t.Errorf("%+v", p)
	}
	// explicit list, with a callback of another family
	eng := fam("ENG: L ENGINE MASTER Switch", "Step Up", "SimF15EngineMasterSwitchLeftIncrease", "Step Down", "SimF15EngineMasterSwitchLeftDecrease", "OFF", "SimF15EngineMasterSwitchLeftOff")
	other := func(cb string) Position { return Position{Label: "ON", Callback: cb, Kind: Explicit} }
	p := eng.Plan("", []string{"SimF15EngineMasterSwitchLeftOnGuardClosed", "SimF15EngineMasterSwitchLeftOff"}, other)
	if cbs(p) != "latching:SimF15EngineMasterSwitchLeftOnGuardClosed,SimF15EngineMasterSwitchLeftOff" || p.Positions[0].Label != "ON" || p.Positions[1].Label != "OFF" {
		t.Errorf("%+v", p)
	}
	ej := fam("SEAT: EJECT Handle", "Hold For Eject", "SimEject", "No Delay", "SimEjectNoDelay")
	if got := cbs(ej.Plan("", []string{"SimEject"}, nil)); got != "momentary:SimEject" {
		t.Error(got)
	}
	mal := fam("TEST: MAL & IND LTS Button", "Hold", "SimMalIndLights", "Release", "SimMalIndLightsOFF")
	if got := cbs(mal.Plan("", []string{"SimMalIndLights", "SimMalIndLightsOFF"}, nil)); got != "momentary:SimMalIndLights,SimMalIndLightsOFF" {
		t.Error(got)
	}
	// layout entries with callbacks
	seat := func(cb string) Position { return Position{Label: cb, Callback: cb, Kind: Explicit} }
	if got := cbs(PlanCallbacks("", []string{"SimSeatUp", "SimSeatDown"}, seat)); got != "buttons:SimSeatUp,SimSeatDown" {
		t.Error(got)
	}
	if got := cbs(PlanCallbacks(UseExplicit, []string{"SimF15FCRNctrOn", "SimF15FCRNctrOff"}, seat)); got != "latching:SimF15FCRNctrOn,SimF15FCRNctrOff" {
		t.Error(got)
	}
	if got := cbs(PlanCallbacks("", []string{"SimPickle"}, seat)); got != "momentary:SimPickle" {
		t.Error(got)
	}
}

// The real files (testdata/bms, local only): with "BMS - Auto.key" read
// first, every family of the F-15C key file is an F-15C family.
func TestRealKeyFiles(t *testing.T) {
	dir := "../../testdata/bms/User/Config"
	k16, err1 := keyfile.ReadFile(filepath.Join(dir, "BMS - Auto.key"))
	k15, err2 := keyfile.ReadFile(filepath.Join(dir, "BMS - Auto-F15ABCD.key"))
	if err1 != nil || err2 != nil {
		if _, err := os.Stat(dir); err != nil {
			t.Skip("testdata/bms not available")
		}
		t.Fatal(err1, err2)
	}
	c := New()
	c.AddKeyFile(k16)
	c.AddKeyFile(k15)
	for _, n := range []string{"MCCP: MASTER CAUTION Button", "MCCP: VOL Knob", "HUD: SYMBOL Wheel - HUD Power", "MPCD: BRT Button", "STEER: MODE Knob", "SEAT: EJECTION CONTROLS Lever", "ICCP: R2 Knob"} {
		if c.Lookup(F15C, n) == nil {
			t.Errorf("F-15C %s unknown", n)
		}
	}
	if f := c.Lookup(F16, "STICK: TRIM Left"); f == nil || len(f.Positions) != 1 {
		t.Errorf("F-16 trim: %+v", f)
	}
	if f := c.Lookup(F16, "MISC: PITCH Switch"); f == nil || cbs(f.Plan("", nil, nil)) != "latching:SimRightAPUp,SimRightAPMid,SimRightAPDown" {
		t.Errorf("PITCH: %+v", f)
	}
	if f := c.Set(F16).Family("TCN: TCN Band Switch"); f != nil {
		t.Errorf("F-15C family in the F-16 set: %+v", f)
	}
	if f := c.Lookup(F16, "TCN: TCN Band Switch"); f == nil {
		t.Error("no fallback to the union")
	}
}
