package appwin

import (
	"image"
	"reflect"
	"strings"
	"testing"

	"glassforge/internal/overlay"
)

func TestScaleAndMinTrack(t *testing.T) {
	if got := scale(900, 96); got != 900 {
		t.Errorf("scale 96 = %d", got)
	}
	if got := scale(900, 144); got != 1350 {
		t.Errorf("scale 144 = %d", got)
	}
	if got := scale(600, 0); got != 600 {
		t.Errorf("scale 0 dpi = %d", got)
	}
	if got := minTrack(120, image.Rectangle{}); got != image.Pt(1125, 750) {
		t.Errorf("minTrack 120 = %v", got)
	}
	// Never larger than a small monitor.
	if got := minTrack(144, image.Rect(0, 0, 1280, 680)); got != image.Pt(1280, 680) {
		t.Errorf("minTrack small screen = %v", got)
	}
}

func mons() []overlay.Monitor {
	return []overlay.Monitor{
		{Rect: image.Rect(-1920, 0, 0, 1080), Work: image.Rect(-1920, 0, 0, 1080)},
		{Rect: image.Rect(0, 0, 2560, 1440), Work: image.Rect(0, 0, 2560, 1400), Primary: true},
	}
}

func TestPlaceRectDefault(t *testing.T) {
	got := placeRect(image.Rectangle{}, mons(), 96)
	want := image.Rect(580, 250, 1980, 1150) // 1400 × 900 centred on the primary work area
	if got != want {
		t.Errorf("default = %v, want %v", got, want)
	}
	// Scaled, then clamped to 95 % of a small work area.
	got = placeRect(image.Rectangle{}, []overlay.Monitor{{Work: image.Rect(0, 0, 1920, 1040), Primary: true}}, 144)
	if got.Dx() != 1824 || got.Dy() != 988 || got.Min.X != 48 || got.Min.Y != 26 {
		t.Errorf("clamped default = %v", got)
	}
	// No monitor known.
	got = placeRect(image.Rectangle{}, nil, 96)
	if got.Dx() != 1400 || got.Dy() != 900 {
		t.Errorf("no monitor = %v", got)
	}
}

func TestPlaceRectRemembered(t *testing.T) {
	r := image.Rect(-1800, 100, -400, 1000) // on the left monitor
	if got := placeRect(r, mons(), 96); got != r {
		t.Errorf("remembered = %v, want %v", got, r)
	}
	// Too small: grown to the minimum, top-left kept.
	if got := placeRect(image.Rect(100, 100, 300, 200), mons(), 96); got != image.Rect(100, 100, 1000, 700) {
		t.Errorf("grown = %v", got)
	}
	// Title bar off every monitor (monitor unplugged): default.
	if got := placeRect(image.Rect(5000, 100, 6400, 1000), mons(), 96); got != image.Rect(580, 250, 1980, 1150) {
		t.Errorf("off-screen = %v", got)
	}
	// Title bar above the desktop: default.
	if got := placeRect(image.Rect(100, -900, 1500, 0), mons(), 96); got != image.Rect(580, 250, 1980, 1150) {
		t.Errorf("above = %v", got)
	}
	// Monitors unknown: trusted.
	if got := placeRect(image.Rect(5000, 100, 6400, 1000), nil, 96); got != image.Rect(5000, 100, 6400, 1000) {
		t.Errorf("unknown monitors = %v", got)
	}
}

func TestClassify(t *testing.T) {
	base := "http://127.0.0.1:8765/"
	for _, c := range []struct {
		url  string
		want linkKind
	}{
		{"http://127.0.0.1:8765/manual/", linkInternal},
		{"http://127.0.0.1:8765/manual/fr/#ch8", linkInternal},
		{"HTTP://127.0.0.1:8765/api/debug.zip", linkInternal},
		{"http://127.0.0.1:8766/", linkExternal},
		{"http://localhost:8765/", linkExternal},
		{"https://127.0.0.1:8765/", linkExternal},
		{"https://github.com/FuchyBe/glass-forge/releases", linkExternal},
		{"mailto:someone@example.com", linkExternal},
		{"about:blank", linkOther},
		{"blob:http://127.0.0.1:8765/1f2e", linkOther},
		{"data:text/plain,hi", linkOther},
		{"", linkOther},
	} {
		if got := classify(base, c.url); got != c.want {
			t.Errorf("classify(%q) = %d, want %d", c.url, got, c.want)
		}
	}
	// Default ports.
	if classify("http://127.0.0.1/", "http://127.0.0.1:80/x") != linkInternal {
		t.Error("default port 80 not matched")
	}
}

