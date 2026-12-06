package kbd

import (
	"bytes"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
)

// PoKeys is the decoded configuration of a PoLabs PoKeys device (.pkc file
// saved by the PoKeys configuration software).
type PoKeys struct {
	Serial   int
	UserID   int
	Type     string // "PoKeys57U v1.1", "PoKeys56U"...
	Name     string // device name stored in MiscUSBSettings
	Joystick string // joystick device name, when the file has one
	Pins     []PoPin
	Notes    []string // things the file configures that were not decoded, or look wrong
}

// PoPin is one pin that does something.
type PoPin struct {
	Pin       int    // 1-based, as printed on the board (protocol pin code + 1)
	Function  string // "digital input", "digital output", "analog input", "triggered input", "encoder"...
	Inverted  bool   // pin polarity inverted
	Keys      []PoKey
	JoyButton int // USB joystick button, 1-based, 0 = none
	Note      string
}

// PoKey is a keystroke a pin sends.
//
// When: "press" (triggered input, key down event: the switch is activated),
// "release" (triggered input, key up event), "hold" (direct mapping: the key
// is down while the pin is active), "dirA" / "dirB" (encoder turned in
// direction A or B).
type PoKey struct {
	When string
	Key  Key
}

// PoKeys modifier byte = HID modifier byte (bit 0 Ctrl, 1 Shift, 2 Alt,
// 3 Windows, 6 Alt Gr), codes = HID usages.

var pkcBadRef = regexp.MustCompile(`&#[xX]([0-9a-fA-F]+);|&#([0-9]+);`)

// sanitizePKC removes character references to characters XML 1.0 forbids
// (the PoKeys software writes the NULs of its fixed-size names as &#x0;).
func sanitizePKC(b []byte) []byte {
	return pkcBadRef.ReplaceAllFunc(b, func(m []byte) []byte {
		sm := pkcBadRef.FindSubmatch(m)
		var n uint64
		var err error
		if len(sm[1]) > 0 {
			n, err = strconv.ParseUint(string(sm[1]), 16, 32)
		} else {
			n, err = strconv.ParseUint(string(sm[2]), 10, 32)
		}
		xmlOK := n == 9 || n == 10 || n == 13 || (n >= 0x20 && n <= 0xD7FF) ||
			(n >= 0xE000 && n <= 0xFFFD) || (n >= 0x10000 && n <= 0x10FFFF)
		if err == nil && xmlOK {
			return m
		}
		return nil
	})
}

type pkcNode struct {
	Name string
	Text string
	Kids []*pkcNode
}

func (n *pkcNode) child(name string) *pkcNode {
	if n == nil {
		return nil
	}
	for _, k := range n.Kids {
		if k.Name == name {
			return k
		}
	}
	return nil
}

func (n *pkcNode) text(name string) string {
	if c := n.child(name); c != nil {
		return strings.TrimSpace(c.Text)
	}
	return ""
}

func (n *pkcNode) num(name string) int {
	v, _ := strconv.Atoi(n.text(name))
	return v
}

// bytes decodes a base64 byte array element (nil when missing or invalid).
func (n *pkcNode) bytes(name string) []byte {
	s := n.text(name)
	if s == "" {
		return nil
	}
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return nil
	}
	return b
}

func readPKC(b []byte) (*pkcNode, error) {
	dec := xml.NewDecoder(bytes.NewReader(sanitizePKC(b)))
	dec.Strict = false
	var stack []*pkcNode
	var root *pkcNode
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			n := &pkcNode{Name: t.Name.Local}
			if len(stack) > 0 {
				p := stack[len(stack)-1]
				p.Kids = append(p.Kids, n)
			} else if root == nil {
				root = n
			}
			stack = append(stack, n)
		case xml.EndElement:
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		case xml.CharData:
			if len(stack) > 0 {
				stack[len(stack)-1].Text += string(t)
			}
		}
	}
	if root == nil || root.Name != "Settings" {
		return nil, fmt.Errorf("not a PoKeys .pkc file (no <Settings> root)")
	}
	return root, nil
}

