package main

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"glassforge/internal/autostart"
	"image"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"glassforge/internal/app"
	"glassforge/internal/bmsdir"
	"glassforge/internal/check"
	"glassforge/internal/layout"
	"glassforge/internal/logx"
	"glassforge/internal/profile"
	"glassforge/internal/rtt"
	"glassforge/internal/tray"
	"glassforge/internal/update"
	"glassforge/web"
)

// settings belong to this computer (settings.json in the data folder); the
// user's work is in the profile.
type settings struct {
	BMSDir string `json:"bmsDir"`
	// RTTDir: display PC of a cockpit with several PCs — the copy of the
	// Tools\RTTRemote folder whose RTTClient.ini Glass Forge places ("" =
	// the one of the BMS folder).
	RTTDir string `json:"rttDir,omitempty"`
	// Lan: find the other Glass Forge PCs of the cockpit (off by default).
	Lan   bool   `json:"lan,omitempty"`
	LanID string `json:"lanId,omitempty"`
	// Glass: the BMS Glass CPD / PAD page in a window of Glass Forge.
	Glass GlassWin `json:"glass"`
	// LedPorts: serial ports where a Glass Forge LED board answered; the
	// only ports opened without a click on Find boards.
	LedPorts   []string `json:"ledPorts,omitempty"`
	KeyFile    string   `json:"keyFile,omitempty"`
	ProfileDir string   `json:"profileDir,omitempty"` // "" = <data>\profile
	DebugLog   bool     `json:"debugLog"`
	AutoUpdate bool     `json:"autoUpdate"`
	// Instruments module: one window per instrument ("rwr", "adi"…).
	Instruments map[string]InstWin `json:"instruments,omitempty"`
	RWR         *RWRWin            `json:"rwr,omitempty"` // alpha.10/11, moved to Instruments
	// Glass Forge's own window: last place, or the browser instead.
	Window     image.Rectangle `json:"window"`
	UseBrowser bool            `json:"useBrowser"`
}

type updateState struct {
	State     string         `json:"state"` // idle, checking, ready, downloading, restarting, error
	Error     string         `json:"error,omitempty"`
	Done      int64          `json:"done,omitempty"`
	Total     int64          `json:"total,omitempty"`
	Checked   string         `json:"checked,omitempty"`
	Available bool           `json:"available"`
	Latest    string         `json:"latest,omitempty"`
	Changelog []update.Entry `json:"changelog,omitempty"`
	Manual    string         `json:"manual,omitempty"`
	None      bool           `json:"none,omitempty"` // no release published yet
}

type server struct {
	mu         sync.Mutex
	data       string
	set        settings
	prof       *profile.Store
	notice     string
	port       int
	manifest   string
	lastPing   time.Time
	quit       chan struct{}
	quitOnce   sync.Once
	upd        updateState
	updM       *update.Manifest
	inst       instruments
	ui         uiWin
	background bool        // started with Windows (-background)
	last       *app.Result // last report, for the debug report
	in         *inputs
	learn      *learner
	lan        lanState
	notified   string // version already announced near the clock
	glass      glassState
	outs       outputs // LED outputs (module "outputs")
}

func newServer(data, manifest string) *server {
	s := &server{data: data, manifest: manifest, quit: make(chan struct{}), lastPing: time.Now()}
	s.set.AutoUpdate = true
	if b, err := os.ReadFile(s.setPath()); err == nil {
		if err := json.Unmarshal(b, &s.set); err != nil {
			log.Printf("settings: %v", err)
		}
	}
	s.upd.State = "idle"
	return s
}

func (s *server) setPath() string { return filepath.Join(s.data, "settings.json") }

// saveSettings writes settings.json; call with s.mu held.
func (s *server) saveSettings() {
	b, _ := json.MarshalIndent(s.set, "", "  ")
	tmp := s.setPath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err == nil {
		os.Rename(tmp, s.setPath())
	}
}

func (s *server) idle() time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	return time.Since(s.lastPing)
}

func (s *server) stop() { s.quitOnce.Do(func() { close(s.quit) }) }

