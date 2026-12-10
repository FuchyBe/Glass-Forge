package main

import (
	"encoding/json"
	"fmt"
	"glassforge/internal/dinput"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"glassforge/internal/axes"
	"glassforge/internal/bmscfg"
	"glassforge/internal/bmsdir"
	"glassforge/internal/devsort"
	"glassforge/internal/hwinput"
	"glassforge/internal/keyfile"
	"glassforge/internal/live"
	"glassforge/internal/logx"
	"glassforge/internal/profile"
)

// inputs runs the controller monitor: it reads every board (never
// exclusively), explains each event and streams it to the Inputs page.
type inputs struct {
	mu     sync.Mutex
	src    hwinput.Source
	sim    *hwinput.Sim // demo / tests only (-sim)
	err    string
	mon    *live.Monitor
	recent []live.Hit
	subs   map[chan []byte]bool
	prof   *profile.Store
	onHit  func(live.Hit) // learning
	watch  *axes.Watch
	amap   *axes.Mapping // axismapping.dat, nil when absent
	cfgDir string
	virt   *virtual
}

func newInputs(prof *profile.Store, sim bool) *inputs {
	in := &inputs{mon: live.New(live.Config{}), subs: map[chan []byte]bool{}, prof: prof, watch: axes.NewWatch(), virt: newVirtual(sim)}
	var err error
	if sim {
		in.sim = hwinput.NewSim()
		in.src = in.sim
	} else {
		in.src, err = hwinput.Open()
	}
	if err != nil {
		in.err = err.Error()
		log.Printf("input: %v", err)
		return in
	}
	in.refreshDevices()
	return in
}

// start reads the events. Call it after the first configure: the boards
// send their current state at once (latched switches), and those events
// need DeviceSorting and the key file to be explained.
func (in *inputs) start() {
	if in.src != nil && in.err == "" {
		go in.loop()
		go in.axisFrames()
	}
	in.virt.apply(in.prof.Get())
}

// configure loads the BMS side for the monitor: DeviceSorting, the two
// settings, the key file being checked.
func (in *inputs) configure(base, keyName string) {
	if !bmsdir.IsBMS(base) {
		return
	}
	cfgDir := bmsdir.ConfigDir(base)
	srt, _ := devsort.Read(filepath.Join(cfgDir, "DeviceSorting.txt"))
	c := bmscfg.Load(cfgDir)
	var kf *keyfile.File
	kp := bmsdir.DefaultKeyFile(base)
	if keyName != "" {
		kp = filepath.Join(cfgDir, filepath.Base(keyName))
	}
	if kp != "" {
		kf, _ = keyfile.ReadFile(kp)
	}
	am, err := axes.ReadMapping(filepath.Join(cfgDir, "axismapping.dat"))
	if err != nil {
		log.Printf("axes: %v", err)
	}
	in.mu.Lock()
	in.amap, in.cfgDir = am, cfgDir
	in.mu.Unlock()
	in.virt.setConfig(srt, c.Int("g_nButtonsPerDevice", 32), kf)
	in.mon.SetConfig(live.Config{Sorting: srt, ButtonsPerDev: c.Int("g_nButtonsPerDevice", 32), ShiftMagnitude: c.Int("g_nHotasPinkyShiftMagnitude", 256), Key: kf})
	if in.sim != nil && len(in.sim.Devices()) == 0 {
		in.plugSimFrom(srt, c.Int("g_nButtonsPerDevice", 32))
	}
}

// plugSimFrom creates one simulated board per DeviceSorting line (demo).
func (in *inputs) plugSimFrom(srt []devsort.Device, buttons int) {
	for i, d := range srt {
		vid, pid := d.VIDPID()
		var v, p uint16
		fmt.Sscanf(vid, "%04X", &v)
		fmt.Sscanf(pid, "%04X", &p)
		nax := 8
		if strings.Contains(strings.ToUpper(d.Name), "MFD") {
			nax = 0
		}
		id := fmt.Sprintf("sim%d", i)
		in.sim.Plug(hwinput.Device{ID: id, Path: fmt.Sprintf(`\\?\HID#VID_%04X&PID_%04X#7&sim&0&%04d#{x}`, v, p, i),
			VID: v, PID: p, Product: d.Name, Buttons: buttons, Axes: nax, Connected: true})
		for a := 0; a < nax; a++ {
			in.sim.SetAxis(id, a, hwinput.AxisMax/2)
		}
	}
	in.sim.Plug(hwinput.SimPoKeys57U()) // a keyboard-type board, for the demo
	in.refreshDevices()
}

