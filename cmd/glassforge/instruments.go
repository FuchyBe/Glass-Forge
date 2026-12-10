package main

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"log"
	"net/http"
	"strconv"
	"sync"
	"time"

	"glassforge/internal/bmsdata"
	"glassforge/internal/gauges"
	"glassforge/internal/overlay"
	"glassforge/internal/rwr"
)

// InstWin is the window of one instrument (per PC: settings). Each
// instrument has its own window, on the monitor of the builder's choice
// (often a small LCD behind a panel of the cockpit).
type InstWin struct {
	On     bool    `json:"on"`
	X      int     `json:"x"`
	Y      int     `json:"y"`
	W      int     `json:"w"`
	H      int     `json:"h"`
	Bright float64 `json:"bright"`
}

// RWRWin is the RWR window of alpha.10 and alpha.11 (settings "rwr"); read
// once and moved to Instruments["rwr"].
type RWRWin struct {
	On     bool    `json:"on"`
	X      int     `json:"x"`
	Y      int     `json:"y"`
	Size   int     `json:"size"`
	Bright float64 `json:"bright"`
}

func (c InstWin) norm() InstWin {
	if c.W < 64 {
		c.W = 400
	}
	if c.H < 64 {
		c.H = c.W
	}
	if c.W > 3000 {
		c.W = 3000
	}
	if c.H > 3000 {
		c.H = 3000
	}
	if c.Bright <= 0 || c.Bright > 1 {
		c.Bright = 1
	}
	return c
}

func (c InstWin) rect() image.Rectangle { return image.Rect(c.X, c.Y, c.X+c.W, c.Y+c.H) }

// instKind is one instrument Glass Forge can draw.
type instKind struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// instKinds: the RWR first, then the gauges.
func instKinds() []instKind {
	out := []instKind{{"rwr", "RWR"}}
	for _, k := range gauges.Kinds() {
		out = append(out, instKind{k.ID, k.Name})
	}
	return out
}

func knownInst(id string) bool {
	for _, k := range instKinds() {
		if k.ID == id {
			return true
		}
	}
	return false
}

// drawInst draws instrument id from a snapshot.
func drawInst(dst *image.RGBA, id string, snap bmsdata.Snapshot, now time.Time, bright float64) {
	if id == "rwr" {
		r := snap.RWR
		if !snap.Running {
			r = bmsdata.RWR{} // BMS not running: dark scope
		}
		rwr.Draw(dst, r, now, rwr.Options{Style: "f16", Brightness: bright})
		return
	}
	f := snap.Flight
	if !snap.Running {
		f = bmsdata.Flight{} // BMS not running: gauges at rest
	}
	gauges.Draw(dst, id, f, now, gauges.Options{Brightness: bright, Style: "vector"})
}

// instWindow is one open window and its two frames (one drawn while the
// other is shown).
type instWindow struct {
	win *overlay.Window
	buf [2]*image.RGBA
	k   int
}

// instruments draws the instruments from BMS shared memory, 30 times a
// second, each into its own window that never takes the focus from BMS.
// Read only.
type instruments struct {
	sim bool

	mu     sync.Mutex
	on     bool // module turned on
	cfg    map[string]InstWin
	src    bmsdata.Source
	wins   map[string]*instWindow
	errs   map[string]string
	snap   bmsdata.Snapshot
	stop   chan struct{}
	frames int // frames drawn since start (for the tests)
}

func (in *instruments) apply(moduleOn bool, cfg map[string]InstWin) {
	in.mu.Lock()
	defer in.mu.Unlock()
	in.on = moduleOn
	in.cfg = map[string]InstWin{}
	for id, c := range cfg {
		in.cfg[id] = c.norm()
	}
	if !moduleOn {
		in.shutdownLocked()
		return
	}
	if in.wins == nil {
		in.wins, in.errs = map[string]*instWindow{}, map[string]string{}
	}
	if in.src == nil {
		if in.sim {
			in.src = bmsdata.Sim()
		} else {
			in.src = bmsdata.Open(30)
		}
		in.stop = make(chan struct{})
		go in.loop(in.stop)
	}
	for id, w := range in.wins { // closed or removed
		if c, ok := in.cfg[id]; !ok || !c.On {
			w.win.Close()
			delete(in.wins, id)
		}
	}
	for _, k := range instKinds() {
		c, ok := in.cfg[k.ID]
		if !ok || !c.On {
			delete(in.errs, k.ID)
			continue
		}
		if w := in.wins[k.ID]; w != nil {
			w.win.Move(c.rect())
			continue
		}
		win, err := overlay.New("Glass Forge "+k.Name, c.rect())
		if err != nil {
			in.errs[k.ID] = err.Error()
			log.Printf("instrument window %s: %v", k.ID, err)
			continue
		}
		in.wins[k.ID] = &instWindow{win: win}
		delete(in.errs, k.ID)
		log.Printf("instrument window %s at %v", k.ID, c.rect())
	}
}

func (in *instruments) shutdownLocked() {
	for id, w := range in.wins {
		w.win.Close()
		delete(in.wins, id)
	}
	if in.stop != nil {
		close(in.stop)
		in.stop = nil
	}
	if in.src != nil {
		in.src.Close()
		in.src = nil
	}
	in.snap = bmsdata.Snapshot{}
}

func (in *instruments) shutdown() {
	in.mu.Lock()
	in.shutdownLocked()
	in.mu.Unlock()
}

