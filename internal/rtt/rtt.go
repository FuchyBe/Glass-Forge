// Package rtt reads and edits RTTClient.ini, the file of the BMS RTT client
// (Tools\RTTRemote) that places the RTT displays (MFDs, HUD, DED…) on the
// Windows desktop, and checks g_bExportRTTTextures in Falcon BMS User.cfg.
//
// The file is edited in place: every line, comment, blank line and line
// ending is kept, only the values of the RTT display keys change. Keys that
// are missing are added at the end under "# Glass Forge". Helios and BMS
// Glass write the same file: their lines stay as they are.
package rtt

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"glassforge/internal/bmsdir"
)

// Displays known to the RTT client, in the order of the editor.
var Displays = []string{"MFDLEFT", "MFDRIGHT", "HUD", "PFL", "DED", "RWR", "HMS"}

// Section is the comment line above the keys Glass Forge adds.
const Section = "# Glass Forge"

// Rect is in Windows virtual-desktop pixels.
type Rect struct {
	X int `json:"x"`
	Y int `json:"y"`
	W int `json:"w"`
	H int `json:"h"`
}

// Display is one RTT display as the file sets it.
type Display struct {
	Name  string `json:"name"`
	Use   bool   `json:"use"`
	OnTop bool   `json:"onTop"`
	Rect
	Missing []string `json:"missing,omitempty"` // keys absent from the file
}

type line struct {
	text string // without the line ending
	eol  string // "\r\n", "\n" or "" (last line without ending)
	key  string // upper case; "" for comments, blank lines and others
	v0   int    // value span in text
	v1   int
}

// File is a parsed RTTClient.ini.
type File struct {
	lines []line
	eol   string // dominant line ending, for added lines
}

// Find returns Tools\RTTRemote\RTTClient.ini of the BMS folder (any case),
// or the path it would have and false.
func Find(base string) (string, bool) {
	if p := bmsdir.Find(base, "Tools", "RTTRemote", "RTTClient.ini"); p != "" {
		return p, true
	}
	dir := bmsdir.Find(base, "Tools", "RTTRemote")
	if dir == "" {
		dir = filepath.Join(base, "Tools", "RTTRemote")
	}
	return filepath.Join(dir, "RTTClient.ini"), false
}

// ReadFile reads path; a missing file gives an empty File.
func ReadFile(path string) (*File, error) {
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return Parse(""), nil
	}
	if err != nil {
		return nil, err
	}
	return Parse(string(b)), nil
}

// Parse reads the text of an RTTClient.ini.
func Parse(s string) *File {
	f := &File{eol: "\r\n"} // Windows file: CRLF when the file has no line yet
	crlf, lf := 0, 0
	for len(s) > 0 {
		var t, e string
		if i := strings.IndexByte(s, '\n'); i >= 0 {
			t, s = s[:i+1], s[i+1:]
		} else {
			t, s = s, ""
		}
		switch {
		case strings.HasSuffix(t, "\r\n"):
			t, e = t[:len(t)-2], "\r\n"
			crlf++
		case strings.HasSuffix(t, "\n"):
			t, e = t[:len(t)-1], "\n"
			lf++
		}
		f.lines = append(f.lines, parseLine(t, e))
	}
	if lf > crlf {
		f.eol = "\n"
	}
	return f
}

func parseLine(t, e string) line {
	l := line{text: t, eol: e}
	s := strings.TrimLeft(strings.TrimPrefix(t, "\uFEFF"), " \t")
	if s == "" || s[0] == '#' || s[0] == ';' {
		return l
	}
	k, _, ok := strings.Cut(s, "=")
	if !ok {
		return l
	}
	l.key = strings.ToUpper(strings.TrimSpace(k))
	eq := strings.IndexByte(t, '=') + 1
	v0 := eq
	for v0 < len(t) && (t[v0] == ' ' || t[v0] == '\t') {
		v0++
	}
	v1 := len(t)
	for v1 > v0 && (t[v1-1] == ' ' || t[v1-1] == '\t') {
		v1--
	}
	l.v0, l.v1 = v0, v1
	return l
}

// String gives the file text back.
func (f *File) String() string {
	var b strings.Builder
	for _, l := range f.lines {
		b.WriteString(l.text)
		b.WriteString(l.eol)
	}
	return b.String()
}

// EOL is the line ending of the file ("\r\n" or "\n").
func (f *File) EOL() string { return f.eol }

