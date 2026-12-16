// Package profile keeps the user's work (reviewed findings today; panels,
// learned switches and hardware IDs in the next steps) so that it survives
// every new version of Glass Forge.
//
// Files, in the profile folder (local data folder, or a folder synced by
// OneDrive, Google Drive, Dropbox, a NAS…):
//
//	profile.json             the profile, written atomically (temp + rename)
//	history/profile-<time>.json   the previous 30 versions, one per save
//	history/before-schema-<n>.json  copy taken before a format upgrade (kept)
//	history/conflict-<time>.json    a copy changed by another PC meanwhile
//
// Compatibility rules:
//   - Schema is the format number. A file with an older schema is upgraded
//     by Migrate, after a copy in history.
//   - A file written by a NEWER version (higher schema) is read as is: the
//     fields this version does not know are kept and written back unchanged.
//   - Unknown fields are never dropped (Extra), whatever the version.
package profile

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"glassforge/internal/virt"
	"io"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Schema is the format written by this version.
const Schema = 1

// KeepHistory is the number of previous versions kept.
const KeepHistory = 30

// Ignored is a finding the user marked as intended: hidden from the report
// as long as the same finding comes back for the same key file.
type Ignored struct {
	KeyFile string    `json:"keyFile"`
	Code    string    `json:"code"`
	Title   string    `json:"title"`
	At      time.Time `json:"at"`
}

// Board is a physical board Glass Forge has met, recognised by Identity
// (USB serial number, else VID:PID and USB port), so that it keeps its name
// and settings when it is unplugged and plugged again.
type Board struct {
	Identity  string    `json:"identity"`
	Label     string    `json:"label,omitempty"` // the user's name ("Left console")
	VID       uint16    `json:"vid"`
	PID       uint16    `json:"pid"`
	Product   string    `json:"product"`
	Serial    string    `json:"serial,omitempty"`
	Buttons   int       `json:"buttons"`
	FirstSeen time.Time `json:"firstSeen"`
	LastSeen  time.Time `json:"lastSeen"`
}

// LearnedSwitch is a switch learned on the user's cockpit: its BMS lines,
// and for each line the board and button it came from, so the lines can be
// renumbered when DeviceSorting.txt changes.
type LearnedSwitch struct {
	Family string `json:"family"`
	// Aircraft of the cockpit it was learned on ("F-16", "F-15C"): the
	// F-15C switches go into the F-15C twin of Glass Forge.key. "" (profiles
	// before 0.1.0-alpha.15): written into Glass Forge.key, like "F-16".
	Aircraft string         `json:"aircraft,omitempty"`
	At       time.Time      `json:"at"`
	Bindings []LearnedInput `json:"bindings"`
}

// LearnedInput is one line of a learned switch.
type LearnedInput struct {
	Position string `json:"position"`
	Callback string `json:"callback"`
	BMS      int    `json:"bms"`
	Release  bool   `json:"release,omitempty"`
	Board    string `json:"board,omitempty"` // board identity
	Button   int    `json:"button"`          // 0-based button of that board
}

// Profile is the user's work.
type Profile struct {
	Schema  int             `json:"schema"`
	SavedBy string          `json:"savedBy"` // app version
	SavedOn string          `json:"savedOn"` // computer name
	SavedAt time.Time       `json:"savedAt"`
	Ignored []Ignored       `json:"ignored"`
	Boards  []Board         `json:"boards,omitempty"`
	Learned []LearnedSwitch `json:"learned,omitempty"`
	BaseKey string          `json:"baseKey,omitempty"` // the user's key file Glass Forge.key is built from
	Virtual *Virtual        `json:"virtual,omitempty"` // virtual controls (vJoy / keyboard rules)
	FreeJoy []FreeJoyConfig `json:"freejoy,omitempty"` // FreeJoy board configurations (read only)
	// Modules the user turned on on the home screen ("axes", "virtual",
	// "freejoy", "screens"); nil = not chosen yet (the home screen shows).
	Modules []string `json:"modules,omitempty"`
	// Keyboard-type boards: imported SIOC scripts and PoKeys files (read
	// only), and switches learned from their keystrokes.
	KeySources []KeySource  `json:"keySources,omitempty"`
	KeyLearned []KeyLearned `json:"keyLearned,omitempty"`
	// GlassCmds: the commands BMS Glass sends (CPD / Eagle PAD), read from
	// BMS Glass; Glass Forge.key gives each of them a keyboard key.
	GlassCmds *GlassCmds `json:"glassCmds,omitempty"`
	// Outputs: the LED boards (Arduino running the Glass Forge LED
	// firmware), their wiring and which BMS lamp lights which output
	// (0.1.0-alpha.17).
	Outputs []LedBoard `json:"outputs,omitempty"`

	// Extra holds the top-level fields this version does not know (written
	// by a newer version): kept and written back unchanged.
	Extra map[string]json.RawMessage `json:"-"`
}