func (s *server) routes() http.Handler {
	mux := http.NewServeMux()
	sub, _ := fs.Sub(web.Files, ".")
	files := http.FileServer(http.FS(sub))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.URL.Path == "/" {
			b, _ := web.Files.ReadFile("index.html")
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Write(b)
			return
		}
		if len(r.URL.Path) >= 8 && r.URL.Path[:8] == "/manual/" {
			files.ServeHTTP(w, r)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/layouts/art/") && strings.HasSuffix(r.URL.Path, ".svg") {
			w.Header().Set("Content-Type", "image/svg+xml")
			files.ServeHTTP(w, r) // drawings of the layouts (the seat), see web/layouts/README.md
			return
		}
		if r.URL.Path == "/icon.svg" || r.URL.Path == "/favicon.ico" {
			b, _ := web.Files.ReadFile("icon.svg")
			w.Header().Set("Content-Type", "image/svg+xml")
			w.Write(b)
			return
		}
		if r.URL.Path == "/manual" {
			http.Redirect(w, r, "/manual/", http.StatusFound)
			return
		}
		http.NotFound(w, r)
	})
	h := func(path string, fn http.HandlerFunc) {
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			defer logx.Crash(path, false)
			logx.Debugf("%s %s", r.Method, r.URL.RequestURI())
			fn(w, r)
		})
	}
	h("/api/hello", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]string{"app": "glassforge", "version": version})
	})
	h("/api/state", s.apiState)
	h("/api/report", s.apiReport)
	h("/api/bmsdir", s.apiBMSDir)
	h("/api/ignore", s.apiIgnore)
	h("/api/settings", s.apiSettings)
	h("/api/profile/folder", s.apiProfileFolder)
	h("/api/profile/history", s.apiProfileHistory)
	h("/api/profile/restore", s.apiProfileRestore)
	h("/api/profile/export", s.apiProfileExport)
	h("/api/profile/import", s.apiProfileImport)
	h("/api/update/check", s.apiUpdateCheck)
	h("/api/update/install", s.apiUpdateInstall)
	h("/api/debug/report", s.apiDebugReport)
	h("/api/debug/open", s.apiDebugOpen)
	h("/api/input/state", func(w http.ResponseWriter, r *http.Request) {
		bpd := 32
		s.mu.Lock()
		if s.last != nil && s.last.Report != nil {
			bpd = s.last.Report.ButtonsPerDev
		}
		s.mu.Unlock()
		s.in.apiState(w, r, bpd)
	})
	mux.HandleFunc("/api/input/stream", s.in.apiStream) // long-lived: no crash wrapper log per call
	h("/api/input/label", s.in.apiLabel)
	h("/api/input/clear", s.in.apiClear)
	h("/api/input/axes", s.in.apiAxes)
	h("/api/modules", s.apiModules)
	h("/api/show", s.apiShow)
	h("/api/instruments", s.apiInstruments)
	h("/api/outputs", s.apiOutputs)
	h("/api/outputs/scan", s.apiOutputsScan)
	h("/api/outputs/apply", s.apiOutputsApply)
	h("/api/outputs/test", s.apiOutputsTest)
	h("/api/outputs/flash", s.apiOutputsFlash)
	h("/api/outputs/newid", s.apiOutputsNewID)
	h("/api/outputs/check", s.apiOutputsCheck)
	h("/api/layoutwins", s.apiLayoutWins)
	h("/api/rwr.png", s.apiInstPNG)
	h("/api/inst.png", s.apiInstPNG)
	h("/api/rttnet", s.apiRTTNet)
	h("/api/rttnet/dir", s.apiRTTNetDir)
	h("/api/rttnet/preview", s.apiRTTNetPreview)
	h("/api/rttnet/apply", s.apiRTTNetApply)
	h("/api/lan", s.apiLan)
	h("/api/glass", s.apiGlass)
	h("/api/glasscmds", s.apiGlassCmds)
	h("/api/glasscmds/read", s.apiGlassCmdsRead)
	h("/api/keysources", s.in.apiKeySources)
	h("/api/keysources/import", s.in.apiKeySourceImport)
	h("/api/keysources/set", s.in.apiKeySourceSet)
	h("/api/freejoy", s.in.apiFreeJoy)
	h("/api/freejoy/import", s.in.apiFreeJoyImport)
	h("/api/freejoy/set", s.in.apiFreeJoySet)
	h("/api/virtual", s.in.apiVirtual)
	h("/api/virtual/import", s.in.apiVirtualImport)
	h("/api/virtual/assign", s.in.apiVirtualAssign)
	h("/api/virtual/apply", s.in.apiVirtualApply)
	h("/api/virtual/cancel", s.in.apiVirtualCancel)
	h("/api/virtual/set", s.in.apiVirtualSet)
	h("/api/input/axes/reset", s.in.apiAxesReset)
	h("/api/sim", s.in.apiSim)
	h("/api/learn", s.apiLearn)
	h("/api/cockpit", s.apiCockpit)
	mux.Handle("/api/layout", layout.Handler(&layout.Cache{Dir: filepath.Join(s.data, "cache")}, func() string {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.set.BMSDir
	}))
	h("/api/keyfile/preview", s.apiKeyPreview)
	h("/api/keyfile/apply", s.apiKeyApply)
	h("/api/backups", s.apiBackups)
	h("/api/screens", s.apiScreens)
	h("/api/screens/preview", s.apiScreensPreview)
	h("/api/screens/apply", s.apiScreensApply)
	h("/api/screens/export", s.apiScreensExport)
	h("/api/helios/import", s.apiHeliosImport)
	h("/api/ping", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.lastPing = time.Now()
		s.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	h("/api/quit", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST", http.StatusMethodNotAllowed)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		go func() { time.Sleep(200 * time.Millisecond); s.stop() }()
	})
	return mux
}

