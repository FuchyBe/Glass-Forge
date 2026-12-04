package main

import (
	"fmt"
	"io"
	"log"
	"net/http"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"unicode"

	"glassforge/internal/devsort"
	"glassforge/internal/hwinput"
	"glassforge/internal/keyfile"
	"glassforge/internal/live"
	"glassforge/internal/profile"
	"glassforge/internal/virt"
	"glassforge/internal/vout"
)

// vJoy's own USB ids: its devices are outputs of the virtual controls, never
// inputs of them.
const vjoyVID, vjoyPID = 0x1234, 0xBEAD

func isVJoy(d hwinput.Device) bool { return d.VID == vjoyVID && d.PID == vjoyPID }

// virtual runs the virtual controls of the profile.
type virtual struct {
	mu      sync.Mutex
	out     vout.Out
	eng     *virt.Engine
	ids     map[string]string // hwinput device id -> board identity (physical boards only)
	pending *pendingImport

	// for the "no command in the key file" check
	srt []devsort.Device
	bpd int
	kf  *keyfile.File
}

type pendingImport struct {
	File   string            `json:"file"`
	Import *virt.Import      `json:"import"`
	Assign map[string]string `json:"assign"` // Gremlin GUID -> board identity ("-" = skip)
}

func newVirtual(sim bool) *virtual {
	v := &virtual{ids: map[string]string{}}
	if sim {
		v.out = vout.NewSim()
	} else {
		v.out = vout.New()
	}
	v.eng = virt.New(v.out, func(s string) { log.Print(s) })
	return v
}

// apply starts, reloads or stops the rules from the profile.
func (v *virtual) apply(p profile.Profile) {
	v.mu.Lock()
	defer v.mu.Unlock()
	cfg := p.Virtual
	if cfg == nil || !cfg.Enabled {
		v.eng.SetRules(nil)
		if v.out.Status().State == "own" {
			v.out.Close()
		}
		return
	}
	dev := max(cfg.VJoy, 1)
	if st := v.out.Status(); st.State != "own" || st.Device != dev {
		if st.State == "own" {
			v.out.Close()
		}
		st = v.out.Open(dev)
		log.Printf("virtual controls: vJoy %d %s %s", dev, st.State, st.Error)
	}
	v.eng.SetRules(cfg.Rules)
}

// setDevices updates the device id -> board identity map.
func (v *virtual) setDevices(ds []hwinput.Device) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.ids = map[string]string{}
	for _, d := range ds {
		if !isVJoy(d) {
			v.ids[d.ID] = live.Identity(d)
		}
	}
}

func (v *virtual) setConfig(srt []devsort.Device, bpd int, kf *keyfile.File) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.srt, v.bpd, v.kf = srt, bpd, kf
}

// feed passes a physical event to the rules.
func (v *virtual) feed(e hwinput.Event) {
	v.mu.Lock()
	b, ok := v.ids[e.DeviceID]
	v.mu.Unlock()
	if !ok {
		return
	}
	switch e.Kind {
	case hwinput.Button:
		v.eng.Button(b, e.Index, e.Value != 0, e.Time)
	case hwinput.Axis:
		v.eng.Axis(b, e.Index, e.Value, e.Time)
	}
}