var known = map[string]bool{"schema": true, "savedBy": true, "savedOn": true, "savedAt": true, "ignored": true, "boards": true, "learned": true, "baseKey": true, "virtual": true, "freejoy": true, "modules": true, "keySources": true, "keyLearned": true, "glassCmds": true, "outputs": true}

// Virtual holds the virtual controls: rules turning a physical input into a
// vJoy button or a key (what Joystick Gremlin did), and whether they run.
type Virtual struct {
	Enabled bool        `json:"enabled"`
	VJoy    int         `json:"vjoy"` // vJoy device driven (1..16)
	Rules   []virt.Rule `json:"rules"`
	Source  string      `json:"source,omitempty"` // file the rules were imported from
}

// FreeJoyConfig is a FreeJoy Configurator file (.cfg) the user imported,
// kept as is: Glass Forge reads it to show the pin of each button.
type FreeJoyConfig struct {
	Board    string    `json:"board,omitempty"` // board identity, when matched
	VID      uint16    `json:"vid"`
	PID      uint16    `json:"pid"`
	Name     string    `json:"name"` // DeviceName in the file
	File     string    `json:"file"`
	Text     string    `json:"text"`
	Imported time.Time `json:"imported"`
}

// KeySource is a setup file of a keyboard-type board, kept as imported:
// Kind "sioc" (IOCards script run by SIOC + Lo_IOCP) or "pokeys" (.pkc).
type KeySource struct {
	Kind     string    `json:"kind"`
	Name     string    `json:"name"` // board or script name
	File     string    `json:"file"`
	Text     string    `json:"text"`
	Imported time.Time `json:"imported"`
}

// KeyLearned is one position of a switch learned from the keystroke it sends
// (nothing is written: the user's key file already maps that key).
type KeyLearned struct {
	Family   string    `json:"family"`
	Aircraft string    `json:"aircraft,omitempty"` // as LearnedSwitch.Aircraft
	Position string    `json:"position"`
	Callback string    `json:"callback"`
	Scan     int       `json:"scan"`
	Mods     int       `json:"mods"`
	Device   string    `json:"device,omitempty"` // keyboard that sent it
	At       time.Time `json:"at"`
}

// GlassCmds is the list of callbacks BMS Glass sends, as read from its
// /api/callbacks (F16: the CPD; F15: the Eagle PAD), with the address it came
// from and when. Decision of Fabian, 11/12/2026: Glass Forge is the only
// writer of key assignments; BMS Glass only reads the key file.
type GlassCmds struct {
	F16  []string  `json:"f16"`
	F15  []string  `json:"f15"`
	From string    `json:"from"` // BMS Glass address it was read from
	At   time.Time `json:"at"`
}

// LedBoard is an Arduino running the Glass Forge LED firmware, recognised
// by the random serial id kept in its EEPROM (not by its COM port, which
// changes with the USB socket).
type LedBoard struct {
	Serial string `json:"serial"`         // 16 hex digits
	Name   string `json:"name,omitempty"` // the user's name ("Caution panel")
	Kind   string `json:"kind"`           // "uno", "mega2560", "promicro"
	// Wiring: direct pins are outputs 0…len-1, then the MAX7219 chain
	// (output len + 64×device + 8×digit + segment, segments DP,A…G).
	Direct    []LedPin `json:"direct,omitempty"`
	MaxCount  int      `json:"maxCount,omitempty"` // 0..4
	MaxDIN    int      `json:"maxDin,omitempty"`
	MaxCLK    int      `json:"maxClk,omitempty"`
	MaxCS     int      `json:"maxCs,omitempty"`
	Intensity int      `json:"intensity,omitempty"` // MAX7219 brightness 0..15
	// Map: BMS lamp name (bmsdata.LightNames) -> output index.
	Map map[string]int `json:"map,omitempty"`
	// Invert: lamps whose output is lit when the lamp is OFF.
	Invert map[string]bool `json:"invert,omitempty"`
	// Panels: the cockpit panels this board lights ("CAUTION",
	// "GLARESHIELD"…, bmsdata.LightInfo.Panel): the lamps offered first.
	Panels []string `json:"panels,omitempty"`
}