// apiState: everything the page needs besides the report.
func (s *server) apiState(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lastPing = time.Now()
	p := s.prof.Get()
	writeJSON(w, map[string]any{
		"version":     version,
		"settings":    s.set,
		"withWindows": withWindows(),
		"notice":      s.notice,
		"update":      s.upd,
		"profile": map[string]any{
			"dir": s.prof.Dir(), "default": s.prof.Dir() == filepath.Join(s.data, "profile"),
			"savedAt": p.SavedAt, "savedBy": p.SavedBy, "savedOn": p.SavedOn, "reviewed": len(p.Ignored),
			"history": len(s.prof.History()),
		},
		"logDir": logx.Dir(),
	})
}

func (s *server) apiReport(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	dir := s.set.BMSDir
	key := r.URL.Query().Get("key")
	if key == "" {
		key = s.set.KeyFile
	} else if key != s.set.KeyFile {
		s.set.KeyFile = key
		s.saveSettings()
	}
	s.lastPing = time.Now()
	s.mu.Unlock()
	t0 := time.Now()
	var g16, g15 []string
	if g := s.prof.Get().GlassCmds; g != nil {
		g16, g15 = g.F16, g.F15
	}
	res := app.AnalyzeGlass(dir, key, g16, g15)
	if res.Error != "" && key != "" && res.Report == nil && bmsdir.IsBMS(dir) {
		res = app.AnalyzeGlass(dir, "", g16, g15) // remembered key file gone: default one
	}
	if res.Report != nil {
		p := s.prof.Get()
		for i, f := range res.Report.Findings {
			if f.Severity != check.OK && p.IsIgnored(res.Report.KeyFile, f.Code, f.Title) {
				res.Report.Findings[i].Ignored = true
			}
		}
		log.Printf("report %s: %d findings, %d DX lines, %s", res.Report.KeyFile, len(res.Report.Findings), res.Report.DXLines, time.Since(t0).Round(time.Millisecond))
	} else {
		log.Printf("report: %s", res.Error)
	}
	s.mu.Lock()
	s.last = res
	s.mu.Unlock()
	if res.Report != nil {
		s.in.configure(dir, res.Report.KeyFile)
	}
	writeJSON(w, s.forLayout(res, r.URL.Query().Get("layout")))
}