func norm(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

type vBoard struct {
	ID        string `json:"id"` // hwinput device id (connected only)
	Identity  string `json:"identity"`
	Label     string `json:"label"`
	Product   string `json:"product"`
	Connected bool   `json:"connected"`
	Instance  string `json:"instance,omitempty"` // DirectInput instance GUID
}

type vRule struct {
	virt.Rule
	Active bool   `json:"active"`
	Where  string `json:"where"` // board name
}

type vUnbound struct {
	Button int      `json:"button"` // vJoy button
	BMS    int      `json:"bms"`
	Rules  []string `json:"rules"`
}

func (in *inputs) boardsForVirtual() []vBoard {
	p := in.prof.Get()
	var out []vBoard
	seen := map[string]bool{}
	if in.src != nil {
		for _, d := range in.src.Devices() {
			if isVJoy(d) || !d.Connected {
				continue
			}
			id := live.Identity(d)
			b := vBoard{ID: d.ID, Identity: id, Product: d.Product, Connected: true, Instance: in.mon.SlotOf(d).Instance}
			if pb, ok := p.Board(id); ok {
				b.Label = pb.Label
			}
			seen[id] = true
			out = append(out, b)
		}
	}
	for _, pb := range p.Boards {
		if !seen[pb.Identity] && !(pb.VID == vjoyVID && pb.PID == vjoyPID) {
			out = append(out, vBoard{Identity: pb.Identity, Label: pb.Label, Product: pb.Product})
		}
	}
	return out
}

func (in *inputs) apiVirtual(w http.ResponseWriter, r *http.Request) {
	v := in.virt
	p := in.prof.Get()
	cfg := p.Virtual
	if cfg == nil {
		cfg = &profile.Virtual{VJoy: 1}
	}
	boards := in.boardsForVirtual()
	name := map[string]string{}
	for _, b := range boards {
		n := b.Label
		if n == "" {
			n = b.Product
		}
		name[b.Identity] = n
	}
	act := v.eng.Active()
	rules := []vRule{}
	for _, ru := range cfg.Rules {
		rules = append(rules, vRule{Rule: ru, Active: act[ru.ID], Where: name[ru.Board]})
	}
	v.mu.Lock()
	pend := v.pending
	unb := v.unboundLocked(cfg.Rules)
	v.mu.Unlock()
	var simLog []string
	if sim, ok := v.out.(*vout.Sim); ok && r.URL.Query().Get("simlog") != "" {
		simLog = sim.Snapshot() // demo mode only: what would have been sent
	}
	writeJSON(w, map[string]any{
		"simLog":  simLog,
		"enabled": cfg.Enabled, "vjoy": max(cfg.VJoy, 1), "source": cfg.Source,
		"status": v.out.Status(), "rules": rules, "boards": boards,
		"pending": pend, "unbound": unb, "vjoyInSorting": v.vjoySlotLocked() >= 0,
	})
}

func (v *virtual) vjoySlotLocked() int {
	for i, d := range v.srt {
		if vid, pid := d.VIDPID(); vid == "1234" && pid == "BEAD" {
			return i
		}
	}
	return -1
}

// unboundLocked lists the vJoy buttons sent by the rules that no line of the
// key file reads.
func (v *virtual) unboundLocked(rules []virt.Rule) []vUnbound {
	slot := v.vjoySlotLocked()
	if slot < 0 || v.kf == nil || v.bpd <= 0 {
		return []vUnbound{}
	}
	bound := map[int]bool{}
	for _, l := range v.kf.Lines {
		if l.Kind == keyfile.DX {
			bound[l.Button] = true
		}
	}
	by := map[int][]string{}
	add := func(o virt.Output, n string) {
		if o.Button > 0 && !bound[slot*v.bpd+o.Button-1] {
			if !contains(by[o.Button], n) {
				by[o.Button] = append(by[o.Button], n)
			}
		}
	}
	for _, r := range rules {
		n := r.Name
		if n == "" {
			n = fmt.Sprintf("%s %d", r.Input, r.Index+1)
		}
		add(r.Out, n)
		for _, o := range append(append([]virt.Output{}, r.Short...), r.Long...) {
			add(o, n)
		}
	}
	out := []vUnbound{}
	for b, ns := range by {
		out = append(out, vUnbound{Button: b, BMS: slot*v.bpd + b - 1, Rules: ns})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Button < out[j].Button })
	return out
}

// apiVirtualImport reads a Joystick Gremlin profile (body = the .xml) and
// guesses which board each of its devices is (same product name, only one).
func (in *inputs) apiVirtualImport(w http.ResponseWriter, r *http.Request) {
	data, err := io.ReadAll(io.LimitReader(r.Body, 8<<20))
	if err != nil {
		httpErr(w, err)
		return
	}
	im, err := virt.ParseGremlin(data)
	if err != nil {
		httpErr(w, err)
		return
	}
	boards := in.boardsForVirtual()
	pi := &pendingImport{File: filepath.Base(r.URL.Query().Get("name")), Import: im, Assign: map[string]string{}}
	taken := map[string]bool{}
	for _, d := range im.Devices { // Gremlin keys devices by DirectInput instance GUID
		for _, b := range boards {
			if b.Connected && b.Instance != "" && strings.EqualFold(b.Instance, d.GUID) && !taken[b.Identity] {
				pi.Assign[d.GUID] = b.Identity
				taken[b.Identity] = true
			}
		}
	}
	for _, d := range im.Devices {
		if pi.Assign[d.GUID] != "" {
			continue
		}
		var c []string
		for _, b := range boards {
			if b.Connected && norm(b.Product) == norm(d.Name) {
				c = append(c, b.Identity)
			}
		}
		same := 0
		for _, o := range im.Devices {
			if norm(o.Name) == norm(d.Name) {
				same++
			}
		}
		if len(c) == 1 && same == 1 && !taken[c[0]] {
			pi.Assign[d.GUID] = c[0]
			taken[c[0]] = true
		}
	}
	in.virt.mu.Lock()
	in.virt.pending = pi
	in.virt.mu.Unlock()
	writeJSON(w, pi)
}

