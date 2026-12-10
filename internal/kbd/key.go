// Package kbd understands cockpit boards that send keystrokes to Falcon BMS
// instead of joystick buttons: it names keys the way BMS's key file does
// (DirectInput scan codes), converts USB HID keyboard codes, and decodes the
// configuration of the boards seen in the field (SIOC / Lo_IOCP scripts of
// OpenCockpits IOCards, PoKeys .pkc files).
package kbd

import (
	"fmt"
	"strings"
)

// BMS modifier bits, as in the key file.
const (
	ModShift = 1
	ModCtrl  = 2
	ModAlt   = 4
)

// Key is a keystroke as BMS sees it.
type Key struct {
	Scan uint16 // DirectInput (DIK) scan code; extended keys are 0x80|code (Right Ctrl 0x9D, arrows 0xC8...)
	Mods int    // BMS bits: 1 Shift, 2 Ctrl, 4 Alt
}

// Valid reports whether the key has a scan code.
func (k Key) Valid() bool { return k.Scan != 0 }

// String gives "Ctrl+Shift+F", "Alt+F12", "Num 5". The order of the
// modifiers is Ctrl, Shift, Alt.
func (k Key) String() string {
	if k.Scan == 0 {
		return "(none)"
	}
	var p []string
	if k.Mods&ModCtrl != 0 {
		p = append(p, "Ctrl")
	}
	if k.Mods&ModShift != 0 {
		p = append(p, "Shift")
	}
	if k.Mods&ModAlt != 0 {
		p = append(p, "Alt")
	}
	p = append(p, ScanName(k.Scan))
	return strings.Join(p, "+")
}

// ScanName names a DirectInput scan code (US layout), "0xNN" when unknown.
func ScanName(scan uint16) string {
	if scan < uint16(len(dikNames)) && dikNames[scan] != "" {
		return dikNames[scan]
	}
	return fmt.Sprintf("0x%02X", scan)
}

// dikNames is the DirectInput keyboard table (DIK_*), US layout names.
var dikNames = func() [256]string {
	var t [256]string
	set := func(first int, names ...string) {
		for i, n := range names {
			t[first+i] = n
		}
	}
	set(0x01, "Esc", "1", "2", "3", "4", "5", "6", "7", "8", "9", "0", "-", "=", "Backspace", "Tab")
	set(0x10, "Q", "W", "E", "R", "T", "Y", "U", "I", "O", "P", "[", "]", "Enter", "L Ctrl")
	set(0x1E, "A", "S", "D", "F", "G", "H", "J", "K", "L", ";", "'", "`", "L Shift", "\\")
	set(0x2C, "Z", "X", "C", "V", "B", "N", "M", ",", ".", "/", "R Shift", "Num *", "L Alt", "Space", "Caps Lock")
	set(0x3B, "F1", "F2", "F3", "F4", "F5", "F6", "F7", "F8", "F9", "F10", "Num Lock", "Scroll Lock")
	set(0x47, "Num 7", "Num 8", "Num 9", "Num -", "Num 4", "Num 5", "Num 6", "Num +", "Num 1", "Num 2", "Num 3", "Num 0", "Num .")
	t[0x56] = "<> (102nd key)"
	t[0x57], t[0x58] = "F11", "F12"
	set(0x64, "F13", "F14", "F15", "F16", "F17", "F18", "F19", "F20", "F21", "F22", "F23")
	t[0x76] = "F24"
	t[0x70] = "Kana"
	t[0x73] = "ABNT /"
	t[0x79] = "Convert"
	t[0x7B] = "No Convert"
	t[0x7D] = "Yen"
	t[0x7E] = "ABNT ,"
	t[0x8D] = "Num ="
	t[0x90] = "Prev Track"
	t[0x91] = "@"
	t[0x92] = ":"
	t[0x93] = "_"
	t[0x94] = "Kanji"
	t[0x95] = "Stop"
	t[0x96] = "AX"
	t[0x97] = "Unlabeled"
	t[0x99] = "Next Track"
	t[0x9C] = "Num Enter"
	t[0x9D] = "R Ctrl"
	t[0xA0] = "Mute"
	t[0xA1] = "Calculator"
	t[0xA2] = "Play/Pause"
	t[0xA4] = "Media Stop"
	t[0xAE] = "Volume Down"
	t[0xB0] = "Volume Up"
	t[0xB2] = "Web Home"
	t[0xB3] = "Num ,"
	t[0xB5] = "Num /"
	t[0xB7] = "Print Screen"
	t[0xB8] = "R Alt"
	t[0xC5] = "Pause"
	t[0xC7] = "Home"
	t[0xC8] = "Up"
	t[0xC9] = "Page Up"
	t[0xCB] = "Left"
	t[0xCD] = "Right"
	t[0xCF] = "End"
	t[0xD0] = "Down"
	t[0xD1] = "Page Down"
	t[0xD2] = "Insert"
	t[0xD3] = "Delete"
	t[0xDB] = "L Win"
	t[0xDC] = "R Win"
	t[0xDD] = "Menu"
	t[0xDE] = "Power"
	t[0xDF] = "Sleep"
	t[0xE3] = "Wake"
	t[0xE5] = "Web Search"
	t[0xE6] = "Web Favorites"
	t[0xE7] = "Web Refresh"
	t[0xE8] = "Web Stop"
	t[0xE9] = "Web Forward"
	t[0xEA] = "Web Back"
	t[0xEB] = "My Computer"
	t[0xEC] = "Mail"
	t[0xED] = "Media Select"
	return t
}()
