package hwinput

import (
	"slices"
	"testing"
)

func TestRawKeyToDIK(t *testing.T) {
	// MapVirtualKey(MAPVK_VK_TO_VSC_EX) stand-in: 'A' 0x1E, VK_RCONTROL E0 1D.
	vk := func(v uint16) uint32 {
		switch v {
		case 0x41:
			return 0x1E
		case 0xA3:
			return 0xE01D
		}
		return 0
	}
	cases := []struct {
		name              string
		make, flags, vkey uint16
		want              int
		ok                bool
	}{
		{"A", 0x1E, 0, 0x41, 0x1E, true},
		{"A up", 0x1E, riKeyBreak, 0x41, 0x1E, true},
		{"left ctrl", 0x1D, 0, 0x11, DIKLCtrl, true},
		{"right ctrl", 0x1D, riKeyE0, 0x11, DIKRCtrl, true},
		{"right alt", 0x38, riKeyE0, 0x12, DIKRAlt, true},
		{"right shift", 0x36, 0, 0x10, DIKRShift, true},
		{"up", 0x48, riKeyE0, 0x26, 0xC8, true},
		{"down", 0x50, riKeyE0, 0x28, 0xD0, true},
		{"left", 0x4B, riKeyE0, 0x25, 0xCB, true},
		{"right", 0x4D, riKeyE0, 0x27, 0xCD, true},
		{"num enter", 0x1C, riKeyE0, 0x0D, 0x9C, true},
		{"num 8 (no E0)", 0x48, 0, 0x68, 0x48, true},
		{"print screen", 0x37, riKeyE0, 0x2C, 0xB7, true},
		{"fake shift down", 0x2A, riKeyE0, 0x10, 0, false},
		{"fake shift up", 0x2A, riKeyE0 | riKeyBreak, 0x10, 0, false},
		{"fake right shift", 0x36, riKeyE0, 0x10, 0, false},
		{"pause (E1 half)", 0x1D, riKeyE1, vkPause, DIKPause, true},
		{"pause (second half)", 0x45, 0, vkFake, 0, false},
		{"numlock", 0x45, 0, vkNumLock, DIKNumLock, true},
		{"numlock with E0", 0x45, riKeyE0, vkNumLock, DIKNumLock, true},
		{"injected VK only", 0, 0, 0x41, 0x1E, true},
		{"injected extended VK only", 0, 0, 0xA3, DIKRCtrl, true},
		{"nothing", 0, 0, 0, 0, false},
		{"unknown VK", 0, 0, 0x99, 0, false},
	}
	for _, c := range cases {
		got, ok := rawKeyToDIK(c.make, c.flags, c.vkey, vk)
		if got != c.want || ok != c.ok {
			t.Errorf("%s: got 0x%X %v, want 0x%X %v", c.name, got, ok, c.want, c.ok)
		}
	}
	if _, ok := rawKeyToDIK(0, 0, 0x41, nil); ok {
		t.Error("no mapper: VK-only key should be skipped")
	}
}

func TestKeyTracker(t *testing.T) {
	k := newKeyTracker()
	if e, m := k.set("pc", DIKLShift, true); !e || m != ModShift {
		t.Fatalf("shift down: %v %d", e, m)
	}
	if e, _ := k.set("pc", DIKLShift, true); e {
		t.Fatal("auto-repeat reported")
	}
	// Ctrl on the board, Shift on the PC keyboard: one combination.
	if e, m := k.set("board", DIKRCtrl, true); !e || m != ModShift|ModCtrl {
		t.Fatalf("ctrl on board: %v %d", e, m)
	}
	if e, m := k.set("board", 0x1E, true); !e || m != ModShift|ModCtrl {
		t.Fatalf("A: %v %d", e, m)
	}
	// Right Alt held as well as left Alt: Alt stays until both are up.
	k.set("pc", DIKLAlt, true)
	k.set("pc", DIKRAlt, true)
	if _, m := k.set("pc", DIKLAlt, false); m&ModAlt == 0 {
		t.Fatal("alt dropped while right alt held")
	}
	if _, m := k.set("pc", DIKRAlt, false); m != ModShift|ModCtrl {
		t.Fatalf("after alts: %d", m)
	}
	if e, _ := k.set("pc", 0x10, false); e {
		t.Fatal("up of a key never down reported")
	}
	st := keyState(k, "board")
	if len(st) != 256 || !st[DIKRCtrl] || !st[0x1E] || st[DIKLShift] {
		t.Fatal("board state")
	}
	if len(keyState(k, "none")) != 256 {
		t.Fatal("unknown keyboard state")
	}
	k.reset("board") // unplugged
	if m := k.mods(); m != ModShift {
		t.Fatalf("after unplug: %d", m)
	}
	if e, _ := k.set("pc", 300, true); e {
		t.Fatal("out of range scan code")
	}

	// Missed release: Windows says Shift is up, Ctrl is held.
	k.set("pc", DIKLCtrl, true)
	if d := k.resync(func(bit int) bool { return bit == ModCtrl }); d != ModShift {
		t.Fatalf("resync dropped %d", d)
	}
	if m := k.mods(); m != ModCtrl {
		t.Fatalf("after resync: %d", m)
	}
	if e, _ := k.set("pc", DIKLShift, false); e {
		t.Fatal("late release of a resynced modifier reported")
	}
}

