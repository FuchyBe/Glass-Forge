package main

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"glassforge/internal/avrflash"
	"glassforge/internal/bmsdata"
	"glassforge/internal/ledout"
	"glassforge/internal/logx"
	"glassforge/internal/profile"
	"glassforge/internal/serialport"
)

// LED outputs (module "outputs", phase 3): Arduino boards running the Glass
// Forge LED firmware light the cockpit lamps from BMS. Nothing is opened
// while the module is off; ports that do not answer HELLO are closed at
// once; the wiring and the lamp map are saved in the profile on Apply only.

const (
	outputsHz     = 20
	outputsRescan = 5 * time.Second // new ports (a board plugged in)
)

type flashJob struct {
	Port   string `json:"port"`
	Kind   string `json:"kind"`
	Phase  string `json:"phase"` // reset, write, verify, done, error
	Done   int    `json:"done"`
	Total  int    `json:"total"`
	Error  string `json:"error,omitempty"`
	Active bool   `json:"active"`
}

type outputs struct {
	sim bool
	// prov / timing: the serial ports (System, or a fake in -sim and tests).
	prov   serialport.Provider
	timing ledout.Timing
	// boards returns the saved boards (the profile).
	boards func() []profile.LedBoard
	// knownPorts / addPort: the ports where a Glass Forge board answered
	// before (settings "ledPorts"): the only ports opened automatically.
	knownPorts func() []string
	addPort    func(port string)

	mu    sync.Mutex
	on    bool
	mgr   *ledout.Manager
	src   bmsdata.Source
	stop  chan struct{}
	done  chan struct{}
	snap  bmsdata.Snapshot
	flash flashJob
	// flashFn writes the firmware (avrflash.Flash; faked in -sim).
	flashFn func(port, kind string, prog avrflash.Progress) (string, error)
	// simLeds: the LEDs of the virtual boards of -sim (GET /api/outputs).
	simLeds func() map[string][]bool
}

// simOutputs: one virtual LED board on COM3, an Arduino with another sketch
// on COM5 and a port held by another program on COM4, for the demo.
func simOutputs() (serialport.Provider, func(port, kind string, prog avrflash.Progress) (string, error), func() map[string][]bool) {
	f := &serialport.Fake{}
	var mu sync.Mutex
	virt := map[string]*ledout.FakeBoard{}
	b := ledout.NewFakeBoard(ledout.KindUno, 0x5EED00C0FFEE0017)
	b.Attach(f, "COM3")
	virt["5EED00C0FFEE0017"] = b
	other := ledout.NewFakeBoard(ledout.KindUno, 1)
	other.Silent = true
	other.Attach(f, "COM5")
	f.Add(serialport.Info{Name: "COM4", Device: `\Device\USBSER001`}, func(int) (serialport.Port, error) { return nil, serialport.ErrBusy })
	fl := func(port, kind string, prog avrflash.Progress) (string, error) {
		const n = 4864
		prog("reset", 0, n)
		time.Sleep(400 * time.Millisecond)
		for a := 0; a < n; a += 512 {
			prog("write", a, n)
			time.Sleep(60 * time.Millisecond)
		}
		for a := 0; a < n; a += 512 {
			prog("verify", a, n)
			time.Sleep(30 * time.Millisecond)
		}
		if port == "COM5" { // the demo "other sketch" becomes a Glass Forge board
			f.Remove("COM5")
			nb := ledout.NewFakeBoard(ledout.KindUno, 0x5EED00C0FFEE0042)
			nb.Attach(f, "COM5")
			mu.Lock()
			virt["5EED00C0FFEE0042"] = nb
			mu.Unlock()
		}
		prog("done", n, n)
		return "", nil
	}
	leds := func() map[string][]bool {
		mu.Lock()
		defer mu.Unlock()
		out := map[string][]bool{}
		for id, b := range virt {
			out[id] = b.Outputs()
		}
		return out
	}
	return f, fl, leds
}

func (o *outputs) apply(moduleOn bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.on = moduleOn
	if !moduleOn {
		o.shutdownLocked()
		return
	}
	if o.mgr != nil {
		return
	}
	if o.prov == nil {
		o.prov, o.timing, o.flashFn = serialport.System, ledout.DefaultTiming, nil
		if o.sim {
			o.prov, o.flashFn, o.simLeds = simOutputs()
		}
	}
	if o.timing == (ledout.Timing{}) {
		o.timing = ledout.DefaultTiming
	}
	if o.flashFn == nil {
		prov := o.prov
		o.flashFn = func(port, kind string, prog avrflash.Progress) (string, error) {
			hex, ok := ledout.Firmware(kind)
			if !ok {
				return "", fmt.Errorf("no firmware for %s", kind)
			}
			return avrflash.Flash(prov, port, kind, hex, avrflash.DefaultOptions, prog)
		}
	}
	o.mgr = ledout.NewManager(o.prov, o.timing)
	var known []string
	if o.knownPorts != nil {
		known = o.knownPorts()
	}
	if o.sim {
		known = append(known, "COM3") // the virtual board of the demo
	}
	o.mgr.SetKnown(known)
	o.mgr.OnBoard = o.addPort
	if o.sim {
		o.src = bmsdata.Sim()
	} else {
		o.src = bmsdata.Open(30)
	}
	o.stop, o.done = make(chan struct{}), make(chan struct{})
	go o.loop(o.mgr, o.src, o.stop, o.done)
	go func(m *ledout.Manager) {
		defer logx.Crash("outputs scan", false)
		m.Scan(false) // known board ports only: Find boards asks the others
	}(o.mgr)
	log.Printf("outputs: on")
}

