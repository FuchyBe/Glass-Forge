// Glass Forge: visual setup and troubleshooting for Falcon BMS cockpit
// builders.
//
// The exe serves a local page on 127.0.0.1 (port 8722, or any free port)
// and opens it in the default browser. A second launch only opens the page
// of the copy already running. The exe quits when asked from the page, or
// when no page has pinged it for 90 s.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"glassforge/internal/overlay"
	"glassforge/internal/tray"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"glassforge/internal/bmsdir"
	"glassforge/internal/logx"
	"glassforge/internal/profile"
	"glassforge/internal/safewrite"
	"glassforge/internal/update"
)

var version = "dev"

// DefaultPort is tried first, so the page keeps its address across
// restarts and updates.
const DefaultPort = 8722

// ManifestURL is the update manifest: the latest GitHub release of the
// public repo (beta.json and its signature beta.json.sig are release assets).
const ManifestURL = "https://github.com/FuchyBe/Glass-Forge/releases/latest/download/beta.json"

func dataDir() string {
	if d := os.Getenv("GLASSFORGE_DATA"); d != "" { // tests
		return d
	}
	if d, err := os.UserConfigDir(); err == nil {
		return filepath.Join(d, "GlassForge")
	}
	return "."
}

func main() {
	defer logx.Crash("main", true)
	bmsFlag := flag.String("bms", "", "Falcon BMS folder (default: detected)")
	port := flag.Int("port", 0, "local port (0 = 8722, else any free port)")
	noBrowser := flag.Bool("no-browser", false, "do not open the browser")
	manifest := flag.String("manifest", ManifestURL, "update manifest URL")
	sim := flag.Bool("sim", false, "simulated controllers (demo and tests)")
	background := flag.Bool("background", false, "start without opening the page and keep running (Start with Windows)")
	flag.Parse()

	dd := dataDir()
	if _, err := logx.Start(filepath.Join(dd, "logs"), version); err != nil {
		fmt.Fprintln(os.Stderr, "log:", err)
	}
	os.Remove(filepath.Join(dd, "glassforge.log")) // alpha.1 log, replaced by logs\
	update.CleanupOld()

	s := newServer(dd, *manifest)
	logx.SetVerbose(s.set.DebugLog)
	if *bmsFlag != "" {
		s.set.BMSDir = *bmsFlag
	}
	if !bmsdir.IsBMS(s.set.BMSDir) {
		if d := bmsdir.Detect(); d != "" {
			s.set.BMSDir = d
		}
	}
	log.Printf("BMS: %q", s.set.BMSDir)
	pdir := s.set.ProfileDir
	if pdir == "" {
		pdir = filepath.Join(dd, "profile")
	}
	st, err := profile.Open(pdir, version)
	if err != nil {
		log.Printf("profile %s: %v, local folder used", pdir, err)
		st, err = profile.Open(filepath.Join(dd, "profile"), version)
		if err != nil {
			log.Fatal(err)
		}
		s.notice = "The profile folder " + pdir + " cannot be reached; the local copy is used."
	}
	s.prof = st
	if st.Notice != "" {
		s.notice = st.Notice
	}
	journal, err := safewrite.Open(filepath.Join(dd, "backups"))
	if err != nil {
		log.Fatal(err)
	}
	s.learn = newLearner(s, journal)
	s.in = newInputs(st, *sim)
	s.in.onHit = s.learn.feed
	s.in.configure(s.set.BMSDir, s.set.KeyFile)
	s.in.start()
	overlay.EnableDPI()
	s.inst.sim = *sim
	s.outs.sim = *sim
	s.applyInstruments()
	s.applyOutputs()
	s.applyLan()
	s.applyGlass()

	ln, err := listen(*port)
	if err != nil {
		log.Fatal(err)
	}
	if ln == nil { // another copy owns the port
		if *background {
			return // started with Windows while a copy already runs
		}
		log.Printf("already running: showing its window")
		if !askRunningCopy(DefaultPort) { // an older copy: its page in the browser
			openBrowser(fmt.Sprintf("http://127.0.0.1:%d/", DefaultPort))
		}
		return
	}
	s.port = ln.Addr().(*net.TCPAddr).Port
	url := fmt.Sprintf("http://127.0.0.1:%d/", s.port)
	log.Printf("page: %s", url)
	srv := &http.Server{Handler: localOnly(s.routes()), ErrorLog: log.Default(), ReadHeaderTimeout: 10 * time.Second}
	go srv.Serve(ln)
	s.background = *background
	stopTray, err := tray.Start("Glass Forge", func() { s.showUI() }, func() { s.stop() })
	if err != nil {
		log.Printf("tray: %v", err)
	}
	defer stopTray()
	if *background {
		log.Printf("background start: page not opened")
	} else if !*noBrowser {
		s.showUI()
	} else {
		fmt.Println(url)
	}
	if s.set.AutoUpdate {
		go func() {
			defer logx.Crash("update check", false)
			time.Sleep(3 * time.Second)
			s.checkUpdate()
		}()
	}

	tick := time.NewTicker(10 * time.Second)
	lastCheck := time.Now()
	for {
		select {
		case <-s.quit:
			log.Printf("quit")
			s.in.virt.shutdown()
			s.inst.shutdown()
			s.outs.shutdown()
			s.closeGlass()
			s.closeUI()
			return
		case <-tick.C:
			// Glass Forge may run for days near the clock (start with
			// Windows, instruments): look for a new version every 6 hours.
			if time.Since(lastCheck) >= updateEvery {
				lastCheck = time.Now()
				s.mu.Lock()
				auto := s.set.AutoUpdate
				s.mu.Unlock()
				if auto {
					go s.periodicUpdateCheck()
				}
			}
			if idle := s.idle(); idle > 90*time.Second {
				if s.in.virt.running() || s.inst.running() || s.outs.running() || s.glassShown() || *background {
					continue // the virtual controls, instruments, LED boards (or a start with Windows) keep Glass Forge running without a page
				}
				log.Printf("no page for %s, quit", idle.Round(time.Second))
				return
			}
		}
	}
}

