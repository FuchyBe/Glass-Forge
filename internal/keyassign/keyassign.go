// Package keyassign plans and writes the keyboard lines of the commands BMS
// Glass sends (CPD for the F-16, Eagle PAD for the F-15C).
//
// Adapted from BMS Glass (FuchyBe/BMS-CPD) internal/keys, GPL-3.0 (same
// author): pairplan.go PlanPairAutoAssign, autoassign.go CandidatePool and
// EditKeyFile / EditBindings, KeyName. Only the planning and the text editing
// are kept: nothing here writes a file, makes a .bak or looks at a process.
// Glass Forge writes through its journal (internal/safewrite).
//
// Rules of the plan:
//   - a callback with no keyboard binding in a text gets a free combination of
//     CandidatePool; a combination used by any line of either text (key or
//     first stroke of a combo), or already planned, is never taken;
//   - a callback of both aircraft gets the same combination in the F-16 and
//     the F-15C text; a binding that exists in one text is reused in the other
//     when it is free there;
//   - an existing line of the callback with no key gets its key fields filled
//     in place (every other byte kept); otherwise a line is added at the end,
//     under a "# --- Glass Forge: BMS Glass commands" header, with the file's
//     own line ending.
//
// Only keyboard lines (third field 0) are read or changed.
package keyassign

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"glassforge/internal/keyfile"
)

// Header opens the block of added lines.
const Header = "# --- Glass Forge: BMS Glass commands"

// F15Suffix ends the name of the F-15C key file: "BMS - Auto-F15ABCD.key".
const F15Suffix = "-F15ABCD"

// Description of the added lines.
const lineDesc = "BMS Glass"

// ModsCtrlAltShift: bit0 Shift, bit1 Ctrl, bit2 Alt.
const ModsCtrlAltShift = 7

// Combo is one keyboard key: Scan (DirectInput code) + Mods, after the combo
// first stroke ComboScan + ComboMods when ComboScan != 0.
type Combo struct {
	Scan      uint16
	Mods      int
	ComboScan uint16
	ComboMods int
}

// IsZero: no key.
func (c Combo) IsZero() bool { return c.Scan == 0 }

// String: "Ctrl+Alt+Shift+F3", or "Ctrl+K › 1" for a combo.
func (c Combo) String() string {
	if c.IsZero() {
		return ""
	}
	s := KeyName(c.Scan, c.Mods)
	if c.ComboScan != 0 {
		s = KeyName(c.ComboScan, c.ComboMods) + " › " + s
	}
	return s
}

func (c Combo) strokes() [][2]int {
	if c.ComboScan != 0 {
		return [][2]int{{int(c.Scan), c.Mods}, {int(c.ComboScan), c.ComboMods}}
	}
	return [][2]int{{int(c.Scan), c.Mods}}
}

var dikNames = func() map[uint16]string {
	m := map[uint16]string{0x01: "Esc", 0x0C: "-", 0x0D: "=", 0x0E: "Backspace", 0x0F: "Tab", 0x1A: "[", 0x1B: "]",
		0x1C: "Enter", 0x1D: "LCtrl", 0x27: ";", 0x28: "'", 0x29: "`", 0x2A: "LShift", 0x2B: "\\", 0x33: ",", 0x34: ".",
		0x35: "/", 0x36: "RShift", 0x37: "Num*", 0x38: "LAlt", 0x39: "Space", 0x3A: "CapsLock", 0x45: "NumLock",
		0x46: "ScrollLock", 0x4A: "Num-", 0x4E: "Num+", 0x53: "Num.", 0x57: "F11", 0x58: "F12", 0x9C: "NumEnter",
		0x9D: "RCtrl", 0xB5: "Num/", 0xB7: "PrtSc", 0xB8: "RAlt", 0xC5: "Pause", 0xC7: "Home", 0xC8: "Up", 0xC9: "PgUp",
		0xCB: "Left", 0xCD: "Right", 0xCF: "End", 0xD0: "Down", 0xD1: "PgDn", 0xD2: "Ins", 0xD3: "Del"}
	for i, d := range "1234567890" {
		m[uint16(0x02+i)] = string(d)
	}
	for i := 0; i < 10; i++ {
		m[uint16(0x3B+i)] = fmt.Sprintf("F%d", i+1)
	}
	for i, c := range "QWERTYUIOP" {
		m[uint16(0x10+i)] = string(c)
	}
	for i, c := range "ASDFGHJKL" {
		m[uint16(0x1E+i)] = string(c)
	}
	for i, c := range "ZXCVBNM" {
		m[uint16(0x2C+i)] = string(c)
	}
	for i, sc := range []uint16{0x52, 0x4F, 0x50, 0x51, 0x4B, 0x4C, 0x4D, 0x47, 0x48, 0x49} {
		m[sc] = fmt.Sprintf("Num%d", i)
	}
	return m
}()