func TestKeyboardPaths(t *testing.T) {
	cases := []struct {
		path     string
		vid, pid uint16
	}{
		{`\\?\HID#VID_1DC3&PID_1001&MI_00#7&2a3b&0&0000#{884b96c3-56ef-11d1-bc8c-00a0c91405dd}`, 0x1DC3, 0x1001},
		{`\\?\HID#{00001124-0000-1000-8000-00805f9b34fb}_VID&0002046d_PID&b342&Col01#9&1&0&0000#{884b96c3-56ef-11d1-bc8c-00a0c91405dd}`, 0x046D, 0xB342},
		{`\\?\ACPI#PNP0303#4&1d401fb5&0#{884b96c3-56ef-11d1-bc8c-00a0c91405dd}`, 0, 0},
	}
	for _, c := range cases {
		if v, p := vidPIDFromPath(c.path); v != c.vid || p != c.pid {
			t.Errorf("%s: %04X:%04X", c.path, v, p)
		}
	}
	if n := keyboardName(cases[2].path, 0, 0); n != "PS/2 keyboard" {
		t.Errorf("ps2 name %q", n)
	}
	if n := keyboardName(cases[0].path, 0x1DC3, 0x1001); n != "Keyboard 1DC3:1001" {
		t.Errorf("usb name %q", n)
	}
	if n := keyboardName(`\\?\Root#RDP_KBD#0000#{884b96c3-56ef-11d1-bc8c-00a0c91405dd}`, 0, 0); n != "Remote Desktop keyboard" {
		t.Errorf("rdp name %q", n)
	}
	want := `\\?\HID#VID_1DC3&PID_1001&MI_00#7&2a3b&0&0000#{4d1e55b2-f16f-11cf-88cb-001111000030}`
	if got := hidInterfacePath(cases[0].path); got != want {
		t.Errorf("hid path %q", got)
	}
	if got := hidInterfacePath(cases[2].path); got != "" {
		t.Errorf("ps2 hid path %q", got)
	}
}

func TestSimKeys(t *testing.T) {
	s := NewSim()
	ev := s.Events()
	pk := SimPoKeys57U()
	pc := Device{ID: "pc", Product: "PC keyboard", Keyboard: true}
	s.Plug(pk)
	s.Plug(pc)
	next(t, ev)
	next(t, ev)
	if d := s.Devices(); len(d) != 2 || !d[0].Keyboard || d[0].Product != "PoKeys57U" {
		t.Fatalf("devices %+v", d)
	}

	s.Key("pc", DIKLShift, true)
	s.Key(pk.ID, DIKRCtrl, true)
	s.Key(pk.ID, 0x20, true)
	s.Key(pk.ID, 0x20, true) // auto-repeat: nothing
	s.Key(pk.ID, 0x20, false)
	s.Key("pc", DIKLShift, false)
	s.Key("nope", 0x20, true) // unknown: nothing
	want := []Event{
		{DeviceID: "pc", Kind: Key, Index: DIKLShift, Value: 1, Mods: ModShift},
		{DeviceID: pk.ID, Kind: Key, Index: DIKRCtrl, Value: 1, Mods: ModShift | ModCtrl},
		{DeviceID: pk.ID, Kind: Key, Index: 0x20, Value: 1, Mods: ModShift | ModCtrl},
		{DeviceID: pk.ID, Kind: Key, Index: 0x20, Value: 0, Mods: ModShift | ModCtrl},
		{DeviceID: "pc", Kind: Key, Index: DIKLShift, Value: 0, Mods: ModCtrl},
	}
	for _, w := range want {
		e := next(t, ev)
		if e.DeviceID != w.DeviceID || e.Kind != w.Kind || e.Index != w.Index || e.Value != w.Value || e.Mods != w.Mods || e.Time.IsZero() {
			t.Fatalf("got %+v want %+v", e, w)
		}
	}
	if e := Key.String(); e != "key" {
		t.Fatalf("kind name %q", e)
	}
	st := s.State(pk.ID)
	if len(st) != 256 || !st[DIKRCtrl] || st[0x20] {
		t.Fatal("pokeys state")
	}

	// Unplugging the board releases its Ctrl without events.
	s.Unplug(pk.ID)
	if e := next(t, ev); e.Kind != Disconnect {
		t.Fatalf("unplug %+v", e)
	}
	s.Key("pc", 0x1E, true)
	if e := next(t, ev); e.Mods != 0 {
		t.Fatalf("ctrl of the unplugged board still held: %+v", e)
	}
	if st := s.State(pk.ID); !slices.Equal(st, make([]bool, 256)) {
		t.Fatal("unplugged board keys")
	}
	s.Close()
}
