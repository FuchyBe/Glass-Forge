package kbd

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestDecodeSIOC(t *testing.T) {
	cases := []struct {
		code int
		want Key
		unk  int
		ok   bool
	}{
		{798, Key{0x1E, ModCtrl | ModAlt}, 0, true},
		{304, Key{0x30, ModAlt}, 0, true},
		{33305, Key{0x19, ModShift | ModCtrl}, 0, true},
		{65554, Key{0x12, ModShift}, 0, true},     // right Shift
		{1040, Key{0x10, ModCtrl}, 0, true},       // right Ctrl flag
		{2048 + 0x10, Key{0x10, ModAlt}, 0, true}, // right Alt flag
		{131072 + 0x10, Key{0x10, 0}, 0, true},    // push-key flag is not a modifier
		{0x58, Key{0x58, 0}, 0, true},
		{0xC8, Key{0xC8, 0}, 0, true}, // extended keys fit the low byte
		{4096 + 0x10, Key{0x10, 0}, 4096, true},
		{0, Key{}, 0, false},
		{512, Key{0, ModCtrl}, 0, false},
		{-5, Key{}, 0, false},
	}
	for _, c := range cases {
		k, unk, ok := DecodeSIOC(c.code)
		if ok != c.ok || unk != c.unk || (ok && k != c.want) {
			t.Errorf("DecodeSIOC(%d) = %+v,%d,%v want %+v,%d,%v", c.code, k, unk, ok, c.want, c.unk, c.ok)
		}
	}
}

const siocSample = `// header
Var 0013, Link IOCP, Offset 0, Value 0     // flags

Var 0601, Link IOCARD_SW, Input 1     // CMDS /SEMI AUTO
{
  IF V0601 = 1
  {
    V0999 = 801
  }
}
Var 0602, Link IOCARD_SW, Input 2, Device 3     // two states
{
  IF V0602 = 1 { V0999 = 304 }
  IF V0602 = 0 { V0602 = 1040 }
}
Var 0603, Link IOCARD_SW, Input 3     // nested comparison
{
  IF V0603 = 1
  {
    V0999 = 33305
  }
  IF V0603 = 0
  {
    IF V0999 = 33310
    {
    }
  }
}
Var 0604, Link IOCARD_SW, Input 4     // no block at all
Var 0605, Link IOCARD_SW, Input 5     // unconditional, weird
{
  V0999 = 0
  V0999 = V0100
  IF V0100 > 3 { V0999 = 305 }
  IF V0605 >= 1 { V0999 = 306 }
  garbage ( ; { } }
}
Var 0606, Link IOCARD_ENCODER, Input 6     // not a switch
{
  IF V0606 = 1 { V0999 = 304 }
}
Var 0607, Link IOCARD_SW, Input 7     // last one, block never closed
{
  IF V0607 = 1
  {
    V0999 = 33063
`

func TestParseSIOCShapes(t *testing.T) {
	in := ParseSIOC(siocSample)
	byNo := map[int]SIOCInput{}
	for _, i := range in {
		byNo[i.Input] = i
	}
	if len(in) != 6 { // inputs 1, 2, 3, 4, 5, 7
		t.Fatalf("got %d inputs: %+v", len(in), in)
	}
	if _, ok := byNo[6]; ok {
		t.Errorf("IOCARD_ENCODER must be skipped")
	}
	i1 := byNo[1]
	if i1.Var != 601 || i1.Comment != "CMDS /SEMI AUTO" || len(i1.Events) != 1 {
		t.Fatalf("input 1: %+v", i1)
	}
	if e := i1.Events[0]; e.State != 1 || e.Code != 801 || e.Target != 999 || !e.OK || e.Key != (Key{0x21, ModCtrl | ModAlt}) || e.Problem != "" {
		t.Errorf("input 1 event: %+v", e)
	}
	i2 := byNo[2]
	if i2.Device != 3 || len(i2.Events) != 2 {
		t.Fatalf("input 2: %+v", i2)
	}
	if e := i2.Events[0]; !e.OK || e.Key != (Key{0x30, ModAlt}) {
		t.Errorf("input 2 on: %+v", e)
	}
	if e := i2.Events[1]; e.OK || e.State != 0 || e.Target != 602 || !strings.Contains(e.Problem, "sets V0602, not V0999: Lo_IOCP never sends it") || e.Key != (Key{0x10, ModCtrl}) {
		t.Errorf("input 2 off: %+v", e)
	}
	i3 := byNo[3]
	if len(i3.Events) != 2 || !i3.Events[0].OK {
		t.Fatalf("input 3: %+v", i3)
	}
	if e := i3.Events[1]; e.OK || e.State != 0 || e.Code != 33310 || !strings.Contains(e.Problem, "compares V0999 = 33310") {
		t.Errorf("input 3 comparison: %+v", e)
	}
	if i4 := byNo[4]; len(i4.Events) != 0 {
		t.Errorf("input 4: %+v", i4)
	}
	i5 := byNo[5]
	if len(i5.Events) < 3 {
		t.Fatalf("input 5: %+v", i5)
	}
	if e := i5.Events[0]; e.OK || e.State != -1 || !strings.Contains(e.Problem, "code 0") {
		t.Errorf("input 5 code 0: %+v", e)
	}
	if e := i5.Events[1]; e.OK || e.Problem == "" {
		t.Errorf("input 5 non-number: %+v", e)
	}
	i7 := byNo[7]
	if len(i7.Events) != 1 || i7.Events[0].Code != 33063 {
		t.Errorf("input 7 (unclosed block): %+v", i7)
	}
}

