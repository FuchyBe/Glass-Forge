// Glass Forge: visual setup and troubleshooting for Falcon BMS cockpit
// builders. Step 1: the troubleshoot report of a key file.
//
// The exe serves a local page on 127.0.0.1 and opens it in the default
// browser. It quits when asked from the page, or when no page has pinged it
// for a minute.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"glassforge/internal/app"
	"glassforge/internal/bmsdir"
	"glassforge/web"
)

var version = "dev"

type settings struct {
	BMSDir string `json:"bmsDir"`
}

type server struct {
	mu       sync.Mutex
	set      settings
	setPath  string
	lastPing time.Time
	quit     chan struct{}
}

func dataDir() string {
	if d, err := os.UserConfigDir(); err == nil {
		return filepath.Join(d, "GlassForge")
	}
	return "."
}

func main() {
	bmsFlag := flag.String("bms", "", "Falcon BMS folder (default: detected)")
	port := flag.Int("port", 0, "local port (0 = any free port)")
	noBrowser := flag.Bool("nobrowser", false, "do not open the browser")
	flag.Parse()

	dd := dataDir()
	os.MkdirAll(dd, 0o755)
	if f, err := os.OpenFile(filepath.Join(dd, "glassforge.log"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644); err == nil {
		log.SetOutput(f)
	}
	log.Printf("Glass Forge %s", version)

	s := &server{setPath: filepath.Join(dd, "settings.json"), quit: make(chan struct{}), lastPing: time.Now()}
	if b, err := os.ReadFile(s.setPath); err == nil {
		json.Unmarshal(b, &s.set)
	}
	if *bmsFlag != "" {
		s.set.BMSDir = *bmsFlag
	}
	if !bmsdir.IsBMS(s.set.BMSDir) {
		s.set.BMSDir = bmsdir.Detect()
	}
	log.Printf("BMS: %q", s.set.BMSDir)

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(web.Index)
	})
	mux.HandleFunc("/api/report", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		dir := s.set.BMSDir
		s.lastPing = time.Now()
		s.mu.Unlock()
		writeJSON(w, app.Analyze(dir, r.URL.Query().Get("key")))
	})
	mux.HandleFunc("/api/bmsdir", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST", http.StatusMethodNotAllowed)
			return
		}
		var body struct {
			Dir string `json:"dir"`
		}
		json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body)
		s.mu.Lock()
		s.set.BMSDir = filepath.Clean(body.Dir)
		b, _ := json.MarshalIndent(s.set, "", "  ")
		os.WriteFile(s.setPath, b, 0o644)
		s.mu.Unlock()
		writeJSON(w, map[string]bool{"ok": bmsdir.IsBMS(body.Dir)})
	})
	mux.HandleFunc("/api/ping", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.lastPing = time.Now()
		s.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/api/quit", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST", http.StatusMethodNotAllowed)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		go func() { time.Sleep(200 * time.Millisecond); close(s.quit) }()
	})

	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", *port))
	if err != nil {
		log.Fatal(err)
	}
	url := "http://" + ln.Addr().String() + "/"
	log.Printf("page: %s", url)
	go http.Serve(ln, localOnly(mux))
	if !*noBrowser {
		if err := openBrowser(url); err != nil {
			log.Printf("browser: %v", err)
		}
	} else {
		fmt.Println(url)
	}

	tick := time.NewTicker(10 * time.Second)
	for {
		select {
		case <-s.quit:
			log.Printf("quit")
			return
		case <-tick.C:
			s.mu.Lock()
			idle := time.Since(s.lastPing)
			s.mu.Unlock()
			if idle > 90*time.Second {
				log.Printf("no page for %s, quit", idle.Round(time.Second))
				return
			}
		}
	}
}

// localOnly refuses requests whose Host is not the loopback address, so a
// web page elsewhere cannot drive the local server (DNS rebinding).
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
		h.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(v)
}