// LedPin is a direct output pin of a LED board.
type LedPin struct {
	Pin int  `json:"pin"`
	Low bool `json:"low,omitempty"` // active low
}

// LedBoard returns the LED board with that serial id.
func (p Profile) LedBoard(serial string) (LedBoard, bool) {
	for _, b := range p.Outputs {
		if b.Serial == serial {
			return b, true
		}
	}
	return LedBoard{}, false
}

// SetLedBoard adds or replaces the LED board with the same serial id.
func (p *Profile) SetLedBoard(b LedBoard) {
	for i := range p.Outputs {
		if p.Outputs[i].Serial == b.Serial {
			p.Outputs[i] = b
			return
		}
	}
	p.Outputs = append(p.Outputs, b)
}

// ForgetLedBoard removes a LED board.
func (p *Profile) ForgetLedBoard(serial string) bool {
	for i := range p.Outputs {
		if p.Outputs[i].Serial == serial {
			p.Outputs = append(p.Outputs[:i], p.Outputs[i+1:]...)
			return true
		}
	}
	return false
}

// MarshalJSON writes the known fields and Extra.
func (p Profile) MarshalJSON() ([]byte, error) {
	type plain Profile
	b, err := json.Marshal(plain(p))
	if err != nil || len(p.Extra) == 0 {
		return b, err
	}
	m := map[string]json.RawMessage{}
	json.Unmarshal(b, &m)
	for k, v := range p.Extra {
		if !known[k] {
			m[k] = v
		}
	}
	return json.Marshal(m)
}

// UnmarshalJSON reads the known fields and keeps the others in Extra.
func (p *Profile) UnmarshalJSON(b []byte) error {
	type plain Profile
	var q plain
	if err := json.Unmarshal(b, &q); err != nil {
		return err
	}
	m := map[string]json.RawMessage{}
	if err := json.Unmarshal(b, &m); err != nil {
		return err
	}
	*p = Profile(q)
	p.Extra = nil
	for k, v := range m {
		if !known[k] {
			if p.Extra == nil {
				p.Extra = map[string]json.RawMessage{}
			}
			p.Extra[k] = v
		}
	}
	return nil
}

// IsIgnored reports whether the finding is marked as intended.
func (p Profile) IsIgnored(keyFile, code, title string) bool {
	for _, i := range p.Ignored {
		if strings.EqualFold(i.KeyFile, keyFile) && i.Code == code && i.Title == title {
			return true
		}
	}
	return false
}

// SetIgnored marks or unmarks a finding; it reports whether it changed.
func (p *Profile) SetIgnored(keyFile, code, title string, on bool) bool {
	for n, i := range p.Ignored {
		if strings.EqualFold(i.KeyFile, keyFile) && i.Code == code && i.Title == title {
			if on {
				return false
			}
			p.Ignored = append(p.Ignored[:n], p.Ignored[n+1:]...)
			return true
		}
	}
	if !on {
		return false
	}
	p.Ignored = append(p.Ignored, Ignored{KeyFile: keyFile, Code: code, Title: title, At: time.Now().UTC()})
	return true
}

// Board returns the board with identity id.
func (p Profile) Board(id string) (Board, bool) {
	for _, b := range p.Boards {
		if b.Identity == id {
			return b, true
		}
	}
	return Board{}, false
}

// SeeBoard records a board seen now (new, or LastSeen updated); it reports
// whether something worth saving changed (a new board, or a day later).
func (p *Profile) SeeBoard(b Board, now time.Time) bool {
	for i := range p.Boards {
		o := &p.Boards[i]
		if o.Identity == b.Identity {
			changed := now.Sub(o.LastSeen) > 24*time.Hour || o.Buttons != b.Buttons || o.Product != b.Product
			o.LastSeen, o.Buttons, o.Product = now, b.Buttons, b.Product
			return changed
		}
	}
	b.FirstSeen, b.LastSeen = now, now
	p.Boards = append(p.Boards, b)
	return true
}