// running: at least one instrument window is shown (Glass Forge must stay
// alive).
func (in *instruments) running() bool {
	in.mu.Lock()
	defer in.mu.Unlock()
	return len(in.wins) > 0
}

func (in *instruments) loop(stop chan struct{}) {
	t := time.NewTicker(time.Second / 30)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case now := <-t.C:
			in.mu.Lock()
			src := in.src
			if src == nil {
				in.mu.Unlock()
				return
			}
			type job struct {
				id string
				w  *instWindow
				c  InstWin
			}
			jobs := make([]job, 0, len(in.wins))
			for id, w := range in.wins {
				jobs = append(jobs, job{id, w, in.cfg[id]})
			}
			in.mu.Unlock()

			snap := src.Get()
			for _, j := range jobs {
				w := j.w
				w.k ^= 1
				b := w.buf[w.k]
				if b == nil || b.Rect.Dx() != j.c.W || b.Rect.Dy() != j.c.H {
					b = image.NewRGBA(image.Rect(0, 0, j.c.W, j.c.H))
					w.buf[w.k] = b
				}
				drawInst(b, j.id, snap, now, j.c.Bright)
				w.win.Show(b)
			}

			in.mu.Lock()
			if in.src == src { // not stopped meanwhile
				in.snap = snap
				in.frames++
			}
			in.mu.Unlock()
		}
	}
}

func (s *server) instrumentsOn() bool { return contains(s.prof.Get().Modules, "instruments") }

// instConfig returns the instrument windows of the settings, moving the
// RWR window of alpha.10/11 to Instruments["rwr"] the first time. Called
// with s.mu held.
func (s *server) instConfigLocked() map[string]InstWin {
	if s.set.Instruments == nil {
		s.set.Instruments = map[string]InstWin{}
		if old := s.set.RWR; old != nil && old.Size > 0 {
			s.set.Instruments["rwr"] = InstWin{On: old.On, X: old.X, Y: old.Y, W: old.Size, H: old.Size, Bright: old.Bright}.norm()
		}
		s.set.RWR = nil
		s.saveSettings()
	}
	out := make(map[string]InstWin, len(s.set.Instruments))
	for id, c := range s.set.Instruments {
		out[id] = c
	}
	return out
}

func (s *server) applyInstruments() {
	s.mu.Lock()
	cfg := s.instConfigLocked()
	s.mu.Unlock()
	s.inst.apply(s.instrumentsOn(), cfg)
}

// apiInstruments: GET the state; POST {"id": "adi", "win": {...}} sets one
// window, POST {"id": "adi", "remove": true} forgets it.
func (s *server) apiInstruments(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		var q struct {
			ID     string  `json:"id"`
			Win    InstWin `json:"win"`
			Remove bool    `json:"remove"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&q); err != nil {
			httpErr(w, err)
			return
		}
		if !knownInst(q.ID) {
			http.Error(w, "unknown instrument "+q.ID, http.StatusBadRequest)
			return
		}
		s.mu.Lock()
		s.instConfigLocked()
		if q.Remove {
			delete(s.set.Instruments, q.ID)
		} else {
			s.set.Instruments[q.ID] = q.Win.norm()
		}
		s.saveSettings()
		s.mu.Unlock()
		s.applyInstruments()
	}
	s.mu.Lock()
	cfg := s.instConfigLocked()
	s.mu.Unlock()
	in := &s.inst
	in.mu.Lock()
	shown := map[string]bool{}
	for id := range in.wins {
		shown[id] = true
	}
	errs := map[string]string{}
	for id, e := range in.errs {
		errs[id] = e
	}
	snap := in.snap
	out := map[string]any{"module": in.on, "kinds": instKinds(), "windows": cfg, "shown": shown, "errors": errs,
		"bms": snap.Running, "power": snap.Flight.Power, "rwrPower": snap.RWR.Power, "contacts": len(snap.RWR.Contacts), "sim": in.sim}
	in.mu.Unlock()
	out["monitors"] = overlay.Monitors()
	writeJSON(w, out)
}

// apiInstPNG: instrument ?id= drawn from the last reading of BMS, for the
// previews of the page (?w=&h=, default 240 square).
func (s *server) apiInstPNG(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	if id == "" {
		id = "rwr" // /api/rwr.png of alpha.10
	}
	if !knownInst(id) {
		http.Error(w, "unknown instrument", http.StatusNotFound)
		return
	}
	s.inst.mu.Lock()
	on, snap := s.inst.on, s.inst.snap
	s.inst.mu.Unlock()
	if !on {
		http.Error(w, "the Instruments module is off", http.StatusNotFound)
		return
	}
	wd, _ := strconv.Atoi(r.URL.Query().Get("w"))
	ht, _ := strconv.Atoi(r.URL.Query().Get("h"))
	if wd < 32 || wd > 800 {
		wd = 240
	}
	if ht < 32 || ht > 800 {
		ht = wd
	}
	bright := 1.0
	s.mu.Lock()
	if c, ok := s.set.Instruments[id]; ok {
		bright = c.norm().Bright
	}
	s.mu.Unlock()
	img := image.NewRGBA(image.Rect(0, 0, wd, ht))
	drawInst(img, id, snap, time.Now(), bright)
	var b bytes.Buffer
	png.Encode(&b, img)
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(b.Bytes())
}
