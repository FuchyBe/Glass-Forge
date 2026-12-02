// Package bmsdir finds the Falcon BMS install and the files Glass Forge reads.
package bmsdir

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Detect returns the BMS base folder: the registry first (Windows), then
// common folders. "" if not found.
func Detect() string {
	if d := detectRegistry(); IsBMS(d) {
		return d
	}
	for _, d := range fallbacks() {
		if IsBMS(d) {
			return d
		}
	}
	return ""
}

func fallbacks() []string {
	var out []string
	for _, drive := range []string{"C", "D", "E", "F", "G", "H"} {
		for _, p := range []string{`Falcon BMS 4.38`, `Falcon BMS 4.37`, `Games\Falcon BMS 4.38`, `Program Files\Falcon BMS 4.38`} {
			out = append(out, drive+`:\`+p)
		}
	}
	return out
}

// IsBMS reports whether dir looks like a BMS install (User\Config exists).
func IsBMS(dir string) bool {
	if dir == "" {
		return false
	}
	return isDir(Find(dir, "User", "Config"))
}

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

// Find walks path components case-insensitively; "" if a part is missing.
func Find(base string, parts ...string) string {
	p := base
	for _, c := range parts {
		p = child(p, c)
		if p == "" {
			return ""
		}
	}
	return p
}

func child(dir, name string) string {
	if dir == "" {
		return ""
	}
	p := filepath.Join(dir, name)
	if _, err := os.Stat(p); err == nil {
		return p
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	for _, e := range ents {
		if strings.EqualFold(e.Name(), name) {
			return filepath.Join(dir, e.Name())
		}
	}
	return ""
}

// ConfigDir is User\Config.
func ConfigDir(base string) string { return Find(base, "User", "Config") }

// KeyFiles lists the .key files of User\Config, sorted by name.
func KeyFiles(base string) []string {
	dir := ConfigDir(base)
	ents, _ := os.ReadDir(dir)
	var out []string
	for _, e := range ents {
		if !e.IsDir() && strings.EqualFold(filepath.Ext(e.Name()), ".key") {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	sort.Strings(out)
	return out
}

// DefaultKeyFile picks the key file to check: "BMS - Auto.key" (the
// Alternative Launcher's F-16 file) if present, else the most recently
// changed one.
func DefaultKeyFile(base string) string {
	files := KeyFiles(base)
	var best string
	var bestT int64
	for _, f := range files {
		if strings.EqualFold(filepath.Base(f), "BMS - Auto.key") {
			return f
		}
		if st, err := os.Stat(f); err == nil && st.ModTime().Unix() > bestT {
			best, bestT = f, st.ModTime().Unix()
		}
	}
	return best
}

// CallbackLists returns the BMS text lists of callbacks found under Docs
// (Complete Callback List.txt, New Key File Functions.txt).
func CallbackLists(base string) []string {
	var out []string
	docs := Find(base, "Docs")
	if docs == "" {
		return nil
	}
	filepath.WalkDir(docs, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		n := strings.ToLower(d.Name())
		if !d.IsDir() && (n == "complete callback list.txt" || n == "new key file functions.txt") {
			out = append(out, p)
		}
		return nil
	})
	sort.Strings(out)
	return out
}

// Cockpit is one cockpit folder of Data\Art\CkptArt (or of a theater add-on).
type Cockpit struct {
	Name      string // folder name, e.g. "F-16AM BAC"
	Theater   string // "" for the base install, else the add-on folder name
	Dir       string
	Buttons3D string // path of 3dButtons.dat, "" if absent
}

// Cockpits lists the cockpit folders that have a 3dButtons.dat.
func Cockpits(base string) []Cockpit {
	var out []Cockpit
	add := func(theater, ckpt string) {
		ents, _ := os.ReadDir(ckpt)
		for _, e := range ents {
			if !e.IsDir() {
				continue
			}
			d := filepath.Join(ckpt, e.Name())
			if b := child(d, "3dButtons.dat"); b != "" {
				out = append(out, Cockpit{Name: e.Name(), Theater: theater, Dir: d, Buttons3D: b})
			}
		}
	}
	data := Find(base, "Data")
	add("", Find(data, "Art", "CkptArt"))
	ents, _ := os.ReadDir(data)
	for _, e := range ents {
		if e.IsDir() && strings.HasPrefix(strings.ToLower(e.Name()), "add-on") {
			add(e.Name(), Find(filepath.Join(data, e.Name()), "Art", "CkptArt"))
		}
	}
	return out
}
