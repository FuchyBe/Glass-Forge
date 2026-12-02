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
package catalog

import (
	"bufio"
	"os"
	"sort"
	"strings"

	"glassforge/internal/keyfile"
)

// PosKind tells what a callback does to its control.
type PosKind int

const (
	Explicit  PosKind = iota // sets one position (ON, OFF, BATT...)
	Relative                 // toggle, cycle, step, increase...
	Momentary                // hold, push, press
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

// IsSwitch: a control with at least two explicit positions.
func (f *Family) IsSwitch() bool { return len(f.Explicit()) >= 2 }

// Catalog is the merged knowledge.
type Catalog struct {
	Known    map[string]bool    // every callback seen in a BMS source
	Desc     map[string]string  // callback -> description
	Families []*Family          // in first-seen order
	ByCB     map[string]*Family // callback -> its family
}

// New returns an empty catalog.
func New() *Catalog {
	return &Catalog{Known: map[string]bool{}, Desc: map[string]string{}, ByCB: map[string]*Family{}}
}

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

// AddKeyFile adds the callbacks and families of a key file. Families of
// files added first win (add the checked file first).
func (c *Catalog) AddKeyFile(kf *keyfile.File) {
	byName := map[string]*Family{}
	for _, f := range c.Families {
		byName[f.Name] = f
	}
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
		if _, ok := c.ByCB[l.Callback]; ok {
			continue
		}
		name, label, ok := splitDesc(l.Desc)
		if !ok {
			continue
		}
		fam := byName[name]
		if fam == nil {
			fam = &Family{Name: name}
			byName[name] = fam
			c.Families = append(c.Families, fam)
		}
		fam.Positions = append(fam.Positions, Position{Label: label, Callback: l.Callback, Kind: classify(name, label)})
		c.ByCB[l.Callback] = fam
	}
}

// AddCallbacks marks callbacks as known (e.g. from 3dButtons.dat).
func (c *Catalog) AddCallbacks(cbs []string) {
	for _, cb := range cbs {
		c.Known[cb] = true
	}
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

func classify(family, label string) PosKind {
	l := strings.ToLower(label)
	for _, w := range []string{"hold", "push", "press", "uncage", "momentary", "latched", "simulate"} {
		if strings.Contains(l, w) {
			return Momentary
		}
	}
	for _, w := range []string{"toggle", "tog.", "cycle", "step", "incr", "decr", "volume", "brightness", "tilt", "level"} {
		if strings.Contains(l, w) {
			return Relative
		}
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

// IsToggle reports whether a relative label flips or cycles the control
// (as opposed to stepping it one notch).
func IsToggle(label string) bool {
	l := strings.ToLower(label)
	return strings.Contains(l, "toggle") || strings.Contains(l, "tog.") || strings.Contains(l, "cycle")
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
