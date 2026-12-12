// Package catalog builds the list of BMS callbacks and groups them into
// physical controls ("families"): the positions of one switch or knob.
//
// Sources, merged: the BMS text lists (Complete Callback List.txt, New Key
// File Functions.txt), every .key file of User\Config and the 3dButtons.dat
// of every installed cockpit. The official list alone is incomplete (it
// misses about 90 F-15 callbacks and some F-16 ones), hence the merge.
//
// Families come from the key file descriptions, "PANEL: CONTROL - POSITION",
// e.g. "ELEC: MAIN PWR Switch - BATT".
//
// Each aircraft has its own families (a Set): the F-16 ones come from the
// F-16 key files, the F-15C ones from the "-F15ABCD.key" files. A callback
// can belong to a family of each aircraft (ExtinguishMasterCaution is
// "EYE: MASTER CAUTION Button" for the F-16 and "MCCP: MASTER CAUTION Button"
// for the F-15C), and two aircraft never share a family: the F-15C
// "STICK: TRIM Left" stays apart from the F-16 one. A cockpit looks its
// families up in its own aircraft first (Lookup), then in the union.
package catalog

import (
	"bufio"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"glassforge/internal/keyfile"
)

// Aircraft names used for the sets.
const (
	F16  = "F-16"
	F15C = "F-15C"
)

// PosKind tells what a callback does to its control.
type PosKind int

const (
	Explicit  PosKind = iota // sets one position (ON, OFF, BATT...)
	Relative                 // toggle, cycle, step, increase...
	Momentary                // hold, push, press
	Release                  // sent when a held button is released ("Release")
)

// Position is one callback of a family.
type Position struct {
	Label    string
	Callback string
	Kind     PosKind
}

// Family is one physical control and its callbacks.
type Family struct {
	Name      string // "ELEC: MAIN PWR Switch"
	Positions []Position
}

// Explicit returns the explicit positions.
func (f *Family) Explicit() []Position {
	var out []Position
	for _, p := range f.Positions {
		if p.Kind == Explicit {
			out = append(out, p)
		}
	}
	return out
}

// NewFamily builds a family from label, callback pairs, classified like the
// key file descriptions (for tests and hand-made families).
func NewFamily(name string, labelCallback ...string) *Family {
	f := &Family{Name: name}
	for i := 0; i+1 < len(labelCallback); i += 2 {
		f.Positions = append(f.Positions, Position{Label: labelCallback[i], Callback: labelCallback[i+1], Kind: classify(name, labelCallback[i])})
	}
	refine(f)
	return f
}

// IsSwitch: a control with at least two explicit positions.
func (f *Family) IsSwitch() bool { return len(f.Explicit()) >= 2 }

// Set is the families of one aircraft.
type Set struct {
	Aircraft string
	Families []*Family          // in first-seen order
	ByCB     map[string]*Family // callback -> its family in this aircraft
	Desc     map[string]string  // callback -> description in this aircraft's key files
	CB3D     map[string]bool    // callbacks of this aircraft's 3dButtons.dat
	byName   map[string]*Family
}

func newSet(a string) *Set {
	return &Set{Aircraft: a, ByCB: map[string]*Family{}, Desc: map[string]string{}, CB3D: map[string]bool{}, byName: map[string]*Family{}}
}

// Family returns the family of this aircraft named name, or nil.
func (s *Set) Family(name string) *Family {
	if s == nil {
		return nil
	}
	return s.byName[name]
}

// Catalog is the merged knowledge.
type Catalog struct {
	Known map[string]bool   // every callback seen in a BMS source
	Desc  map[string]string // callback -> description (first key file read)
	// Families and ByCB are the union of the aircraft sets: the families of
	// the first aircraft read (the checked key file's), then the families
	// of the others whose name is new, with only the callbacks no earlier
	// family holds. The troubleshoot checks use it.
	Families []*Family
	ByCB     map[string]*Family
	Sets     map[string]*Set
	order    []string // aircraft, in the order they were first read
	byName   map[string]*Family
}

