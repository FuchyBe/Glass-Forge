package main

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"log"
	"net/http"
	"sync"
	"time"

	"glassforge/internal/bmsdata"
	"glassforge/internal/overlay"
	"glassforge/internal/rwr"
)

// RWRWin is the RWR window of the "instruments" module (per PC: settings).
type RWRWin struct {
	On     bool    `json:"on"`
	X      int     `json:"x"`
	Y      int     `json:"y"`
	Size   int     `json:"size"` // square, pixels
	Bright float64 `json:"bright"`
}

func (c RWRWin) norm() RWRWin {
	if c.Size < 120 {
		c.Size = 400
	}
	if c.Size > 2000 {
		c.Size = 2000
	}
	if c.Bright <= 0 || c.Bright > 1 {
		c.Bright = 1
	}
	return c
}

func (c RWRWin) rect() image.Rectangle { return image.Rect(c.X, c.Y, c.X+c.Size, c.Y+c.Size) }

// instruments draws the RWR from BMS shared memory, 30 times a second, into
// its own window that never takes the focus from BMS. Read only.
type instruments struct {
	sim bool

	mu     sync.Mutex
	on     bool // module turned on
	cfg    RWRWin
	src    bmsdata.Source
	win    *overlay.Window
	winErr string
	frame  *image.RGBA
	snap   bmsdata.Snapshot
	stop   chan struct{}
}

func (in *instruments) apply(moduleOn bool, cfg RWRWin) {
	cfg = cfg.norm()
	in.mu.Lock()
	defer in.mu.Unlock()
	in.on, in.cfg = moduleOn, cfg
	if !moduleOn {
		in.shutdownLocked()
		return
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
	switch {
	case cfg.On && in.win == nil:
		w, err := overlay.New("Glass Forge RWR", cfg.rect())
		if err != nil {
			in.winErr = err.Error()
			log.Printf("rwr window: %v", err)
		} else {
			in.win, in.winErr = w, ""
			log.Printf("rwr window at %v", cfg.rect())
		}
	case cfg.On:
		in.win.Move(cfg.rect())
	case in.win != nil:
		in.win.Close()
		in.win = nil
	}
}

func (in *instruments) shutdownLocked() {
	if in.win != nil {
		in.win.Close()
		in.win = nil
	}
	if in.stop != nil {
		close(in.stop)
		in.stop = nil
	}
	if in.src != nil {
		in.src.Close()
		in.src = nil
	}
	in.frame, in.snap = nil, bmsdata.Snapshot{}
}

func (in *instruments) shutdown() {
	in.mu.Lock()
	in.shutdownLocked()
	in.mu.Unlock()
}

// running: the RWR window is shown (Glass Forge must stay alive).
func (in *instruments) running() bool {
	in.mu.Lock()
	defer in.mu.Unlock()
	return in.win != nil
}

func (in *instruments) loop(stop chan struct{}) {
	t := time.NewTicker(time.Second / 30)
	defer t.Stop()
	var buf [2]*image.RGBA
	k := 0
	for {
		select {
		case <-stop:
			return
		case now := <-t.C:
			in.mu.Lock()
			src, win, cfg := in.src, in.win, in.cfg
			in.mu.Unlock()
			if src == nil {
				return
			}
			snap := src.Get()
			size := cfg.Size
			if win == nil {
				size = 400 // preview only
			}
			k ^= 1
			if buf[k] == nil || buf[k].Rect.Dx() != size {
				buf[k] = image.NewRGBA(image.Rect(0, 0, size, size))
			}
			r := snap.RWR
			if !snap.Running {
				r = bmsdata.RWR{} // BMS not running: dark scope
			}
			rwr.Draw(buf[k], r, now, rwr.Options{Style: "f16", Brightness: cfg.Bright})
			if win != nil {
				win.Show(buf[k])
			}
			in.mu.Lock()
			if in.src == src { // not stopped meanwhile
				in.frame, in.snap = buf[k], snap
			}
			in.mu.Unlock()
		}
	}
}

func (s *server) instrumentsOn() bool { return contains(s.prof.Get().Modules, "instruments") }

func (s *server) applyInstruments() {
	s.mu.Lock()
	cfg := s.set.RWR
	s.mu.Unlock()
	s.inst.apply(s.instrumentsOn(), cfg)
}

func (s *server) apiInstruments(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		var c RWRWin
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&c); err != nil {
			httpErr(w, err)
			return
		}
		c = c.norm()
		s.mu.Lock()
		s.set.RWR = c
		s.saveSettings()
		s.mu.Unlock()
		s.applyInstruments()
	}
	in := &s.inst
	in.mu.Lock()
	out := map[string]any{"module": in.on, "rwr": in.cfg, "window": in.win != nil, "windowError": in.winErr,
		"bms": in.snap.Running, "power": in.snap.RWR.Power, "contacts": len(in.snap.RWR.Contacts), "sim": in.sim}
	in.mu.Unlock()
	out["monitors"] = overlay.Monitors()
	writeJSON(w, out)
}

// apiRWRPNG: the last frame, for the preview on the page.
func (s *server) apiRWRPNG(w http.ResponseWriter, r *http.Request) {
	s.inst.mu.Lock()
	f := s.inst.frame
	var cp *image.RGBA
	if f != nil {
		cp = image.NewRGBA(f.Rect)
		copy(cp.Pix, f.Pix)
	}
	s.inst.mu.Unlock()
	if cp == nil {
		http.Error(w, "the Instruments module is off", http.StatusNotFound)
		return
	}
	var b bytes.Buffer
	png.Encode(&b, cp)
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(b.Bytes())
}
