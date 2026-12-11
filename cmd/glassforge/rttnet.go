package main

import (
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"glassforge/internal/bmsdir"
	"glassforge/internal/rtt"
)

// Cockpit with several PCs (alpha.13). BMS and RTTServer run on the main
// PC; a display PC runs RTTClient from a copy of the Tools\RTTRemote folder
// (no BMS install needed). Glass Forge sets both files, always through
// Preview and Apply, with a dated copy (safewrite).

// rttClientPath: the RTTClient.ini Glass Forge places — the one of the
// RTTRemote folder chosen for a display PC, else the one of the BMS folder.
func (s *server) rttClientPath() (path string, exists, display bool, err error) {
	s.mu.Lock()
	dir, base := s.set.RTTDir, s.set.BMSDir
	s.mu.Unlock()
	if dir != "" {
		if p := bmsdir.Find(dir, "RTTClient.ini"); p != "" {
			return p, true, true, nil
		}
		return filepath.Join(dir, "RTTClient.ini"), false, true, nil
	}
	if !bmsdir.IsBMS(base) {
		return "", false, false, errors.New("Pick your BMS folder first (Troubleshoot tab), or, on a display PC without BMS, the RTTRemote folder (Screens › Several PCs).")
	}
	path, exists = rtt.Find(base)
	return path, exists, false, nil
}

// rttDirOK: a folder that holds RTTClient (the .ini or the program).
func rttDirOK(dir string) error {
	st, err := os.Stat(dir)
	if err != nil || !st.IsDir() {
		return errors.New("folder not found: " + dir)
	}
	for _, n := range []string{"RTTClient.ini", "RTTClient64.exe", "RTTClient.exe"} {
		if bmsdir.Find(dir, n) != "" {
			return nil
		}
	}
	return errors.New("no RTTClient in " + dir + ": pick the RTTRemote folder copied from Tools\\RTTRemote of your BMS install")
}

type rttNetBody struct {
	Client *rtt.Net `json:"client"`
	Server *struct {
		Port int `json:"port"`
	} `json:"server"`
}

// rttNetPlan builds the new RTTClient.ini and RTTServer.ini (nil when not
// asked or when that file is not on this PC).
func (s *server) rttNetPlan(b rttNetBody) (cli, srv *fileChange, err error) {
	if b.Client != nil {
		path, exists, _, perr := s.rttClientPath()
		if perr != nil {
			return nil, nil, perr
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
		if err := f.SetNet(*b.Client); err != nil {
			return nil, nil, err
		}
		text := f.String()
		cli = &fileChange{Path: path, Exists: exists, Changed: text != old, Diff: rtt.Diff(old, text), old: old, text: text}
		if f.GeneratedByHelios() {
			cli.Note = "Helios wrote this file: if Helios writes it again, it puts its own settings back."
		}
	}
	if b.Server != nil {
		base := s.bmsDir()
		if !bmsdir.IsBMS(base) {
			return nil, nil, errors.New("RTTServer.ini is on the PC running BMS: pick your BMS folder there (Troubleshoot tab)")
		}
		path, exists := rtt.FindServer(base)
		if !exists {
			return nil, nil, errors.New("no RTTServer.ini in Tools\\RTTRemote of your BMS install: Glass Forge does not create it")
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, nil, err
		}
		old := string(raw)
		f := rtt.Parse(old)
		if err := f.OpenServer(b.Server.Port); err != nil {
			return nil, nil, err
		}
		text := f.String()
		srv = &fileChange{Path: path, Exists: true, Changed: text != old, Diff: rtt.Diff(old, text), old: old, text: text}
	}
	return cli, srv, nil
}

// apiRTTNet: GET the network side of RTT on this PC.
func (s *server) apiRTTNet(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	dir, base := s.set.RTTDir, s.set.BMSDir
	s.mu.Unlock()
	out := map[string]any{"rttDir": dir, "bms": bmsdir.IsBMS(base), "defaultPort": rtt.DefaultPort}
	if path, exists, display, err := s.rttClientPath(); err == nil {
		f, rerr := rtt.ReadFile(path)
		if rerr == nil {
			out["client"] = map[string]any{"path": path, "exists": exists, "net": f.Net(), "display": display}
		}
	}
	if bmsdir.IsBMS(base) {
		if path, ok := rtt.FindServer(base); ok {
			if f, err := rtt.ReadFile(path); err == nil {
				out["server"] = map[string]any{"path": path, "srv": f.Server()}
			}
		}
	}
	s.inst.mu.Lock()
	out["bmsData"] = s.inst.snap.Running // instruments module: shared memory seen
	s.inst.mu.Unlock()
	out["lan"] = s.lanView()
	writeJSON(w, out)
}

// apiRTTNetDir: POST {"dir": "D:\\RTTRemote"} picks the RTTRemote folder of a
// display PC; {"dir": ""} goes back to the one of the BMS folder.
func (s *server) apiRTTNetDir(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Dir string `json:"dir"`
	}
	if err := readJSON(w, r, &b); err != nil {
		httpErr(w, err)
		return
	}
	dir := strings.Trim(strings.TrimSpace(b.Dir), `"`)
	if dir != "" {
		if err := rttDirOK(dir); err != nil {
			httpErr(w, err)
			return
		}
	}
	s.mu.Lock()
	s.set.RTTDir = dir
	s.saveSettings()
	s.mu.Unlock()
	log.Printf("rtt: RTTRemote folder of this PC = %q", dir)
	s.apiRTTNet(w, r)
}

func (s *server) apiRTTNetPreview(w http.ResponseWriter, r *http.Request) {
	var b rttNetBody
	if err := readJSON(w, r, &b); err != nil {
		httpErr(w, err)
		return
	}
	cli, srv, err := s.rttNetPlan(b)
	if err != nil {
		httpErr(w, err)
		return
	}
	writeJSON(w, map[string]any{"client": cli, "server": srv})
}

func (s *server) apiRTTNetApply(w http.ResponseWriter, r *http.Request) {
	var b rttNetBody
	if err := readJSON(w, r, &b); err != nil {
		httpErr(w, err)
		return
	}
	cli, srv, err := s.rttNetPlan(b)
	if err != nil {
		httpErr(w, err)
		return
	}
	written := []string{}
	for _, c := range []*fileChange{cli, srv} {
		if c == nil || !c.Changed {
			continue
		}
		if st, err := os.Stat(filepath.Dir(c.Path)); err != nil || !st.IsDir() {
			httpErr(w, errors.New("folder not found: "+filepath.Dir(c.Path)))
			return
		}
		if _, err := s.learn.journal.Write(c.Path, []byte(c.text), "RTT network settings"); err != nil {
			httpErr(w, err)
			return
		}
		written = append(written, c.Path)
	}
	log.Printf("rtt network: applied, %d file(s) written", len(written))
	writeJSON(w, map[string]any{"written": written, "client": cli, "server": srv})
}