// SetLearned stores (or replaces) a learned switch.
func (p *Profile) SetLearned(l LearnedSwitch) {
	for i := range p.Learned {
		if p.Learned[i].Family == l.Family && p.Learned[i].Plane() == l.Plane() {
			p.Learned[i] = l
			return
		}
	}
	p.Learned = append(p.Learned, l)
}

// ForgetLearned removes a learned switch of aircraft ("" = of every
// aircraft); it reports whether it existed.
func (p *Profile) ForgetLearned(family, aircraft string) bool {
	ch := false
	var kept []LearnedSwitch
	for _, l := range p.Learned {
		if l.Family == family && (aircraft == "" || l.Plane() == PlaneOf(aircraft)) {
			ch = true
			continue
		}
		kept = append(kept, l)
	}
	p.Learned = kept
	return ch
}

// Plane is the aircraft whose key file holds the switch: "" is the F-16
// file (Glass Forge.key).
func (l LearnedSwitch) Plane() string { return PlaneOf(l.Aircraft) }

// Plane: as LearnedSwitch.Plane.
func (k KeyLearned) Plane() string { return PlaneOf(k.Aircraft) }

// PlaneOf: "" -> "F-16".
func PlaneOf(aircraft string) string {
	if aircraft == "" {
		return "F-16"
	}
	return aircraft
}

// Shows reports whether a switch learned for aircraft a is shown on a
// cockpit of aircraft b: the same aircraft, or a profile from before the
// aircraft was kept (shown on every cockpit, as then).
func Shows(a, b string) bool { return a == "" || PlaneOf(a) == PlaneOf(b) }

// SetBoardLabel names a board; it reports whether it changed.
func (p *Profile) SetBoardLabel(id, label string) bool {
	for i := range p.Boards {
		if p.Boards[i].Identity == id && p.Boards[i].Label != label {
			p.Boards[i].Label = label
			return true
		}
	}
	return false
}

// migrations[n] upgrades a schema-n document to schema n+1. The document is
// the raw JSON object, so a migration can rename or move any field.
var migrations = map[int]func(doc map[string]json.RawMessage) error{
	// 0: files without a schema field (none were published; kept as an
	// example and for hand-made files).
	0: func(doc map[string]json.RawMessage) error {
		if _, ok := doc["ignored"]; !ok {
			doc["ignored"] = json.RawMessage("[]")
		}
		return nil
	},
}

// Migrate upgrades doc to Schema. It returns the schema found.
func Migrate(doc map[string]json.RawMessage) (from int, err error) {
	if raw, ok := doc["schema"]; ok {
		if err := json.Unmarshal(raw, &from); err != nil {
			return 0, fmt.Errorf("schema: %w", err)
		}
	}
	for v := from; v < Schema; v++ {
		m := migrations[v]
		if m == nil {
			return from, fmt.Errorf("no upgrade from format %d", v)
		}
		if err := m(doc); err != nil {
			return from, fmt.Errorf("upgrade from format %d: %w", v, err)
		}
		doc["schema"] = json.RawMessage(fmt.Sprint(v + 1))
	}
	return from, nil
}

// Store is a profile folder.
type Store struct {
	mu      sync.Mutex
	dir     string
	version string
	prof    Profile
	sum     [32]byte // hash of profile.json as last read or written
	Notice  string   // what happened at load, for the page ("" = nothing)
}

// Open loads (or creates) the profile in dir. version is the app version
// written in savedBy.
func Open(dir, version string) (*Store, error) {
	s := &Store{dir: dir, version: version}
	if err := os.MkdirAll(filepath.Join(dir, "history"), 0o755); err != nil {
		return nil, err
	}
	return s, s.load()
}

func (s *Store) path() string { return filepath.Join(s.dir, "profile.json") }

