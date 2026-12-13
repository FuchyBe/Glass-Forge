package main

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"

	"glassforge/internal/app"
	"glassforge/internal/catalog"
	"glassforge/internal/check"
	"glassforge/internal/keyfile"
	"glassforge/internal/layout"
	"glassforge/internal/profile"
	"glassforge/web"
)

// switchState is what the cockpit page shows for one switch of the layout.
type switchState struct {
	Family    string          `json:"family"`
	Label     string          `json:"label,omitempty"` // name shown (the layout's "name", else the family without its panel)
	Kind      string          `json:"kind,omitempty"`  // latching, buttons, momentary (how it is learned)
	Note      string          `json:"note,omitempty"`  // why the layout's "use" / "positions" was not followed
	Positions []positionState `json:"positions"`
	Status    string          `json:"status"` // learned, mapped, partial, toggle, none, unknown
	Finding   string          `json:"finding,omitempty"`
	Learned   bool            `json:"learned"`
}

type positionState struct {
	Label    string   `json:"label"`
	Callback string   `json:"callback"`
	Lines    []int    `json:"lines,omitempty"`   // DX lines of the checked key file
	Buttons  []int    `json:"buttons,omitempty"` // their BMS numbers
	Release  []bool   `json:"release,omitempty"`
	Pins     []string `json:"pins,omitempty"` // where each button is wired (FreeJoy), "" when unknown
	Keys     []string `json:"keys,omitempty"` // keystrokes from keyboard-type boards: "Ctrl+Alt+A (SIOC input 5 on)"
}

// layoutCtx is a resolved layout: its aircraft and its panels and switches.
type layoutCtx struct {
	ID       string
	Aircraft string
	Image    map[string]int
	Panels   []lpanel
	Switches []lswitch
}

// loadLayout resolves the layout id of the user's BMS install ("" or an
// unknown id: the F-16 base layout).
func (s *server) loadLayout(id string) (*layoutCtx, error) {
	file, aircraft := "layouts/f16.json", catalog.F16
	s.mu.Lock()
	bms := s.set.BMSDir
	s.mu.Unlock()
	for _, l := range layout.Find(bms) {
		if l.ID == id && l.Aircraft == "F-15C" {
			file, aircraft = "layouts/f15c.json", catalog.F15C
		}
	}
	raw, err := web.Files.ReadFile(file)
	if err != nil {
		return nil, err
	}
	var lf layoutFile
	if err := json.Unmarshal(raw, &lf); err != nil {
		return nil, err
	}
	if aircraft != catalog.F16 {
		id = lf.Base // one F-15C sheet: no variants
	}
	panels, switches := lf.resolve(id)
	return &layoutCtx{ID: id, Aircraft: aircraft, Image: lf.Image, Panels: panels, Switches: switches}, nil
}

