package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"glassforge/internal/hwinput"
	"glassforge/internal/kbd"
	"glassforge/internal/keyfile"
	"glassforge/internal/live"
	"glassforge/internal/profile"
)

// Keyboard-type boards (PoKeys in keyboard mode, IOCards through SIOC and
// Lo_IOCP, keyboard encoders) send keystrokes, not joystick buttons. Glass
// Forge reads the keys (never intercepted), finds the command they trigger in
// the key file, and links them to the cockpit. Nothing is written.

// keyCommands: the commands the key file binds to k (no combo).
func keyCommands(kf *keyfile.File, k kbd.Key) []live.Command {
	if kf == nil || !k.Valid() {
		return nil
	}
	var out []live.Command
	for _, l := range kf.KeyLines(k.Scan, k.Mods) {
		switch l.Callback {
		case "SimDoNothing", "RadioMessageSend", "OTWRadioMenuStep", "OTWRadioMenuStepBack":
			continue // nothing, or radio menu keys (only while a radio menu is open)
		}
		out = append(out, live.Command{Callback: l.Callback, Desc: l.Desc, Line: l.No})
	}
	return out
}

func keyOf(scan, mods int) kbd.Key { return kbd.Key{Scan: uint16(scan), Mods: mods} }

// keySourceIndex: for each key, where it comes from on the cockpit
// ("SIOC input 5 on", "PoKeys57U pin 12 press", "learned").
func keySourceIndex(p profile.Profile) map[kbd.Key][]string {
	idx := map[kbd.Key][]string{}
	add := func(k kbd.Key, s string) {
		if k.Valid() {
			idx[k] = append(idx[k], s)
		}
	}
	for _, src := range p.KeySources {
		switch src.Kind {
		case "sioc":
			for _, in := range kbd.ParseSIOC(src.Text) {
				for _, e := range in.Events {
					if e.OK {
						add(e.Key, fmt.Sprintf("SIOC input %d%s", in.Input, siocState(e.State)))
					}
				}
			}
		case "pokeys":
			pk, err := kbd.ParsePKC([]byte(src.Text))
			if err != nil {
				continue
			}
			for _, pin := range pk.Pins {
				for _, k := range pin.Keys {
					add(k.Key, fmt.Sprintf("%s pin %d %s", pk.Name, pin.Pin, k.When))
				}
			}
		}
	}
	for _, l := range p.KeyLearned {
		add(keyOf(l.Scan, l.Mods), "learned")
	}
	return idx
}

func siocState(st int) string {
	switch st {
	case 1:
		return " on"
	case 0:
		return " off"
	}
	return ""
}

// keyHit explains a keystroke for the Live list and learning.
func (in *inputs) keyHit(e hwinput.Event) live.Hit {
	k := keyOf(e.Index, e.Mods)
	h := live.Hit{Time: e.Time, DeviceID: e.DeviceID, Kind: "key", Index: e.Index, Value: e.Value, BMS: -1, Slot: -1, Key: k.String(), Mods: e.Mods}
	h.Device = "keyboard"
	for _, d := range in.keyboards() {
		if d.ID == e.DeviceID {
			h.Device = d.Product
		}
	}
	if e.DeviceID == hwinput.InjectedKeyboardID {
		h.Device = "keys sent by a program (SIOC/Lo_IOCP…)"
	}
	h.Commands = keyCommands(in.mon.KeyFile(), k)
	if len(h.Commands) == 0 {
		h.Note = "No command in the key file for " + k.String()
	}
	if src := keySourceIndex(in.prof.Get())[k]; len(src) > 0 {
		h.Pin = strings.Join(src, ", ")
	}
	return h
}

// ---- learning from keystrokes ----

type kbLearn struct {
	cur  int
	keys map[int]kbd.Key
	dev  map[int]string
	cbs  map[int][]live.Command
}