// New returns an empty catalog.
func New() *Catalog {
	return &Catalog{Known: map[string]bool{}, Desc: map[string]string{}, ByCB: map[string]*Family{}, Sets: map[string]*Set{}, byName: map[string]*Family{}}
}

// AircraftOfKeyFile: "F-15C" for a "<name>-F15ABCD.key" file (the file BMS
// reads in the F-15C), else "F-16".
func AircraftOfKeyFile(path string) string {
	const suf = "-F15ABCD"
	stem := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	if len(stem) > len(suf) && strings.EqualFold(stem[len(stem)-len(suf):], suf) {
		return F15C
	}
	return F16
}

// AircraftOfCockpit: the aircraft of a cockpit folder of Data\Art\CkptArt
// ("F-15C AGRS" -> F-15C, "F-16AM BAC" -> F-16), "" for the others.
func AircraftOfCockpit(name string) string {
	n := strings.ToUpper(strings.TrimSpace(name))
	switch {
	case strings.HasPrefix(n, "F-15"):
		return F15C
	case strings.HasPrefix(n, "F-16"):
		return F16
	}
	return ""
}

// Set returns the families of an aircraft (nil if none was read).
func (c *Catalog) Set(aircraft string) *Set { return c.Sets[aircraft] }

func (c *Catalog) set(aircraft string) *Set {
	s := c.Sets[aircraft]
	if s == nil {
		s = newSet(aircraft)
		c.Sets[aircraft] = s
		c.order = append(c.order, aircraft)
	}
	return s
}

// Aircraft lists the aircraft read, the first one (the checked key file's)
// first.
func (c *Catalog) Aircraft() []string { return append([]string(nil), c.order...) }

// AddList adds a plain text list (one callback per line).
func (c *Catalog) AddList(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		s := strings.TrimSpace(sc.Text())
		if s == "" || strings.HasPrefix(s, "#") {
			continue
		}
		if fl := strings.Fields(s); len(fl) > 0 {
			c.Known[fl[0]] = true
		}
	}
	return sc.Err()
}

// AddKeyFile adds the callbacks and families of a key file to the aircraft
// its name tells (AircraftOfKeyFile). Within one aircraft, families of files
// added first win (add the checked file first).
func (c *Catalog) AddKeyFile(kf *keyfile.File) { c.AddKeyFileFor(AircraftOfKeyFile(kf.Path), kf) }

// AddKeyFileFor adds a key file to the families of aircraft.
func (c *Catalog) AddKeyFileFor(aircraft string, kf *keyfile.File) {
	s := c.set(aircraft)
	touched := map[*Family]bool{}
	for _, l := range kf.Lines {
		if l.Callback == "" || l.Callback == "SimDoNothing" {
			continue
		}
		c.Known[l.Callback] = true
		if l.Desc == "" {
			continue
		}
		if _, ok := c.Desc[l.Callback]; !ok {
			c.Desc[l.Callback] = l.Desc
		}
		if _, ok := s.Desc[l.Callback]; !ok {
			s.Desc[l.Callback] = l.Desc
		}
		if _, ok := s.ByCB[l.Callback]; ok {
			continue
		}
		name, label, ok := splitDesc(l.Desc)
		if !ok {
			continue
		}
		fam := s.byName[name]
		if fam == nil {
			fam = &Family{Name: name}
			s.byName[name] = fam
			s.Families = append(s.Families, fam)
		}
		fam.Positions = append(fam.Positions, Position{Label: label, Callback: l.Callback, Kind: classify(name, label)})
		s.ByCB[l.Callback] = fam
		touched[fam] = true
	}
	for f := range touched {
		refine(f)
	}
	c.rebuildUnion()
}