func (s *Store) load() error {
	b, err := os.ReadFile(s.path())
	if errors.Is(err, os.ErrNotExist) {
		s.prof = Profile{Schema: Schema, Ignored: []Ignored{}}
		log.Printf("profile: new profile in %s", s.dir)
		return nil
	}
	if err != nil {
		return err
	}
	p, from, err := decode(b)
	if err != nil {
		// Never overwrite an unreadable profile: keep a copy, start empty.
		bad := filepath.Join(s.dir, "history", "unreadable-"+stamp()+".json")
		os.WriteFile(bad, b, 0o644)
		s.prof = Profile{Schema: Schema, Ignored: []Ignored{}}
		s.Notice = "Your profile could not be read; a copy was kept in " + bad + "."
		log.Printf("profile: %v (copy: %s)", err, bad)
		return nil
	}
	s.sum = sha256.Sum256(b)
	if from < Schema {
		cp := filepath.Join(s.dir, "history", fmt.Sprintf("before-schema-%d.json", Schema))
		if _, err := os.Stat(cp); err != nil {
			os.WriteFile(cp, b, 0o644)
		}
		s.prof = p
		s.Notice = fmt.Sprintf("Your profile was upgraded to the new format (copy of the old one in history).")
		log.Printf("profile: upgraded from format %d to %d", from, Schema)
		return s.saveLocked()
	}
	if p.Schema > Schema {
		log.Printf("profile: written by a newer version (format %d, %s): unknown fields kept", p.Schema, p.SavedBy)
	}
	s.prof = p
	log.Printf("profile: %s, format %d, saved by %s on %s, %d reviewed findings", s.path(), p.Schema, p.SavedBy, p.SavedOn, len(p.Ignored))
	return nil
}

// decode reads and upgrades a profile file.
func decode(b []byte) (Profile, int, error) {
	doc := map[string]json.RawMessage{}
	if err := json.Unmarshal(b, &doc); err != nil {
		return Profile{}, 0, err
	}
	from, err := Migrate(doc)
	if err != nil {
		return Profile{}, from, err
	}
	nb, _ := json.Marshal(doc)
	var p Profile
	if err := json.Unmarshal(nb, &p); err != nil {
		return Profile{}, from, err
	}
	if p.Ignored == nil {
		p.Ignored = []Ignored{}
	}
	p.renameFamilies()
	return p, from, nil
}

// renamedFamilies: ids of learned switches that a layout used to give and
// no longer does (not a format change: the same data under the new id).
var renamedFamilies = map[string]string{
	// the F-16 canopy spider was a "callbacks" entry, now its own family
	"CB: AFCanopyLock + AFCanopyUnlock": "LEFT WALL: SPIDER",
}

// renameFamilies gives the learned switches their current id; an old entry
// is dropped when the switch was also learned under the new id.
func (p *Profile) renameFamilies() {
	var out []LearnedSwitch
	for _, l := range p.Learned {
		if to, ok := renamedFamilies[l.Family]; ok {
			dup := false
			for _, o := range p.Learned {
				dup = dup || o.Family == to && o.Plane() == l.Plane()
			}
			if dup {
				continue
			}
			l.Family = to
		}
		out = append(out, l)
	}
	p.Learned = out
}

// Dir is the profile folder.
func (s *Store) Dir() string { return s.dir }

// Get returns a copy of the profile.
func (s *Store) Get() Profile {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.prof
	p.Ignored = append([]Ignored(nil), s.prof.Ignored...)
	p.Boards = append([]Board(nil), s.prof.Boards...)
	p.Learned = append([]LearnedSwitch(nil), s.prof.Learned...)
	return p
}

// Update changes the profile with fn and saves it when fn returns true.
func (s *Store) Update(fn func(p *Profile) bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !fn(&s.prof) {
		return nil
	}
	return s.saveLocked()
}

// saveLocked writes profile.json atomically and keeps the previous version
// in history. A file changed by another computer since it was read is kept
// as a conflict copy.
func (s *Store) saveLocked() error {
	if s.prof.Schema < Schema {
		s.prof.Schema = Schema
	}
	host, _ := os.Hostname()
	s.prof.SavedBy, s.prof.SavedOn, s.prof.SavedAt = s.version, host, time.Now().UTC()
	b, err := json.MarshalIndent(s.prof, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	if old, err := os.ReadFile(s.path()); err == nil {
		if sha256.Sum256(old) != s.sum && s.sum != ([32]byte{}) {
			c := filepath.Join(s.dir, "history", "conflict-"+stamp()+".json")
			os.WriteFile(c, old, 0o644)
			log.Printf("profile: changed elsewhere since it was read, copy kept: %s", c)
		}
		os.WriteFile(filepath.Join(s.dir, "history", "profile-"+stamp()+".json"), old, 0o644)
	}
	tmp := s.path() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, s.path()); err != nil {
		os.Remove(tmp)
		return err
	}
	s.sum = sha256.Sum256(b)
	s.pruneLocked()
	return nil
}