// feedKey: a key down while a switch is learned. The first key turns the
// session into keyboard learning (a board that sends keys).
func (l *learner) feedKey(h live.Hit) {
	if h.Value != 1 || hwinput.ModifierBit(h.Index) != 0 {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.sess == nil {
		return
	}
	if l.kb == nil {
		if len(l.sess.Result()) > 0 || len(l.inputOf) > 0 {
			return // already learning joystick buttons
		}
		l.kb = &kbLearn{keys: map[int]kbd.Key{}, dev: map[int]string{}, cbs: map[int][]live.Command{}}
	}
	n := len(l.positionsLocked())
	if l.kb.cur >= n {
		return
	}
	l.kb.keys[l.kb.cur] = keyOf(h.Index, h.Mods)
	l.kb.dev[l.kb.cur] = h.Device
	l.kb.cbs[l.kb.cur] = h.Commands
	l.kb.cur++
}

func (l *learner) positionsLocked() []string {
	f, _ := l.srv.family(l.family)
	if f == nil {
		return nil
	}
	var out []string
	for _, p := range sessionConfig(f).Positions {
		out = append(out, p.Label)
	}
	return out
}

// kbViewLocked fills the view of a keyboard learning session.
func (l *learner) kbViewLocked(v *learnView) {
	f, _ := l.srv.family(l.family)
	if f == nil {
		return
	}
	c := sessionConfig(f)
	v.Mode = "keyboard"
	v.Keyboard = true
	v.Positions = c.Positions
	v.Result, v.Error, v.CanAtFirst, v.AtFirst = nil, "", false, false
	v.Warnings = nil
	v.Captured = map[string]string{}
	v.Current = l.kb.cur
	v.Phase = "waiting"
	if l.kb.cur >= len(c.Positions) {
		v.Phase, v.Current = "done", -1
	}
	for i, p := range c.Positions {
		k, ok := l.kb.keys[i]
		if !ok {
			continue
		}
		v.Captured[p.Label] = k.String()
		hit := false
		var other []string
		for _, cmd := range l.kb.cbs[i] {
			if cmd.Callback == p.Callback {
				hit = true
			} else {
				other = append(other, cmd.Callback)
			}
		}
		switch {
		case hit:
			v.Captured[p.Label] += " ✓"
		case len(other) > 0:
			v.Warnings = append(v.Warnings, fmt.Sprintf("%s: your key file gives %s to %s, not to %s. Change the key on the board, or the line in your key file.", p.Label, k, strings.Join(other, ", "), p.Callback))
		default:
			v.Warnings = append(v.Warnings, fmt.Sprintf("%s: %s is not in your key file: BMS will do nothing with it.", p.Label, k))
		}
	}
}

// kbSaveLocked keeps the learned keys in the profile (nothing is written to
// a key file: the user's key file already maps them).
func (l *learner) kbSaveLocked() ([]profile.KeyLearned, error) {
	f, _ := l.srv.family(l.family)
	if f == nil {
		return nil, errors.New("unknown switch")
	}
	c := sessionConfig(f)
	if l.kb.cur < len(c.Positions) {
		return nil, errors.New("the switch is not learned yet")
	}
	var out []profile.KeyLearned
	now := time.Now().UTC()
	for i, p := range c.Positions {
		k := l.kb.keys[i]
		out = append(out, profile.KeyLearned{Family: f.Name, Position: p.Label, Callback: p.Callback, Scan: int(k.Scan), Mods: k.Mods, Device: l.kb.dev[i], At: now})
	}
	return out, nil
}

// ---- imported setups (SIOC scripts, PoKeys files) ----

type keySrcView struct {
	Index    int            `json:"index"`
	Kind     string         `json:"kind"`
	Name     string         `json:"name"`
	File     string         `json:"file"`
	Imported time.Time      `json:"imported"`
	Rows     []keySrcRow    `json:"rows"`
	Notes    []string       `json:"notes,omitempty"`
	Counts   map[string]int `json:"counts"`
}

type keySrcRow struct {
	Input    string `json:"input"` // "Input 5 on", "Pin 12 press"
	Comment  string `json:"comment,omitempty"`
	Key      string `json:"key,omitempty"`
	Callback string `json:"callback,omitempty"`
	Desc     string `json:"desc,omitempty"`
	Problem  string `json:"problem,omitempty"`
}

func rowFor(kf *keyfile.File, input, comment string, k kbd.Key, problem string) keySrcRow {
	r := keySrcRow{Input: input, Comment: comment, Problem: problem}
	if k.Valid() {
		r.Key = k.String()
	}
	if problem == "" && k.Valid() {
		cmds := keyCommands(kf, k)
		switch {
		case kf == nil:
		case len(cmds) == 0:
			r.Problem = r.Key + " is not in your key file: BMS does nothing with it"
		default:
			var cbs, ds []string
			for _, c := range cmds {
				cbs, ds = append(cbs, c.Callback), append(ds, c.Desc)
			}
			r.Callback, r.Desc = strings.Join(cbs, ", "), strings.Join(ds, " · ")
			if len(cmds) > 1 {
				r.Problem = "this key triggers " + fmt.Sprint(len(cmds)) + " commands"
			}
		}
	}
	return r
}

func (in *inputs) keySourceViews() []keySrcView {
	kf := in.mon.KeyFile()
	out := []keySrcView{}
	for i, src := range in.prof.Get().KeySources {
		v := keySrcView{Index: i, Kind: src.Kind, Name: src.Name, File: src.File, Imported: src.Imported, Counts: map[string]int{}}
		switch src.Kind {
		case "sioc":
			for _, si := range kbd.ParseSIOC(src.Text) {
				for _, e := range si.Events {
					v.Rows = append(v.Rows, rowFor(kf, fmt.Sprintf("Input %d%s", si.Input, siocState(e.State)), si.Comment, e.Key, e.Problem))
				}
			}
		case "pokeys":
			pk, err := kbd.ParsePKC([]byte(src.Text))
			if err != nil {
				v.Notes = append(v.Notes, err.Error())
				break
			}
			v.Notes = append(v.Notes, pk.Notes...)
			for _, p := range pk.Pins {
				for _, k := range p.Keys {
					v.Rows = append(v.Rows, rowFor(kf, fmt.Sprintf("Pin %d %s", p.Pin, k.When), p.Note, k.Key, ""))
				}
				if p.JoyButton > 0 {
					v.Rows = append(v.Rows, keySrcRow{Input: fmt.Sprintf("Pin %d", p.Pin), Comment: fmt.Sprintf("joystick button %d (seen as a game controller)", p.JoyButton)})
				}
			}
		}
		for _, r := range v.Rows {
			switch {
			case r.Problem != "":
				v.Counts["problem"]++
			case r.Callback != "":
				v.Counts["ok"]++
			}
		}
		out = append(out, v)
	}
	return out
}

func (in *inputs) apiKeySources(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{"sources": in.keySourceViews()})
}