func TestParseSIOCNoPanic(t *testing.T) {
	for _, s := range []string{"", "{", "}", "Var", "Var 1, Link IOCARD_SW", "Var 1, Link IOCARD_SW, Input", "Var 1, Link IOCARD_SW, Input 1 {{{{", "IF V1 = 1 {", "Var 1, Link IOCARD_SW, Input 1\n{ IF V1 = { V0999 = }", "\x00\xff//"} {
		ParseSIOC(s)
	}
}

func TestSIOCTesterFile(t *testing.T) {
	kf := loadKeyFile(t)
	raw := readTestFile(t, filepath.Join(testRoot, "Fichier SIOC carte open cockpit", "Falcon.txt"))
	inputs := ParseSIOC(string(raw))
	byNo := map[int]SIOCInput{}
	for _, i := range inputs {
		byNo[i.Input] = i
	}
	if len(inputs) != 44 {
		t.Errorf("%d inputs, want 44", len(inputs))
	}

	// Established examples.
	want := map[int]string{5: "SimEWSModeMan", 31: "SimFuelSwitchResv", 1: "SimEWSModeAuto", 47: "AFGearDown", 48: "AFGearUp", 57: "SimIFFMasterLow"}
	for no, cb := range want {
		in := byNo[no]
		if len(in.Events) == 0 || !in.Events[0].OK || !has(callbacks(kf, in.Events[0].Key), cb) {
			t.Errorf("input %d: %+v does not resolve to %s", no, in.Events, cb)
		}
	}
	if k := byNo[5].Events[0].Key; k.String() != "Ctrl+Alt+A" || byNo[5].Events[0].Code != 798 {
		t.Errorf("input 5 = %v", k)
	}
	if k := byNo[31].Events[0].Key; k.String() != "Alt+B" {
		t.Errorf("input 31 = %v", k)
	}

	// The tester's script problems.
	for _, c := range []struct {
		input, ev int
		sub       string
	}{
		{18, 0, "sets V0616, not V0999"},
		{18, 1, "sets V0616, not V0999"},
		{23, 0, "sets V0621, not V0999"},
		{24, 1, "sets V0622, not V0999"},
		{25, 1, "compares V0999 = 33310"},
	} {
		evs := byNo[c.input].Events
		if len(evs) <= c.ev || evs[c.ev].OK || !strings.Contains(evs[c.ev].Problem, c.sub) {
			t.Errorf("input %d event %d: want problem %q, got %+v", c.input, c.ev, c.sub, evs)
		}
	}

	// How many events end on a BMS callback?
	total, sent, hit := 0, 0, 0
	for _, in := range inputs {
		for _, e := range in.Events {
			total++
			if !e.OK {
				continue
			}
			sent++
			if len(callbacks(kf, e.Key)) > 0 {
				hit++
			} else {
				t.Logf("input %d (%s) state %d: %s (code %d) is not bound in the key file", in.Input, in.Comment, e.State, e.Key, e.Code)
			}
		}
	}
	t.Logf("SIOC: %d events, %d really sent, %d of those resolve to a BMS callback (%d%%)", total, sent, hit, 100*hit/sent)
	if hit*100 < sent*90 {
		t.Errorf("only %d/%d sent events resolve to a callback", hit, sent)
	}
}
