package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"glassforge/internal/webwin"
)

// BMS Glass hosted, not absorbed (way A, Fabian 11/12/2026): Glass Forge
// shows the CPD / PAD page that BMS Glass serves (http://<PC>:8740/) in a
// window that never takes the focus, placed like an instrument. BMS Glass
// keeps all its code; nothing is written on its side. "/" is the CPD or the
// Eagle PAD, as chosen in BMS Glass.

// DefaultGlassURL: BMS Glass on this PC.
const DefaultGlassURL = "http://localhost:8740/"

// GlassWin is the BMS Glass window (settings "glass").
type GlassWin struct {
	InstWin
	URL  string  `json:"url"`
	Zoom float64 `json:"zoom"`
}

func (g GlassWin) norm() GlassWin {
	g.InstWin = g.InstWin.norm()
	if g.URL == "" {
		g.URL = DefaultGlassURL
	}
	if g.Zoom <= 0 || g.Zoom > 4 {
		g.Zoom = 1
	}
	return g
}

// cleanGlassURL accepts http(s)://host[:port]/path, and a bare host or
// host:port (port 8740 then).
func cleanGlassURL(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return DefaultGlassURL, true
	}
	if !strings.Contains(s, "://") {
		if !strings.Contains(s, ":") {
			s += ":8740"
		}
		s = "http://" + s + "/"
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return "", false
	}
	if u.Path == "" {
		u.Path = "/"
	}
	return u.String(), true
}

type glassState struct {
	mu    sync.Mutex
	win   *webwin.Window
	shown string // URL shown
	err   string
}

// applyGlass opens, moves or closes the BMS Glass window after the settings
// (module "instruments" on and the window ticked).
func (s *server) applyGlass() {
	s.mu.Lock()
	g := s.set.Glass.norm()
	dataDir := filepath.Join(s.data, "webview-glass")
	s.mu.Unlock()
	on := s.instrumentsOn() && g.On
	gs := &s.glass
	gs.mu.Lock()
	defer gs.mu.Unlock()
	if gs.win != nil && (gs.win.Closed() || !on) {
		gs.win.Close()
		gs.win, gs.shown = nil, ""
	}
	if !on {
		gs.err = ""
		return
	}
	if gs.win == nil {
		w, err := webwin.Open(webwin.Options{Title: "Glass Forge BMS Glass", URL: g.URL, Rect: g.rect(), DataDir: dataDir, Zoom: g.Zoom})
		if err != nil {
			gs.err = err.Error()
			log.Printf("BMS Glass window: %v", err)
			return
		}
		gs.win, gs.shown, gs.err = w, g.URL, ""
		log.Printf("BMS Glass window: %s at %v", g.URL, g.rect())
		return
	}
	gs.win.Move(g.rect())
	gs.win.SetZoom(g.Zoom)
	if gs.shown != g.URL {
		gs.win.Navigate(g.URL)
		gs.shown = g.URL
	}
}

func (s *server) closeGlass() {
	s.glass.mu.Lock()
	if s.glass.win != nil {
		s.glass.win.Close()
		s.glass.win = nil
	}
	s.glass.mu.Unlock()
}

func (s *server) glassShown() bool {
	s.glass.mu.Lock()
	defer s.glass.mu.Unlock()
	return s.glass.win != nil && !s.glass.win.Closed()
}

// probeGlass: is BMS Glass answering at u? (GET /api/pair/status, public.)
func probeGlass(u string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	rq, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(u, "/")+"/api/pair/status", nil)
	if err != nil {
		return false
	}
	r, err := http.DefaultClient.Do(rq)
	if err != nil {
		return false
	}
	r.Body.Close()
	return r.StatusCode == http.StatusOK
}

// apiGlass: GET the BMS Glass window; POST {"win": {...}, "url": "...",
// "zoom": 1} sets it.
func (s *server) apiGlass(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		var b GlassWin
		if err := readJSON(w, r, &b); err != nil {
			httpErr(w, err)
			return
		}
		u, ok := cleanGlassURL(b.URL)
		if !ok {
			httpErr(w, errors.New("give the address of BMS Glass, e.g. http://localhost:8740/ or 192.168.1.20"))
			return
		}
		b.URL = u
		s.mu.Lock()
		s.set.Glass = b.norm()
		s.saveSettings()
		s.mu.Unlock()
		s.applyGlass()
	}
	s.mu.Lock()
	g := s.set.Glass.norm()
	s.mu.Unlock()
	s.glass.mu.Lock()
	errText := s.glass.err
	if s.glass.win != nil && errText == "" {
		errText = s.glass.win.Err()
	}
	s.glass.mu.Unlock()
	writeJSON(w, map[string]any{"glass": g, "shown": s.glassShown(), "error": errText, "reachable": probeGlass(g.URL),
		"available": webwin.Available(), "module": s.instrumentsOn()})
}