func (in *inputs) apiVirtualAssign(w http.ResponseWriter, r *http.Request) {
	var b struct{ GUID, Board string }
	if err := readJSON(w, r, &b); err != nil {
		httpErr(w, err)
		return
	}
	v := in.virt
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.pending == nil {
		httpErr(w, fmt.Errorf("no import in progress"))
		return
	}
	for g, id := range v.pending.Assign { // one board, one Gremlin device
		if id == b.Board && g != b.GUID && b.Board != "-" {
			delete(v.pending.Assign, g)
		}
	}
	if b.Board == "" {
		delete(v.pending.Assign, b.GUID)
	} else {
		v.pending.Assign[b.GUID] = b.Board
	}
	w.WriteHeader(http.StatusNoContent)
}

// apiVirtualApply replaces the rules of the profile by the import (devices
// marked "-" are left out). The rules do not run until enabled.
func (in *inputs) apiVirtualApply(w http.ResponseWriter, r *http.Request) {
	v := in.virt
	v.mu.Lock()
	pi := v.pending
	if pi == nil {
		v.mu.Unlock()
		httpErr(w, fmt.Errorf("no import in progress"))
		return
	}
	for _, d := range pi.Import.Devices {
		if pi.Assign[d.GUID] == "" {
			v.mu.Unlock()
			httpErr(w, fmt.Errorf("say which board is %q (%s), or skip it", d.Label, d.Name))
			return
		}
	}
	var rules []virt.Rule
	for _, ru := range pi.Import.Rules {
		id := pi.Assign[strings.TrimPrefix(ru.Board, "gremlin:")]
		if id == "" || id == "-" {
			continue
		}
		ru.Board = id
		rules = append(rules, ru)
	}
	dev := 1
	if len(pi.Import.VJoy) > 0 {
		dev = pi.Import.VJoy[0]
	}
	v.pending = nil
	v.mu.Unlock()
	err := in.prof.Update(func(p *profile.Profile) bool {
		en := p.Virtual != nil && p.Virtual.Enabled
		p.Virtual = &profile.Virtual{Enabled: en, VJoy: dev, Rules: rules, Source: pi.File}
		return true
	})
	if err != nil {
		httpErr(w, err)
		return
	}
	log.Printf("virtual controls: %d rules imported from %s", len(rules), pi.File)
	v.apply(in.prof.Get())
	w.WriteHeader(http.StatusNoContent)
}

func (in *inputs) apiVirtualCancel(w http.ResponseWriter, r *http.Request) {
	in.virt.mu.Lock()
	in.virt.pending = nil
	in.virt.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

// apiVirtualSet turns the rules on or off, picks the vJoy device, deletes a
// rule or all of them.
func (in *inputs) apiVirtualSet(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Enabled *bool    `json:"enabled"`
		VJoy    int      `json:"vjoy"`
		Delete  []string `json:"delete"`
		Clear   bool     `json:"clear"`
	}
	if err := readJSON(w, r, &b); err != nil {
		httpErr(w, err)
		return
	}
	err := in.prof.Update(func(p *profile.Profile) bool {
		if p.Virtual == nil {
			p.Virtual = &profile.Virtual{VJoy: 1}
		}
		c := p.Virtual
		if b.Enabled != nil {
			c.Enabled = *b.Enabled
		}
		if b.VJoy >= 1 && b.VJoy <= 16 {
			c.VJoy = b.VJoy
		}
		if b.Clear {
			c.Rules, c.Source, c.Enabled = nil, "", false
		}
		if len(b.Delete) > 0 {
			var keep []virt.Rule
			for _, ru := range c.Rules {
				if !contains(b.Delete, ru.ID) {
					keep = append(keep, ru)
				}
			}
			c.Rules = keep
		}
		return true
	})
	if err != nil {
		httpErr(w, err)
		return
	}
	in.virt.apply(in.prof.Get())
	w.WriteHeader(http.StatusNoContent)
}

// running: rules are enabled and vJoy or the keyboard is being driven.
func (v *virtual) running() bool {
	return v.out.Status().State == "own"
}

// shutdown releases every virtual button (quit).
func (v *virtual) shutdown() {
	v.eng.Stop()
	v.out.Close()
}

// sortingCopy returns DeviceSorting.txt as last read.
func (in *inputs) sortingCopy() []devsort.Device {
	in.virt.mu.Lock()
	defer in.virt.mu.Unlock()
	return append([]devsort.Device(nil), in.virt.srt...)
}