func (o *outputs) shutdownLocked() {
	if o.mgr == nil {
		return
	}
	close(o.stop)
	done, mgr, src := o.done, o.mgr, o.src
	o.mgr, o.src, o.stop, o.done = nil, nil, nil, nil
	o.snap = bmsdata.Snapshot{}
	o.mu.Unlock()
	<-done
	mgr.Close()
	src.Close()
	o.mu.Lock()
	log.Printf("outputs: off")
}

func (o *outputs) shutdown() {
	o.mu.Lock()
	o.on = false
	o.shutdownLocked()
	o.mu.Unlock()
}

// running: Glass Forge must stay alive (lamps lit while flying).
func (o *outputs) running() bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.mgr != nil && len(o.mgr.Connected()) > 0
}

func (o *outputs) manager() *ledout.Manager {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.mgr
}

func (o *outputs) loop(m *ledout.Manager, src bmsdata.Source, stop, done chan struct{}) {
	defer close(done)
	defer logx.Crash("outputs loop", false)
	t := time.NewTicker(time.Second / outputsHz)
	defer t.Stop()
	lastScan := time.Now()
	for {
		select {
		case <-stop:
			return
		case now := <-t.C:
			snap := src.Get()
			o.mu.Lock()
			o.snap = snap
			o.mu.Unlock()
			conn := m.Connected()
			for _, b := range o.boards() {
				if _, ok := conn[b.Serial]; !ok {
					continue
				}
				cfg := ledConfig(b)
				m.Push(b.Serial, cfg, boardStates(b, cfg, snap, now))
			}
			if now.Sub(lastScan) >= outputsRescan && o.flashing() == "" {
				lastScan = now
				go m.Scan(false)
			}
		}
	}
}

func (o *outputs) flashing() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.flash.Active {
		return o.flash.Port
	}
	return ""
}

// ledConfig is the wiring of a saved board.
func ledConfig(b profile.LedBoard) ledout.Config {
	c := ledout.Config{MaxCount: b.MaxCount, MaxDIN: b.MaxDIN, MaxCLK: b.MaxCLK, MaxCS: b.MaxCS, Intensity: b.Intensity}
	for _, p := range b.Direct {
		c.Direct = append(c.Direct, ledout.Pin{Pin: p.Pin, Low: p.Low})
	}
	return c
}

// lampOn: the lamp as it looks now (blinking included); everything is dark
// when BMS is not running.
func lampOn(snap bmsdata.Snapshot, name string, now time.Time) bool {
	return snap.Running && snap.Flight.LampOn(name, now)
}

// boardStates is the state of every output of a board.
func boardStates(b profile.LedBoard, cfg ledout.Config, snap bmsdata.Snapshot, now time.Time) []bool {
	st := make([]bool, cfg.Outputs())
	for lamp, i := range b.Map {
		if i < 0 || i >= len(st) {
			continue
		}
		on := lampOn(snap, lamp, now)
		if b.Invert[lamp] && snap.Running && snap.Flight.Power {
			on = !on
		}
		st[i] = st[i] || on
	}
	return st
}

// ---- API ------------------------------------------------------------------

func (s *server) outputsOn() bool { return contains(s.prof.Get().Modules, "outputs") }

func (s *server) applyOutputs() {
	if s.outs.boards == nil {
		s.outs.boards = func() []profile.LedBoard { return s.prof.Get().Outputs }
		s.outs.knownPorts = func() []string {
			s.mu.Lock()
			defer s.mu.Unlock()
			return append([]string(nil), s.set.LedPorts...)
		}
		s.outs.addPort = func(port string) {
			s.mu.Lock()
			defer s.mu.Unlock()
			for _, p := range s.set.LedPorts {
				if p == port {
					return
				}
			}
			s.set.LedPorts = append(s.set.LedPorts, port)
			s.saveSettings()
		}
	}
	s.outs.apply(s.outputsOn())
}

