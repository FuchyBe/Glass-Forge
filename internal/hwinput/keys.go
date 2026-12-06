package hwinput

// Keystrokes: DirectInput scan codes, modifier tracking, keyboard names.
// Pure helpers shared by the Windows source, the Sim and the tests.

import (
	"fmt"
	"strconv"
	"strings"
)

// Modifier bits of Event.Mods, as in the key lines of the BMS .key files.
const (
	ModShift = 1
	ModCtrl  = 2
	ModAlt   = 4
)

// DirectInput scan codes (DIK_*) of the modifier keys and of the keys with
// quirks. Extended (E0) keys are the make code | 0x80.
const (
	DIKLShift  = 0x2A
	DIKRShift  = 0x36
	DIKLCtrl   = 0x1D
	DIKRCtrl   = 0x9D
	DIKLAlt    = 0x38
	DIKRAlt    = 0xB8
	DIKNumLock = 0x45
	DIKPause   = 0xC5
)

// InjectedKeyboardID is the DeviceID of the keystrokes that no physical
// keyboard sent (Windows gives no device for them): SendInput and
// keybd_event, used by SIOC/Lo_IOCP for IOCards, scripts and macro tools.
const InjectedKeyboardID = "keyboard:injected"

// OwnKeystrokeTag: keystrokes injected with this dwExtraInfo (SendInput,
// keybd_event; Raw Input keeps its low 32 bits in ExtraInformation) are
// Glass Forge's own and are not reported, so that keys Glass Forge sends to
// BMS do not come back as inputs.
const OwnKeystrokeTag = 0x47464B59 // "GFKY"

// ModifierBit returns the Mods bit of a modifier scan code (left or right),
// 0 for any other key.
func ModifierBit(scan int) int {
	switch scan {
	case DIKLShift, DIKRShift:
		return ModShift
	case DIKLCtrl, DIKRCtrl:
		return ModCtrl
	case DIKLAlt, DIKRAlt:
		return ModAlt
	}
	return 0
}

// Raw Input RAWKEYBOARD.Flags bits.
const (
	riKeyBreak = 1
	riKeyE0    = 2
	riKeyE1    = 4
)

// Virtual-key codes used by the scan code conversion.
const (
	vkPause   = 0x13
	vkNumLock = 0x90
	vkFake    = 0xFF // KEYBOARD_OVERRUN_MAKE_CODE: no real key
)

// rawKeyToDIK converts one Raw Input keyboard record into a DirectInput scan
// code. ok is false for the records that are not a key: the fake shifts
// Windows wraps around extended keys (E0 2A / E0 36), the second half of
// Pause, overrun codes. vkToScan (MapVirtualKey MAPVK_VK_TO_VSC_EX: 0xE0xx
// for extended keys) fills in the scan code of keystrokes injected with a
// virtual key only (make code 0); nil skips that.
func rawKeyToDIK(makeCode, flags, vkey uint16, vkToScan func(uint16) uint32) (scan int, ok bool) {
	switch {
	case vkey == vkPause || flags&riKeyE1 != 0:
		// Pause = E1 1D 45: the E1 record carries VK_PAUSE.
		return DIKPause, true
	case vkey == vkNumLock:
		// NumLock is 0x45 whatever the E0 flag says (keyboards disagree).
		return DIKNumLock, true
	case vkey == vkFake:
		// Second half of Pause (45 with VK 0xFF) and other fake records.
		return 0, false
	}
	mc := int(makeCode)
	ext := flags&riKeyE0 != 0
	if mc == 0 || mc > 0x7F {
		if vkey == 0 || vkToScan == nil {
			return 0, false
		}
		v := vkToScan(vkey)
		mc = int(v & 0x7F)
		ext = v&0xFF00 == 0xE000 || v&0xFF00 == 0xE100
		if mc == 0 {
			return 0, false
		}
	}
	if ext && (mc == DIKLShift || mc == DIKRShift) {
		return 0, false // fake shift around an extended key
	}
	if ext {
		mc |= 0x80
	}
	return mc, true
}

// keyTracker holds the keys down on every keyboard. Mods is the union over
// all keyboards: a combination can span the PC keyboard and a board.
// Not safe for concurrent use (the sources hold their lock).
type keyTracker struct {
	down map[string]*[256]bool
}

func newKeyTracker() *keyTracker { return &keyTracker{down: map[string]*[256]bool{}} }