// forLayout: a copy of the result for the cockpit sheet the user works on:
// the findings that the sheet makes moot are left out (see layoutMoot). The
// result kept in s.last stays whole, for the other sheets.
func (s *server) forLayout(res *app.Result, layoutID string) *app.Result {
	if layoutID == "" || res == nil || res.Report == nil || res.Catalog == nil {
		return res
	}
	ctx, err := s.loadLayout(layoutID)
	if err != nil {
		return res
	}
	key, _ := res.KeyFor(ctx.Aircraft)
	if key != res.Key {
		return res
	}
	var keep []check.Finding
	for _, f := range res.Report.Findings {
		if !layoutMoot(res.Catalog, ctx, key, f) {
			keep = append(keep, f)
		}
	}
	if len(keep) == len(res.Report.Findings) {
		return res
	}
	rep, out := *res.Report, *res
	rep.Findings = keep
	out.Report = &rep
	return &out
}

func (s *server) apiBMSDir(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Dir string `json:"dir"`
	}
	if err := readJSON(w, r, &body); err != nil {
		httpErr(w, err)
		return
	}
	s.mu.Lock()
	s.set.BMSDir = filepath.Clean(body.Dir)
	s.set.KeyFile = ""
	s.saveSettings()
	s.mu.Unlock()
	ok := bmsdir.IsBMS(body.Dir)
	log.Printf("BMS folder set: %q (BMS: %v)", body.Dir, ok)
	writeJSON(w, map[string]bool{"ok": ok})
}

func (s *server) apiIgnore(w http.ResponseWriter, r *http.Request) {
	var b struct {
		KeyFile, Code, Title string
		On                   bool
	}
	if err := readJSON(w, r, &b); err != nil {
		httpErr(w, err)
		return
	}
	err := s.prof.Update(func(p *profile.Profile) bool { return p.SetIgnored(b.KeyFile, b.Code, b.Title, b.On) })
	if err != nil {
		httpErr(w, err)
		return
	}
	log.Printf("finding %q on %s: intended=%v", b.Title, b.KeyFile, b.On)
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) apiSettings(w http.ResponseWriter, r *http.Request) {
	var b struct {
		DebugLog    *bool `json:"debugLog"`
		AutoUpdate  *bool `json:"autoUpdate"`
		WithWindows *bool `json:"withWindows"`
		UseBrowser  *bool `json:"useBrowser"`
	}
	if err := readJSON(w, r, &b); err != nil {
		httpErr(w, err)
		return
	}
	s.mu.Lock()
	if b.DebugLog != nil {
		s.set.DebugLog = *b.DebugLog
		logx.SetVerbose(*b.DebugLog)
	}
	if b.AutoUpdate != nil {
		s.set.AutoUpdate = *b.AutoUpdate
	}
	if b.UseBrowser != nil {
		s.set.UseBrowser = *b.UseBrowser
	}
	if b.WithWindows != nil { // HKCU\...\Run "Glass Forge": the user's explicit choice, undone by unticking
		exe, err := os.Executable()
		if err == nil {
			err = autostart.Set(*b.WithWindows, exe, "-background")
		}
		if err != nil {
			s.mu.Unlock()
			httpErr(w, err)
			return
		}
		log.Printf("start with Windows: %v", *b.WithWindows)
	}
	s.saveSettings()
	s.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) apiProfileFolder(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Dir string `json:"dir"`
	}
	if err := readJSON(w, r, &b); err != nil {
		httpErr(w, err)
		return
	}
	dir := b.Dir
	if dir == "" {
		dir = filepath.Join(s.data, "profile")
	}
	if !filepath.IsAbs(dir) {
		httpErr(w, errors.New("give a full folder path, e.g. C:\\Users\\you\\OneDrive\\Glass Forge"))
		return
	}
	adopted, err := s.prof.MoveTo(dir)
	if err != nil {
		httpErr(w, err)
		return
	}
	s.mu.Lock()
	if b.Dir == "" {
		s.set.ProfileDir = ""
	} else {
		s.set.ProfileDir = filepath.Clean(dir)
	}
	s.notice = ""
	s.saveSettings()
	s.mu.Unlock()
	writeJSON(w, map[string]bool{"adopted": adopted})
}