// apiCockpit returns the layout data (panels and switch places, ours) and,
// for every switch it holds, its state in the key file of the layout's
// aircraft and the profile.
func (s *server) apiCockpit(w http.ResponseWriter, r *http.Request) {
	ctx, err := s.loadLayout(r.URL.Query().Get("layout"))
	if err != nil {
		httpErr(w, err)
		return
	}
	res := s.lastResult()
	var key *keyfile.File
	keyName := ""
	if res != nil && res.Report != nil {
		var kp string
		key, kp = res.KeyFor(ctx.Aircraft)
		keyName = filepath.Base(kp)
	}
	// every switch gets its family id (the synthetic one for "callbacks")
	for i := range ctx.Switches {
		ctx.Switches[i].Family = ctx.Switches[i].ID()
	}
	data := map[string]any{"image": ctx.Image, "panels": ctx.Panels, "switches": ctx.Switches, "aircraft": ctx.Aircraft}
	out := map[string]switchState{}
	if res != nil && res.Catalog != nil && key != nil {
		byCB := map[string][]keyfile.Line{}
		for _, l := range key.DXLines() {
			byCB[l.Callback] = append(byCB[l.Callback], l)
		}
		finding := map[string]string{}
		if res.Report != nil && key == res.Key {
			for _, f := range res.Report.Findings {
				if f.Family != "" && f.Severity != check.OK && !f.Ignored {
					finding[f.Family] = f.Code
				}
			}
		}
		prof := s.prof.Get()
		kidx := keySourceIndex(prof)
		keysOf := map[string][]keyfile.Line{} // callback -> bound keyboard lines
		for _, l := range key.Lines {
			if l.Kind == keyfile.Key && l.Bound && l.ComboScan == 0 {
				keysOf[l.Callback] = append(keysOf[l.Callback], l)
			}
		}
		klearned := map[string]bool{}
		for _, k := range prof.KeyLearned {
			if profile.Shows(k.Aircraft, ctx.Aircraft) {
				klearned[k.Family] = true
			}
		}
		learned := map[string]bool{}
		lb := map[string][]int{}
		lr := map[string][]bool{}
		for _, l := range learnedFor(prof.Learned, ctx.Aircraft) {
			learned[l.Family] = true
			for _, b := range l.Bindings {
				lb[l.Family+"|"+b.Callback] = append(lb[l.Family+"|"+b.Callback], b.BMS)
				lr[l.Family+"|"+b.Callback] = append(lr[l.Family+"|"+b.Callback], b.Release)
			}
		}
		for _, x := range ctx.Switches {
			id := x.Family
			eff := effective(res.Catalog, ctx.Aircraft, x)
			if eff == nil {
				out[id] = switchState{Family: id, Label: x.label(nil), Status: "unknown"}
				continue
			}
			st := switchState{Family: id, Label: eff.Label, Kind: eff.Plan.Kind, Note: eff.Plan.Note, Learned: learned[id] || klearned[id], Finding: finding[id]}
			if x.Use == catalog.UseToggle && st.Finding == "switch-toggle" {
				st.Finding = "" // the layout asks for the toggle: a push button
			}
			mapped, need := 0, 0
			for i, p := range eff.Plan.Positions {
				ps := positionState{Label: p.Label, Callback: p.Callback}
				optional := eff.Plan.Kind == catalog.MomentKey && i > 0 // the release command
				if !optional {
					need++
				}
				if learned[id] { // what Glass Forge.key holds
					ps.Buttons, ps.Release = lb[id+"|"+p.Callback], lr[id+"|"+p.Callback]
					st.Positions = append(st.Positions, ps)
					continue
				}
				for _, l := range byCB[p.Callback] {
					ps.Lines = append(ps.Lines, l.No)
					ps.Buttons = append(ps.Buttons, l.Button)
					ps.Release = append(ps.Release, l.Release)
				}
				for _, l := range keysOf[p.Callback] {
					k := keyOf(int(l.Scan), l.Mods)
					if src := kidx[k]; len(src) > 0 {
						ps.Keys = append(ps.Keys, k.String()+" ("+strings.Join(src, ", ")+")")
					}
				}
				if (len(ps.Lines) > 0 || len(ps.Keys) > 0) && !optional {
					mapped++
				}
				st.Positions = append(st.Positions, ps)
			}
			switch {
			case st.Learned:
				st.Status = "learned"
			case st.Finding == "switch-incomplete" && mapped >= need:
				st.Finding = "" // the missing position is not on this sheet
				st.Status = "mapped"
			case st.Finding == "switch-toggle":
				st.Status = "toggle"
			case mapped == 0:
				st.Status = "none"
			case mapped < need || st.Finding != "":
				st.Status = "partial"
			default:
				st.Status = "mapped"
			}
			for i := range st.Positions {
				ps := &st.Positions[i]
				any := false
				for _, b := range ps.Buttons {
					pin := s.in.pinOfBMS(b)
					ps.Pins = append(ps.Pins, pin)
					any = any || pin != ""
				}
				if !any {
					ps.Pins = nil
				}
			}
			out[id] = st
		}
	} else {
		for _, x := range ctx.Switches {
			out[x.Family] = switchState{Family: x.Family, Label: x.label(nil), Status: "unknown"}
		}
	}
	data["states"] = out
	data["press"], data["release"] = s.hitMap(res, ctx)
	data["bpd"], data["shift"] = 32, 0
	if res != nil && res.Report != nil {
		data["bpd"], data["shift"] = res.Report.ButtonsPerDev, res.Report.ShiftMagnitude
	}
	data["keyFile"] = keyName
	data["ownKey"] = strings.EqualFold(keyName, OwnKey) || strings.EqualFold(keyName, OwnTwin)
	writeJSON(w, data)
}

