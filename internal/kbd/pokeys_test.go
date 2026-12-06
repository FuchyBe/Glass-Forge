package kbd

import (
	"encoding/base64"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func arr(n int, set map[int]byte) string {
	b := make([]byte, n)
	for i, v := range set {
		b[i] = v
	}
	return base64.StdEncoding.EncodeToString(b)
}

// synthetic builds a small .pkc exercising every decoded feature.
func synthetic() []byte {
	misc := append([]byte{1, 0, 0, 0, 0, 0, 0, 0, 0x38, 2, 0x1E, 7}, []byte("Nov 25 2025MyBoard\x00\x00\x00\x00")...)
	var bools strings.Builder
	for i := 0; i < 32; i++ {
		fmt.Fprintf(&bools, "<boolean>%v</boolean>", i == 1)
	}
	return []byte(`<?xml version="1.0"?>
<Settings>
  <deviceType>30</deviceType>
  <deviceUserID>7</deviceUserID>
  <deviceSerial>4242</deviceSerial>
  <MiscUSBSettings>` + base64.StdEncoding.EncodeToString(misc) + `</MiscUSBSettings>
  <PinFunctions>` + arr(55, map[int]byte{
		0: 0x82, // digital input, inverted, direct key
		1: 0x20, // triggered
		2: 0x02, // digital input, macro
		4: 0x04, // output
		5: 0x02, // encoder A
		6: 0x02, // encoder B
		7: 0x82, // digital input with joystick button
		8: 0x08, // analog input on a joystick axis
		9: 0x82, // key with Windows modifier
	}) + `</PinFunctions>
  <PinKeyMapping>` + arr(55, map[int]byte{0: 3 | 16, 2: 5, 3: 3, 9: 3}) + `</PinKeyMapping>
  <PinKeyCode>` + arr(55, map[int]byte{0: 0x04, 2: 1, 3: 0x05, 9: 0x04}) + `</PinKeyCode>
  <PinKeyModifiers>` + arr(55, map[int]byte{0: 3, 9: 8}) + `</PinKeyModifiers>
  <TriggeredKeyboard>
    <downKeyCode>` + arr(55, map[int]byte{1: 0x3A}) + `</downKeyCode>
    <downKeyModifier>` + arr(55, map[int]byte{1: 4}) + `</downKeyModifier>
    <upKeyCode>` + arr(55, map[int]byte{1: 0x3B}) + `</upKeyCode>
    <upKeyModifier>` + arr(55, nil) + `</upKeyModifier>
  </TriggeredKeyboard>
  <JoystickAxisMapping>` + arr(6, map[int]byte{2: 9}) + `</JoystickAxisMapping>
  <JoystickButtonsMapping>` + arr(32, map[int]byte{3: 8}) + `</JoystickButtonsMapping>
  <JoystickButtonsMappingUp>` + arr(32, nil) + `</JoystickButtonsMappingUp>
  <JoystickTriggeredMapping>` + bools.String() + `</JoystickTriggeredMapping>
  <EncoderOptions>` + arr(50, map[int]byte{0: 0x55, 1: 0xA5}) + `</EncoderOptions>
  <EncoderChannelA>` + arr(50, map[int]byte{0: 5, 1: 20}) + `</EncoderChannelA>
  <EncoderChannelB>` + arr(50, map[int]byte{0: 6, 1: 21}) + `</EncoderChannelB>
  <EncoderKeyCodeDirA>` + arr(50, map[int]byte{0: 0x52, 1: 0}) + `</EncoderKeyCodeDirA>
  <EncoderKeyModifierDirA>` + arr(50, map[int]byte{0: 1}) + `</EncoderKeyModifierDirA>
  <EncoderKeyCodeDirB>` + arr(50, map[int]byte{0: 0x51, 1: 0}) + `</EncoderKeyCodeDirB>
  <EncoderKeyModifierDirB>` + arr(50, map[int]byte{0: 4}) + `</EncoderKeyModifierDirB>
  <Macros>
    <Macro><Name>zero</Name></Macro>
    <Macro><Name>RADIO O&#x0;&#x0;</Name></Macro>
  </Macros>
  <MatrixKeyboardSettings><enabled>1</enabled></MatrixKeyboardSettings>
</Settings>`)
}

func TestParsePKCSynthetic(t *testing.T) {
	pk, err := ParsePKC(synthetic())
	if err != nil {
		t.Fatal(err)
	}
	if pk.Serial != 4242 || pk.UserID != 7 || pk.Type != "PoKeys57U v1.1" || pk.Name != "MyBoard" {
		t.Errorf("header: %+v", pk)
	}
	byPin := map[int]PoPin{}
	for _, p := range pk.Pins {
		byPin[p.Pin] = p
	}
	if p := byPin[1]; p.Function != "digital input" || !p.Inverted || len(p.Keys) != 1 ||
		p.Keys[0] != (PoKey{"hold", Key{0x1E, ModCtrl | ModShift}}) || !strings.Contains(p.Note, "repeats") {
		t.Errorf("pin 1: %+v", p)
	}
	if p := byPin[2]; p.Function != "triggered input" || len(p.Keys) != 2 ||
		p.Keys[0] != (PoKey{"press", Key{0x3B, ModAlt}}) || p.Keys[1] != (PoKey{"release", Key{0x3C, 0}}) {
		t.Errorf("pin 2: %+v", p)
	}
	if p := byPin[3]; len(p.Keys) != 0 || !strings.Contains(p.Note, `macro 1 "RADIO O"`) {
		t.Errorf("pin 3 (macro): %+v", p)
	}
	if _, ok := byPin[4]; ok {
		t.Errorf("pin 4 is inactive and must not be listed: %+v", byPin[4])
	}
	if p := byPin[5]; p.Function != "digital output" {
		t.Errorf("pin 5: %+v", p)
	}
	if p := byPin[6]; p.Function != "encoder" || len(p.Keys) != 2 ||
		p.Keys[0] != (PoKey{"dirA", Key{0xC8, ModCtrl}}) || p.Keys[1] != (PoKey{"dirB", Key{0xD0, ModAlt}}) ||
		!strings.Contains(p.Note, "encoder 1, channel A pin 6, channel B pin 7") {
		t.Errorf("pin 6 (encoder 1): %+v", p)
	}
	if p := byPin[7]; !strings.HasPrefix(p.Function, "encoder") || len(p.Keys) != 0 {
		t.Errorf("pin 7 (encoder B): %+v", p)
	}
	if p := byPin[21]; p.Function != "encoder" || len(p.Keys) != 0 || !strings.Contains(p.Note, `dirA: macro 0 "zero"`) || !strings.Contains(p.Note, `dirB: macro 0`) {
		t.Errorf("pin 21 (macro encoder): %+v", p)
	}
	if p := byPin[8]; p.JoyButton != 4 {
		t.Errorf("pin 8 joystick button: %+v", p)
	}
	if p := byPin[9]; p.Function != "analog input" || !strings.Contains(p.Note, "joystick axis X") {
		t.Errorf("pin 9: %+v", p)
	}
	if p := byPin[10]; len(p.Keys) != 0 || !strings.Contains(p.Note, "no BMS equivalent") {
		t.Errorf("pin 10 (Windows modifier): %+v", p)
	}
	if len(pk.Notes) != 2 || !strings.Contains(pk.Notes[0], "pin 4: inactive") || !strings.Contains(pk.Notes[1], "matrix") {
		t.Errorf("notes: %v", pk.Notes)
	}
}

func TestParsePKCErrors(t *testing.T) {
	for _, s := range []string{"", "not xml", "<foo/>", "<Settings><PinFunctions>!!!</PinFunctions></Settings>", "<Settings><deviceType>x</deviceType>"} {
		pk, err := ParsePKC([]byte(s))
		if s == "<Settings><PinFunctions>!!!</PinFunctions></Settings>" || strings.HasPrefix(s, "<Settings><deviceType>") {
			if err == nil && len(pk.Pins) != 0 {
				t.Errorf("%q: %+v", s, pk)
			}
			continue
		}
		if err == nil {
			t.Errorf("%q: want an error", s)
		}
	}
}

// Real files from the tester: decoded keys are checked against the BMS key
// file: a pin that sends a key that BMS knows is a pin that works.
func TestPKCTesterFiles(t *testing.T) {
	kf := loadKeyFile(t)
	files, _ := filepath.Glob(filepath.Join(testRoot, "PoKeys", "*.pkc"))
	if len(files) == 0 {
		t.Skip("tester PoKeys files not available")
	}
	all := map[string]*PoKeys{}
	totalKeys, totalHit := 0, 0
	for _, f := range files {
		pk, err := ParsePKC(readTestFile(t, f))
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		name := filepath.Base(f)
		all[name] = pk
		keys, hit := 0, 0
		for _, p := range pk.Pins {
			if p.Pin < 1 || p.Pin > 55 {
				t.Errorf("%s: pin %d out of range", name, p.Pin)
			}
			for _, k := range p.Keys {
				keys++
				cb := callbacks(kf, k.Key)
				if len(cb) > 0 {
					hit++
				} else {
					t.Logf("%s pin %d %s %s: not bound in the key file", name, p.Pin, k.When, k.Key)
				}
			}
		}
		totalKeys += keys
		totalHit += hit
		t.Logf("%s: %s serial %d user id %d name %q, %d pins, %d keys, %d resolve to a callback; notes %v",
			name, pk.Type, pk.Serial, pk.UserID, pk.Name, len(pk.Pins), keys, hit, pk.Notes)
	}
	t.Logf("PoKeys: %d keys, %d resolve to a BMS callback (%d%%)", totalKeys, totalHit, 100*totalHit/totalKeys)
	if totalHit*100 < totalKeys*90 {
		t.Errorf("only %d/%d keys resolve", totalHit, totalKeys)
	}

	// Identity.
	if pk := all["56U1.pkc"]; pk != nil {
		if pk.Serial != 31887 || pk.Type != "PoKeys56U" || pk.Name != "PoKeys56U" || pk.Joystick != "Virtual Joystick" {
			t.Errorf("56U1 header: %+v", pk)
		}
	}
	if pk := all["57U0.pkc"]; pk != nil {
		if pk.Serial != 51463 || pk.Type != "PoKeys57U v1.1" || pk.Name != "PoKeys57U" {
			t.Errorf("57U0 header: %+v", pk)
		}
		if len(pk.Notes) != 2 || !strings.Contains(pk.Notes[0], "pin 51") {
			t.Errorf("57U0 should report the stale key mappings of pins 51 and 54: %v", pk.Notes)
		}
	}

	// A few decoded pins, with what BMS does with them.
	pinKeys := func(file string, pin int) []PoKey {
		pk := all[file]
		if pk == nil {
			return nil
		}
		for _, p := range pk.Pins {
			if p.Pin == pin {
				return p.Keys
			}
		}
		return nil
	}
	for _, c := range []struct {
		file string
		pin  int
		when string
		key  string
		cb   string
	}{
		{"57U0BMS4.38.pkc", 51, "hold", "Shift+F1", ""},
		{"57U0BMS4.38.pkc", 30, "press", "Ctrl+Shift+Alt+Num 5", "SimMainPowerMain"},
		{"57U0BMS4.38.pkc", 30, "release", "Ctrl+Shift+Alt+Num 7", "SimMainPowerBatt"},
		{"57U0BMS4.38.pkc", 31, "press", "Ctrl+Shift+Alt+Num 8", "SimMainPowerOff"},
		{"57U0BMS4.38.pkc", 45, "press", "Ctrl+Shift+Alt+F3", "SimLEFAuto"},
		{"57U0BMS4.38.pkc", 46, "hold", "Alt+E", "SimFLTBIT"},
		{"57U2.pkc", 31, "dirA", "Ctrl+Shift+G", ""},
	} {
		found := false
		for _, k := range pinKeys(c.file, c.pin) {
			if k.When == c.when && k.Key.String() == c.key {
				found = true
				cb := callbacks(kf, k.Key)
				t.Logf("%s pin %d %s %s -> %s", c.file, c.pin, c.when, k.Key, join(cb))
				if c.cb != "" && !has(cb, c.cb) {
					t.Errorf("%s pin %d %s %s: callbacks %v, want %s", c.file, c.pin, c.when, c.key, cb, c.cb)
				}
			}
		}
		if !found {
			t.Errorf("%s pin %d: no %s %s in %+v", c.file, c.pin, c.when, c.key, pinKeys(c.file, c.pin))
		}
	}
}