type lampJSON struct {
	Name  string `json:"name"`
	Label string `json:"label"`
	Panel string `json:"panel"`
	Color string `json:"color"`
	On    bool   `json:"on"`
}

// apiOutputs: GET the state of the module, the ports, the saved boards and
// the lamps (live).
func (s *server) apiOutputs(w http.ResponseWriter, r *http.Request) {
	o := &s.outs
	o.mu.Lock()
	on, mgr, snap, fl, sim, simLeds := o.on, o.mgr, o.snap, o.flash, o.sim, o.simLeds
	o.mu.Unlock()
	now := time.Now()
	lamps := []lampJSON{}
	for _, l := range bmsdata.LightNames() {
		lamps = append(lamps, lampJSON{l.Name, l.Label, l.Panel, l.Color, lampOn(snap, l.Name, now)})
	}
	out := map[string]any{"module": on, "sim": sim, "bms": snap.Running, "power": snap.Flight.Power, "lamps": lamps,
		"boards": s.prof.Get().Outputs, "flash": fl, "firmware": ledout.FirmwareVersion,
		"kinds": []map[string]string{{"id": "uno", "name": ledout.KindLabel("uno")}, {"id": "nano-old", "name": ledout.KindLabel("nano-old")}, {"id": "mega2560", "name": ledout.KindLabel("mega2560")}, {"id": "promicro", "name": ledout.KindLabel("promicro")}}}
	if simLeds != nil {
		out["simLeds"] = simLeds()
	}
	if mgr != nil {
		out["ports"] = mgr.Ports()
		out["scanning"] = mgr.Scanning()
	} else {
		out["ports"] = []ledout.PortState{}
	}
	writeJSON(w, out)
}

func (s *server) outMgr(w http.ResponseWriter) *ledout.Manager {
	m := s.outs.manager()
	if m == nil {
		httpErr(w, errors.New("the LED outputs module is off"))
	}
	return m
}

// apiOutputsScan: POST asks every port again (a full scan).
func (s *server) apiOutputsScan(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		httpErr(w, errors.New("POST only"))
		return
	}
	m := s.outMgr(w)
	if m == nil {
		return
	}
	if p := s.outs.flashing(); p != "" {
		httpErr(w, errors.New("a board is being flashed on "+p))
		return
	}
	go m.Scan(true)
	writeJSON(w, map[string]bool{"ok": true})
}

// checkLedBoard validates a board sent by the page.
func checkLedBoard(b *profile.LedBoard, hello *ledout.Hello) error {
	b.Serial = strings.ToUpper(strings.TrimSpace(b.Serial))
	if len(b.Serial) != 16 || strings.Trim(b.Serial, "0123456789ABCDEF") != "" {
		return errors.New("bad board id")
	}
	if len(b.Name) > 80 {
		b.Name = b.Name[:80]
	}
	cfg := ledConfig(*b)
	h := ledout.Hello{Kind: kindNum(b.Kind)}
	if hello != nil {
		h = *hello
	} else {
		switch b.Kind {
		case "uno":
			h.DigitalPin, h.MaxDirect = 20, 18
		case "mega2560":
			h.DigitalPin, h.MaxDirect = 70, 68
		case "promicro":
			h.DigitalPin, h.MaxDirect = 31, 30
		}
	}
	if err := cfg.Check(h); err != nil {
		return err
	}
	n := cfg.Outputs()
	for lamp, i := range b.Map {
		if i < 0 || i >= n {
			delete(b.Map, lamp) // the wiring shrank
		}
	}
	for lamp, v := range b.Invert {
		if _, ok := b.Map[lamp]; !ok || !v {
			delete(b.Invert, lamp)
		}
	}
	panels := map[string]bool{}
	for _, l := range bmsdata.LightNames() {
		panels[l.Panel] = true
	}
	var ps []string
	for _, p := range b.Panels {
		if panels[p] && !contains(ps, p) {
			ps = append(ps, p)
		}
	}
	b.Panels = ps
	return nil
}

func kindNum(k string) int {
	switch k {
	case "uno", "nano-old":
		return ledout.KindUno
	case "mega2560":
		return ledout.KindMega
	case "promicro":
		return ledout.KindProMicro
	}
	return 0
}

func (o *outputs) helloOf(serial string) *ledout.Hello {
	m := o.manager()
	if m == nil {
		return nil
	}
	if h, ok := m.Connected()[serial]; ok {
		return &h
	}
	return nil
}

