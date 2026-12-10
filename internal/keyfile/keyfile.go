// Package keyfile parses Falcon BMS .key files (keyboard and DirectX lines).
//
// Keyboard line: Callback SoundID 0 KeyCode Mods ComboKey ComboMods Visibility "Description"
// DX line:       Callback ButtonID -1|-2|-4|8 -2|-3 0|0x42 0x0 SoundID ["Description"]
//
// The 4th field of a DX line is -2 for a button and -3 for a POV hat. The 5th
// is the event: 0 = press, 0x42 = release (BMS Technical Manual 10.5.2).
package keyfile

import (
	"bufio"
	"io"
	"os"
	"strconv"
	"strings"
)

// Kind of a parsed line.
type Kind int

const (
	Other Kind = iota // comment, blank, unparsable
	Key               // keyboard line
	DX                // DirectX button line
	POV               // DirectX POV hat line
)

// Line is one parsed line of a key file.
type Line struct {
	No       int    // 1-based line number
	Raw      string // the line as read
	Kind     Kind
	Callback string
	Desc     string // quoted description, "" if none

	// DX and POV only
	Button  int  // BMS DX button number (POV: POV index)
	Invoke  int  // -1 default, -2 key down, -4 key up, 8 UI default
	Release bool // true when the event field is 0x42
	Dir     int  // POV direction field (0..7), DX lines: 0

	// Keyboard only
	KeyCode   string
	Scan      uint16 // DirectInput scan code (DIK), 0 when unbound or unparsable
	Mods      int    // BMS modifier bits: 1 Shift, 2 Ctrl, 4 Alt
	ComboScan uint16 // second key of a two-stroke combo, 0 = none
	ComboMods int    // modifiers of the combo key
	Bound     bool   // true when the line has a usable scan code
}

// File is a parsed key file.
type File struct {
	Path  string
	Lines []Line
}

// ReadFile parses the key file at path.
func ReadFile(path string) (*File, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	kf, err := Parse(f)
	if err != nil {
		return nil, err
	}
	kf.Path = path
	return kf, nil
}

// Parse reads a key file.
func Parse(r io.Reader) (*File, error) {
	kf := &File{}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	n := 0
	for sc.Scan() {
		n++
		kf.Lines = append(kf.Lines, ParseLine(n, sc.Text()))
	}
	return kf, sc.Err()
}

// ParseLine parses one line.
func ParseLine(no int, raw string) Line {
	l := Line{No: no, Raw: raw}
	s := strings.TrimSpace(strings.TrimPrefix(raw, "\ufeff"))
	if s == "" || strings.HasPrefix(s, "#") {
		return l
	}
	if i := strings.Index(s, `"`); i >= 0 {
		d := s[i+1:]
		if j := strings.LastIndex(d, `"`); j >= 0 {
			d = d[:j]
		}
		l.Desc = strings.TrimSpace(d)
		s = strings.TrimSpace(s[:i])
	}
	f := strings.Fields(s)
	if len(f) < 2 {
		return l
	}
	l.Callback = f[0]
	// DX/POV: field 3 is -1, -2, -4 or 8 and field 4 is -2 or -3.
	if len(f) >= 6 && (f[3] == "-2" || f[3] == "-3") && isInvoke(f[2]) {
		b, err := strconv.Atoi(f[1])
		if err == nil {
			l.Button = b
			l.Invoke, _ = strconv.Atoi(f[2])
			ev := strings.ToLower(f[4])
			if f[3] == "-3" {
				l.Kind = POV
				l.Dir, _ = strconv.Atoi(f[4])
			} else {
				l.Kind = DX
				l.Release = ev == "0x42" || ev == "66"
			}
			return l
		}
	}
	if len(f) >= 4 {
		l.Kind = Key
		l.KeyCode = f[3]
		l.Scan = parseScan(f[3])
		l.Bound = l.Scan != 0
		if len(f) >= 5 {
			l.Mods = parseInt(f[4])
		}
		if len(f) >= 6 {
			l.ComboScan = parseScan(f[5])
		}
		if len(f) >= 7 {
			l.ComboMods = parseInt(f[6])
		}
	}
	return l
}

// parseScan reads a scan code field ("0x1E", "0X2B", "30"). 0xFFFFFFFF
// (unbound), 0 and anything that does not fit a uint16 give 0.
func parseScan(s string) uint16 {
	v, err := strconv.ParseUint(s, 0, 64)
	if err != nil || v == 0 || v > 0xFFFF {
		return 0
	}
	return uint16(v)
}

func parseInt(s string) int {
	v, err := strconv.ParseInt(s, 0, 32)
	if err != nil {
		return 0
	}
	return int(v)
}

func isInvoke(s string) bool { return s == "-1" || s == "-2" || s == "-4" || s == "8" }

// DXLines returns the DX button lines (not POV).
func (k *File) DXLines() []Line {
	var out []Line
	for _, l := range k.Lines {
		if l.Kind == DX {
			out = append(out, l)
		}
	}
	return out
}

// KeyLines returns the bound keyboard lines whose key is scan with exactly
// the modifiers mods (BMS bits: 1 Shift, 2 Ctrl, 4 Alt) and no combo key.
// Lines of third-party references (SimDoNothing) are included; the caller
// filters them.
func (k *File) KeyLines(scan uint16, mods int) []Line {
	var out []Line
	if scan == 0 {
		return nil
	}
	for _, l := range k.Lines {
		if l.Kind == Key && l.Bound && l.Scan == scan && l.Mods == mods && l.ComboScan == 0 {
			out = append(out, l)
		}
	}
	return out
}

// Callbacks returns every callback named in the file, with the first
// non-empty description seen for it.
func (k *File) Callbacks() map[string]string {
	m := map[string]string{}
	for _, l := range k.Lines {
		if l.Callback == "" {
			continue
		}
		if d, ok := m[l.Callback]; !ok || (d == "" && l.Desc != "") {
			m[l.Callback] = l.Desc
		}
	}
	return m
}
