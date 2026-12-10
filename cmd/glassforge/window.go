package main

import (
	"fmt"
	"image"
	"log"
	"net/http"
	"path/filepath"
	"sync"
	"time"

	"glassforge/internal/appwin"
)

// Glass Forge's own window (WebView2, the Edge engine of Windows), showing
// the local page. Falls back to the default browser when WebView2 is missing
// or fails, or when the user prefers the browser (Settings).

type uiWin struct {
	mu  sync.Mutex
	win *appwin.Window
}

// showUI opens the window, or brings it to the front.
func (s *server) showUI() {
	url := fmt.Sprintf("http://127.0.0.1:%d/", s.port)
	s.mu.Lock()
	useBrowser, rect := s.set.UseBrowser, s.set.Window
	s.mu.Unlock()
	if useBrowser || !appwin.Available() {
		if err := openBrowser(url); err != nil {
			log.Printf("browser: %v", err)
		}
		return
	}
	s.ui.mu.Lock()
	defer s.ui.mu.Unlock()
	if s.ui.win != nil && !s.ui.win.Closed() {
		s.ui.win.Show()
		return
	}
	w, err := appwin.Open(appwin.Options{
		Title:   "Glass Forge",
		URL:     url,
		DataDir: filepath.Join(s.data, "webview"),
		Rect:    rect,
		OnClose: func(r image.Rectangle) {
			s.saveWindow(r)
			if s.in.virt.running() || s.inst.running() || s.background {
				log.Printf("window closed: Glass Forge keeps running near the clock")
				return
			}
			log.Printf("window closed: quit")
			s.stop()
		},
		OnExternal: func(u string) { openBrowser(u) },
	})
	if err != nil {
		log.Printf("window: %v; opening the browser instead", err)
		openBrowser(url)
		return
	}
	s.ui.win = w
}

func (s *server) saveWindow(r image.Rectangle) {
	if r.Empty() {
		return
	}
	s.mu.Lock()
	s.set.Window = r
	s.saveSettings()
	s.mu.Unlock()
}

// closeUI saves the window place and closes it (Glass Forge quits).
func (s *server) closeUI() {
	s.ui.mu.Lock()
	w := s.ui.win
	s.ui.win = nil
	s.ui.mu.Unlock()
	if w != nil {
		if !w.Closed() {
			s.saveWindow(w.Rect())
		}
		w.Close()
	}
}

// apiShow: a second launch asks the running copy to show its window.
func (s *server) apiShow(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST", http.StatusMethodNotAllowed)
		return
	}
	go s.showUI()
	writeJSON(w, map[string]any{"ok": true})
}

// askRunningCopy: true when the copy already running shows its window.
func askRunningCopy(port int) bool {
	allowForeground()
	c := http.Client{Timeout: 3 * time.Second}
	resp, err := c.Post(fmt.Sprintf("http://127.0.0.1:%d/api/show", port), "application/json", nil)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}
