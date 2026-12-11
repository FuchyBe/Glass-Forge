package main

import (
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"glassforge/internal/bmscfg"
	"glassforge/internal/bmsdir"
	"glassforge/internal/helios"
	"glassforge/internal/rtt"
	"glassforge/internal/screens"
)

// heliosState keeps the last Helios profile imported, for its monitors when
// Windows cannot give them (Linux tests).
type heliosState struct {
	mu   sync.Mutex
	prof *helios.Profile
}

var lastHelios heliosState

type screenDisplay struct {
	Name  string `json:"name"`
	Use   bool   `json:"use"`
	X     int    `json:"x"`
	Y     int    `json:"y"`
	W     int    `json:"w"`
	H     int    `json:"h"`
	OnTop bool   `json:"onTop"`
}

type screensBody struct {
	Displays []screenDisplay `json:"displays"`
}

func (s *server) bmsDir() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.set.BMSDir
}

// monitors: Windows (or GLASSFORGE_MONITORS), else the Helios import.
func monitors() ([]screens.Monitor, string, string) {
	m, src, err := screens.List()
	if err == nil && len(m) > 0 {
		return m, src, ""
	}
	lastHelios.mu.Lock()
	p := lastHelios.prof
	lastHelios.mu.Unlock()
	if p != nil {
		var out []screens.Monitor
		for i, hm := range p.Monitors {
			out = append(out, screens.Monitor{Name: fmt.Sprintf("Helios %d", i+1), X: hm.X, Y: hm.Y, W: hm.W, H: hm.H, Primary: hm.X == 0 && hm.Y == 0,
				WorkX: hm.X, WorkY: hm.Y, WorkW: hm.W, WorkH: hm.H})
		}
		return out, "helios", ""
	}
	msg := "no monitor found"
	if err != nil {
		msg = err.Error()
	}
	return nil, "", msg
}

// cfgPath is Falcon BMS User.cfg (it may not exist yet).
func cfgPath(base string) string {
	dir := bmsdir.ConfigDir(base)
	if dir == "" {
		return ""
	}
	if p := bmsdir.Find(dir, "Falcon BMS User.cfg"); p != "" {
		return p
	}
	return filepath.Join(dir, "Falcon BMS User.cfg")
}

type cfgInfo struct {
	Path      string `json:"path"`
	Value     string `json:"value"` // effective, Falcon BMS.cfg then User.cfg
	OK        bool   `json:"ok"`
	Below     string `json:"below,omitempty"` // value set by the launcher below the marker
	MarkerSet bool   `json:"marker"`
}

func readCfgInfo(base string) cfgInfo {
	ci := cfgInfo{Path: cfgPath(base)}
	if ci.Path == "" {
		return ci
	}
	v, _ := bmscfg.Load(filepath.Dir(ci.Path)).Value(rtt.ExportKey)
	ci.Value = strings.TrimSpace(v)
	ci.OK = ci.Value == "1"
	if b, err := os.ReadFile(ci.Path); err == nil {
		st := rtt.ReadCfg(string(b))
		ci.Below, ci.MarkerSet = st.Below, st.Marker
	}
	return ci
}

func (s *server) apiScreens(w http.ResponseWriter, r *http.Request) {
	base := s.bmsDir()
	mons, src, merr := monitors()
	out := map[string]any{"monitors": mons, "monitorSource": src, "monitorError": merr, "displays": rtt.Displays}
	path, exists, display, perr := s.rttClientPath()
	if perr != nil {
		out["error"] = perr.Error()
		writeJSON(w, out)
		return
	}
	out["displayPC"] = display
	f, err := rtt.ReadFile(path)
	if err != nil {
		httpErr(w, err)
		return
	}
	out["rtt"] = map[string]any{"path": path, "exists": exists, "layout": f.Layout(), "info": f.Info()}
	if !display {
		out["cfg"] = readCfgInfo(base)
	}
	writeJSON(w, out)
}

type fileChange struct {
	Path    string         `json:"path"`
	Exists  bool           `json:"exists"`
	Changed bool           `json:"changed"`
	Diff    []rtt.DiffLine `json:"diff"`
	Note    string         `json:"note,omitempty"`
	old     string
	text    string
}