func TestVersions(t *testing.T) {
	v, ok := parseVersion("131.0.2903.70")
	if !ok || v != (version{131, 0, 2903, 70}) {
		t.Fatalf("parse = %v %v", v, ok)
	}
	if v.String() != "131.0.2903.70" {
		t.Errorf("String = %s", v)
	}
	if v, ok := parseVersion("120.0.1 beta"); !ok || v != (version{120, 0, 1, 0}) {
		t.Errorf("channel suffix: %v %v", v, ok)
	}
	for _, bad := range []string{"", "0.0.0.0", "1.2.3.4.5", "a.b", "131..1", "-1.0"} {
		if _, ok := parseVersion(bad); ok {
			t.Errorf("parseVersion(%q) accepted", bad)
		}
	}
	for _, c := range []struct {
		a, b string
		want int
	}{
		{"131.0.2903.70", minRuntime, 1},
		{"86.0.616.0", minRuntime, 0},
		{"86.0.615.99", minRuntime, -1},
		{"100.0.0.0", "99.9.9999.9999", 1},
		{"100.1.0.0", "100.0.9.9", 1},
	} {
		a, _ := parseVersion(c.a)
		b, _ := parseVersion(c.b)
		if got := a.compare(b); got != c.want {
			t.Errorf("compare(%s, %s) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}

func TestWinPaths(t *testing.T) {
	if got := winJoin(`C:\Program Files (x86)\`, `Microsoft\EdgeWebView\Application`, "131.0.1.2"); got != `C:\Program Files (x86)\Microsoft\EdgeWebView\Application\131.0.1.2` {
		t.Errorf("winJoin = %s", got)
	}
	if got := winBase(`C:\x\Application\131.0.1.2\`); got != "131.0.1.2" {
		t.Errorf("winBase = %s", got)
	}
	for goarch, want := range map[string]string{"amd64": "x64", "arm64": "arm64", "386": "x86"} {
		got, err := clientDLL(`C:\rt\131.0.1.2`, goarch)
		if err != nil || got != `C:\rt\131.0.1.2\EBWebView\`+want+`\EmbeddedBrowserWebView.dll` {
			t.Errorf("clientDLL %s = %s, %v", goarch, got, err)
		}
	}
	if _, err := archDir("riscv64"); err == nil {
		t.Error("riscv64 accepted")
	}
}

// fakeReg is a registry: "HKLM|path|name" → value.
type fakeReg map[string]string

func (f fakeReg) read(hkcu bool, path, name string) string {
	root := "HKLM"
	if hkcu {
		root = "HKCU"
	}
	return f[root+"|"+path+"|"+name]
}

func env(name string) string {
	return map[string]string{
		"ProgramFiles(x86)": `C:\Program Files (x86)`,
		"ProgramFiles":      `C:\Program Files`,
		"LOCALAPPDATA":      `C:\Users\fabian\AppData\Local`,
	}[name]
}

func TestRuntimeDirs(t *testing.T) {
	// Per-machine install: EBWebView, then pv under location, then the
	// default folders; per-user pv under LOCALAPPDATA.
	reg := fakeReg{
		"HKLM|" + keyClientState + "|EBWebView": `C:\Program Files (x86)\Microsoft\EdgeWebView\Application\131.0.2903.70`,
		"HKLM|" + keyClients + "|pv":            "131.0.2903.70",
		"HKLM|" + keyClients + "|location":      `C:\Program Files (x86)\Microsoft\EdgeWebView\Application`,
		"HKCU|" + keyClients + "|pv":            "130.0.1.1",
	}
	got := runtimeDirs(reg.read, env)
	want := []string{
		`C:\Program Files (x86)\Microsoft\EdgeWebView\Application\131.0.2903.70`,
		`C:\Program Files\Microsoft\EdgeWebView\Application\131.0.2903.70`,
		`C:\Users\fabian\AppData\Local\Microsoft\EdgeWebView\Application\130.0.1.1`,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("runtimeDirs =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	// Removed runtime (pv 0.0.0.0) and nothing else: no folder.
	if got := runtimeDirs(fakeReg{"HKLM|" + keyClients + "|pv": "0.0.0.0"}.read, env); len(got) != 0 {
		t.Errorf("removed runtime: %v", got)
	}

	// location already ending with the version.
	reg = fakeReg{
		"HKCU|" + keyClients + "|pv":       "131.0.1.1",
		"HKCU|" + keyClients + "|location": `D:\RT\131.0.1.1`,
	}
	got = runtimeDirs(reg.read, env)
	if len(got) != 2 || got[0] != `D:\RT\131.0.1.1` {
		t.Errorf("location with version: %v", got)
	}
}

func TestParseGUID(t *testing.T) {
	g, err := parseGUID("{4e8a3389-c9d8-4bd2-b6b5-124fee6cc14d}")
	if err != nil {
		t.Fatal(err)
	}
	want := guid{0x4e8a3389, 0xc9d8, 0x4bd2, [8]byte{0xb6, 0xb5, 0x12, 0x4f, 0xee, 0x6c, 0xc1, 0x4d}}
	if g != want {
		t.Errorf("parseGUID = %+v, want %+v", g, want)
	}
	if g2, err := parseGUID("00000000-0000-0000-C000-000000000046"); err != nil || g2.Data4[0] != 0xC0 || g2.Data4[7] != 0x46 {
		t.Errorf("IUnknown = %+v %v", g2, err)
	}
	for _, bad := range []string{"", "{1234}", "4e8a3389-c9d8-4bd2-b6b5-124fee6cc14", "zz8a3389-c9d8-4bd2-b6b5-124fee6cc14d"} {
		if _, err := parseGUID(bad); err == nil {
			t.Errorf("parseGUID(%q) accepted", bad)
		}
	}
}