// layoutFile is web/layouts/f16.json: panels and switches of the base
// layout, and per variant only the changes (see web/layouts/README.md).
type layoutFile struct {
	Image    map[string]int   `json:"image"`
	Base     string           `json:"base"`
	Panels   []lpanel         `json:"panels"`
	Switches []lswitch        `json:"switches"`
	Variants map[string]lvary `json:"variants"`
}

type lpanel struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Group string `json:"group,omitempty"`
	// Art: a drawing of the layouts folder shown in place of the cockpit
	// picture ("art/seat-aces2.svg"); the rects of the panel and of its
	// switches are then in the pixels of that drawing.
	Art  string `json:"art,omitempty"`
	Rect []int  `json:"rect"`
}

type lswitch struct {
	Panel     string   `json:"panel"`
	Family    string   `json:"family,omitempty"`
	Callbacks []string `json:"callbacks,omitempty"`
	// Name: the name shown (optional; for "callbacks" entries mostly).
	Name string `json:"name,omitempty"`
	// Use: how the family is learned and shown, "toggle" | "steps" |
	// "explicit" ("" = from the key file labels), see web/layouts/README.md.
	Use string `json:"use,omitempty"`
	// Positions: the callbacks learned, in panel order (overrides the
	// family's choice).
	Positions []string `json:"positions,omitempty"`
	// Labels: the name of a position by callback, when the key file's own
	// label is wrong or misleading for this control.
	Labels map[string]string `json:"labels,omitempty"`
	Rect   []int             `json:"rect"`
}

// cbPrefix starts the family id of a layout entry that lists callbacks.
const cbPrefix = "CB: "

// ID is the family the switch learns: its family, or for an entry with
// "callbacks" only, "CB: SimSeatUp + SimSeatDown".
func (x lswitch) ID() string {
	if x.Family != "" && !strings.HasPrefix(x.Family, cbPrefix) {
		return x.Family
	}
	if len(x.Callbacks) > 0 {
		return cbPrefix + strings.Join(x.Callbacks, " + ")
	}
	return x.Family
}

// callbacksOfID: the callbacks of a "CB: a + b" id, nil for a family.
func callbacksOfID(id string) []string {
	if !strings.HasPrefix(id, cbPrefix) {
		return nil
	}
	return strings.Split(strings.TrimPrefix(id, cbPrefix), " + ")
}

// label: the name shown for the switch.
func (x lswitch) label(cat *catalog.Catalog) string {
	if x.Name != "" {
		return x.Name
	}
	id := x.ID()
	if cbs := callbacksOfID(id); cbs != nil {
		if cat != nil {
			var names []string
			for _, cb := range cbs {
				d := cat.Desc[cb]
				if d == "" {
					names = nil
					break
				}
				names = append(names, d)
			}
			if len(names) > 0 {
				return strings.Join(names, " / ")
			}
		}
		return strings.Join(cbs, " / ")
	}
	if i := strings.Index(id, ":"); i >= 0 {
		return strings.TrimSpace(id[i+1:])
	}
	return id
}

// effSwitch is a switch of a layout as it is shown and learned.
type effSwitch struct {
	ID       string
	Aircraft string
	Label    string
	Family   *catalog.Family // its positions and the extra ones the layout lists (purged on export)
	Plan     catalog.Plan
}