// rebuildUnion recomputes Families and ByCB from the sets.
func (c *Catalog) rebuildUnion() {
	c.Families, c.ByCB, c.byName = nil, map[string]*Family{}, map[string]*Family{}
	for i, a := range c.order {
		s := c.Sets[a]
		for _, f := range s.Families {
			if i == 0 {
				c.Families = append(c.Families, f)
				c.byName[f.Name] = f
				for _, p := range f.Positions {
					c.ByCB[p.Callback] = f
				}
				continue
			}
			if c.byName[f.Name] != nil {
				continue // the first aircraft's family of that name wins
			}
			u := &Family{Name: f.Name}
			for _, p := range f.Positions {
				if c.ByCB[p.Callback] == nil {
					u.Positions = append(u.Positions, p)
				}
			}
			if len(u.Positions) == 0 {
				continue
			}
			if len(u.Positions) == len(f.Positions) {
				u = f
			}
			c.Families = append(c.Families, u)
			c.byName[u.Name] = u
			for _, p := range u.Positions {
				c.ByCB[p.Callback] = u
			}
		}
	}
}

// AddCallbacks marks callbacks as known (e.g. from 3dButtons.dat).
func (c *Catalog) AddCallbacks(cbs []string) {
	for _, cb := range cbs {
		c.Known[cb] = true
	}
}

// Add3D adds the controls of a cockpit's 3dButtons.dat: their callbacks are
// known, and belong to aircraft ("" = none of the sets).
func (c *Catalog) Add3D(aircraft string, ctrls []Control3D) {
	var s *Set
	if aircraft != "" {
		s = c.set(aircraft)
	}
	for _, ct := range ctrls {
		c.AddCallbacks(ct.Callbacks)
		if s != nil {
			for _, cb := range ct.Callbacks {
				s.CB3D[cb] = true
			}
		}
	}
}

// Lookup finds the family name for a cockpit of aircraft: that aircraft's
// family first, then the union, then the other aircraft's.
func (c *Catalog) Lookup(aircraft, name string) *Family {
	if f := c.Sets[aircraft].Family(name); f != nil {
		return f
	}
	if f := c.byName[name]; f != nil {
		return f
	}
	for _, a := range c.order {
		if f := c.Sets[a].Family(name); f != nil {
			return f
		}
	}
	return nil
}

// FamilyOf finds the family of a callback for a cockpit of aircraft: that
// aircraft's family first, then the union.
func (c *Catalog) FamilyOf(aircraft, cb string) *Family {
	if s := c.Sets[aircraft]; s != nil {
		if f := s.ByCB[cb]; f != nil {
			return f
		}
	}
	return c.ByCB[cb]
}

// Description of a callback for aircraft: its key files first.
func (c *Catalog) Description(aircraft, cb string) string {
	if s := c.Sets[aircraft]; s != nil {
		if d := s.Desc[cb]; d != "" {
			return d
		}
	}
	return c.Desc[cb]
}

// PositionOf describes a callback as a position for aircraft: its label in
// its family, else the end of its description, else the callback itself.
func (c *Catalog) PositionOf(aircraft, cb string) Position {
	if f := c.FamilyOf(aircraft, cb); f != nil {
		for _, p := range f.Positions {
			if p.Callback == cb {
				return p
			}
		}
	}
	d := c.Description(aircraft, cb)
	if d == "" {
		return Position{Label: cb, Callback: cb, Kind: Momentary}
	}
	name, label := "", d
	if n, l, ok := splitDesc(d); ok {
		name, label = n, l
	} else if i := strings.Index(d, ":"); i >= 0 && strings.TrimSpace(d[i+1:]) != "" {
		name, label = strings.TrimSpace(d[:i]), strings.TrimSpace(d[i+1:])
	}
	return Position{Label: label, Callback: cb, Kind: classify(name, label)}
}