// KeyName names a DirectInput key with its modifiers ("Ctrl+Alt+Shift+F1");
// letters are those of the US QWERTY key at that position (BMS stores scan
// codes, i.e. physical keys: on an AZERTY keyboard "A" is the key labelled Q).
func KeyName(scan uint16, mods int) string {
	var p []string
	if mods&2 != 0 {
		p = append(p, "Ctrl")
	}
	if mods&4 != 0 {
		p = append(p, "Alt")
	}
	if mods&1 != 0 {
		p = append(p, "Shift")
	}
	n, ok := dikNames[scan]
	if !ok {
		n = fmt.Sprintf("0x%02X", scan)
	}
	return strings.Join(append(p, n), "+")
}

// Candidate is a key combination the plan may use.
type Candidate struct {
	Name string // "Ctrl+Alt+Shift+F1"
	Scan uint16
	Mods int
}

// CandidatePool lists the combinations tried, in order: Ctrl+Alt+Shift, then
// Ctrl+Shift, then Alt+Shift, each with F1…F12, digits 1…0, letters A…Z and
// numpad 0…9 (174 combinations). No Windows global shortcut uses
// Ctrl+Alt+Shift without the Win key; combos already in the file are skipped.
var CandidatePool = func() []Candidate {
	type key struct {
		name string
		scan uint16
	}
	var keys []key
	for i := 0; i < 10; i++ {
		keys = append(keys, key{fmt.Sprintf("F%d", i+1), uint16(0x3B + i)})
	}
	keys = append(keys, key{"F11", 0x57}, key{"F12", 0x58})
	for i, d := range "1234567890" {
		keys = append(keys, key{string(d), uint16(0x02 + i)})
	}
	letters := map[rune]uint16{
		'Q': 0x10, 'W': 0x11, 'E': 0x12, 'R': 0x13, 'T': 0x14, 'Y': 0x15, 'U': 0x16, 'I': 0x17, 'O': 0x18, 'P': 0x19,
		'A': 0x1E, 'S': 0x1F, 'D': 0x20, 'F': 0x21, 'G': 0x22, 'H': 0x23, 'J': 0x24, 'K': 0x25, 'L': 0x26,
		'Z': 0x2C, 'X': 0x2D, 'C': 0x2E, 'V': 0x2F, 'B': 0x30, 'N': 0x31, 'M': 0x32,
	}
	for c := 'A'; c <= 'Z'; c++ {
		keys = append(keys, key{string(c), letters[c]})
	}
	for i, sc := range []uint16{0x52, 0x4F, 0x50, 0x51, 0x4B, 0x4C, 0x4D, 0x47, 0x48, 0x49} {
		keys = append(keys, key{fmt.Sprintf("Num%d", i), sc})
	}
	// Ctrl+Alt alone is avoided (AltGr on AZERTY / QWERTZ layouts).
	mods := []struct {
		name string
		m    int
	}{{"Ctrl+Alt+Shift+", ModsCtrlAltShift}, {"Ctrl+Shift+", 3}, {"Alt+Shift+", 5}}
	var out []Candidate
	for _, md := range mods {
		for _, k := range keys {
			out = append(out, Candidate{Name: md.name + k.name, Scan: k.scan, Mods: md.m})
		}
	}
	return out
}()

// ---- indexing ----

type kbLine struct {
	start, end int // content range in the file (line terminator excluded)
	kl         keyfile.Line
}

type index struct {
	data         []byte
	lines        []kbLine
	firstBound   map[string]int // callback -> index in lines (the line BMS uses)
	firstUnbound map[string]int
	used         map[[2]int]bool // strokes used by a bound line (key and combo first stroke)
}

// tokenSpans returns the [start,end) byte ranges of the tokens of a key line
// (blanks separate, "…" is one token).
func tokenSpans(l string) [][2]int {
	var out [][2]int
	i := 0
	if strings.HasPrefix(l, "\ufeff") {
		i = len("\ufeff")
	}
	for i < len(l) {
		for i < len(l) && (l[i] == ' ' || l[i] == '\t') {
			i++
		}
		if i >= len(l) {
			break
		}
		if l[i] == '"' {
			j := strings.IndexByte(l[i+1:], '"')
			if j < 0 {
				out = append(out, [2]int{i, len(l)})
				break
			}
			out = append(out, [2]int{i, i + j + 2})
			i += j + 2
			continue
		}
		j := i
		for j < len(l) && l[j] != ' ' && l[j] != '\t' {
			j++
		}
		out = append(out, [2]int{i, j})
		i = j
	}
	return out
}