// joys: the game controllers (keyboards are listed apart, see keyboards()).
func (in *inputs) joys() []hwinput.Device {
	var out []hwinput.Device
	for _, d := range in.src.Devices() {
		if !d.Keyboard {
			out = append(out, d)
		}
	}
	return out
}

// keyboards: the PC keyboard, keyboard-type boards (PoKeys…) and
// "keyboard:injected" (keys sent by software such as Lo_IOCP for SIOC).
func (in *inputs) keyboards() []hwinput.Device {
	var out []hwinput.Device
	for _, d := range in.src.Devices() {
		if d.Keyboard {
			out = append(out, d)
		}
	}
	return out
}

func (in *inputs) refreshDevices() {
	ds := in.joys()
	if in.sim == nil && os.Getenv("GLASSFORGE_NO_DINPUT") == "" { // escape hatch if DirectInput misbehaves on a PC
		if list, err := dinput.Enumerate(); err != nil {
			log.Printf("DirectInput: %v", err)
		} else {
			in.mon.SetInstances(list)
		}
	} else {
		in.mon.SetInstances(simInstances(ds))
	}
	in.mon.SetDevices(ds)
	in.virt.setDevices(ds)
	now := time.Now().UTC()
	in.prof.Update(func(p *profile.Profile) bool {
		ch := false
		for _, d := range ds {
			if d.Connected && p.SeeBoard(profile.Board{Identity: live.Identity(d), VID: d.VID, PID: d.PID, Product: d.Product, Serial: d.Serial, Buttons: d.Buttons}, now) {
				ch = true
			}
		}
		return ch
	})
}

func (in *inputs) loop() {
	defer logx.Crash("input loop", false)
	for e := range in.src.Events() {
		if e.Kind == hwinput.Connect || e.Kind == hwinput.Disconnect {
			in.refreshDevices()
			log.Printf("input: %s %s", e.Kind, e.DeviceID)
		}
		if e.Kind == hwinput.Disconnect {
			in.watch.Forget(e.DeviceID)
		}
		if e.Kind == hwinput.Key {
			if e.Value == 1 && hwinput.ModifierBit(e.Index) == 0 { // a key down (modifiers alone are not shown)
				h := in.keyHit(e)
				if in.onHit != nil {
					in.onHit(h)
				}
				in.publish(h)
			}
			continue
		}
		in.virt.feed(e)
		if e.Kind == hwinput.Axis {
			in.watch.Feed(e.DeviceID, e.Index, e.Value, e.Time)
			continue // sent by axisFrames, 20 times a second at most
		}
		h := in.mon.Explain(e)
		h.Pin = in.pinOfHit(h)
		logx.Debugf("input: %s %d=%d bms %d %d command(s)", h.Device, h.Index, h.Value, h.BMS, len(h.Commands))
		if in.onHit != nil {
			in.onHit(h)
		}
		in.publish(h)
	}
}

type deviceView struct {
	hwinput.Device
	Identity string     `json:"identity"`
	Label    string     `json:"label"`
	Slot     live.Slot  `json:"slot"`
	First    int        `json:"first"` // first BMS number (-1 when not in DeviceSorting)
	Pressed  []int      `json:"pressed"`
	Seen     *time.Time `json:"lastSeen,omitempty"`
	FreeJoy  string     `json:"freejoy,omitempty"` // FreeJoy file used for the pins
	Pins     []string   `json:"pins,omitempty"`    // per button, from the FreeJoy file
}

func (in *inputs) apiState(w http.ResponseWriter, r *http.Request, bpd int) {
	p := in.prof.Get()
	var devs []deviceView
	if in.src != nil {
		for _, d := range in.joys() {
			v := deviceView{Device: d, Identity: live.Identity(d), Slot: in.mon.SlotOf(d), First: -1, Pressed: []int{}}
			if b, ok := p.Board(v.Identity); ok {
				v.Label = b.Label
				t := b.LastSeen
				v.Seen = &t
			}
			if v.Slot.Index >= 0 {
				v.First = v.Slot.Index * bpd
			}
			if c := in.freejoyFor(v.Identity, d.VID, d.PID); c != nil {
				v.FreeJoy = c.Name
				for i := 0; i < d.Buttons; i++ {
					v.Pins = append(v.Pins, pinText(c, i))
				}
			}
			for i, on := range in.src.State(d.ID) {
				if on {
					v.Pressed = append(v.Pressed, i)
				}
			}
			devs = append(devs, v)
		}
	}
	// boards met before and not plugged now
	var away []profile.Board
	for _, b := range p.Boards {
		found := false
		for _, d := range devs {
			if d.Identity == b.Identity {
				found = true
			}
		}
		if !found {
			away = append(away, b)
		}
	}
	in.mu.Lock()
	recent := append([]live.Hit(nil), in.recent...)
	in.mu.Unlock()
	writeJSON(w, map[string]any{"error": in.err, "sim": in.sim != nil, "buttonsPerDevice": bpd,
		"devices": devs, "keyboards": in.keyboardsView(), "away": away, "issues": in.mon.Issues(), "recent": recent})
}

