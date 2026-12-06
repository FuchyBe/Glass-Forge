package keyfile

import (
	"strings"
	"testing"
)

func TestParseLine(t *testing.T) {
	cases := []struct {
		raw  string
		kind Kind
		cb   string
		btn  int
		rel  bool
		desc string
	}{
		{`SimMainPowerOff 592 -1 -2 0 0x0 310`, DX, "SimMainPowerOff", 592, false, ""},
		{`SimLaserArmOff 0 -2 -2 0x42 0x0 0`, DX, "SimLaserArmOff", 0, true, ""},
		{`AFElevatorTrimUp 0 -1 -3 0 0x0 -1`, POV, "AFElevatorTrimUp", 0, false, ""},
		{`SimMainPowerBatt 310 0 0xFFFFFFFF 0 0 0 1 "ELEC: MAIN PWR Switch - BATT"`, Key, "SimMainPowerBatt", 0, false, "ELEC: MAIN PWR Switch - BATT"},
		{`# SimDoNothing 2 -1 -3 0 0x0 0`, Other, "", 0, false, ""},
		{``, Other, "", 0, false, ""},
	}
	for _, c := range cases {
		l := ParseLine(1, c.raw)
		if l.Kind != c.kind || l.Callback != c.cb || l.Button != c.btn || l.Release != c.rel || l.Desc != c.desc {
			t.Errorf("%q -> %+v", c.raw, l)
		}
	}
}

func TestKeyboardFields(t *testing.T) {
	src := `SimEWSModeMan 115 0 0x1E 6 0 0 1 "CMDS: MODE Knob - MAN"
SimRingCommMenu -1 0 0X2B 0 0 0 1 "UI: Ring Comm Menu"
SimMainPowerBatt 310 0 0xFFFFFFFF 0 0 0 1 "ELEC: MAIN PWR Switch - BATT"
CommandsSetKeyCombo 0 0 0x10 2 0x20 6 1 "combo"
SimUp 0 0 0xC8 0 0 0 1 "up arrow"
SimEWSModeManBis 115 0 0x1E 6 0 0 1 "dup"
SimBad 0 0 zz 0 0 0 1 "bad"
`
	kf, err := Parse(strings.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	l := kf.Lines[0]
	if l.Kind != Key || !l.Bound || l.Scan != 0x1E || l.Mods != 6 || l.ComboScan != 0 {
		t.Errorf("line 0: %+v", l)
	}
	if l := kf.Lines[1]; l.Scan != 0x2B || !l.Bound {
		t.Errorf("0X prefix: %+v", l)
	}
	if l := kf.Lines[2]; l.Bound || l.Scan != 0 {
		t.Errorf("unbound: %+v", l)
	}
	if l := kf.Lines[3]; l.Scan != 0x10 || l.Mods != 2 || l.ComboScan != 0x20 || l.ComboMods != 6 {
		t.Errorf("combo: %+v", l)
	}
	if l := kf.Lines[6]; l.Bound || l.Scan != 0 {
		t.Errorf("unparsable: %+v", l)
	}
	got := kf.KeyLines(0x1E, 6)
	if len(got) != 2 || got[0].Callback != "SimEWSModeMan" {
		t.Errorf("KeyLines 0x1E/6: %+v", got)
	}
	if got := kf.KeyLines(0x10, 2); len(got) != 0 {
		t.Errorf("combo lines must be excluded: %+v", got)
	}
	if got := kf.KeyLines(0xC8, 0); len(got) != 1 {
		t.Errorf("extended key: %+v", got)
	}
	if got := kf.KeyLines(0, 0); got != nil {
		t.Errorf("scan 0: %+v", got)
	}
}
