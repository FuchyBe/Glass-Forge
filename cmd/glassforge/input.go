package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"path/filepath"
	"sync"
	"time"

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
}

func newInputs(prof *profile.Store, sim bool) *inputs {
	in := &inputs{mon: live.New(live.Config{}), subs: map[chan []byte]bool{}, prof: prof}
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
	}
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
		in.sim.Plug(hwinput.Device{ID: fmt.Sprintf("sim%d", i), Path: fmt.Sprintf(`\\?\HID#VID_%04X&PID_%04X#7&sim&0&%04d#{x}`, v, p, i),
			VID: v, PID: p, Product: d.Name, Buttons: buttons, Connected: true})
	}
	in.refreshDevices()
}

func (in *inputs) refreshDevices() {
	ds := in.src.Devices()
	in.mon.SetDevices(ds)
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
		if e.Kind == hwinput.Axis {
			continue // not shown yet
		}
		h := in.mon.Explain(e)
		logx.Debugf("input: %s %d=%d bms %d %d command(s)", h.Device, h.Index, h.Value, h.BMS, len(h.Commands))
		if in.onHit != nil {
			in.onHit(h)
		}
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
}

type deviceView struct {
	hwinput.Device
	Identity string     `json:"identity"`
	Label    string     `json:"label"`
	Slot     live.Slot  `json:"slot"`
	First    int        `json:"first"` // first BMS number (-1 when not in DeviceSorting)
	Pressed  []int      `json:"pressed"`
	Seen     *time.Time `json:"lastSeen,omitempty"`
}

func (in *inputs) apiState(w http.ResponseWriter, r *http.Request, bpd int) {
	p := in.prof.Get()
	var devs []deviceView
	if in.src != nil {
		for _, d := range in.src.Devices() {
			v := deviceView{Device: d, Identity: live.Identity(d), Slot: in.mon.SlotOf(d), First: -1, Pressed: []int{}}
			if b, ok := p.Board(v.Identity); ok {
				v.Label = b.Label
				t := b.LastSeen
				v.Seen = &t
			}
			if v.Slot.Index >= 0 {
				v.First = v.Slot.Index * bpd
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
		"devices": devs, "away": away, "issues": in.mon.Issues(), "recent": recent})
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
	}
	if err := readJSON(w, r, &b); err != nil {
		httpErr(w, err)
		return
	}
	switch {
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