// isKeyboardLine: a keyboard line has the third field 0 and at least 8
// fields (Callback Sound 0 Key Mods ComboKey ComboMods Visibility [desc]).
func isKeyboardLine(raw string) bool {
	t := strings.TrimSpace(strings.TrimPrefix(raw, "\ufeff"))
	if t == "" || t[0] == '#' || t[0] == '/' || t[0] == ';' {
		return false
	}
	sp := tokenSpans(raw)
	if len(sp) < 8 {
		return false
	}
	tok := func(i int) string { return raw[sp[i][0]:sp[i][1]] }
	if tok(2) != "0" {
		return false
	}
	_, err := strconv.Atoi(tok(1))
	return err == nil
}

func indexOf(data []byte) *index {
	ix := &index{data: data, firstBound: map[string]int{}, firstUnbound: map[string]int{}, used: map[[2]int]bool{}}
	n := 0
	for pos := 0; pos < len(data); {
		nl := bytes.IndexByte(data[pos:], '\n')
		next, end := len(data), len(data)
		if nl >= 0 {
			end = pos + nl
			next = end + 1
		}
		if end > pos && data[end-1] == '\r' {
			end--
		}
		n++
		raw := string(data[pos:end])
		if kl := keyfile.ParseLine(n, raw); kl.Kind == keyfile.Key && isKeyboardLine(raw) {
			ix.lines = append(ix.lines, kbLine{start: pos, end: end, kl: kl})
			i := len(ix.lines) - 1
			if kl.Bound {
				if _, ok := ix.firstBound[kl.Callback]; !ok {
					ix.firstBound[kl.Callback] = i
				}
				ix.used[[2]int{int(kl.Scan), kl.Mods & 7}] = true
				if kl.ComboScan != 0 {
					// A combo first stroke must stay free: pressed alone it
					// arms the combo in BMS.
					ix.used[[2]int{int(kl.ComboScan), kl.ComboMods & 7}] = true
				}
			} else if _, ok := ix.firstUnbound[kl.Callback]; !ok {
				ix.firstUnbound[kl.Callback] = i
			}
		}
		pos = next
	}
	return ix
}

func (ix *index) bound(cb string) bool {
	_, ok := ix.firstBound[cb]
	return ok
}

// ComboOf returns the key BMS uses for cb in data (first bound keyboard
// line); zero when none.
func ComboOf(data []byte, cb string) Combo {
	ix := indexOf(data)
	if i, ok := ix.firstBound[cb]; ok {
		l := ix.lines[i].kl
		return Combo{Scan: l.Scan, Mods: l.Mods & 7, ComboScan: l.ComboScan, ComboMods: l.ComboMods & 7}
	}
	return Combo{}
}

// Missing returns the callbacks of cbs (deduplicated, in order) that have no
// bound keyboard line in data.
func Missing(data []byte, cbs []string) []string {
	ix := indexOf(data)
	seen := map[string]bool{}
	var out []string
	for _, c := range cbs {
		if c = strings.TrimSpace(c); c == "" || seen[c] {
			continue
		}
		seen[c] = true
		if !ix.bound(c) {
			out = append(out, c)
		}
	}
	return out
}

// ---- plan ----

// model is one text of the pair, with the strokes taken so far.
type model struct {
	ix       *index
	reserved map[[2]int]bool
}

func newModel(data []byte) *model {
	if data == nil {
		return nil
	}
	m := &model{ix: indexOf(data), reserved: map[[2]int]bool{}}
	for k := range m.ix.used {
		m.reserved[k] = true
	}
	return m
}

func (m *model) combo(cb string) Combo {
	if i, ok := m.ix.firstBound[cb]; ok {
		l := m.ix.lines[i].kl
		return Combo{Scan: l.Scan, Mods: l.Mods & 7, ComboScan: l.ComboScan, ComboMods: l.ComboMods & 7}
	}
	return Combo{}
}

func (m *model) action(cb string) string {
	if _, ok := m.ix.firstUnbound[cb]; ok {
		return "replace"
	}
	return "append"
}

func (m *model) free(c Combo) bool {
	for _, s := range c.strokes() {
		if m.reserved[s] {
			return false
		}
	}
	return true
}

func (m *model) take(c Combo) {
	for _, s := range c.strokes() {
		m.reserved[s] = true
	}
}

