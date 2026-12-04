package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"glassforge/internal/freejoy"
	"glassforge/internal/live"
	"glassforge/internal/profile"
)

// FreeJoy boards: the user imports the .cfg files saved by the FreeJoy
// Configurator; Glass Forge keeps them in the profile and shows, for every
// button, the pin it is wired to. Read only: nothing is sent to the boards.

type fjCache struct {
	mu  sync.Mutex
	key string
	cfg []*freejoy.Config // same order as profile.FreeJoy (nil: unreadable)
}

var fjc fjCache

func (in *inputs) freejoyConfigs() ([]profile.FreeJoyConfig, []*freejoy.Config) {
	stored := in.prof.Get().FreeJoy
	var k strings.Builder
	for _, s := range stored {
		k.WriteString(s.File + "|" + s.Board + "|" + s.Imported.String() + "\n")
	}
	fjc.mu.Lock()
	defer fjc.mu.Unlock()
	if fjc.key != k.String() || len(fjc.cfg) != len(stored) {
		fjc.cfg = make([]*freejoy.Config, len(stored))
		for i, s := range stored {
			fjc.cfg[i], _ = freejoy.Parse([]byte(s.Text))
		}
		fjc.key = k.String()
	}
	return stored, fjc.cfg
}

// freejoyFor finds the configuration of a board: by its identity, or else
// by VID/PID when only one imported file has them.
func (in *inputs) freejoyFor(identity string, vid, pid uint16) *freejoy.Config {
	stored, cfg := in.freejoyConfigs()
	var hit *freejoy.Config
	n := 0
	for i, s := range stored {
		if identity != "" && s.Board == identity {
			return cfg[i]
		}
		if s.VID == vid && s.PID == pid {
			hit, n = cfg[i], n+1
		}
	}
	if n == 1 {
		return hit
	}
	return nil
}

func pinText(c *freejoy.Config, dx int) string {
	if c == nil {
		return ""
	}
	b, ok := c.Button(dx + 1)
	if !ok {
		return ""
	}
	s := b.Source
	if b.Type != "button" {
		s += " · " + b.Type
	}
	if b.Inverted {
		s += " (inverted)"
	}
	return s
}

func hex16(s string) uint16 {
	v, _ := strconv.ParseUint(s, 16, 16)
	return uint16(v)
}

// pinOfBMS says where the board button behind a BMS number is wired.
func (in *inputs) pinOfBMS(bms int) string {
	slot, vid, pid, id, dx := in.mon.Locate(bms)
	if slot < 0 {
		return ""
	}
	return pinText(in.freejoyFor(id, hex16(vid), hex16(pid)), dx)
}

// pinOfHit says where the button of a live event is wired.
func (in *inputs) pinOfHit(h live.Hit) string {
	if h.Kind != "button" {
		return ""
	}
	for _, d := range in.src.Devices() {
		if d.ID == h.DeviceID {
			return pinText(in.freejoyFor(live.Identity(d), d.VID, d.PID), h.Index)
		}
	}
	return ""
}

type fjView struct {
	Index      int             `json:"index"`
	File       string          `json:"file"`
	Imported   time.Time       `json:"imported"`
	Board      string          `json:"board"`
	BoardName  string          `json:"boardName"`
	Connected  bool            `json:"connected"`
	Candidates []fjCandidate   `json:"candidates,omitempty"`
	Config     *freejoy.Config `json:"config"`
	Error      string          `json:"error,omitempty"`
}

type fjCandidate struct {
	Identity string `json:"identity"`
	Name     string `json:"name"`
}

// matchBoards lists the boards with the file's VID/PID, plugged in first.
func (in *inputs) matchBoards(vid, pid uint16) (conn, known []fjCandidate) {
	seen := map[string]bool{}
	p := in.prof.Get()
	name := func(id, prod string) string {
		if b, ok := p.Board(id); ok && b.Label != "" {
			return b.Label
		}
		return prod
	}
	if in.src != nil {
		for _, d := range in.src.Devices() {
			if d.Connected && d.VID == vid && d.PID == pid {
				id := live.Identity(d)
				seen[id] = true
				conn = append(conn, fjCandidate{id, name(id, d.Product)})
			}
		}
	}
	for _, b := range p.Boards {
		if b.VID == vid && b.PID == pid && !seen[b.Identity] {
			known = append(known, fjCandidate{b.Identity, name(b.Identity, b.Product)})
		}
	}
	return
}

func (in *inputs) apiFreeJoy(w http.ResponseWriter, r *http.Request) {
	stored, cfg := in.freejoyConfigs()
	out := []fjView{}
	for i, s := range stored {
		v := fjView{Index: i, File: s.File, Imported: s.Imported, Board: s.Board, Config: cfg[i]}
		if cfg[i] == nil {
			v.Error = "this file could not be read"
		}
		conn, known := in.matchBoards(s.VID, s.PID)
		all := append(conn, known...)
		for _, c := range all {
			if c.Identity == s.Board {
				v.BoardName = c.Name
			}
		}
		for _, c := range conn {
			if c.Identity == s.Board {
				v.Connected = true
			}
		}
		if s.Board == "" || len(all) > 1 {
			v.Candidates = all
		}
		out = append(out, v)
	}
	writeJSON(w, map[string]any{"configs": out})
}

// apiFreeJoyImport stores a FreeJoy Configurator file (body) in the profile.
func (in *inputs) apiFreeJoyImport(w http.ResponseWriter, r *http.Request) {
	data, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		httpErr(w, err)
		return
	}
	c, err := freejoy.Parse(data)
	if err != nil {
		httpErr(w, err)
		return
	}
	file := filepath.Base(r.URL.Query().Get("name"))
	conn, known := in.matchBoards(c.VID, c.PID)
	board := ""
	switch {
	case len(conn) == 1:
		board = conn[0].Identity
	case len(conn) == 0 && len(known) == 1:
		board = known[0].Identity
	}
	fc := profile.FreeJoyConfig{Board: board, VID: c.VID, PID: c.PID, Name: c.Name, File: file, Text: string(data), Imported: time.Now().UTC()}
	replaced := false
	in.prof.Update(func(p *profile.Profile) bool {
		for i, o := range p.FreeJoy {
			if (board != "" && o.Board == board) || (o.VID == c.VID && o.PID == c.PID && o.Name == c.Name) {
				p.FreeJoy[i] = fc
				replaced = true
				return true
			}
		}
		p.FreeJoy = append(p.FreeJoy, fc)
		return true
	})
	writeJSON(w, map[string]any{"ok": true, "name": c.Name, "board": board, "replaced": replaced, "buttons": len(c.Buttons), "axes": len(c.Axes),
		"message": fmt.Sprintf("%s: %d buttons, %d axes", c.Name, len(c.Buttons), len(c.Axes))})
}

// apiFreeJoySet: {"index":i,"board":"identity"} links a file to a board;
// {"index":i,"delete":true} removes it.
func (in *inputs) apiFreeJoySet(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Index  int    `json:"index"`
		Board  string `json:"board"`
		Delete bool   `json:"delete"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&req); err != nil {
		httpErr(w, err)
		return
	}
	err := in.prof.Update(func(p *profile.Profile) bool {
		if req.Index < 0 || req.Index >= len(p.FreeJoy) {
			return false
		}
		if req.Delete {
			p.FreeJoy = append(p.FreeJoy[:req.Index], p.FreeJoy[req.Index+1:]...)
			return true
		}
		p.FreeJoy[req.Index].Board = req.Board
		return true
	})
	if err != nil {
		httpErr(w, err)
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}
