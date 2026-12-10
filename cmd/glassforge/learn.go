package main

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"glassforge/internal/app"
	"glassforge/internal/bmsdir"
	"glassforge/internal/catalog"
	"glassforge/internal/keyfile"
	"glassforge/internal/learn"
	"glassforge/internal/live"
	"glassforge/internal/profile"
	"glassforge/internal/safewrite"
)

// OwnKey is the key file Glass Forge writes. The user's own key file is
// never changed: BMS uses this one only when the user picks it in Setup.
const OwnKey = "Glass Forge.key"

// learner drives one learning session at a time and writes Glass Forge.key.
type learner struct {
	mu      sync.Mutex
	srv     *server
	sess    *learn.Session
	family  string
	inputOf map[int]live.Hit // BMS number -> the event that captured it
	journal *safewrite.Journal
	kb      *kbLearn // learning from keystrokes (keyboard-type boards)
}

func newLearner(s *server, journal *safewrite.Journal) *learner {
	return &learner{srv: s, journal: journal}
}

// feed receives every explained controller event.
func (l *learner) feed(h live.Hit) {
	if h.Kind == "key" {
		l.feedKey(h)
		return
	}
	if h.Kind != "button" || h.BMS < 0 {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.sess == nil || l.kb != nil {
		return
	}
	if h.Value == 1 {
		l.inputOf[h.BMS] = h
	}
	l.sess.Feed(h.BMS, h.Value == 1, h.Time)
}

func (s *server) lastResult() *app.Result {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.last
}

// family finds a switch family in the catalog of the last report.
func (s *server) family(name string) (*catalog.Family, error) {
	res := s.lastResult()
	if res == nil || res.Catalog == nil {
		return nil, errors.New("run the checks first")
	}
	for _, f := range res.Catalog.Families {
		if f.Name == name {
			return f, nil
		}
	}
	return nil, fmt.Errorf("unknown switch %q", name)
}

// volumeSteps: a knob that has both Power On/Off and Volume Incr./Decr.
// commands (AUDIO1 COMM 1 and COMM 2) is learned like MSL and THREAT, as
// two buttons, Volume Incr. and Volume Decr. (Fabian, 06/12/2026): builders
// wire an encoder there.
func volumeSteps(f *catalog.Family) []catalog.Position {
	var inc, dec *catalog.Position
	for i := range f.Positions {
		lb := strings.ToLower(f.Positions[i].Label)
		switch {
		case strings.Contains(lb, "volume incr") && inc == nil:
			inc = &f.Positions[i]
		case strings.Contains(lb, "volume decr") && dec == nil:
			dec = &f.Positions[i]
		}
	}
	if inc == nil || dec == nil {
		return nil
	}
	return []catalog.Position{*inc, *dec}
}

// switchPositions: the positions shown and learned for a family.
func switchPositions(f *catalog.Family) []catalog.Position {
	if v := volumeSteps(f); v != nil {
		return v
	}
	if pos := f.Explicit(); len(pos) > 0 {
		return pos
	}
	return f.Positions
}

func sessionConfig(f *catalog.Family) learn.Config {
	if v := volumeSteps(f); v != nil {
		return learn.Config{Family: f.Name, Mode: learn.Latching, Positions: []learn.Position{{Label: v[0].Label, Callback: v[0].Callback}, {Label: v[1].Label, Callback: v[1].Callback}}}
	}
	cfg := learn.Config{Family: f.Name, Mode: learn.Latching}
	for _, p := range f.Explicit() {
		cfg.Positions = append(cfg.Positions, learn.Position{Label: p.Label, Callback: p.Callback})
	}
	if len(cfg.Positions) > 1 {
		return cfg
	}
	// No latching positions: push buttons and rockers. Every command that is
	// not a release becomes its own press: a rocker (Level Up / Level Down,
	// Increase / Decrease) is learned as two buttons, one per side.
	var press, rel []learn.Position
	for _, p := range f.Positions {
		lb := strings.ToLower(p.Label)
		pos := learn.Position{Label: p.Label, Callback: p.Callback}
		if strings.Contains(lb, "release") {
			rel = append(rel, pos)
		} else if !containsPos(press, p.Callback) {
			press = append(press, pos)
		}
	}
	if len(press) > 1 {
		return learn.Config{Family: f.Name, Mode: learn.Latching, Positions: press}
	}
	cfg = learn.Config{Family: f.Name, Mode: learn.Momentary}
	if len(press) == 1 {
		cfg.Positions = press
	} else if len(f.Positions) > 0 {
		cfg.Positions = []learn.Position{{Label: f.Positions[0].Label, Callback: f.Positions[0].Callback}}
	}
	if len(rel) > 0 && len(cfg.Positions) == 1 && rel[0].Callback != cfg.Positions[0].Callback {
		cfg.Positions = append(cfg.Positions, rel[0])
	}
	return cfg
}

func containsPos(l []learn.Position, cb string) bool {
	for _, p := range l {
		if p.Callback == cb {
			return true
		}
	}
	return false
}

type learnView struct {
	Active    bool              `json:"active"`
	Family    string            `json:"family,omitempty"`
	Mode      string            `json:"mode,omitempty"`
	Positions []learn.Position  `json:"positions,omitempty"`
	Current   int               `json:"current"`
	Phase     string            `json:"phase,omitempty"`
	Error     string            `json:"error,omitempty"`
	Warnings  []string          `json:"warnings,omitempty"`
	Result    []learn.Binding   `json:"result,omitempty"`
	Captured  map[string]string `json:"captured,omitempty"` // position -> "Board · button n" when known
	// CanAtFirst: latching, nothing captured yet: the user may say the
	// switch is already in its first position. AtFirst: they did.
	CanAtFirst bool `json:"canAtFirst,omitempty"`
	AtFirst    bool `json:"atFirst,omitempty"`
	Keyboard   bool `json:"keyboard,omitempty"` // learning from keystrokes
}

func (l *learner) viewLocked() learnView {
	v := learnView{Active: l.sess != nil}
	if l.sess == nil {
		return v
	}
	v.Family = l.family
	if l.kb != nil {
		l.kbViewLocked(&v)
		return v
	}
	cfg := l.sess
	_, idx, ok := cfg.Current()
	if !ok {
		idx = -1
	}
	v.Current = idx
	v.Phase = [...]string{"waiting", "release-seen", "done", "failed"}[cfg.Phase()]
	if err := cfg.Err(); err != nil {
		v.Error = err.Error()
	}
	v.Warnings = cfg.Warnings()
	v.Result = cfg.Result()
	v.AtFirst = cfg.AtFirstSet()
	f, _ := l.srv.family(l.family)
	if f != nil {
		c := sessionConfig(f)
		v.Positions = c.Positions
		v.Mode = map[learn.Mode]string{learn.Latching: "latching", learn.Momentary: "momentary"}[c.Mode]
		if c.Mode == learn.Latching && (len(f.Explicit()) <= 1 || volumeSteps(f) != nil) {
			v.Mode = "one button per position"
		}
		v.CanAtFirst = c.Mode == learn.Latching && idx == 0 && len(v.Result) == 0 && v.Error == "" && !v.AtFirst
	}
	// a button already used by another command fires both
	if res := l.srv.lastResult(); res != nil && res.Key != nil && f != nil {
		own := map[string]bool{}
		for _, p := range f.Positions {
			own[p.Callback] = true
		}
		for _, b := range v.Result {
			for _, kl := range res.Key.DXLines() {
				if kl.Kind == keyfile.DX && kl.Button == b.BMS && kl.Release == b.Release && !own[kl.Callback] {
					v.Warnings = append(v.Warnings, fmt.Sprintf("BMS %d is also mapped to %s (line %d): both commands will fire. Pick another button or remove that line.", b.BMS, kl.Callback, kl.No))
				}
			}
		}
	}
	v.Captured = map[string]string{}
	for _, b := range v.Result {
		label := fmt.Sprintf("BMS %d", b.BMS)
		if h, ok := l.inputOf[b.BMS]; ok {
			label = fmt.Sprintf("%s · button %d", h.Device, h.Index+1)
		}
		if b.Release {
			label += " released"
		}
		if old, ok := v.Captured[b.Position]; ok {
			label = old + " + " + label
		}
		v.Captured[b.Position] = label
	}
	return v
}

func (s *server) apiLearn(w http.ResponseWriter, r *http.Request) {
	l := s.learn
	var body struct {
		Action string `json:"action"` // start, next, back, reset, cancel, save
		Family string `json:"family"`
	}
	if r.Method == http.MethodPost {
		if err := readJSON(w, r, &body); err != nil {
			httpErr(w, err)
			return
		}
	}
	switch body.Action {
	case "start":
		f, err := s.family(body.Family)
		if err != nil {
			httpErr(w, err)
			return
		}
		sess, err := learn.NewSession(sessionConfig(f))
		if err != nil {
			httpErr(w, err)
			return
		}
		l.mu.Lock()
		l.sess, l.family, l.inputOf, l.kb = sess, f.Name, map[int]live.Hit{}, nil
		l.mu.Unlock()
		log.Printf("learn: start %s", f.Name)
	case "next", "back", "reset", "atfirst":
		l.mu.Lock()
		switch {
		case l.kb != nil && body.Action == "back":
			if l.kb.cur > 0 {
				l.kb.cur--
				delete(l.kb.keys, l.kb.cur)
			}
		case l.kb != nil && body.Action == "reset":
			l.kb = nil
		case l.kb != nil && body.Action == "next":
			// a position with no key: nothing to capture with keystrokes
		case l.sess != nil:
			map[string]func(){"next": l.sess.Next, "back": l.sess.Back, "reset": l.sess.Reset, "atfirst": l.sess.AtFirst}[body.Action]()
		}
		l.mu.Unlock()
	case "cancel":
		l.mu.Lock()
		l.sess, l.kb = nil, nil
		l.mu.Unlock()
	case "save":
		l.mu.Lock()
		if l.kb != nil {
			keys, err := l.kbSaveLocked()
			fam := l.family
			if err == nil {
				l.sess, l.kb = nil, nil
			}
			l.mu.Unlock()
			if err != nil {
				httpErr(w, err)
				return
			}
			s.prof.Update(func(p *profile.Profile) bool {
				var kept []profile.KeyLearned
				for _, k := range p.KeyLearned {
					if k.Family != fam {
						kept = append(kept, k)
					}
				}
				p.KeyLearned = append(kept, keys...)
				return true
			})
			log.Printf("learn: saved %s from keystrokes", fam)
			break
		}
		if l.sess == nil || l.sess.Phase() != learn.Done {
			l.mu.Unlock()
			httpErr(w, errors.New("the switch is not learned yet"))
			return
		}
		ls := profile.LearnedSwitch{Family: l.family, At: time.Now().UTC()}
		for _, b := range l.sess.Result() {
			in := profile.LearnedInput{Position: b.Position, Callback: b.Callback, BMS: b.BMS, Release: b.Release, Button: -1}
			if h, ok := l.inputOf[b.BMS]; ok {
				in.Button = h.Index
				for _, d := range s.in.joys() {
					if d.ID == h.DeviceID {
						in.Board = live.Identity(d)
					}
				}
			}
			ls.Bindings = append(ls.Bindings, in)
		}
		l.sess = nil
		l.mu.Unlock()
		res := s.lastResult()
		err := s.prof.Update(func(p *profile.Profile) bool {
			p.SetLearned(ls)
			if p.BaseKey == "" && res != nil && res.Report != nil && !strings.EqualFold(res.Report.KeyFile, OwnKey) {
				p.BaseKey = res.Report.KeyFile
			}
			return true
		})
		if err != nil {
			httpErr(w, err)
			return
		}
		log.Printf("learn: saved %s (%d lines)", ls.Family, len(ls.Bindings))
	case "forget":
		if err := s.prof.Update(func(p *profile.Profile) bool {
			ch := p.ForgetLearned(body.Family)
			var kept []profile.KeyLearned
			for _, k := range p.KeyLearned {
				if k.Family != body.Family {
					kept = append(kept, k)
				}
			}
			if len(kept) != len(p.KeyLearned) {
				p.KeyLearned, ch = kept, true
			}
			return ch
		}); err != nil {
			httpErr(w, err)
			return
		}
	}
	l.mu.Lock()
	v := l.viewLocked()
	l.mu.Unlock()
	writeJSON(w, map[string]any{"session": v, "learned": s.prof.Get().Learned})
}

// ---- Glass Forge.key ----

// ownKey builds Glass Forge.key from the user's key file and the learned
// switches. It returns the base name, the new text and the diff.
func (s *server) ownKey() (base string, text string, diff []learn.DiffLine, err error) {
	p := s.prof.Get()
	res := s.lastResult()
	if res == nil || res.Report == nil {
		return "", "", nil, errors.New("run the checks first")
	}
	base = p.BaseKey
	if base == "" {
		base = res.Report.KeyFile
	}
	if strings.EqualFold(base, OwnKey) {
		return "", "", nil, errors.New("pick your own key file in the Key file list, not Glass Forge.key")
	}
	if len(p.Learned) == 0 {
		return base, "", nil, errors.New("no switch learned yet")
	}
	cfgDir := bmsdir.ConfigDir(s.set.BMSDir)
	kf, err := keyfile.ReadFile(filepath.Join(cfgDir, filepath.Base(base)))
	if err != nil {
		return base, "", nil, err
	}
	var groups []learn.Learned
	for _, ls := range p.Learned {
		g := learn.Learned{Family: ls.Family}
		if f, err := s.family(ls.Family); err == nil {
			for _, pos := range f.Positions {
				g.Purge = append(g.Purge, pos.Callback)
			}
		}
		for _, b := range ls.Bindings {
			g.Bindings = append(g.Bindings, learn.Binding{Callback: b.Callback, BMS: b.BMS, Release: b.Release, Position: b.Position, Family: ls.Family})
			if !contains(g.Purge, b.Callback) {
				g.Purge = append(g.Purge, b.Callback)
			}
		}
		groups = append(groups, g)
	}
	text, diff = learn.MergeAll(kf, groups, 0)
	text = withSounds(text, kf)
	const h = "# --- Glass Forge: x\n"
	for i := range diff {
		if diff[i].Op == "+" {
			diff[i].Text = strings.TrimRight(withSounds(h+diff[i].Text+"\n", kf)[len(h):], "\n")
		}
	}
	header := "# Glass Forge.key — built by Glass Forge from \"" + filepath.Base(base) + "\" (" + time.Now().Format("2006-01-02 15:04") + "). Your own key file is unchanged."
	eol := learn.DetectEOL(kf)
	return base, header + eol + text, diff, nil
}

func contains(l []string, v string) bool {
	for _, x := range l {
		if x == v {
			return true
		}
	}
	return false
}

func (s *server) apiKeyPreview(w http.ResponseWriter, r *http.Request) {
	base, _, diff, err := s.ownKey()
	if err != nil {
		writeJSON(w, map[string]any{"error": err.Error(), "base": base})
		return
	}
	target := filepath.Join(bmsdir.ConfigDir(s.set.BMSDir), OwnKey)
	_, exists := os.Stat(target)
	writeJSON(w, map[string]any{"base": base, "target": target, "exists": exists == nil, "diff": diff})
}

func (s *server) apiKeyApply(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST", http.StatusMethodNotAllowed)
		return
	}
	base, text, _, err := s.ownKey()
	if err != nil {
		httpErr(w, err)
		return
	}
	target := filepath.Join(bmsdir.ConfigDir(s.set.BMSDir), OwnKey)
	if _, err := keyfile.Parse(strings.NewReader(text)); err != nil {
		httpErr(w, fmt.Errorf("the new key file does not parse: %w", err))
		return
	}
	e, err := s.learn.journal.Write(target, []byte(text), "Glass Forge.key built from "+base)
	if err != nil {
		httpErr(w, err)
		return
	}
	writeJSON(w, map[string]any{"target": target, "entry": e})
}