// pokeys device types (hardware IDs of the protocol specification).
var pokeysTypes = map[int]string{
	0: "PoKeys55", 10: "PoKeys56U", 11: "PoKeys56E", 28: "PoKeys57U", 30: "PoKeys57U v1.1",
	31: "PoKeys57E v1.1", 32: "PoKeys57CNC", 33: "PoKeys57CNCpro4x25", 35: "PoKeys57U OEM",
	36: "PoKeys57E OEM", 37: "PoPLC57NG", 38: "PoKeys57CNCdb25",
}

// pin function bits (protocol command 0x10)
const (
	pfSpecial   = 1
	pfDigIn     = 2
	pfDigOut    = 4
	pfAnaIn     = 8
	pfAnaOut    = 16
	pfTriggered = 32
	pfCounter   = 64
	pfInvert    = 128
)

// key mapping option bits (protocol command 0x20)
const (
	kmEnable  = 1
	kmDirect  = 2
	kmMacro   = 4
	kmMacroC  = 8
	kmRepeat  = 16
	maxPoPins = 55
)

func pinFunctionName(f byte) string {
	var p []string
	if f&pfTriggered != 0 {
		p = append(p, "triggered input")
	}
	if f&pfDigIn != 0 {
		p = append(p, "digital input")
	}
	if f&pfDigOut != 0 {
		p = append(p, "digital output")
	}
	if f&pfAnaIn != 0 {
		p = append(p, "analog input")
	}
	if f&pfAnaOut != 0 {
		p = append(p, "analog output")
	}
	if f&pfCounter != 0 {
		p = append(p, "digital counter")
	}
	if f&pfSpecial != 0 {
		p = append(p, "special function")
	}
	return strings.Join(p, " + ")
}

func at(b []byte, i int) byte {
	if i >= 0 && i < len(b) {
		return b[i]
	}
	return 0
}

