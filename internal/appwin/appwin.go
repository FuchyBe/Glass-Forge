// Package appwin gives Glass Forge a window of its own: a native Win32
// window hosting Microsoft Edge WebView2, which shows the local page served
// by the app (http://127.0.0.1:PORT/). No WebView2Loader.dll is shipped: the
// Evergreen WebView2 Runtime installed on the PC is found the way the
// official loader finds it, and its EmbeddedBrowserWebView.dll is called
// directly. When the runtime is missing or anything fails, Open returns an
// error quickly and the caller opens the page in the default browser.
//
// Outside Windows, Available is false and Open returns an error.
//
// The runtime search and the COM plumbing are in internal/wv2, shared with
// internal/webwin.
//
// This file holds the parts that do not need Windows (window placement,
// links), so that they are tested everywhere.
package appwin

import (
	"image"
	"net/url"
	"strings"

	"glassforge/internal/overlay"
)

// Options describes a window.
type Options struct {
	Title   string
	URL     string // first page, normally http://127.0.0.1:PORT/
	DataDir string // WebView2 user data folder, under %APPDATA%\GlassForge

	// Rect is the window rectangle (virtual-desktop pixels, frame
	// included). Zero: 1400 × 900 (scaled to the DPI) centred on the
	// primary monitor. A rectangle whose title bar is off every monitor is
	// replaced by the default.
	Rect image.Rectangle

	// OnClose runs (in a goroutine of its own) after the user closed the
	// window, with its last normal (not minimised, not maximised)
	// rectangle. Close does not call it.
	OnClose func(r image.Rectangle)

	// OnExternal receives the links that must leave the app (another
	// origin than URL, mailto:), in a goroutine of its own. Nil: such a
	// link is left to WebView2.
	OnExternal func(url string)

	// DevTools enables the developer tools (F12, "Inspect"). Keep it false
	// in a release.
	DevTools bool

	// child marks a window opened by the page (the manual): it takes the
	// title of its document and a light background.
	child bool
	// origin is the URL whose origin counts as "inside the app" (the main
	// window's URL, also for its children).
	origin string
}

const (
	defaultW, defaultH = 1400, 900 // at 96 DPI
	minW, minH         = 900, 600  // at 96 DPI
)

// scale converts a size at 96 DPI to dpi.
func scale(v, dpi int) int {
	if dpi <= 0 {
		dpi = 96
	}
	return (v*dpi + 48) / 96
}

// minTrack is the smallest window size at dpi, never larger than the work
// area of the monitor (when known).
func minTrack(dpi int, work image.Rectangle) image.Point {
	p := image.Pt(scale(minW, dpi), scale(minH, dpi))
	if !work.Empty() {
		p.X = min(p.X, work.Dx())
		p.Y = min(p.Y, work.Dy())
	}
	return p
}

// primaryWork is the work area of the primary monitor (the first one if
// none is marked primary, 1920 × 1040 if the list is empty).
func primaryWork(mons []overlay.Monitor) image.Rectangle {
	for _, m := range mons {
		if m.Primary && !m.Work.Empty() {
			return m.Work
		}
	}
	for _, m := range mons {
		if !m.Work.Empty() {
			return m.Work
		}
	}
	return image.Rect(0, 0, 1920, 1040)
}

// titleVisible reports whether enough of the title bar of r lies on a
// monitor for the user to grab it.
func titleVisible(r image.Rectangle, mons []overlay.Monitor, dpi int) bool {
	bar := image.Rect(r.Min.X, r.Min.Y, r.Max.X, r.Min.Y+scale(32, dpi))
	for _, m := range mons {
		work := m.Work
		if work.Empty() {
			work = m.Rect
		}
		in := bar.Intersect(work)
		if in.Dx() >= scale(120, dpi) && in.Dy() >= scale(16, dpi) {
			return true
		}
	}
	return false
}

// placeRect returns where to open the window: r when it is usable (grown
// to the minimum size), else the default size centred on the primary
// monitor's work area. mons empty (monitors unknown): r is trusted.
func placeRect(r image.Rectangle, mons []overlay.Monitor, dpi int) image.Rectangle {
	r = r.Canon()
	if !r.Empty() && (len(mons) == 0 || titleVisible(r, mons, dpi)) {
		m := minTrack(dpi, image.Rectangle{})
		if r.Dx() < m.X {
			r.Max.X = r.Min.X + m.X
		}
		if r.Dy() < m.Y {
			r.Max.Y = r.Min.Y + m.Y
		}
		return r
	}
	work := primaryWork(mons)
	w, h := scale(defaultW, dpi), scale(defaultH, dpi)
	w = min(w, work.Dx()*95/100)
	h = min(h, work.Dy()*95/100)
	x := work.Min.X + (work.Dx()-w)/2
	y := work.Min.Y + (work.Dy()-h)/2
	return image.Rect(x, y, x+w, y+h)
}

// ---- links ----

type linkKind int

const (
	linkOther    linkKind = iota // about:, blob:, data:… left to WebView2
	linkInternal                 // same origin as the app
	linkExternal                 // another site, mailto:
)

// origin returns scheme://host:port with the default port filled in, or ""
// for a URL without a network origin.
func origin(u *url.URL) string {
	s := strings.ToLower(u.Scheme)
	port := u.Port()
	if port == "" {
		switch s {
		case "http":
			port = "80"
		case "https":
			port = "443"
		}
	}
	h := strings.ToLower(u.Hostname())
	if h == "" {
		return ""
	}
	return s + "://" + h + ":" + port
}

// classify tells where target (a link the page follows or opens) belongs,
// compared with base (the app's URL).
func classify(base, target string) linkKind {
	t, err := url.Parse(strings.TrimSpace(target))
	if err != nil {
		return linkOther
	}
	switch strings.ToLower(t.Scheme) {
	case "http", "https":
		b, err := url.Parse(base)
		if err == nil {
			if o := origin(b); o != "" && o == origin(t) {
				return linkInternal
			}
		}
		return linkExternal
	case "mailto":
		return linkExternal
	}
	return linkOther
}