func (s *server) apiProfileHistory(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, s.prof.History())
}

func (s *server) apiProfileRestore(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Name string `json:"name"`
	}
	if err := readJSON(w, r, &b); err != nil {
		httpErr(w, err)
		return
	}
	if err := s.prof.Restore(b.Name); err != nil {
		httpErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) apiProfileExport(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="Glass-Forge-profile-`+time.Now().Format("2006-01-02")+`.zip"`)
	if err := s.prof.Export(w); err != nil {
		log.Printf("export: %v", err)
	}
}

func (s *server) apiProfileImport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST", http.StatusMethodNotAllowed)
		return
	}
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 32<<20))
	if err != nil {
		httpErr(w, err)
		return
	}
	if err := s.prof.Import(b); err != nil {
		httpErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- update ----

func (s *server) checkUpdate() updateState {
	s.mu.Lock()
	if s.upd.State == "downloading" || s.upd.State == "restarting" {
		u := s.upd
		s.mu.Unlock()
		return u
	}
	s.upd.State, s.upd.Error = "checking", ""
	s.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	res, err := update.Check(ctx, s.manifest, version)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.upd.Checked = time.Now().Format("15:04")
	if err != nil && strings.Contains(err.Error(), "HTTP 404") {
		s.upd = updateState{State: "idle", Checked: s.upd.Checked, None: true}
		s.updM = nil
		log.Printf("update check: no release published yet")
		return s.upd
	}
	if err != nil {
		s.upd = updateState{State: "error", Error: err.Error(), Checked: s.upd.Checked}
		s.updM = nil
		log.Printf("update check: %v", err)
		return s.upd
	}
	s.upd.State, s.upd.Available, s.upd.Latest, s.upd.Changelog, s.upd.Manual = "idle", res.Available, res.Latest, res.Changelog, res.Manual
	s.updM = res.Manifest
	if res.Available {
		s.upd.State = "ready"
	}
	log.Printf("update check: current %s, latest %s, available %v", version, res.Latest, res.Available)
	return s.upd
}

func (s *server) apiUpdateCheck(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, s.checkUpdate())
}

// apiUpdateInstall downloads and verifies the new exe, swaps it in and
// restarts on the same port; the page follows /api/state.
func (s *server) apiUpdateInstall(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST", http.StatusMethodNotAllowed)
		return
	}
	s.mu.Lock()
	m := s.updM
	if m == nil || s.upd.State != "ready" {
		s.mu.Unlock()
		httpErr(w, errors.New("no update to install: check again"))
		return
	}
	s.upd.State, s.upd.Done, s.upd.Total, s.upd.Error = "downloading", 0, 0, ""
	port := s.port
	s.mu.Unlock()
	w.WriteHeader(http.StatusAccepted)
	go func() {
		defer logx.Crash("update install", false)
		fail := func(err error) {
			log.Printf("update: %v", err)
			s.mu.Lock()
			s.upd.State, s.upd.Error = "error", err.Error()
			s.mu.Unlock()
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		path, err := update.Stage(ctx, *m, "swap", func(done, total int64) {
			s.mu.Lock()
			s.upd.Done, s.upd.Total = done, total
			s.mu.Unlock()
		})
		if err != nil {
			fail(err)
			return
		}
		if err := update.Install("swap", path, nil); err != nil {
			fail(err)
			return
		}
		log.Printf("update: %s installed, restarting", m.Version)
		s.mu.Lock()
		s.upd.State = "restarting"
		s.mu.Unlock()
		time.Sleep(500 * time.Millisecond) // the page sees "restarting"
		os.Args = append([]string{os.Args[0]}, withoutPort(os.Args[1:])...)
		os.Args = append(os.Args, "-port", itoa(port))
		if err := update.Restart(s.stop); err != nil {
			fail(err)
		}
	}()
}

func withoutPort(args []string) []string {
	out := []string{}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "-port" || a == "--port" {
			i++
			continue
		}
		if len(a) > 6 && (a[:6] == "-port=" || (len(a) > 7 && a[:7] == "--port=")) {
			continue
		}
		out = append(out, a)
	}
	return out
}

// ---- debug ----

// apiDebugReport downloads a zip to attach to a bug report: the last 3
// session logs, crash reports, settings, profile, the last report and the
// BMS files the report was built from (DeviceSorting.txt, Falcon BMS
// User.cfg, the key file, RTTClient.ini). Nothing else of the BMS install.
func (s *server) apiDebugReport(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	set, last := s.set, s.last
	s.mu.Unlock()
	if r.Method != http.MethodGet {
		w.Header().Set("Content-Type", "application/zip")
		return // HEAD from the browser's download manager
	}
	log.Printf("debug report saved")
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="Glass-Forge-debug-`+time.Now().Format("20060102-1504")+`.zip"`)
	z := zip.NewWriter(w)
	defer z.Close()
	add := func(name string, b []byte) {
		if f, err := z.Create(name); err == nil {
			f.Write(b)
		}
	}
	addFile := func(name, path string) {
		if b, err := os.ReadFile(path); err == nil {
			add(name, b)
		}
	}
	info := map[string]any{"version": version, "os": runtime.GOOS + "/" + runtime.GOARCH, "go": runtime.Version(),
		"time": time.Now().Format(time.RFC3339), "settings": set, "profileDir": s.prof.Dir()}
	b, _ := json.MarshalIndent(info, "", "  ")
	add("info.json", b)
	for i, l := range logx.List() {
		if i < 3 {
			addFile("logs/"+filepath.Base(l), l)
		}
	}
	crashes, _ := filepath.Glob(filepath.Join(logx.Dir(), "crash-*.txt"))
	for _, c := range crashes {
		addFile("logs/"+filepath.Base(c), c)
	}
	addFile("profile.json", filepath.Join(s.prof.Dir(), "profile.json"))
	if last != nil {
		b, _ := json.MarshalIndent(last, "", "  ")
		add("report.json", b)
	}
	if bmsdir.IsBMS(set.BMSDir) {
		cfg := bmsdir.ConfigDir(set.BMSDir)
		for _, n := range []string{"DeviceSorting.txt", "Falcon BMS User.cfg"} {
			addFile("bms/"+n, filepath.Join(cfg, n))
		}
		if last != nil && last.Report != nil {
			addFile("bms/"+last.Report.KeyFile, filepath.Join(cfg, filepath.Base(last.Report.KeyFile)))
		}
		if p, ok := rtt.Find(set.BMSDir); ok {
			addFile("bms/RTTClient.ini", p)
		}
		if p, ok := rtt.FindServer(set.BMSDir); ok {
			addFile("bms/RTTServer.ini", p)
		}
	}
	if set.RTTDir != "" {
		addFile("rttremote/RTTClient.ini", filepath.Join(set.RTTDir, "RTTClient.ini"))
	}
}

// apiDebugOpen opens the log folder in Explorer.
func (s *server) apiDebugOpen(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST", http.StatusMethodNotAllowed)
		return
	}
	if err := openFolder(logx.Dir()); err != nil {
		httpErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func withWindows() bool {
	on, _ := autostart.Enabled()
	return on
}

// updateEvery: time between two update checks while Glass Forge runs.
const updateEvery = 6 * time.Hour

// periodicUpdateCheck checks for a new version and, the first time one is
// seen, says so near the clock (the page shows its banner as usual).
// Nothing is downloaded or installed without the user's click.
func (s *server) periodicUpdateCheck() {
	defer logx.Crash("update check", false)
	u := s.checkUpdate()
	if u.State != "ready" || u.Latest == "" {
		return
	}
	s.mu.Lock()
	first := s.notified != u.Latest
	s.notified = u.Latest
	s.mu.Unlock()
	if first {
		log.Printf("update: %s available, notification shown", u.Latest)
		tray.Notify("Glass Forge "+u.Latest+" is available", "Open Glass Forge and click Update now. Your profile and settings are kept.")
	}
}