// apiStream: server-sent events, one "hit" per controller event.
func (in *inputs) apiStream(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	c := make(chan []byte, 64)
	in.mu.Lock()
	in.subs[c] = true
	in.mu.Unlock()
	defer func() {
		in.mu.Lock()
		delete(in.subs, c)
		in.mu.Unlock()
	}()
	fmt.Fprint(w, ": hello\n\n")
	fl.Flush()
	tick := time.NewTicker(15 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case b := <-c:
			fmt.Fprintf(w, "data: %s\n\n", b)
			fl.Flush()
		case <-tick.C:
			fmt.Fprint(w, ": ping\n\n")
			fl.Flush()
		}
	}
}

func (in *inputs) apiLabel(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Identity string `json:"identity"`
		Label    string `json:"label"`
	}
	if err := readJSON(w, r, &b); err != nil {
		httpErr(w, err)
		return
	}
	if len(b.Label) > 60 {
		b.Label = b.Label[:60]
	}
	if err := in.prof.Update(func(p *profile.Profile) bool { return p.SetBoardLabel(b.Identity, b.Label) }); err != nil {
		httpErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (in *inputs) apiClear(w http.ResponseWriter, r *http.Request) {
	in.mon.ClearIssues()
	in.mu.Lock()
	in.recent = nil
	in.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

// apiSim drives the simulated boards (-sim only): {"device","button","value"}
// or {"device","unplug":true} / {"device","plug":true}.
func (in *inputs) apiSim(w http.ResponseWriter, r *http.Request) {
	if in.sim == nil {
		http.NotFound(w, r)
		return
	}
	var b struct {
		Device       string `json:"device"`
		Button       int    `json:"button"`
		Value        int    `json:"value"`
		Unplug, Plug bool
		Axis         *int  `json:"axis"`
		Keys         []int `json:"keys"` // press these scan codes in order, then release them in reverse (demo of a keyboard board)
	}
	if err := readJSON(w, r, &b); err != nil {
		httpErr(w, err)
		return
	}
	switch {
	case len(b.Keys) > 0:
		for _, k := range b.Keys {
			in.sim.Key(b.Device, k, true)
		}
		for i := len(b.Keys) - 1; i >= 0; i-- {
			in.sim.Key(b.Device, b.Keys[i], false)
		}
	case b.Axis != nil:
		in.sim.SetAxis(b.Device, *b.Axis, b.Value)
	case b.Unplug:
		in.sim.Unplug(b.Device)
	case b.Plug:
		for _, d := range in.sim.Devices() {
			if d.ID == b.Device {
				d.Connected = true
				in.sim.Plug(d)
			}
		}
	case b.Value == 1:
		in.sim.Press(b.Device, b.Button)
	default:
		in.sim.Release(b.Device, b.Button)
	}
	w.WriteHeader(http.StatusNoContent)
}

// axisFrames streams the axes that moved, 20 times a second at most, as
// {"axes":[…]} on the same stream as the hits.
func (in *inputs) axisFrames() {
	defer logx.Crash("axis frames", false)
	t := time.NewTicker(50 * time.Millisecond)
	defer t.Stop()
	for range t.C {
		ch := in.watch.Changed()
		if len(ch) == 0 {
			continue
		}
		b, _ := json.Marshal(map[string]any{"axes": ch})
		in.mu.Lock()
		for c := range in.subs {
			select {
			case c <- b:
			default:
			}
		}
		in.mu.Unlock()
	}
}

type axisView struct {
	Index int    `json:"index"`
	Slot  int    `json:"slot"` // DirectInput slot, -1 beyond Slider 1
	Name  string `json:"name"` // X, Rx, Slider 0…
	BMS   []int  `json:"bms"`  // BMS axes (axes.Names) reading it
	// Same model plugged twice: BMS cannot tell the boards apart; the BMS
	// axes are given for each place the board may take (BMS device index).
	Cand   map[int][]int `json:"cand,omitempty"`
	Invert *bool         `json:"invert,omitempty"`
	Stat   axes.Stat     `json:"stat"`
}

type axisDevice struct {
	ID       string     `json:"id"`
	Product  string     `json:"product"`
	Label    string     `json:"label"`
	Slot     live.Slot  `json:"slot"`
	Launcher string     `json:"launcher,omitempty"` // Alternative Launcher file read for Invert
	Slots    []int      `json:"slots,omitempty"`    // all DeviceSorting places of this model, when ambiguous
	Axes     []axisView `json:"axes"`
}

// apiAxes lists the axes of the plugged boards and how BMS uses them (read
// from axismapping.dat and the launcher files; nothing is written).
func (in *inputs) apiAxes(w http.ResponseWriter, r *http.Request) {
	in.mu.Lock()
	am, dir := in.amap, in.cfgDir
	in.mu.Unlock()
	stats := map[string]axes.Stat{}
	for _, s := range in.watch.Get() {
		stats[fmt.Sprintf("%s|%d", s.Device, s.Index)] = s
	}
	p := in.prof.Get()
	out := []axisDevice{}
	if in.src != nil {
		for _, d := range in.joys() {
			if !d.Connected || d.Axes == 0 {
				continue
			}
			v := axisDevice{ID: d.ID, Product: d.Product, Slot: in.mon.SlotOf(d), Axes: []axisView{}}
			if b, ok := p.Board(live.Identity(d)); ok {
				v.Label = b.Label
			}
			if v.Slot.Ambiguous && !v.Slot.ByOrder {
				for i, sd := range in.sortingCopy() {
					vid, pid := sd.VIDPID()
					if vid == fmt.Sprintf("%04X", d.VID) && pid == fmt.Sprintf("%04X", d.PID) {
						v.Slots = append(v.Slots, i)
					}
				}
			}
			var lf *axes.Launcher
			if v.Slot.Index >= 0 && dir != "" {
				lf = axes.FindLauncher(dir, v.Slot.Name, v.Slot.Instance)
			}
			if lf != nil {
				v.Launcher = filepath.Base(lf.File)
			}
			for i := 0; i < d.Axes; i++ {
				av := axisView{Index: i, Slot: d.AxisSlot(i), BMS: []int{}}
				if av.Slot >= 0 {
					av.Name = hwinput.AxisSlotNames[av.Slot]
					if u := am.Uses(v.Slot.Index, av.Slot); u != nil {
						av.BMS = u
					}
					if len(v.Slots) > 1 {
						av.Cand = map[int][]int{}
						for _, si := range v.Slots {
							if u := am.Uses(si, av.Slot); u != nil {
								av.Cand[si] = u
							}
						}
						av.BMS = []int{}
						for _, u := range av.Cand {
							av.BMS = append(av.BMS, u...)
						}
					}
					if lf != nil {
						inv := lf.Invert[av.Slot]
						av.Invert = &inv
					}
				}
				st, ok := stats[fmt.Sprintf("%s|%d", d.ID, i)]
				if !ok {
					st = axes.Stat{Device: d.ID, Index: i, Value: -1, Issues: []string{}}
				}
				av.Stat = st
				v.Axes = append(v.Axes, av)
			}
			out = append(out, v)
		}
	}
	writeJSON(w, map[string]any{"devices": out, "names": axes.Names, "mapping": am != nil})
}

func (in *inputs) apiAxesReset(w http.ResponseWriter, r *http.Request) {
	in.watch.Reset()
	w.WriteHeader(http.StatusNoContent)
}

// simInstances plays DirectInput in demo mode: the boards in plug order,
// each with a made-up instance GUID.
func simInstances(ds []hwinput.Device) []dinput.Instance {
	var out []dinput.Instance
	for i, d := range ds {
		if !d.Connected {
			continue
		}
		out = append(out, dinput.Instance{
			GUID:    fmt.Sprintf("%08X-0000-11EF-8001-444553540000", 0x51000000+i),
			Product: fmt.Sprintf("%04X%04X-0000-0000-0000-504944564944", d.PID, d.VID),
			Name:    d.Product, Path: dinput.Norm(d.Path),
		})
	}
	return out
}

// publish sends an explained event to the pages (Live list, cockpit).
func (in *inputs) publish(h live.Hit) {
	b, _ := json.Marshal(h)
	in.mu.Lock()
	in.recent = append(in.recent, h)
	if len(in.recent) > 200 {
		in.recent = in.recent[len(in.recent)-200:]
	}
	for c := range in.subs {
		select {
		case c <- b:
		default: // slow page: skip
		}
	}
	in.mu.Unlock()
}
