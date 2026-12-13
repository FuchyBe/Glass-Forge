package main

import (
	"encoding/json"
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
	"glassforge/internal/keyassign"
	"glassforge/internal/keyfile"
	"glassforge/internal/learn"
	"glassforge/internal/live"
	"glassforge/internal/profile"
	"glassforge/internal/safewrite"
	"glassforge/web"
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
	sw      *effSwitch       // the switch learned: its aircraft, family and plan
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

// switchFor finds what a learning session learns: the switch family of the
// layout (with its "use" / "positions"), else a family of the catalog for
// the layout's aircraft (a finding of the Troubleshoot tab).
func (s *server) switchFor(layoutID, family string) (*effSwitch, error) {
	res := s.lastResult()
	if res == nil || res.Catalog == nil {
		return nil, errors.New("run the checks first")
	}
	ctx, err := s.loadLayout(layoutID)
	if err != nil {
		return nil, err
	}
	for _, x := range ctx.Switches {
		if x.ID() == family {
			if e := effective(res.Catalog, ctx.Aircraft, x); e != nil {
				return e, nil
			}
		}
	}
	x := lswitch{Family: family, Callbacks: callbacksOfID(family)}
	if e := effective(res.Catalog, ctx.Aircraft, x); e != nil {
		return e, nil
	}
	return nil, fmt.Errorf("unknown switch %q", family)
}

// configOf is the learning session of a plan: the positions the cockpit
// page shows, in the same order (one function for both).
func configOf(family string, p catalog.Plan) learn.Config {
	cfg := learn.Config{Family: family, Mode: learn.Latching}
	if p.Kind == catalog.MomentKey {
		cfg.Mode = learn.Momentary
	}
	for _, x := range p.Positions {
		cfg.Positions = append(cfg.Positions, learn.Position{Label: x.Label, Callback: x.Callback})
	}
	return cfg
}

// modeName is the learning mode shown to the user.
func modeName(p catalog.Plan) string {
	return map[string]string{catalog.Latching: "latching", catalog.Buttons: "one button per position", catalog.MomentKey: "momentary"}[p.Kind]
}

// switchPositions: the positions shown for a family with no layout hint.
func switchPositions(f *catalog.Family) []catalog.Position { return f.Plan("", nil, nil).Positions }

// sessionConfig: the learning session of a family with no layout hint.
func sessionConfig(f *catalog.Family) learn.Config { return configOf(f.Name, f.Plan("", nil, nil)) }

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
	f := l.familyLocked()
	if l.sw != nil {
		c := configOf(l.family, l.sw.Plan)
		v.Positions = c.Positions
		v.Mode = modeName(l.sw.Plan)
		v.CanAtFirst = l.sw.Plan.Kind == catalog.Latching && idx == 0 && len(v.Result) == 0 && v.Error == "" && !v.AtFirst
	}
	// a button already used by another command fires both
	if res := l.srv.lastResult(); res != nil && res.Key != nil && f != nil {
		own := map[string]bool{}
		for _, p := range f.Positions {
			own[p.Callback] = true
		}
		key, _ := res.KeyFor(l.sw.Aircraft)
		for _, b := range v.Result {
			for _, kl := range key.DXLines() {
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
		Action   string `json:"action"` // start, next, back, reset, cancel, save, forget
		Family   string `json:"family"`
		Layout   string `json:"layout"`   // start: the layout shown (its aircraft, "use" and "positions")
		Aircraft string `json:"aircraft"` // forget: "" = every aircraft
	}
	if r.Method == http.MethodPost {
		if err := readJSON(w, r, &body); err != nil {
			httpErr(w, err)
			return
		}
	}
	switch body.Action {
	case "start":
		sw, err := s.switchFor(body.Layout, body.Family)
		if err != nil {
			httpErr(w, err)
			return
		}
		sess, err := learn.NewSession(configOf(sw.ID, sw.Plan))
		if err != nil {
			httpErr(w, err)
			return
		}
		l.mu.Lock()
		l.sess, l.family, l.sw, l.inputOf, l.kb = sess, sw.ID, sw, map[int]live.Hit{}, nil
		l.mu.Unlock()
		log.Printf("learn: start %s (%s, %s)", sw.ID, sw.Aircraft, sw.Plan.Kind)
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
			fam, plane := l.family, l.sw.Aircraft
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
					if k.Family != fam || k.Plane() != profile.PlaneOf(plane) {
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
		ls := profile.LearnedSwitch{Family: l.family, Aircraft: l.sw.Aircraft, At: time.Now().UTC()}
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
			if p.BaseKey == "" && res != nil && res.Report != nil && !strings.EqualFold(res.Report.KeyFile, OwnKey) && !strings.EqualFold(res.Report.KeyFile, OwnTwin) {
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
			ch := p.ForgetLearned(body.Family, body.Aircraft)
			var kept []profile.KeyLearned
			for _, k := range p.KeyLearned {
				if k.Family != body.Family || body.Aircraft != "" && k.Plane() != profile.PlaneOf(body.Aircraft) {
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

// familyLocked: the family being learned (nil when none).
func (l *learner) familyLocked() *catalog.Family {
	if l.sw == nil {
		return nil
	}
	return l.sw.Family
}

// ---- Glass Forge.key ----

// OwnTwin is the F-15C key file Glass Forge builds next to Glass Forge.key
// (BMS reads "<name>-F15ABCD.key" when the F-15C is in 3D).
const OwnTwin = "Glass Forge-F15ABCD.key"

// ownBuild is what Preview shows and Apply writes.
type ownBuild struct {
	Base string // the user's key file Glass Forge.key is built from
	Text string
	Diff []learn.DiffLine
	// Glass: the lines added for the commands of BMS Glass (F-16 file).
	Glass   []glassLine
	Skipped []string // BMS Glass commands that got no key (no free combination)
	// Twin: Glass Forge-F15ABCD.key, built from the user's F-15C key file;
	// nil when the user has none (NoTwin says so).
	Twin   *ownTwin
	NoTwin string
}

type ownTwin struct {
	Base  string // the user's F-15C key file
	Text  string
	Diff  []learn.DiffLine
	Glass []glassLine
}

// ownKey builds Glass Forge.key from the user's key file, the learned
// switches and the commands of BMS Glass, and its F-15C twin. The user's
// files are only read.
func (s *server) ownKey() (*ownBuild, error) {
	p := s.prof.Get()
	res := s.lastResult()
	if res == nil || res.Report == nil {
		return nil, errors.New("run the checks first")
	}
	base := p.BaseKey
	if base == "" {
		base = res.Report.KeyFile
	}
	b := &ownBuild{Base: base}
	if strings.EqualFold(base, OwnKey) {
		return nil, errors.New("pick your own key file in the Key file list, not Glass Forge.key")
	}
	gc := p.GlassCmds
	hasGlass := gc != nil && (len(gc.F16) > 0 || len(gc.F15) > 0)
	if len(p.Learned) == 0 && !hasGlass {
		return b, errors.New("no switch learned yet, and the commands of BMS Glass are not read yet")
	}
	cfgDir := bmsdir.ConfigDir(s.set.BMSDir)
	basePath := filepath.Join(cfgDir, filepath.Base(base))
	kf, err := keyfile.ReadFile(basePath)
	if err != nil {
		return b, err
	}
	// F-15C switches go into the F-15C twin, the others into Glass Forge.key
	var groups, groups15 []learn.Learned
	shared := map[string]map[string]bool{
		catalog.F16:  s.sharedCallbacks(res, catalog.F16),
		catalog.F15C: s.sharedCallbacks(res, catalog.F15C),
	}
	for _, ls := range p.Learned {
		g := learn.Learned{Family: ls.Family}
		for _, cb := range s.purgeOf(res, ls) {
			if !contains(g.Purge, cb) {
				g.Purge = append(g.Purge, cb)
			}
		}
		for _, bd := range ls.Bindings {
			g.Bindings = append(g.Bindings, learn.Binding{Callback: bd.Callback, BMS: bd.BMS, Release: bd.Release, Position: bd.Position, Family: ls.Family})
			if !contains(g.Purge, bd.Callback) {
				g.Purge = append(g.Purge, bd.Callback)
			}
		}
		// a callback that two switches of the sheet hold (ENGINE MASTER ON =
		// the Closed of the guard) keeps the lines of the builder's key file
		for _, cb := range g.Purge {
			if shared[ls.Plane()][cb] {
				g.Keep = append(g.Keep, cb)
			}
		}
		if ls.Plane() == catalog.F15C {
			groups15 = append(groups15, g)
		} else {
			groups = append(groups, g)
		}
	}
	if catalog.AircraftOfKeyFile(base) == catalog.F15C {
		// built from an F-15C file (profiles of earlier versions): everything goes there
		groups, groups15 = append(groups, groups15...), nil
	}
	text, diff := mergeLearned(kf, groups)
	eol := learn.DetectEOL(kf)
	now := time.Now().Format("2006-01-02 15:04")

	twinPath := keyassign.TwinPath(basePath)
	var data15 []byte
	if twinPath != "" {
		if data15, err = os.ReadFile(twinPath); err != nil {
			return b, err
		}
	}
	text15, diff15 := string(data15), []learn.DiffLine(nil)
	if twinPath != "" && len(groups15) > 0 {
		kf15, err := keyfile.Parse(strings.NewReader(text15))
		if err != nil {
			return b, err
		}
		kf15.Path = twinPath
		text15, diff15 = mergeLearned(kf15, groups15)
	}
	var glass15 []glassLine
	if hasGlass {
		// The learned switches come first: a key they use is never taken.
		var in15 []byte
		if twinPath != "" {
			in15 = []byte(text15)
		}
		plan := keyassign.Plan(keyassign.Input{Data16: []byte(text), Data15: in15, Cbs16: gc.F16, Cbs15: gc.F15})
		edited, err := keyassign.Edit([]byte(text), plan.F16)
		if err != nil {
			return b, err
		}
		diff = append(diff, lineDiff(text, string(edited))...)
		text = string(edited)
		b.Glass = glassLines(plan.F16)
		for _, sk := range plan.Skipped {
			b.Skipped = append(b.Skipped, sk.Callback+": "+sk.Reason)
		}
		if twinPath != "" && len(gc.F15) > 0 {
			ted, err := keyassign.Edit([]byte(text15), plan.F15)
			if err != nil {
				return b, err
			}
			diff15 = append(diff15, lineDiff(text15, string(ted))...)
			text15 = string(ted)
			glass15 = glassLines(plan.F15)
		}
	}
	need15 := len(groups15) > 0 || hasGlass && len(gc.F15) > 0
	switch {
	case twinPath != "" && need15:
		bom := ""
		body := text15
		if strings.HasPrefix(body, "\ufeff") {
			bom, body = "\ufeff", body[len("\ufeff"):]
		}
		teol := detectEOL(data15)
		header := "# " + OwnTwin + " \u2014 built by Glass Forge from \"" + filepath.Base(twinPath) + "\" (" + now + "). Your own F-15C key file is unchanged."
		b.Twin = &ownTwin{Base: filepath.Base(twinPath), Text: bom + header + teol + body, Diff: diff15, Glass: glass15}
	case need15:
		what := "the Eagle PAD commands of BMS Glass get no key"
		if len(groups15) > 0 {
			what = "the F-15C switches you learned are not written"
			if hasGlass && len(gc.F15) > 0 {
				what += ", and the Eagle PAD commands of BMS Glass get no key,"
			}
		}
		b.NoTwin = "You have no F-15C key file next to " + filepath.Base(base) + " (" + keyassign.TwinName(filepath.Base(base)) + "): Glass Forge does not make one. BMS uses your F-15C keys as they are, and " + what + " until an F-15C key file exists."
	}
	header := "# Glass Forge.key \u2014 built by Glass Forge from \"" + filepath.Base(base) + "\" (" + now + "). Your own key file is unchanged."
	b.Text, b.Diff = header+eol+text, diff
	return b, nil
}

// mergeLearned writes learned switches into a copy of kf (MergeAll), with
// the cockpit sounds of the user's file.
func mergeLearned(kf *keyfile.File, groups []learn.Learned) (string, []learn.DiffLine) {
	text, diff := learn.MergeAll(kf, groups, 0)
	text = withSounds(text, kf)
	const h = "# --- Glass Forge: x\n"
	for i := range diff {
		if diff[i].Op == "+" {
			diff[i].Text = strings.TrimRight(withSounds(h+diff[i].Text+"\n", kf)[len(h):], "\n")
		}
	}
	return text, diff
}

// purgeOf: the callbacks whose old lines a learned switch replaces, all
// those of its family in the aircraft it was learned on.
func (s *server) purgeOf(res *app.Result, ls profile.LearnedSwitch) []string {
	if cbs := callbacksOfID(ls.Family); cbs != nil {
		return cbs
	}
	if res == nil || res.Catalog == nil {
		return nil
	}
	var out []string
	if f := res.Catalog.Lookup(ls.Plane(), ls.Family); f != nil {
		for _, p := range f.Positions {
			out = append(out, p.Callback)
		}
	}
	return out
}

// sharedCallbacks: the callbacks that belong to the positions of two or more
// different switches of the layouts of an aircraft (own family plus the
// positions the layout borrows). Learning one of those switches must not
// remove the builder's lines of the other.
func (s *server) sharedCallbacks(res *app.Result, aircraft string) map[string]bool {
	out := map[string]bool{}
	if res == nil || res.Catalog == nil {
		return out
	}
	file := "layouts/f16.json"
	if aircraft == catalog.F15C {
		file = "layouts/f15c.json"
	}
	raw, err := web.Files.ReadFile(file)
	if err != nil {
		return out
	}
	var lf layoutFile
	if json.Unmarshal(raw, &lf) != nil {
		return out
	}
	ids := []string{lf.Base}
	for id := range lf.Variants {
		ids = append(ids, id)
	}
	owners := map[string]map[string]bool{} // callback -> switch ids
	for _, id := range ids {
		_, switches := lf.resolve(id)
		for _, x := range switches {
			e := effective(res.Catalog, aircraft, x)
			if e == nil {
				continue
			}
			for _, p := range e.Family.Positions {
				if owners[p.Callback] == nil {
					owners[p.Callback] = map[string]bool{}
				}
				owners[p.Callback][e.ID] = true
			}
		}
	}
	for cb, o := range owners {
		if len(o) > 1 {
			out[cb] = true
		}
	}
	return out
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
	b, err := s.ownKey()
	if err != nil {
		base := ""
		if b != nil {
			base = b.Base
		}
		writeJSON(w, map[string]any{"error": err.Error(), "base": base})
		return
	}
	cfg := bmsdir.ConfigDir(s.set.BMSDir)
	target := filepath.Join(cfg, OwnKey)
	_, exists := os.Stat(target)
	out := map[string]any{"base": b.Base, "target": target, "exists": exists == nil, "diff": b.Diff, "glass": b.Glass, "skipped": b.Skipped, "noTwin": b.NoTwin}
	if t := b.Twin; t != nil {
		tt := filepath.Join(cfg, OwnTwin)
		_, ex := os.Stat(tt)
		out["twin"] = map[string]any{"base": t.Base, "target": tt, "exists": ex == nil, "diff": t.Diff, "glass": t.Glass}
	}
	writeJSON(w, out)
}

func (s *server) apiKeyApply(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST", http.StatusMethodNotAllowed)
		return
	}
	b, err := s.ownKey()
	if err != nil {
		httpErr(w, err)
		return
	}
	cfg := bmsdir.ConfigDir(s.set.BMSDir)
	target := filepath.Join(cfg, OwnKey)
	if _, err := keyfile.Parse(strings.NewReader(b.Text)); err != nil {
		httpErr(w, fmt.Errorf("the new key file does not parse: %w", err))
		return
	}
	if b.Twin != nil {
		if _, err := keyfile.Parse(strings.NewReader(b.Twin.Text)); err != nil {
			httpErr(w, fmt.Errorf("the new F-15C key file does not parse: %w", err))
			return
		}
	}
	e, err := s.learn.journal.Write(target, []byte(b.Text), "Glass Forge.key built from "+b.Base)
	if err != nil {
		httpErr(w, err)
		return
	}
	out := map[string]any{"target": target, "entry": e}
	if b.Twin != nil {
		tt := filepath.Join(cfg, OwnTwin)
		te, err := s.learn.journal.Write(tt, []byte(b.Twin.Text), OwnTwin+" built from "+b.Twin.Base)
		if err != nil {
			httpErr(w, fmt.Errorf("Glass Forge.key was written, but %s was not: %w", OwnTwin, err))
			return
		}
		out["twin"], out["twinTarget"] = te, tt
	}
	writeJSON(w, out)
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
