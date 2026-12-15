package main

import (
	"net/http"
	"strconv"

	"glassforge/internal/overlay"
	"glassforge/internal/rtt"
	"glassforge/internal/screens"
)

// layoutWin is one window of this PC, as the Layout tab shows it: an
// instrument, the BMS Glass window or an RTT display. Read only: the tab
// saves the instruments and BMS Glass through /api/instruments and
// /api/glass, and the RTT displays through the Screens preview / apply.
type layoutWin struct {
	Kind   string  `json:"kind"` // "inst", "glass", "rtt"
	ID     string  `json:"id"`
	Name   string  `json:"name"`
	On     bool    `json:"on"`
	X      int     `json:"x"`
	Y      int     `json:"y"`
	W      int     `json:"w"`
	H      int     `json:"h"`
	Bright float64 `json:"bright,omitempty"` // inst
	OnTop  bool    `json:"onTop,omitempty"`  // rtt
	URL    string  `json:"url,omitempty"`    // glass
	Zoom   float64 `json:"zoom,omitempty"`   // glass
}

// apiLayoutWins: GET every window of this PC (instruments, BMS Glass, RTT
// displays) and the monitors, in one answer. The instruments and BMS Glass
// belong to the Instruments module, the RTT displays to the Screens module.
func (s *server) apiLayoutWins(w http.ResponseWriter, r *http.Request) {
	mods := s.prof.Get().Modules
	instOn, rttOn := contains(mods, "instruments"), contains(mods, "screens")
	mons, src, merr := monitors()
	if len(mons) == 0 { // Windows monitors through the overlay package
		for i, m := range overlay.Monitors() {
			name := m.Name
			if name == "" {
				name = "Monitor " + strconv.Itoa(i+1)
			}
			mons = append(mons, screens.Monitor{Name: name, X: m.Rect.Min.X, Y: m.Rect.Min.Y, W: m.Rect.Dx(), H: m.Rect.Dy(), Primary: m.Primary})
		}
		if len(mons) > 0 {
			src, merr = "windows", ""
		}
	}
	out := map[string]any{"monitors": mons, "monitorSource": src, "monitorError": merr,
		"modules": map[string]bool{"instruments": instOn, "screens": rttOn}}
	wins := []layoutWin{}
	if instOn {
		s.mu.Lock()
		cfg := s.instConfigLocked()
		g := s.set.Glass.norm()
		s.mu.Unlock()
		for _, k := range instKinds() {
			c, ok := cfg[k.ID]
			if !ok {
				c = InstWin{}
			}
			c = c.norm()
			wins = append(wins, layoutWin{Kind: "inst", ID: k.ID, Name: k.Name, On: ok && c.On, X: c.X, Y: c.Y, W: c.W, H: c.H, Bright: c.Bright})
		}
		wins = append(wins, layoutWin{Kind: "glass", ID: "glass", Name: "BMS Glass", On: g.On, X: g.X, Y: g.Y, W: g.W, H: g.H, Bright: g.Bright, URL: g.URL, Zoom: g.Zoom})
	}
	if rttOn {
		path, _, _, perr := s.rttClientPath()
		if perr != nil {
			out["rttError"] = perr.Error()
		} else if f, err := rtt.ReadFile(path); err != nil {
			out["rttError"] = err.Error()
		} else {
			out["rttPath"] = path
			for _, d := range f.Layout() {
				wins = append(wins, layoutWin{Kind: "rtt", ID: d.Name, Name: d.Name, On: d.Use, X: d.X, Y: d.Y, W: d.W, H: d.H, OnTop: d.OnTop})
			}
		}
	}
	out["windows"] = wins
	writeJSON(w, out)
}