// listen takes port, or DefaultPort then any free port. It returns nil, nil
// when DefaultPort belongs to another running Glass Forge. After an update
// the new copy waits up to 10 s for the old one to free its port.
func listen(port int) (net.Listener, error) {
	if port != 0 {
		var err error
		for i := 0; i < 40; i++ {
			var ln net.Listener
			if ln, err = net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port)); err == nil {
				return ln, nil
			}
			time.Sleep(250 * time.Millisecond)
		}
		log.Printf("port %d: %v, any free port", port, err)
		return net.Listen("tcp", "127.0.0.1:0")
	}
	if ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", DefaultPort)); err == nil {
		return ln, nil
	}
	if isGlassForge(DefaultPort) {
		return nil, nil
	}
	return net.Listen("tcp", "127.0.0.1:0")
}

func isGlassForge(port int) bool {
	c := http.Client{Timeout: 2 * time.Second}
	r, err := c.Get(fmt.Sprintf("http://127.0.0.1:%d/api/hello", port))
	if err != nil {
		return false
	}
	defer r.Body.Close()
	var h struct{ App string }
	json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&h)
	return h.App == "glassforge"
}

// localOnly refuses requests whose Host is not the loopback address, so a
// web page elsewhere cannot drive the local server (DNS rebinding), and
// cross-site POSTs (a page on another site posting to 127.0.0.1).
func localOnly(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			host = r.Host
		}
		if host != "127.0.0.1" && host != "localhost" {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if o := r.Header.Get("Origin"); o != "" && o != "http://"+r.Host {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
		}
		h.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(v)
}

func httpErr(w http.ResponseWriter, err error) {
	log.Printf("api: %v", err)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusBadRequest)
	json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) error {
	if r.Method != http.MethodPost {
		return errors.New("POST only")
	}
	return json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(v)
}

func itoa(i int) string { return strconv.Itoa(i) }