// effective resolves a layout switch against the families of its aircraft
// (then the others): nil when the family is unknown.
func effective(cat *catalog.Catalog, aircraft string, x lswitch) *effSwitch {
	pos := func(cb string) catalog.Position { return cat.PositionOf(aircraft, cb) }
	id := x.ID()
	e := &effSwitch{ID: id, Aircraft: aircraft, Label: x.label(cat)}
	if cbs := callbacksOfID(id); cbs != nil {
		order := x.Positions
		if len(order) == 0 {
			order = cbs
		}
		e.Plan = catalog.PlanCallbacks(x.Use, order, pos)
		e.Family = &catalog.Family{Name: id}
		for _, cb := range cbs {
			e.Family.Positions = append(e.Family.Positions, pos(cb))
		}
	} else {
		f := cat.Lookup(aircraft, id)
		if f == nil {
			return nil
		}
		e.Plan = f.Plan(x.Use, x.Positions, pos)
		e.Family = &catalog.Family{Name: f.Name, Positions: append([]catalog.Position(nil), f.Positions...)}
	}
	for _, p := range e.Plan.Positions {
		found := false
		for _, q := range e.Family.Positions {
			found = found || q.Callback == p.Callback
		}
		if !found {
			e.Family.Positions = append(e.Family.Positions, p)
		}
	}
	if len(x.Labels) > 0 {
		e.Plan.Positions = relabel(e.Plan.Positions, x.Labels)
		e.Family.Positions = relabel(e.Family.Positions, x.Labels)
	}
	return e
}

// relabel: a copy of ps with the labels of the layout ("labels").
func relabel(ps []catalog.Position, labels map[string]string) []catalog.Position {
	out := append([]catalog.Position(nil), ps...)
	for i := range out {
		if l, ok := labels[out[i].Callback]; ok {
			out[i].Label = l
		}
	}
	return out
}

type lvary struct {
	Extends           string    `json:"extends"`
	RemovePanels      []string  `json:"removePanels"`
	Panels            []lpanel  `json:"panels"`
	ReplaceSwitchesOf []string  `json:"replaceSwitchesOf"`
	Switches          []lswitch `json:"switches"`
}

// resolve applies the changes of a variant (and of the variants it extends)
// to the base layout.
func (lf *layoutFile) resolve(id string) ([]lpanel, []lswitch) {
	panels := append([]lpanel(nil), lf.Panels...)
	switches := append([]lswitch(nil), lf.Switches...)
	var chain []lvary
	seen := map[string]bool{}
	for v, ok := lf.Variants[id]; ok && !seen[id]; v, ok = lf.Variants[id] {
		seen[id] = true
		chain = append([]lvary{v}, chain...)
		id = v.Extends
	}
	for _, v := range chain {
		drop := map[string]bool{}
		for _, p := range v.RemovePanels {
			drop[p] = true
		}
		repl := map[string]bool{}
		for _, p := range v.ReplaceSwitchesOf {
			repl[p] = true
		}
		var np []lpanel
		for _, p := range panels {
			if !drop[p.ID] {
				np = append(np, p)
			}
		}
		for _, p := range v.Panels {
			found := false
			for i := range np {
				if np[i].ID == p.ID {
					np[i], found = p, true
				}
			}
			if !found {
				np = append(np, p)
			}
		}
		panels = np
		var ns []lswitch
		for _, x := range switches {
			if !drop[x.Panel] && !repl[x.Panel] {
				ns = append(ns, x)
			}
		}
		switches = append(ns, v.Switches...)
	}
	return panels, switches
}