// apiKeySourceImport stores a SIOC script (.txt) or a PoKeys file (.pkc).
func (in *inputs) apiKeySourceImport(w http.ResponseWriter, r *http.Request) {
	data, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
	if err != nil {
		httpErr(w, err)
		return
	}
	file := filepath.Base(r.URL.Query().Get("name"))
	src := profile.KeySource{File: file, Text: string(data), Imported: time.Now().UTC()}
	switch {
	case strings.EqualFold(filepath.Ext(file), ".pkc") || strings.Contains(string(data[:min(len(data), 4096)]), "<PinFunctions>"):
		pk, err := kbd.ParsePKC(data)
		if err != nil {
			httpErr(w, fmt.Errorf("not a PoKeys file: %v", err))
			return
		}
		src.Kind, src.Name = "pokeys", pk.Name
		if src.Name == "" {
			src.Name = fmt.Sprintf("%s #%d", pk.Type, pk.Serial)
		}
	case strings.Contains(string(data), "IOCARD_SW"):
		src.Kind, src.Name = "sioc", strings.TrimSuffix(file, filepath.Ext(file))
	default:
		httpErr(w, errors.New("not a SIOC script (no IOCARD_SW input) nor a PoKeys .pkc file"))
		return
	}
	err = in.prof.Update(func(p *profile.Profile) bool {
		for i, o := range p.KeySources {
			if o.Kind == src.Kind && o.File == src.File {
				p.KeySources[i] = src
				return true
			}
		}
		p.KeySources = append(p.KeySources, src)
		return true
	})
	if err != nil {
		httpErr(w, err)
		return
	}
	writeJSON(w, map[string]any{"ok": true, "kind": src.Kind, "name": src.Name})
}

func (in *inputs) apiKeySourceSet(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Index  int  `json:"index"`
		Delete bool `json:"delete"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&req); err != nil {
		httpErr(w, err)
		return
	}
	err := in.prof.Update(func(p *profile.Profile) bool {
		if !req.Delete || req.Index < 0 || req.Index >= len(p.KeySources) {
			return false
		}
		p.KeySources = append(p.KeySources[:req.Index], p.KeySources[req.Index+1:]...)
		return true
	})
	if err != nil {
		httpErr(w, err)
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}

// keyboardsView lists the keyboards seen (for the Inputs page).
func (in *inputs) keyboardsView() []map[string]any {
	var out []map[string]any
	for _, d := range in.keyboards() {
		name := d.Product
		if d.ID == hwinput.InjectedKeyboardID {
			name = "Keys sent by programs (SIOC/Lo_IOCP, scripts…)"
		}
		out = append(out, map[string]any{"id": d.ID, "name": name, "connected": d.Connected})
	}
	sort.Slice(out, func(i, j int) bool { return fmt.Sprint(out[i]["name"]) < fmt.Sprint(out[j]["name"]) })
	return out
}