// ParsePKC decodes a .pkc file. Only pins that do something are returned:
// pins with a function (input, output, analog...), a key, a joystick button
// or an encoder. A key mapping left on a pin that is inactive is not active
// on the device: it is reported in Notes, not in Pins.
func ParsePKC(xmlData []byte) (*PoKeys, error) {
	root, err := readPKC(xmlData)
	if err != nil {
		return nil, err
	}
	pk := &PoKeys{
		Serial: root.num("deviceSerial"),
		UserID: root.num("deviceUserID"),
	}
	dt := root.num("deviceType")
	if t, ok := pokeysTypes[dt]; ok {
		pk.Type = t
	} else {
		pk.Type = fmt.Sprintf("PoKeys (device type %d)", dt)
	}
	pk.Name, pk.Joystick = pkcNames(root.bytes("MiscUSBSettings"))

	funcs := root.bytes("PinFunctions")
	kmap := root.bytes("PinKeyMapping")
	kcode := root.bytes("PinKeyCode")
	kmod := root.bytes("PinKeyModifiers")
	trig := root.child("TriggeredKeyboard")
	var tDownC, tDownM, tUpC, tUpM []byte
	if trig != nil {
		tDownC, tDownM = trig.bytes("downKeyCode"), trig.bytes("downKeyModifier")
		tUpC, tUpM = trig.bytes("upKeyCode"), trig.bytes("upKeyModifier")
	}
	macros := macroNames(root.child("Macros"))
	macroLabel := func(id int) string {
		n := ""
		if id >= 0 && id < len(macros) {
			n = macros[id]
		}
		if n != "" {
			return fmt.Sprintf("macro %d %q", id, n)
		}
		return fmt.Sprintf("macro %d", id)
	}
	const macroNote = " (the key sequence is stored in the device, not in the .pkc)"

	pins := map[int]*PoPin{} // by 0-based index
	get := func(i int) *PoPin {
		if p, ok := pins[i]; ok {
			return p
		}
		f := at(funcs, i)
		p := &PoPin{Pin: i + 1, Function: pinFunctionName(f), Inverted: f&pfInvert != 0}
		pins[i] = p
		return p
	}
	addNote := func(p *PoPin, s string) {
		if p.Note != "" {
			p.Note += "; "
		}
		p.Note += s
	}
	hidKey := func(code, mods byte, p *PoPin, what string) (Key, bool) {
		k, ok := FromHID(code, mods)
		if !ok {
			addNote(p, fmt.Sprintf("%s: HID key 0x%02X with modifiers 0x%02X has no BMS equivalent", what, code, mods))
		}
		return k, ok
	}

	n := maxPoPins
	if len(funcs) > n {
		n = len(funcs)
	}
	for i := 0; i < n; i++ {
		f := at(funcs, i)
		active := f&^pfInvert != 0
		km := at(kmap, i)
		if !active {
			if km&kmEnable != 0 && at(kcode, i) != 0 {
				pk.Notes = append(pk.Notes, fmt.Sprintf("pin %d: inactive, but a key mapping is left on it (not active on the device)", i+1))
			}
			continue
		}
		p := get(i)
		switch {
		case f&pfTriggered != 0:
			for _, e := range []struct {
				when       string
				code, mods byte
			}{
				{"press", at(tDownC, i), at(tDownM, i)},
				{"release", at(tUpC, i), at(tUpM, i)},
			} {
				if e.code == 0 {
					continue
				}
				if k, ok := hidKey(e.code, e.mods, p, e.when); ok {
					p.Keys = append(p.Keys, PoKey{When: e.when, Key: k})
				}
			}
		case f&pfDigIn != 0 && km&kmEnable != 0:
			id := int(at(kcode, i))
			switch {
			case km&(kmMacro|kmMacroC) != 0:
				addNote(p, macroLabel(id)+macroNote)
			case km&kmDirect != 0 && id != 0:
				if k, ok := hidKey(byte(id), at(kmod, i), p, "key"); ok {
					p.Keys = append(p.Keys, PoKey{When: "hold", Key: k})
				}
			}
			if km&kmRepeat != 0 {
				addNote(p, "key repeats while held")
			}
		}
	}

	// Encoders: keys go on the channel A pin.
	encOpt := root.bytes("EncoderOptions")
	encA, encB := root.bytes("EncoderChannelA"), root.bytes("EncoderChannelB")
	for e := 0; e < len(encOpt); e++ {
		o := encOpt[e]
		if o&1 == 0 {
			continue
		}
		a, b := int(at(encA, e)), int(at(encB, e))
		if a >= maxPoPins || b >= maxPoPins {
			continue
		}
		p := get(a)
		p.Function = "encoder"
		addNote(p, fmt.Sprintf("encoder %d, channel A pin %d, channel B pin %d", e+1, a+1, b+1))
		if bp := get(b); bp.Function != "encoder" {
			bp.Function = "encoder (channel B)"
			addNote(bp, fmt.Sprintf("encoder %d: its keys are listed on pin %d", e+1, a+1))
		}
		for _, d := range []struct {
			when        string
			direct, mac byte
			codes, mods []byte
		}{
			{"dirA", 0x10, 0x20, root.bytes("EncoderKeyCodeDirA"), root.bytes("EncoderKeyModifierDirA")},
			{"dirB", 0x40, 0x80, root.bytes("EncoderKeyCodeDirB"), root.bytes("EncoderKeyModifierDirB")},
		} {
			code := at(d.codes, e)
			switch {
			case o&d.mac != 0:
				addNote(p, d.when+": "+macroLabel(int(code))+macroNote)
			case o&d.direct != 0 && code != 0:
				if k, ok := hidKey(code, at(d.mods, e), p, d.when); ok {
					p.Keys = append(p.Keys, PoKey{When: d.when, Key: k})
				}
			}
		}
	}

	// Joystick buttons: 1-based pin codes, bit 7 marks a down-event pin of a
	// triggered mapping; the up-event pins are in the second array.
	jb, jbUp := root.bytes("JoystickButtonsMapping"), root.bytes("JoystickButtonsMappingUp")
	var jt []bool
	for _, c := range root.child("JoystickTriggeredMapping").kids() {
		jt = append(jt, strings.TrimSpace(c.Text) == "true")
	}
	joy := func(code byte, button int, what string) {
		pin := int(code &^ 0x80)
		if pin == 0 {
			return
		}
		if pin > maxPoPins {
			pk.Notes = append(pk.Notes, fmt.Sprintf("joystick button %d: %s from matrix keyboard key / pin %d (not decoded)", button, what, pin))
			return
		}
		p := get(pin - 1)
		if p.JoyButton == 0 {
			p.JoyButton = button
			if what != "" {
				addNote(p, fmt.Sprintf("joystick button %d on %s", button, what))
			}
		} else {
			addNote(p, fmt.Sprintf("also joystick button %d", button))
		}
	}
	for i := 0; i < len(jb) && i < 32; i++ {
		trigd := i < len(jt) && jt[i]
		if trigd {
			joy(jb[i], i+1, "press")
			joy(at(jbUp, i), i+1, "release")
		} else {
			joy(jb[i], i+1, "")
		}
	}

	// Joystick axes: analog input pins.
	axes := root.bytes("JoystickAxisMapping")
	axisName := []string{"rotation X", "rotation Y", "X", "Y", "Z", "throttle"}
	for i := 0; i < len(axes) && i < len(axisName); i++ {
		if pin := int(axes[i]); pin > 0 && pin <= maxPoPins {
			addNote(get(pin-1), "joystick axis "+axisName[i])
		}
	}

	// Features we do not decode.
	if m := root.child("MatrixKeyboardSettings"); m != nil && m.num("enabled") != 0 {
		pk.Notes = append(pk.Notes, "matrix keyboard is enabled: its keys are not decoded")
	}
	if jm := root.child("JoystickMapping"); jm != nil && anyNonZero(jm.bytes("EnableKeyMapping")) {
		pk.Notes = append(pk.Notes, "analog joystick axes mapped to keys: not decoded")
	}

	for i := 0; i < n; i++ {
		if p, ok := pins[i]; ok {
			if p.Function == "" {
				p.Function = "inactive"
			}
			pk.Pins = append(pk.Pins, *p)
		}
	}
	return pk, nil
}