// layoutMoot tells whether a finding of the checked key file does not apply
// to the sheet of the layout: the sheet asks for the toggle command
// ("use": "toggle"), or every position of the sheet is mapped and the one
// the finding names is not on the sheet (ROLL has 2 positions on a B30).
func layoutMoot(cat *catalog.Catalog, ctx *layoutCtx, key *keyfile.File, f check.Finding) bool {
	if f.Family == "" || cat == nil || key == nil {
		return false
	}
	for _, x := range ctx.Switches {
		if x.ID() != f.Family {
			continue
		}
		switch f.Code {
		case "switch-toggle":
			return x.Use == catalog.UseToggle
		case "switch-incomplete":
			e := effective(cat, ctx.Aircraft, x)
			if e == nil {
				return false
			}
			has := map[string]bool{}
			for _, l := range key.Lines {
				if l.Kind == keyfile.DX || (l.Kind == keyfile.Key && l.Bound && l.ComboScan == 0) {
					has[l.Callback] = true
				}
			}
			for i, p := range e.Plan.Positions {
				if optional := e.Plan.Kind == catalog.MomentKey && i > 0; !optional && !has[p.Callback] {
					return false
				}
			}
			return true
		}
	}
	return false
}

// hitMap tells the page which switch a button moves: BMS number -> family
// and position, for presses and releases, from the learned switches (what
// Glass Forge.key holds) and from the checked key file for the others.
func (s *server) hitMap(res *app.Result, ctx *layoutCtx) (map[int][]string, map[int][]string) {
	press, rel := map[int][]string{}, map[int][]string{}
	add := func(m map[int][]string, n int, v string) {
		for _, x := range m[n] {
			if x == v {
				return
			}
		}
		m[n] = append(m[n], v)
	}
	learned := map[string]bool{}
	for _, l := range learnedFor(s.prof.Get().Learned, ctx.Aircraft) {
		learned[l.Family] = true
		for _, b := range l.Bindings {
			v := l.Family + "|" + b.Position
			if b.Release {
				add(rel, b.BMS, v)
			} else {
				add(press, b.BMS, v)
			}
		}
	}
	if res == nil || res.Key == nil || res.Catalog == nil {
		return press, rel
	}
	// the families of the layout's switches, by callback
	owner := map[string]*effSwitch{}
	for _, x := range ctx.Switches {
		if e := effective(res.Catalog, ctx.Aircraft, x); e != nil {
			for _, p := range e.Family.Positions {
				if owner[p.Callback] == nil {
					owner[p.Callback] = e
				}
			}
		}
	}
	key, _ := res.KeyFor(ctx.Aircraft)
	for _, kl := range key.DXLines() {
		name, label := "", kl.Callback
		if e := owner[kl.Callback]; e != nil {
			name = e.ID
			for _, p := range e.Family.Positions {
				if p.Callback == kl.Callback {
					label = p.Label
				}
			}
		} else if f := res.Catalog.FamilyOf(ctx.Aircraft, kl.Callback); f != nil {
			name = f.Name
			for _, p := range f.Positions {
				if p.Callback == kl.Callback {
					label = p.Label
				}
			}
		}
		if name == "" || learned[name] {
			continue
		}
		n := kl.Button
		if res.Shift > 0 && n >= res.Shift {
			n -= res.Shift // the shifted layer moves the same switch
		}
		if kl.Release {
			add(rel, n, name+"|"+label)
		} else {
			add(press, n, name+"|"+label)
		}
	}
	return press, rel
}

// learnedFor: the learned switches shown on a cockpit of aircraft, one per
// family: the one learned on that aircraft, else one of a profile from
// before the aircraft was kept.
func learnedFor(all []profile.LearnedSwitch, aircraft string) []profile.LearnedSwitch {
	var out []profile.LearnedSwitch
	idx := map[string]int{}
	for _, l := range all {
		if !profile.Shows(l.Aircraft, aircraft) {
			continue
		}
		if i, ok := idx[l.Family]; ok {
			if l.Aircraft != "" {
				out[i] = l
			}
			continue
		}
		idx[l.Family] = len(out)
		out = append(out, l)
	}
	return out
}
