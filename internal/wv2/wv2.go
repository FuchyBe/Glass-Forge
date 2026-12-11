// Package wv2 is the WebView2 plumbing shared by the windows of Glass Forge
// that host Microsoft Edge WebView2 (internal/appwin, the app window, and
// internal/webwin, the borderless cockpit pages): finding the Evergreen
// WebView2 Runtime without WebView2Loader.dll, loading its
// EmbeddedBrowserWebView.dll, and calling COM interfaces in pure Go
// (vtables, Go COM objects for the completion and event handlers).
//
// The code was in internal/appwin until the cockpit pages needed it too;
// the origin credits (go-webview2, Wails) moved with it (loader_windows.go).
//
// This file holds the parts that do not need Windows (runtime search order,
// versions, GUIDs), so that they are tested everywhere.
package wv2

import (
	"fmt"
	"strconv"
	"strings"
)

// Registry keys of the Evergreen WebView2 Runtime (stable channel), as the
// official loader reads them.
const (
	runtimeGUID    = "{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}"
	keyClientState = `SOFTWARE\Microsoft\EdgeUpdate\ClientState\` + runtimeGUID
	keyClients     = `SOFTWARE\Microsoft\EdgeUpdate\Clients\` + runtimeGUID

	// MinRuntime is the first runtime the SDK supports.
	MinRuntime = "86.0.616.0"
)

// Version is a runtime version a.b.c.d.
type Version [4]int

// ParseVersion reads "131.0.2903.70" (a channel suffix after a space is
// ignored). "0.0.0.0", written by EdgeUpdate when the runtime is removed,
// is not a version.
func ParseVersion(s string) (Version, bool) {
	var v Version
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
	return v, v != Version{}
}

// Compare returns -1, 0 or 1.
func (v Version) Compare(o Version) int {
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

func (v Version) String() string {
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
		if _, ok := ParseVersion(pv); !ok {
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

// GUID is a Windows GUID (16 bytes).
type GUID struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

// MustGUID parses "{xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx}" (braces
// optional); it panics on a malformed constant.
func MustGUID(s string) GUID {
	g, err := ParseGUID(s)
	if err != nil {
		panic(err)
	}
	return g
}

// ParseGUID parses "{xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx}" (braces
// optional).
func ParseGUID(s string) (GUID, error) {
	var g GUID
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
