package keyfile

import "testing"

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