// candidate returns the first pool combination free in every model given
// (nil models ignored).
func candidate(ms ...*model) (Combo, bool) {
next:
	for _, c := range CandidatePool {
		for _, m := range ms {
			if m != nil && m.reserved[[2]int{int(c.Scan), c.Mods}] {
				continue next
			}
		}
		return Combo{Scan: c.Scan, Mods: c.Mods}, true
	}
	return Combo{}, false
}

// Item is one planned line.
type Item struct {
	Callback string
	Combo
	Key    string // name of the combination
	Action string // "replace" (existing line with no key) | "append"
	Copied bool   // the combination was taken from the other aircraft's text
}

// Skipped is a callback that cannot be given a key.
type Skipped struct {
	Callback string
	Reason   string
}

// Input of the plan: the texts of the F-16 key file and its F-15C twin
// (Data15 nil: no twin) and the callbacks of each aircraft.
type Input struct {
	Data16, Data15 []byte
	Cbs16, Cbs15   []string
}

// Result is the plan: the items of each text.
type Result struct {
	F16, F15 []Item
	Skipped  []Skipped
}

var callbackNameRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func validCallbackName(s string) bool { return callbackNameRe.MatchString(s) }

func uniq(cbs []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, c := range cbs {
		if c = strings.TrimSpace(c); c != "" && !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	return out
}

// Plan gives a key to every callback of each aircraft that has none in its
// text. A callback missing in both texts gets one combination free in both; a
// callback missing in one text only takes the key it has in the other text
// when that key is free here. Other new keys are free in both texts when
// possible (one key = one command on both aircraft), else free in their own
// text. Data15 nil: F-16 text only (Cbs15 is ignored).
func Plan(in Input) Result {
	res := Result{}
	f16, f15 := newModel(in.Data16), newModel(in.Data15)
	if f16 == nil {
		return res
	}
	in16, in15 := map[string]bool{}, map[string]bool{}
	for _, c := range in.Cbs16 {
		in16[strings.TrimSpace(c)] = true
	}
	if f15 != nil {
		for _, c := range in.Cbs15 {
			in15[strings.TrimSpace(c)] = true
		}
	}
	cbs15 := in.Cbs15
	if f15 == nil {
		cbs15 = nil
	}
	for _, cb := range uniq(append(append([]string(nil), in.Cbs16...), cbs15...)) {
		un16 := in16[cb] && !f16.ix.bound(cb)
		un15 := in15[cb] && !f15.ix.bound(cb)
		if !un16 && !un15 {
			continue
		}
		if !validCallbackName(cb) {
			res.Skipped = append(res.Skipped, Skipped{cb, "invalid callback name"})
			continue
		}
		if un16 && un15 {
			c, ok := candidate(f16, f15)
			if !ok {
				res.Skipped = append(res.Skipped, Skipped{cb, "no free combination left in both files"})
				continue
			}
			f16.take(c)
			f15.take(c)
			res.F16 = append(res.F16, Item{Callback: cb, Combo: c, Key: c.String(), Action: f16.action(cb)})
			res.F15 = append(res.F15, Item{Callback: cb, Combo: c, Key: c.String(), Action: f15.action(cb)})
			continue
		}
		own, other, dst := f16, f15, &res.F16
		if un15 {
			own, other, dst = f15, f16, &res.F15
		}
		var c Combo
		copied := false
		if other != nil && in16[cb] && in15[cb] {
			if ob := other.combo(cb); !ob.IsZero() && own.free(ob) {
				c, copied = ob, true
			}
		}
		if !copied {
			var ok bool
			if c, ok = candidate(own, other); !ok {
				c, ok = candidate(own)
			}
			if !ok {
				res.Skipped = append(res.Skipped, Skipped{cb, "no free Ctrl+Alt+Shift combination left"})
				continue
			}
		}
		own.take(c)
		*dst = append(*dst, Item{Callback: cb, Combo: c, Key: c.String(), Action: own.action(cb), Copied: copied})
	}
	return res
}

// ---- text editing ----

func isZeroField(s string) bool {
	switch strings.ToUpper(s) {
	case "0", "0X0", "0X00", "-1", "0XFFFFFFFF":
		return true
	}
	return false
}

func hexScan(prefix string, v uint16) string {
	if prefix == "0x" {
		return fmt.Sprintf("0x%x", v)
	}
	return fmt.Sprintf("0X%X", v)
}

// Edit returns data with the items applied. Every byte outside the edited
// fields and the added lines is kept (order, comments, line endings, BOM).
// An existing line of the callback with no key gets its Key / Mods fields
// (and a stale combo cleared); the other callbacks get a new line at the end
// under Header, with the file's own line ending.
func Edit(data []byte, items []Item) ([]byte, error) {
	ix := indexOf(data)
	type repl struct {
		start, end int
		text       string
	}
	var reps []repl
	var added []string
	done := map[string]bool{}
	for _, it := range items {
		if !validCallbackName(it.Callback) {
			return nil, fmt.Errorf("invalid callback name: %q", it.Callback)
		}
		if done[it.Callback] {
			return nil, fmt.Errorf("callback twice: %s", it.Callback)
		}
		done[it.Callback] = true
		if it.IsZero() || it.Mods < 0 || it.Mods > 7 || it.ComboMods < 0 || it.ComboMods > 7 {
			return nil, fmt.Errorf("invalid key for %s", it.Callback)
		}
		if ix.bound(it.Callback) {
			return nil, fmt.Errorf("%s already has a key", it.Callback)
		}
		li, ok := ix.firstUnbound[it.Callback]
		if !ok {
			ck, cm := "0", "0"
			if it.ComboScan != 0 {
				ck, cm = hexScan("0X", it.ComboScan), strconv.Itoa(it.ComboMods)
			}
			added = append(added, fmt.Sprintf("%s -1 0 %s %d %s %s 1 \"%s\"", it.Callback, hexScan("0X", it.Scan), it.Mods, ck, cm, lineDesc))
			continue
		}
		l := ix.lines[li]
		line := string(data[l.start:l.end])
		sp := tokenSpans(line)
		prefix := "0X"
		if strings.HasPrefix(line[sp[3][0]:sp[3][1]], "0x") {
			prefix = "0x"
		}
		fields := []repl{
			{sp[3][0], sp[3][1], hexScan(prefix, it.Scan)},
			{sp[4][0], sp[4][1], strconv.Itoa(it.Mods)},
		}
		if it.ComboScan != 0 {
			fields = append(fields, repl{sp[5][0], sp[5][1], hexScan(prefix, it.ComboScan)}, repl{sp[6][0], sp[6][1], strconv.Itoa(it.ComboMods)})
		} else if !isZeroField(line[sp[5][0]:sp[5][1]]) { // stale combo: clear it
			fields = append(fields, repl{sp[5][0], sp[5][1], "0"}, repl{sp[6][0], sp[6][1], "0"})
		}
		for _, f := range fields {
			reps = append(reps, repl{l.start + f.start, l.start + f.end, f.text})
		}
	}
	sort.Slice(reps, func(i, j int) bool { return reps[i].start > reps[j].start })
	out := append([]byte(nil), data...)
	for _, r := range reps {
		out = append(out[:r.start], append([]byte(r.text), out[r.end:]...)...)
	}
	if len(added) > 0 {
		eol := "\n"
		if bytes.Contains(data, []byte("\r\n")) {
			eol = "\r\n"
		}
		if len(out) > 0 && out[len(out)-1] != '\n' {
			out = append(out, eol...)
		}
		out = append(out, Header...)
		out = append(out, eol...)
		for _, l := range added {
			out = append(out, l...)
			out = append(out, eol...)
		}
	}
	return out, nil
}

// ---- twin ----

// IsTwin reports whether path is an F-15C key file (<name>-F15ABCD.key).
func IsTwin(path string) bool {
	stem := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	return len(stem) > len(F15Suffix) && strings.EqualFold(stem[len(stem)-len(F15Suffix):], F15Suffix)
}

// TwinName is the name of the F-15C key file of an F-16 key file name.
func TwinName(base string) string {
	ext := filepath.Ext(base)
	if ext == "" {
		ext = ".key"
	}
	return strings.TrimSuffix(base, filepath.Ext(base)) + F15Suffix + ext
}

// TwinPath returns the F-15C key file of the F-16 key file base, found in the
// same folder without regard to case; "" when there is none.
func TwinPath(base string) string {
	if base == "" || IsTwin(base) {
		return ""
	}
	dir, name := filepath.Dir(base), TwinName(filepath.Base(base))
	p := filepath.Join(dir, name)
	if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
		return p
	}
	if ents, err := os.ReadDir(dir); err == nil {
		for _, e := range ents {
			if !e.IsDir() && strings.EqualFold(e.Name(), name) {
				return filepath.Join(dir, e.Name())
			}
		}
	}
	return ""
}

// MissingIn is Missing for a parsed key file.
func MissingIn(kf *keyfile.File, cbs []string) []string {
	if kf == nil {
		return uniq(cbs)
	}
	var sb strings.Builder
	for _, l := range kf.Lines {
		sb.WriteString(l.Raw)
		sb.WriteByte('\n')
	}
	return Missing([]byte(sb.String()), cbs)
}