// set records a key change of a device. emit is false for an auto-repeat
// (down on a key already down) and for an up on a key not down (released
// before the start, or dropped by resync). mods is the global modifier state
// after the change.
func (t *keyTracker) set(dev string, scan int, down bool) (emit bool, mods int) {
	if scan < 0 || scan > 0xFF {
		return false, t.mods()
	}
	st := t.down[dev]
	if st == nil {
		st = new([256]bool)
		t.down[dev] = st
	}
	if st[scan] != down {
		st[scan] = down
		emit = true
	}
	return emit, t.mods()
}

// mods returns the modifiers held on any keyboard.
func (t *keyTracker) mods() int {
	m := 0
	for _, st := range t.down {
		for _, k := range [...]int{DIKLShift, DIKRShift, DIKLCtrl, DIKRCtrl, DIKLAlt, DIKRAlt} {
			if st[k] {
				m |= ModifierBit(k)
			}
		}
	}
	return m
}

// reset forgets the keys of a device (unplugged): no events.
func (t *keyTracker) reset(dev string) { delete(t.down, dev) }

// keyState returns the keys down of a device, indexed by scan code (256
// entries, all up for a device that never sent a key).
func keyState(t *keyTracker, dev string) []bool {
	out := make([]bool, 256)
	if st := t.down[dev]; st != nil {
		copy(out, st[:])
	}
	return out
}

// resync releases (without events) the modifiers believed held that held
// says are up: a release missed while Windows showed the secure desktop
// (Ctrl+Alt+Del, UAC, lock screen). Returns the bits released.
func (t *keyTracker) resync(held func(bit int) bool) int {
	dropped := 0
	for _, bit := range [...]int{ModShift, ModCtrl, ModAlt} {
		if t.mods()&bit == 0 || held(bit) {
			continue
		}
		dropped |= bit
		for _, st := range t.down {
			for k := range st {
				if ModifierBit(k) == bit {
					st[k] = false
				}
			}
		}
	}
	return dropped
}

// vidPIDFromPath reads the VID and PID of a device interface path:
// \\?\HID#VID_046D&PID_C31C&MI_00#... or, over Bluetooth,
// \\?\HID#{...}_VID&0002046d_PID&b342#... (0, 0 when absent).
func vidPIDFromPath(path string) (vid, pid uint16) {
	p := strings.ToUpper(path)
	get := func(tag string) uint16 {
		i := strings.Index(p, tag)
		if i < 0 {
			return 0
		}
		s := p[i+len(tag):]
		if tag == "VID&" && len(s) >= 8 {
			s = s[4:] // Bluetooth: 4 digits of vendor source, then the VID
		}
		if len(s) < 4 {
			return 0
		}
		v, err := strconv.ParseUint(s[:4], 16, 16)
		if err != nil {
			return 0
		}
		return uint16(v)
	}
	if vid, pid = get("VID_"), get("PID_"); vid == 0 {
		vid, pid = get("VID&"), get("PID&")
	}
	return vid, pid
}

// keyboardName is the name shown for a keyboard without a HID product
// string.
func keyboardName(path string, vid, pid uint16) string {
	p := strings.ToUpper(path)
	switch {
	case strings.Contains(p, "RDP_KBD"):
		return "Remote Desktop keyboard"
	case strings.Contains(p, "ACPI#") || strings.Contains(p, "PNP03"):
		return "PS/2 keyboard"
	case vid != 0:
		return fmt.Sprintf("Keyboard %04X:%04X", vid, pid)
	}
	return "Keyboard"
}

// hidInterfacePath turns a keyboard interface path (raw input name,
// {884b96c3-56ef-11d1-bc8c-00a0c91405dd}) into the HID interface path of the
// same device ({4d1e55b2-f16f-11cf-88cb-001111000030}), where the HID
// strings can be read. Returns "" when path is not a keyboard interface.
func hidInterfacePath(path string) string {
	const kbd, hid = "{884B96C3-56EF-11D1-BC8C-00A0C91405DD}", "{4d1e55b2-f16f-11cf-88cb-001111000030}"
	i := strings.LastIndex(strings.ToUpper(path), kbd)
	if i < 0 || !strings.HasPrefix(strings.ToUpper(path), `\\?\HID#`) {
		return ""
	}
	return path[:i] + hid + path[i+len(kbd):]
}