func (s *server) apiBackups(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Action string `json:"action"` // restore, undoall
		ID     string `json:"id"`
	}
	if r.Method == http.MethodPost {
		if err := readJSON(w, r, &body); err != nil {
			httpErr(w, err)
			return
		}
		switch body.Action {
		case "restore":
			if err := s.learn.journal.Restore(body.ID); err != nil {
				httpErr(w, err)
				return
			}
		case "undoall":
			done, err := s.learn.journal.UndoAll()
			if err != nil {
				httpErr(w, err)
				return
			}
			log.Printf("undo everything: %d file(s)", len(done))
		}
	}
	writeJSON(w, s.learn.journal.Entries())
}

// withSounds gives the new DX lines the cockpit sound BMS uses for the
// command (the sound field of its keyboard line, e.g. 310 = switch click):
// MergeAll writes 0.
func withSounds(text string, kf *keyfile.File) string {
	sound := map[string]string{}
	for _, l := range kf.Lines {
		if l.Kind == keyfile.Key {
			if f := strings.Fields(l.Raw); len(f) > 1 && f[1] != "0" && f[1] != "-1" {
				sound[l.Callback] = f[1]
			}
		}
	}
	lines := strings.SplitAfter(text, "\n")
	in := false
	for i, ln := range lines {
		t := strings.TrimRight(ln, "\r\n")
		if strings.HasPrefix(t, "# --- Glass Forge:") {
			in = true
			continue
		}
		if !in || t == "" || strings.HasPrefix(t, "#") {
			in = in && t != ""
			continue
		}
		f := strings.Fields(t)
		if len(f) == 7 && f[6] == "0" && sound[f[0]] != "" {
			f[6] = sound[f[0]]
			lines[i] = strings.Join(f, " ") + ln[len(t):]
		}
	}
	return strings.Join(lines, "")
}