// screensPlan builds the new RTTClient.ini and, when RTT export is off,
// the new User.cfg, from the current files.
func (s *server) screensPlan(b screensBody) (iniCh, cfgCh *fileChange, err error) {
	base := s.bmsDir()
	path, exists, display, perr := s.rttClientPath()
	if perr != nil {
		return nil, nil, perr
	}
	if len(b.Displays) == 0 {
		return nil, nil, errors.New("no display given")
	}
	old := ""
	if exists {
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, nil, err
		}
		old = string(raw)
	}
	f := rtt.Parse(old)
	for _, d := range b.Displays {
		name := strings.ToUpper(d.Name)
		if !rtt.Known(name) {
			return nil, nil, fmt.Errorf("unknown RTT display %q", d.Name)
		}
		if d.Use && (d.W < 1 || d.H < 1 || d.W > 16384 || d.H > 16384) {
			return nil, nil, fmt.Errorf("%s: give a size between 1 and 16384 px", name)
		}
		if d.X < -32768 || d.X > 32767 || d.Y < -32768 || d.Y > 32767 {
			return nil, nil, fmt.Errorf("%s: position out of the desktop", name)
		}
		if err := f.Set(name, d.Use, rtt.Rect{X: d.X, Y: d.Y, W: d.W, H: d.H}, d.OnTop); err != nil {
			return nil, nil, err
		}
	}
	text := f.String()
	iniCh = &fileChange{Path: path, Exists: exists, Changed: text != old, Diff: rtt.Diff(old, text), old: old, text: text}
	if f.GeneratedByHelios() {
		iniCh.Note = "Helios wrote this file: if Helios writes it again, it puts its own positions back. Helios users can keep Helios in charge and use Export instead."
	}
	if display { // User.cfg is on the PC of BMS
		return iniCh, nil, nil
	}
	ci := readCfgInfo(base)
	if ci.Path != "" && !ci.OK {
		oldCfg := ""
		raw, err := os.ReadFile(ci.Path)
		exists := err == nil
		if err != nil && !os.IsNotExist(err) {
			return nil, nil, err
		}
		oldCfg = string(raw)
		newCfg, changed := rtt.EnableExport(oldCfg)
		cfgCh = &fileChange{Path: ci.Path, Exists: exists, Changed: changed, Diff: rtt.Diff(oldCfg, newCfg), old: oldCfg, text: newCfg}
		if ci.Below != "" && ci.Below != "1" {
			cfgCh.Note = "The BMS launcher sets " + rtt.ExportKey + " " + ci.Below + " below the LAUNCHER OVERRIDES line, which wins: Glass Forge does not write there. Turn RTT export on in the launcher too."
		}
	}
	return iniCh, cfgCh, nil
}

func (s *server) apiScreensPreview(w http.ResponseWriter, r *http.Request) {
	var b screensBody
	if err := readJSON(w, r, &b); err != nil {
		httpErr(w, err)
		return
	}
	ini, cfg, err := s.screensPlan(b)
	if err != nil {
		httpErr(w, err)
		return
	}
	writeJSON(w, map[string]any{"rtt": ini, "cfg": cfg})
}

func (s *server) apiScreensApply(w http.ResponseWriter, r *http.Request) {
	var b screensBody
	if err := readJSON(w, r, &b); err != nil {
		httpErr(w, err)
		return
	}
	ini, cfg, err := s.screensPlan(b)
	if err != nil {
		httpErr(w, err)
		return
	}
	written := []string{}
	if ini.Changed {
		if st, err := os.Stat(filepath.Dir(ini.Path)); err != nil || !st.IsDir() {
			httpErr(w, errors.New("no RTTRemote folder (Tools\\RTTRemote of BMS, or the folder chosen for a display PC): Glass Forge does not create it"))
			return
		}
		if _, err := s.learn.journal.Write(ini.Path, []byte(ini.text), "RTT layout from the Screens page"); err != nil {
			httpErr(w, err)
			return
		}
		written = append(written, ini.Path)
	}
	if cfg != nil && cfg.Changed {
		if _, err := s.learn.journal.Write(cfg.Path, []byte(cfg.text), rtt.ExportKey+" for RTT"); err != nil {
			httpErr(w, err)
			return
		}
		written = append(written, cfg.Path)
	}
	log.Printf("screens: applied, %d file(s) written", len(written))
	writeJSON(w, map[string]any{"written": written, "rtt": ini, "cfg": cfg})
}

// apiScreensExport returns the new RTTClient.ini without writing anything.
func (s *server) apiScreensExport(w http.ResponseWriter, r *http.Request) {
	var b screensBody
	if err := readJSON(w, r, &b); err != nil {
		httpErr(w, err)
		return
	}
	ini, _, err := s.screensPlan(b)
	if err != nil {
		httpErr(w, err)
		return
	}
	log.Printf("screens: RTTClient.ini exported (not written)")
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="RTTClient.ini"`)
	w.Header().Set("Cache-Control", "no-store")
	io.WriteString(w, ini.text)
}

// apiHeliosImport reads a Helios profile sent as the request body.
func (s *server) apiHeliosImport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST", http.StatusMethodNotAllowed)
		return
	}
	p, err := helios.Parse(http.MaxBytesReader(w, r.Body, 64<<20))
	if err != nil {
		httpErr(w, err)
		return
	}
	lastHelios.mu.Lock()
	lastHelios.prof = p
	lastHelios.mu.Unlock()
	controls := 0
	for _, n := range p.Controls {
		controls += n
	}
	log.Printf("helios import: %d monitors, %d viewports, %d instruments, %d controls, %d bindings", len(p.Monitors), len(p.Viewports), len(p.Instruments), controls, p.Bindings)
	writeJSON(w, map[string]any{"profile": p, "notImported": map[string]any{"controls": controls, "byType": p.Controls, "bindings": p.Bindings, "images": len(p.Images)}})
}