// apiOutputsApply: POST {"board": {...}} saves a board (wiring, map) in the
// profile; {"forget": "<serial>"} removes one.
func (s *server) apiOutputsApply(w http.ResponseWriter, r *http.Request) {
	var q struct {
		Board  *profile.LedBoard `json:"board"`
		Forget string            `json:"forget"`
	}
	if err := readJSON(w, r, &q); err != nil {
		httpErr(w, err)
		return
	}
	var err error
	switch {
	case q.Forget != "":
		err = s.prof.Update(func(p *profile.Profile) bool { return p.ForgetLedBoard(q.Forget) })
	case q.Board != nil:
		b := *q.Board
		if err = checkLedBoard(&b, s.outs.helloOf(strings.ToUpper(b.Serial))); err == nil {
			err = s.prof.Update(func(p *profile.Profile) bool { p.SetLedBoard(b); return true })
		}
	default:
		err = errors.New("nothing to apply")
	}
	if err != nil {
		httpErr(w, err)
		return
	}
	writeJSON(w, map[string]any{"ok": true, "boards": s.prof.Get().Outputs})
}

// apiOutputsTest: POST {"board": {...draft...}, "index": i, "ms": 1000}
// lights output i of the draft wiring (-1 all on, -2 all off) without
// saving anything.
func (s *server) apiOutputsTest(w http.ResponseWriter, r *http.Request) {
	var q struct {
		Board profile.LedBoard `json:"board"`
		Index int              `json:"index"`
		MS    int              `json:"ms"`
	}
	if err := readJSON(w, r, &q); err != nil {
		httpErr(w, err)
		return
	}
	m := s.outMgr(w)
	if m == nil {
		return
	}
	b := q.Board
	if err := checkLedBoard(&b, s.outs.helloOf(strings.ToUpper(b.Serial))); err != nil {
		httpErr(w, err)
		return
	}
	if q.MS <= 0 || q.MS > 10000 {
		q.MS = 1000
	}
	i := q.Index
	switch i {
	case -1:
		i = ledout.TestAllOn
	case -2:
		i = ledout.TestAllOff
	}
	if err := m.Test(b.Serial, ledConfig(b), i, time.Duration(q.MS)*time.Millisecond); err != nil {
		httpErr(w, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// apiOutputsNewID: POST {"port": "COM5"} gives the board a new random id
// (two boards with the same id).
func (s *server) apiOutputsNewID(w http.ResponseWriter, r *http.Request) {
	var q struct {
		Port string `json:"port"`
	}
	if err := readJSON(w, r, &q); err != nil {
		httpErr(w, err)
		return
	}
	m := s.outMgr(w)
	if m == nil {
		return
	}
	if err := m.NewID(q.Port); err != nil {
		httpErr(w, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// apiOutputsFlash: POST {"port": "COM5", "kind": "uno"} writes the Glass
// Forge LED firmware into the board (the page asked for confirmation).
// Progress in GET /api/outputs ("flash").
func (s *server) apiOutputsFlash(w http.ResponseWriter, r *http.Request) {
	var q struct {
		Port string `json:"port"`
		Kind string `json:"kind"`
	}
	if err := readJSON(w, r, &q); err != nil {
		httpErr(w, err)
		return
	}
	if _, ok := avrflash.Targets[q.Kind]; !ok {
		httpErr(w, fmt.Errorf("unknown board %q", q.Kind))
		return
	}
	m := s.outMgr(w)
	if m == nil {
		return
	}
	known := false
	for _, p := range m.Ports() {
		if p.Name == q.Port && p.Status != ledout.StatusBusy && p.Status != ledout.StatusBluetooth && p.Status != ledout.StatusIdle {
			known = true
		}
	}
	if !known {
		httpErr(w, fmt.Errorf("%s cannot be flashed (unknown, not asked yet: click Find boards, in use by another program, or Bluetooth)", q.Port))
		return
	}
	o := &s.outs
	o.mu.Lock()
	if o.flash.Active {
		o.mu.Unlock()
		httpErr(w, errors.New("a board is being flashed"))
		return
	}
	o.flash = flashJob{Port: q.Port, Kind: q.Kind, Phase: "reset", Active: true}
	fn := o.flashFn
	o.mu.Unlock()
	m.Release(q.Port)
	go func() {
		defer logx.Crash("outputs flash", false)
		log.Printf("outputs: flashing %s (%s)", q.Port, q.Kind)
		bport, err := fn(q.Port, q.Kind, func(phase string, done, total int) {
			o.mu.Lock()
			o.flash.Phase, o.flash.Done, o.flash.Total = phase, done, total
			o.mu.Unlock()
		})
		o.mu.Lock()
		o.flash.Active = false
		if err != nil {
			o.flash.Phase, o.flash.Error = "error", err.Error()
			log.Printf("outputs: flash %s: %v", q.Port, err)
		} else {
			o.flash.Phase = "done"
			log.Printf("outputs: flash %s done", q.Port)
		}
		o.mu.Unlock()
		m.Resume(q.Port, err)
		if bport != "" {
			m.Resume(bport, nil)
		}
		time.Sleep(1500 * time.Millisecond) // the new firmware starts
		m.Scan(false)
	}()
	writeJSON(w, map[string]bool{"ok": true})
}