func (n *pkcNode) kids() []*pkcNode {
	if n == nil {
		return nil
	}
	return n.Kids
}

func anyNonZero(b []byte) bool {
	for _, x := range b {
		if x != 0 {
			return true
		}
	}
	return false
}

func macroNames(m *pkcNode) []string {
	var out []string
	for _, k := range m.kids() {
		out = append(out, strings.TrimRight(strings.TrimSpace(k.text("Name")), "\x00 "))
	}
	return out
}

var pkcBuildDate = regexp.MustCompile(`^[A-Z][a-z]{2} [ 0-9][0-9] [0-9]{4}`)

// pkcNames extracts the device name and the joystick name from
// MiscUSBSettings: a block of fixed-size strings. The layout differs between
// firmware generations, so the printable runs are read: a build date
// ("Nov 25 2025") may prefix the name.
func pkcNames(b []byte) (name, joystick string) {
	var runs []string
	start := -1
	for i := 0; i <= len(b); i++ {
		if i < len(b) && b[i] >= 0x20 && b[i] < 0x7F {
			if start < 0 {
				start = i
			}
			continue
		}
		if start >= 0 && i-start >= 3 {
			r := string(b[start:i])
			if pkcBuildDate.MatchString(r) {
				r = strings.TrimSpace(r[11:])
			}
			if len(r) >= 3 {
				runs = append(runs, r)
			}
		}
		start = -1
	}
	if len(runs) > 0 {
		name = runs[0]
		// Older files lose the "Po" of "PoKeys56U" to a header.
		if strings.HasPrefix(name, "Keys") {
			name = "Po" + name
		}
	}
	if len(runs) > 1 {
		joystick = runs[1]
	}
	return name, joystick
}
