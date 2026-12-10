package kbd

import (
	"strings"
	"testing"
)

func TestKeyString(t *testing.T) {
	cases := []struct {
		k    Key
		want string
	}{
		{Key{0x21, ModCtrl | ModShift}, "Ctrl+Shift+F"},
		{Key{0x58, ModAlt}, "Alt+F12"},
		{Key{0x4C, 0}, "Num 5"},
		{Key{0x1E, ModCtrl | ModAlt}, "Ctrl+Alt+A"},
		{Key{0xC8, ModShift | ModAlt | ModCtrl}, "Ctrl+Shift+Alt+Up"},
		{Key{0x9D, 0}, "R Ctrl"},
		{Key{0x9C, 0}, "Num Enter"},
		{Key{0x64, 0}, "F13"},
		{Key{0xFE, 0}, "0xFE"},
		{Key{}, "(none)"},
	}
	for _, c := range cases {
		if got := c.k.String(); got != c.want {
			t.Errorf("%+v = %q, want %q", c.k, got, c.want)
		}
	}
}

func TestScanNamesUnique(t *testing.T) {
	seen := map[string]int{}
	for i, n := range dikNames {
		if n == "" {
			continue
		}
		if j, dup := seen[n]; dup {
			t.Errorf("name %q used by 0x%02X and 0x%02X", n, j, i)
		}
		seen[n] = i
	}
	// Letters and digits.
	for scan, want := range map[uint16]string{0x10: "Q", 0x30: "B", 0x2C: "Z", 0x02: "1", 0x0B: "0", 0x39: "Space", 0xD3: "Delete"} {
		if got := ScanName(scan); got != want {
			t.Errorf("ScanName(0x%02X) = %q, want %q", scan, got, want)
		}
	}
}

func TestFromHID(t *testing.T) {
	cases := []struct {
		usage, mods uint8
		want        Key
		ok          bool
	}{
		{0x04, 0, Key{0x1E, 0}, true},                                   // A
		{0x1D, 0, Key{0x2C, 0}, true},                                   // Z
		{0x1E, 0, Key{0x02, 0}, true},                                   // 1
		{0x27, 0, Key{0x0B, 0}, true},                                   // 0
		{0x28, 0, Key{0x1C, 0}, true},                                   // Enter
		{0x2C, 0, Key{0x39, 0}, true},                                   // Space
		{0x3A, 0, Key{0x3B, 0}, true},                                   // F1
		{0x43, 0, Key{0x44, 0}, true},                                   // F10
		{0x44, 0, Key{0x57, 0}, true},                                   // F11
		{0x45, 0, Key{0x58, 0}, true},                                   // F12
		{0x68, 0, Key{0x64, 0}, true},                                   // F13
		{0x73, 0, Key{0x76, 0}, true},                                   // F24
		{0x4F, 0, Key{0xCD, 0}, true},                                   // Right
		{0x52, 0, Key{0xC8, 0}, true},                                   // Up
		{0x4A, 0, Key{0xC7, 0}, true},                                   // Home
		{0x4C, 0, Key{0xD3, 0}, true},                                   // Delete
		{0x62, 0, Key{0x52, 0}, true},                                   // Num 0
		{0x5D, 0, Key{0x4C, 0}, true},                                   // Num 5
		{0x58, 0, Key{0x9C, 0}, true},                                   // Num Enter
		{0x54, 0, Key{0xB5, 0}, true},                                   // Num /
		{0x2D, 0, Key{0x0C, 0}, true},                                   // -
		{0x35, 0, Key{0x29, 0}, true},                                   // `
		{0x04, 1 | 2 | 4, Key{0x1E, ModCtrl | ModShift | ModAlt}, true}, // LCtrl+LShift+LAlt
		{0x04, 16 | 32 | 64, Key{0x1E, ModCtrl | ModShift | ModAlt}, true},
		{0xE4, 0, Key{0x9D, 0}, true},  // RCtrl as a key
		{0x04, 8, Key{0x1E, 0}, false}, // Windows key: not expressible
		{0x00, 0, Key{}, false},
		{0x01, 0, Key{}, false}, // error roll over
		{0xFF, 0, Key{}, false},
	}
	for _, c := range cases {
		got, ok := FromHID(c.usage, c.mods)
		if ok != c.ok || (ok && got != c.want) {
			t.Errorf("FromHID(0x%02X, 0x%02X) = %+v,%v want %+v,%v", c.usage, c.mods, got, ok, c.want, c.ok)
		}
	}
}

// Every converted usage must have a name, and no two usages may share a
// scan code except the two backslash keys.
func TestHIDTableConsistent(t *testing.T) {
	seen := map[uint16]int{}
	for u, d := range hidToDIK {
		if d == 0 {
			continue
		}
		if strings.HasPrefix(ScanName(d), "0x") {
			t.Errorf("usage 0x%02X -> scan 0x%02X has no name", u, d)
		}
		if p, dup := seen[d]; dup && !(d == 0x2B && (p == 0x31 || p == 0x32)) {
			t.Errorf("scan 0x%02X from usages 0x%02X and 0x%02X", d, p, u)
		}
		seen[d] = u
	}
	// All letters, digits, F1-F24, keypad and arrows are covered.
	for u := 0x04; u <= 0x73; u++ {
		if hidToDIK[u] == 0 {
			t.Errorf("usage 0x%02X has no DirectInput code", u)
		}
	}
}
