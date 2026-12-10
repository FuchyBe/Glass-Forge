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
// This file holds the parts that do not need Windows (runtime search order,
// versions, window placement, links), so that they are tested everywhere.
package appwin

import (
	"fmt"
	"image"
	"net/url"
	"strconv"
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

// ---- WebView2 runtime ----

// Registry keys of the Evergreen WebView2 Runtime (stable channel), as the
// official loader reads them.
const (
	runtimeGUID    = "{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}"
	keyClientState = `SOFTWARE\Microsoft\EdgeUpdate\ClientState\` + runtimeGUID
	keyClients     = `SOFTWARE\Microsoft\EdgeUpdate\Clients\` + runtimeGUID
	minRuntime     = "86.0.616.0" // first runtime the SDK supports
)

// version is a runtime version a.b.c.d.
type version [4]int

// parseVersion reads "131.0.2903.70" (a channel suffix after a space is
// ignored). "0.0.0.0", written by EdgeUpdate when the runtime is removed,
// is not a version.
func parseVersion(s string) (version, bool) {
	var v version
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, ' '); i >= 0 {
		s = s[:i]
	}
	parts := strings.Split(s, ".")
	if s == "" || len(parts) > 4 {
		return v, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return v, false
		}
		v[i] = n
	}
	return v, v != version{}
}

func (v version) compare(o version) int {
	for i := range v {
		switch {
		case v[i] < o[i]:
			return -1
		case v[i] > o[i]:
			return 1
		}
	}
	return 0
}

func (v version) String() string {
	return fmt.Sprintf("%d.%d.%d.%d", v[0], v[1], v[2], v[3])
}

// winJoin joins Windows path elements with a backslash.
func winJoin(parts ...string) string {
	var out []string
	for i, p := range parts {
		if i > 0 {
			p = strings.TrimLeft(p, `\/`)
		}
		if i < len(parts)-1 {
			p = strings.TrimRight(p, `\/`)
		}
		if p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, `\`)
}

// winBase is the last element of a Windows path.
func winBase(p string) string {
	p = strings.TrimRight(p, `\/`)
	if i := strings.LastIndexAny(p, `\/`); i >= 0 {
		return p[i+1:]
	}
	return p
}

// regReader reads a string value under HKEY_LOCAL_MACHINE (hkcu false) or
// HKEY_CURRENT_USER, in the 32-bit (WOW6432Node) view then the 64-bit one;
// "" when absent.
type regReader func(hkcu bool, path, name string) string

// runtimeDirs lists, in the order the official loader prefers them
// (per-machine first, then per-user), the folders that may hold the
// runtime, each ending in its version: ClientState\EBWebView, then
// Clients\pv under Clients\location or the default install folders.
func runtimeDirs(read regReader, getenv func(string) string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(d string) {
		k := strings.ToLower(d)
		if d != "" && !seen[k] {
			seen[k] = true
			out = append(out, d)
		}
	}
	for _, hkcu := range []bool{false, true} {
		add(read(hkcu, keyClientState, "EBWebView"))
		pv := strings.TrimSpace(read(hkcu, keyClients, "pv"))
		if _, ok := parseVersion(pv); !ok {
			continue
		}
		if loc := strings.TrimSpace(read(hkcu, keyClients, "location")); loc != "" {
			if strings.EqualFold(winBase(loc), pv) {
				add(loc)
			} else {
				add(winJoin(loc, pv))
			}
		}
		if hkcu {
			if la := getenv("LOCALAPPDATA"); la != "" {
				add(winJoin(la, `Microsoft\EdgeWebView\Application`, pv))
			}
			continue
		}
		for _, env := range []string{"ProgramFiles(x86)", "ProgramFiles"} {
			if pf := getenv(env); pf != "" {
				add(winJoin(pf, `Microsoft\EdgeWebView\Application`, pv))
			}
		}
	}
	return out
}

// archDir is the EBWebView sub-folder for a Go architecture.
func archDir(goarch string) (string, error) {
	switch goarch {
	case "amd64":
		return "x64", nil
	case "arm64":
		return "arm64", nil
	case "386":
		return "x86", nil
	}
	return "", fmt.Errorf("WebView2: unsupported architecture %s", goarch)
}

// clientDLL is the runtime DLL inside a runtime folder.
func clientDLL(dir, goarch string) (string, error) {
	a, err := archDir(goarch)
	if err != nil {
		return "", err
	}
	return winJoin(dir, "EBWebView", a, "EmbeddedBrowserWebView.dll"), nil
}

// ---- COM ----

// guid is a Windows GUID (16 bytes).
type guid struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

// mustGUID parses "{xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx}" (braces
// optional); it panics on a malformed constant.
func mustGUID(s string) guid {
	g, err := parseGUID(s)
	if err != nil {
		panic(err)
	}
	return g
}

func parseGUID(s string) (guid, error) {
	var g guid
	t := strings.TrimSuffix(strings.TrimPrefix(s, "{"), "}")
	f := strings.Split(t, "-")
	if len(f) != 5 || len(f[0]) != 8 || len(f[1]) != 4 || len(f[2]) != 4 || len(f[3]) != 4 || len(f[4]) != 12 {
		return g, fmt.Errorf("bad GUID %q", s)
	}
	d1, err1 := strconv.ParseUint(f[0], 16, 32)
	d2, err2 := strconv.ParseUint(f[1], 16, 16)
	d3, err3 := strconv.ParseUint(f[2], 16, 16)
	if err1 != nil || err2 != nil || err3 != nil {
		return g, fmt.Errorf("bad GUID %q", s)
	}
	g.Data1, g.Data2, g.Data3 = uint32(d1), uint16(d2), uint16(d3)
	rest := f[3] + f[4]
	for i := range g.Data4 {
		b, err := strconv.ParseUint(rest[2*i:2*i+2], 16, 8)
		if err != nil {
			return g, fmt.Errorf("bad GUID %q", s)
		}
		g.Data4[i] = byte(b)
	}
	return g, nil
}
