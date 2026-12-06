package main

import (
	"encoding/json"
	"net/http"
	"strings"

	"glassforge/internal/app"
	"glassforge/internal/check"
	"glassforge/internal/keyfile"
	"glassforge/internal/layout"
	"glassforge/web"
)

// switchState is what the cockpit page shows for one switch family.
type switchState struct {
	Family    string          `json:"family"`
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

// apiCockpit returns the layout data (panels and switch places, ours) and,
// for every family it names, its state in the checked key file and the
// profile.
func (s *server) apiCockpit(w http.ResponseWriter, r *http.Request) {
	file := "layouts/f16.json"
	s.mu.Lock()
	bms := s.set.BMSDir
	s.mu.Unlock()
	id := r.URL.Query().Get("layout")
	for _, l := range layout.Find(bms) {
		if l.ID == id && l.Aircraft == "F-15C" {
			file = "layouts/f15c.json"
		}
	}
	raw, err := web.Files.ReadFile(file)
	if err != nil {
		httpErr(w, err)
		return
	}
	var lf layoutFile
	if err := json.Unmarshal(raw, &lf); err != nil {
		httpErr(w, err)
		return
	}
	if file != "layouts/f16.json" {
		id = lf.Base // one F-15C sheet: no variants
	}
	panels, switches := lf.resolve(id)
	data := map[string]any{"image": lf.Image, "panels": panels, "switches": switches}
	res := s.lastResult()
	states := map[string]switchState{}
	if res != nil && res.Catalog != nil && res.Key != nil {
		byCB := map[string][]keyfile.Line{}
		for _, l := range res.Key.DXLines() {
			byCB[l.Callback] = append(byCB[l.Callback], l)
		}
		finding := map[string]string{}
		if res.Report != nil {
			for _, f := range res.Report.Findings {
				if f.Family != "" && f.Severity != check.OK && !f.Ignored {
					finding[f.Family] = f.Code
				}
			}
		}
		prof := s.prof.Get()
		kidx := keySourceIndex(prof)
		keysOf := map[string][]keyfile.Line{} // callback -> bound keyboard lines
		for _, l := range res.Key.Lines {
			if l.Kind == keyfile.Key && l.Bound && l.ComboScan == 0 {
				keysOf[l.Callback] = append(keysOf[l.Callback], l)
			}
		}
		klearned := map[string]bool{}
		for _, k := range prof.KeyLearned {
			klearned[k.Family] = true
		}
		learned := map[string]bool{}
		lb := map[string][]int{}
		lr := map[string][]bool{}
		for _, l := range s.prof.Get().Learned {
			learned[l.Family] = true
			for _, b := range l.Bindings {
				lb[l.Family+"|"+b.Callback] = append(lb[l.Family+"|"+b.Callback], b.BMS)
				lr[l.Family+"|"+b.Callback] = append(lr[l.Family+"|"+b.Callback], b.Release)
			}
		}
		for _, f := range res.Catalog.Families {
			st := switchState{Family: f.Name, Learned: learned[f.Name] || klearned[f.Name], Finding: finding[f.Name]}
			mapped := 0
			pos := f.Explicit()
			if len(pos) == 0 {
				pos = f.Positions
			}
			for _, p := range pos {
				ps := positionState{Label: p.Label, Callback: p.Callback}
				if learned[f.Name] { // what Glass Forge.key holds
					ps.Buttons, ps.Release = lb[f.Name+"|"+p.Callback], lr[f.Name+"|"+p.Callback]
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
				if len(ps.Lines) > 0 || len(ps.Keys) > 0 {
					mapped++
				}
				st.Positions = append(st.Positions, ps)
			}
			switch {
			case st.Learned:
				st.Status = "learned"
			case st.Finding == "switch-toggle":
				st.Status = "toggle"
			case mapped == 0:
				st.Status = "none"
			case mapped < len(st.Positions) || st.Finding != "":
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
			states[f.Name] = st
		}
	}
	// only the families the layout uses
	out := map[string]switchState{}
	for _, x := range switches {
		if x.Family == "" {
			continue
		}
		if st, ok := states[x.Family]; ok {
			out[x.Family] = st
		} else {
			out[x.Family] = switchState{Family: x.Family, Status: "unknown"}
		}
	}
	data["states"] = out
	data["press"], data["release"] = s.hitMap(res)
	key := ""
	data["bpd"], data["shift"] = 32, 0
	if res != nil && res.Report != nil {
		key = res.Report.KeyFile
		data["bpd"], data["shift"] = res.Report.ButtonsPerDev, res.Report.ShiftMagnitude
	}
	data["keyFile"] = key
	data["ownKey"] = strings.EqualFold(key, OwnKey)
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
	Rect  []int  `json:"rect"`
}

type lswitch struct {
	Panel     string   `json:"panel"`
	Family    string   `json:"family,omitempty"`
	Callbacks []string `json:"callbacks,omitempty"`
	Rect      []int    `json:"rect"`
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

// hitMap tells the page which switch a button moves: BMS number -> family
// and position, for presses and releases, from the learned switches (what
// Glass Forge.key holds) and from the checked key file for the others.
func (s *server) hitMap(res *app.Result) (map[int][]string, map[int][]string) {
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
	for _, l := range s.prof.Get().Learned {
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
	for _, kl := range res.Key.DXLines() {
		f := res.Catalog.ByCB[kl.Callback]
		if f == nil || learned[f.Name] {
			continue
		}
		label := kl.Callback
		for _, p := range f.Positions {
			if p.Callback == kl.Callback {
				label = p.Label
			}
		}
		n := kl.Button
		if res.Shift > 0 && n >= res.Shift {
			n -= res.Shift // the shifted layer moves the same switch
		}
		if kl.Release {
			add(rel, n, f.Name+"|"+label)
		} else {
			add(press, n, f.Name+"|"+label)
		}
	}
	return press, rel
}