// splitDesc: "ELEC: MAIN PWR Switch - BATT" -> ("ELEC: MAIN PWR Switch", "BATT").
func splitDesc(d string) (name, label string, ok bool) {
	d = strings.TrimSpace(d)
	if strings.HasPrefix(strings.ToUpper(d), "REM:") {
		return "", "", false
	}
	i := strings.LastIndex(d, " - ")
	if i <= 0 {
		return "", "", false
	}
	name = strings.TrimSpace(d[:i])
	label = strings.TrimSpace(strings.TrimRight(d[i+3:], "."))
	if name == "" || label == "" || !strings.Contains(name, ":") {
		return "", "", false
	}
	return name, label, true
}

// words splits a label into lower-case words: letters, digits, "/" and "."
// stay inside a word ("tog.", "x/y"), anything else separates.
func words(label string) []string {
	return strings.FieldsFunc(strings.ToLower(label), func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '/' || r == '.' || r == '-')
	})
}

func hasWord(ws []string, list ...string) bool {
	for _, w := range ws {
		w = strings.TrimSuffix(w, ".")
		for _, x := range list {
			if w == x {
				return true
			}
		}
	}
	return false
}

// classify tells what a position label does. Words are matched whole, and
// "hold" only when the label says to hold the button ("Hold", "Hold For
// Eject", "CUTOFF (hold)"): "ALT HOLD" and "ATT HOLD" are positions.
func classify(family, label string) PosKind {
	l := strings.ToLower(strings.TrimSpace(label))
	ws := words(l)
	if len(ws) == 0 {
		return Explicit
	}
	switch l {
	case "release", "released", "on release":
		return Release
	}
	if ws[0] == "hold" && (len(ws) == 1 || ws[1] == "for" || ws[1] == "to") || strings.Contains(l, "(hold)") {
		return Momentary
	}
	if hasWord(ws, "push", "press", "pressed", "uncage", "momentary", "latched", "simulate") {
		return Momentary
	}
	if hasWord(ws, "toggle", "tog", "togg", "cycle", "step", "incr", "decr", "increase", "decrease", "inc", "dec",
		"volume", "brightness", "tilt", "level", "cw", "ccw") {
		return Relative
	}
	// a knob turned "Up"/"Down" steps; a switch set "UP" is a position
	if strings.Contains(strings.ToLower(family), "knob") {
		switch l {
		case "up", "down", "left", "right":
			return Relative
		}
	}
	return Explicit
}

// refine fixes what one label alone cannot tell: next to "Toggle Band X/Y",
// "Toggle Band X" and "Toggle Band Y" set one band each (explicit).
func refine(f *Family) {
	for _, p := range f.Positions {
		if p.Kind != Relative {
			continue
		}
		i := strings.LastIndex(p.Label, " ")
		if i < 0 || !strings.Contains(p.Label[i+1:], "/") {
			continue
		}
		stem := strings.ToLower(p.Label[:i+1])
		alts := strings.Split(strings.ToLower(p.Label[i+1:]), "/")
		for j := range f.Positions {
			q := &f.Positions[j]
			lq := strings.ToLower(q.Label)
			if q.Kind != Relative || q.Callback == p.Callback || !strings.HasPrefix(lq, stem) {
				continue
			}
			for _, a := range alts {
				if a != "" && lq[len(stem):] == a {
					q.Kind = Explicit
				}
			}
		}
	}
}

// IsToggle reports whether a relative label flips or cycles the control
// (as opposed to stepping it one notch).
func IsToggle(label string) bool {
	ws := words(label)
	return hasWord(ws, "toggle", "tog", "togg", "cycle") && Direction(label) == 0
}

// Direction of a relative label: +1 up/increase/clockwise, -1 down/
// decrease/counter-clockwise, 0 none (toggle, cycle).
func Direction(label string) int {
	ws := words(label)
	switch {
	case hasWord(ws, "up", "incr", "increase", "inc", "cw", "fwd", "right"):
		return 1
	case hasWord(ws, "down", "dn", "decr", "decrease", "dec", "ccw", "aft", "left"):
		return -1
	}
	return 0
}

// Sorted returns the known callbacks, sorted.
func (c *Catalog) Sorted() []string {
	out := make([]string, 0, len(c.Known))
	for k := range c.Known {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