func (s *Store) pruneLocked() {
	m, _ := filepath.Glob(filepath.Join(s.dir, "history", "profile-*.json"))
	sort.Strings(m)
	for len(m) > KeepHistory {
		os.Remove(m[0])
		m = m[1:]
	}
}

var seq atomic.Uint32

// stamp is a sortable, unique time for file names (a counter separates
// saves within the same millisecond).
func stamp() string {
	return fmt.Sprintf("%s-%04d", time.Now().Format("20060102-150405.000"), seq.Add(1)%10000)
}

// History lists the saved versions, newest first.
func (s *Store) History() []string {
	m, _ := filepath.Glob(filepath.Join(s.dir, "history", "*.json"))
	if m == nil {
		m = []string{}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(m)))
	for i := range m {
		m[i] = filepath.Base(m[i])
	}
	return m
}

// Restore makes a history file the current profile (the current one goes
// to history first).
func (s *Store) Restore(name string) error {
	name = filepath.Base(name)
	b, err := os.ReadFile(filepath.Join(s.dir, "history", name))
	if err != nil {
		return err
	}
	p, _, err := decode(b)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.prof = p
	log.Printf("profile: restored %s", name)
	return s.saveLocked()
}

// MoveTo copies the profile and its history to dir and uses it from now
// on. When dir already holds a profile (another PC synced it), that one is
// kept and loaded instead, and the current one goes to its history.
func (s *Store) MoveTo(dir string) (adopted bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	dir = filepath.Clean(dir)
	if dir == filepath.Clean(s.dir) {
		return false, nil
	}
	if err := os.MkdirAll(filepath.Join(dir, "history"), 0o755); err != nil {
		return false, err
	}
	old := s.dir
	hist, _ := filepath.Glob(filepath.Join(old, "history", "*.json"))
	for _, h := range hist {
		dst := filepath.Join(dir, "history", filepath.Base(h))
		if _, err := os.Stat(dst); err != nil {
			if b, err := os.ReadFile(h); err == nil {
				os.WriteFile(dst, b, 0o644)
			}
		}
	}
	cur, _ := json.MarshalIndent(s.prof, "", "  ")
	s.dir = dir
	if _, err := os.Stat(s.path()); err == nil {
		os.WriteFile(filepath.Join(dir, "history", "from-"+safe(old)+"-"+stamp()+".json"), cur, 0o644)
		s.sum = [32]byte{}
		if err := s.load(); err != nil {
			return true, err
		}
		log.Printf("profile: now in %s (existing profile adopted)", dir)
		return true, nil
	}
	s.sum = [32]byte{}
	log.Printf("profile: moved from %s to %s", old, dir)
	return false, s.saveLocked()
}

func safe(p string) string {
	b := []byte(filepath.Base(p))
	for i, c := range b {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '-') {
			b[i] = '_'
		}
	}
	return string(b)
}

// Export writes a zip of profile.json and its history.
func (s *Store) Export(w io.Writer) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	z := zip.NewWriter(w)
	add := func(name, path string) {
		b, err := os.ReadFile(path)
		if err != nil {
			return
		}
		if f, err := z.Create(name); err == nil {
			f.Write(b)
		}
	}
	add("profile.json", s.path())
	hist, _ := filepath.Glob(filepath.Join(s.dir, "history", "*.json"))
	for _, h := range hist {
		add("history/"+filepath.Base(h), h)
	}
	return z.Close()
}

// Import replaces the profile by the profile.json of a zip made by Export
// (or a bare profile.json). The current profile goes to history first.
func (s *Store) Import(data []byte) error {
	b := data
	if bytes.HasPrefix(data, []byte("PK")) {
		z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return err
		}
		b = nil
		for _, f := range z.File {
			if f.Name == "profile.json" {
				r, err := f.Open()
				if err != nil {
					return err
				}
				b, err = io.ReadAll(io.LimitReader(r, 16<<20))
				r.Close()
				if err != nil {
					return err
				}
			}
		}
		if b == nil {
			return errors.New("no profile.json in this zip")
		}
	}
	p, _, err := decode(b)
	if err != nil {
		return fmt.Errorf("not a Glass Forge profile: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.prof = p
	log.Printf("profile: imported (%d reviewed findings)", len(p.Ignored))
	return s.saveLocked()
}