// Value returns the last value of key (BMS reads the file top down).
func (f *File) Value(key string) (string, bool) {
	key = strings.ToUpper(key)
	for i := len(f.lines) - 1; i >= 0; i-- {
		if l := f.lines[i]; l.key == key {
			return l.text[l.v0:l.v1], true
		}
	}
	return "", false
}

// Int returns key as a number, def if absent or not a number.
func (f *File) Int(key string, def int) int {
	if v, ok := f.Value(key); ok {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
			return n
		}
	}
	return def
}

// Get returns a display as the file sets it.
func (f *File) Get(name string) Display {
	d := Display{Name: name}
	for _, k := range keys(name) {
		if _, ok := f.Value(k); !ok {
			d.Missing = append(d.Missing, k)
		}
	}
	d.Use = f.Int("USE_"+name, 0) != 0
	d.OnTop = f.Int(name+"_ONTOP", 0) != 0
	d.X, d.Y, d.W, d.H = f.Int(name+"_X", 0), f.Int(name+"_Y", 0), f.Int(name+"_W", 0), f.Int(name+"_H", 0)
	return d
}

// Layout returns every display.
func (f *File) Layout() []Display {
	out := make([]Display, 0, len(Displays))
	for _, n := range Displays {
		out = append(out, f.Get(n))
	}
	return out
}

func keys(name string) []string {
	return []string{"USE_" + name, name + "_X", name + "_Y", name + "_W", name + "_H", name + "_ONTOP"}
}

// Known reports whether name is an RTT display.
func Known(name string) bool {
	for _, d := range Displays {
		if d == name {
			return true
		}
	}
	return false
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// Set gives a display its values. Existing lines are changed in place
// (every line of the key, only when the number differs); missing keys are
// added at the end under "# Glass Forge", only when the display is used.
func (f *File) Set(name string, use bool, r Rect, onTop bool) error {
	name = strings.ToUpper(name)
	if !Known(name) {
		return fmt.Errorf("unknown RTT display %q", name)
	}
	vals := []int{b2i(use), r.X, r.Y, r.W, r.H, b2i(onTop)}
	for i, k := range keys(name) {
		f.setInt(k, vals[i], use)
	}
	return nil
}

func (f *File) setInt(key string, v int, add bool) {
	found := false
	for i := range f.lines {
		l := &f.lines[i]
		if l.key != key {
			continue
		}
		found = true
		if n, err := strconv.Atoi(strings.TrimSpace(l.text[l.v0:l.v1])); err == nil && n == v {
			continue
		}
		nv := strconv.Itoa(v)
		l.text = l.text[:l.v0] + nv + l.text[l.v1:]
		l.v1 = l.v0 + len(nv)
	}
	if found || !add {
		return
	}
	if !f.hasSection() {
		if n := len(f.lines); n > 0 && f.lines[n-1].eol == "" {
			f.lines[n-1].eol = f.eol
		}
		f.lines = append(f.lines, line{text: Section, eol: f.eol})
	}
	if n := len(f.lines); n > 0 && f.lines[n-1].eol == "" {
		f.lines[n-1].eol = f.eol
	}
	f.lines = append(f.lines, parseLine(key+" = "+strconv.Itoa(v), f.eol))
}

func (f *File) hasSection() bool {
	for _, l := range f.lines {
		if strings.TrimSpace(l.text) == Section {
			return true
		}
	}
	return false
}

// GeneratedByHelios reports whether Helios wrote the file (first line).
func (f *File) GeneratedByHelios() bool {
	return len(f.lines) > 0 && strings.Contains(strings.ToLower(f.lines[0].text), "helios")
}

// Info is what the editor shows besides the displays.
type Info struct {
	Renderer  string `json:"renderer"`
	Networked bool   `json:"networked"`
	Host      string `json:"host"`
	Port      string `json:"port"`
	FPS       string `json:"fps"`
	Helios    bool   `json:"helios"`
}

// Info reads RENDERER, NETWORKED, HOST, PORT and FPS.
func (f *File) Info() Info {
	v := func(k string) string { s, _ := f.Value(k); return s }
	return Info{Renderer: v("RENDERER"), Networked: f.Int("NETWORKED", 0) != 0, Host: v("HOST"), Port: v("PORT"), FPS: v("FPS"), Helios: f.GeneratedByHelios()}
}
