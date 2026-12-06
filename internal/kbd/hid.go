package kbd

// HID modifier byte bits (USB HID keyboard report).
const (
	hidLCtrl  = 1
	hidLShift = 2
	hidLAlt   = 4
	hidLGUI   = 8
	hidRCtrl  = 16
	hidRShift = 32
	hidRAlt   = 64
	hidRGUI   = 128
)

// hidToDIK maps a USB HID keyboard usage (usage page 7) to a DirectInput
// scan code. 0 = no equivalent.
var hidToDIK = func() [256]uint16 {
	var t [256]uint16
	// A..Z
	letters := []uint16{0x1E, 0x30, 0x2E, 0x20, 0x12, 0x21, 0x22, 0x23, 0x17, 0x24, 0x25, 0x26, 0x32,
		0x31, 0x18, 0x19, 0x10, 0x13, 0x1F, 0x14, 0x16, 0x2F, 0x11, 0x2D, 0x15, 0x2C}
	for i, d := range letters {
		t[0x04+i] = d
	}
	// 1..9, 0
	for i := 0; i < 10; i++ {
		t[0x1E+i] = uint16(0x02 + i)
	}
	set := func(first int, codes ...uint16) {
		for i, c := range codes {
			t[first+i] = c
		}
	}
	// Enter Esc Backspace Tab Space - = [ ] \ (non-US #) ; ' ` , . / CapsLock
	set(0x28, 0x1C, 0x01, 0x0E, 0x0F, 0x39, 0x0C, 0x0D, 0x1A, 0x1B, 0x2B, 0x2B, 0x27, 0x28, 0x29, 0x33, 0x34, 0x35, 0x3A)
	// F1..F10
	for i := 0; i < 10; i++ {
		t[0x3A+i] = uint16(0x3B + i)
	}
	t[0x44], t[0x45] = 0x57, 0x58 // F11 F12
	// PrintScreen ScrollLock Pause Insert Home PageUp Delete End PageDown Right Left Down Up
	set(0x46, 0xB7, 0x46, 0xC5, 0xD2, 0xC7, 0xC9, 0xD3, 0xCF, 0xD1, 0xCD, 0xCB, 0xD0, 0xC8)
	// NumLock Num/ Num* Num- Num+ NumEnter Num1..Num9 Num0 Num.
	set(0x53, 0x45, 0xB5, 0x37, 0x4A, 0x4E, 0x9C, 0x4F, 0x50, 0x51, 0x4B, 0x4C, 0x4D, 0x47, 0x48, 0x49, 0x52, 0x53)
	t[0x64] = 0x56 // non-US backslash (102nd key)
	t[0x65] = 0xDD // Application (menu)
	t[0x66] = 0xDE // Power
	t[0x67] = 0x8D // Num =
	// F13..F23 then F24 (set 1 scan codes: DirectInput names only F13-F15)
	set(0x68, 0x64, 0x65, 0x66, 0x67, 0x68, 0x69, 0x6A, 0x6B, 0x6C, 0x6D, 0x6E, 0x76)
	t[0x85] = 0xB3 // Num ,
	t[0x87] = 0x73 // International1 (ABNT /, Ro)
	t[0x88] = 0x70 // International2 (Kana)
	t[0x89] = 0x7D // International3 (Yen)
	t[0x8A] = 0x79 // International4 (Convert)
	t[0x8B] = 0x7B // International5 (No Convert)
	// Modifier keys as keys: LCtrl LShift LAlt LGUI RCtrl RShift RAlt RGUI
	set(0xE0, 0x1D, 0x2A, 0x38, 0xDB, 0x9D, 0x36, 0xB8, 0xDC)
	return t
}()

// FromHID converts a USB HID keyboard usage (usage page 7) and the HID
// modifier byte (1 LCtrl, 2 LShift, 4 LAlt, 8 LGUI, 16 RCtrl, 32 RShift,
// 64 RAlt, 128 RGUI) to a BMS key. Left and right modifiers both give the
// BMS bit (RAlt, AltGr included, is Alt). The boolean is false when the
// usage has no DirectInput scan code (usage 0, error codes, unknown) or when
// a GUI (Windows) modifier is set, which a BMS key file cannot express; Key
// still holds what could be converted.
func FromHID(usage uint8, hidMods uint8) (Key, bool) {
	var k Key
	if hidMods&(hidLCtrl|hidRCtrl) != 0 {
		k.Mods |= ModCtrl
	}
	if hidMods&(hidLShift|hidRShift) != 0 {
		k.Mods |= ModShift
	}
	if hidMods&(hidLAlt|hidRAlt) != 0 {
		k.Mods |= ModAlt
	}
	k.Scan = hidToDIK[usage]
	return k, k.Scan != 0 && hidMods&(hidLGUI|hidRGUI) == 0
}
