package wv2

import (
	"reflect"
	"strings"
	"testing"
)

func TestVersions(t *testing.T) {
	v, ok := ParseVersion("131.0.2903.70")
	if !ok || v != (Version{131, 0, 2903, 70}) {
		t.Fatalf("parse = %v %v", v, ok)
	}
	if v.String() != "131.0.2903.70" {
		t.Errorf("String = %s", v)
	}
	if v, ok := ParseVersion("120.0.1 beta"); !ok || v != (Version{120, 0, 1, 0}) {
		t.Errorf("channel suffix: %v %v", v, ok)
	}
	for _, bad := range []string{"", "0.0.0.0", "1.2.3.4.5", "a.b", "131..1", "-1.0"} {
		if _, ok := ParseVersion(bad); ok {
			t.Errorf("ParseVersion(%q) accepted", bad)
		}
	}
	for _, c := range []struct {
		a, b string
		want int
	}{
		{"131.0.2903.70", MinRuntime, 1},
		{"86.0.616.0", MinRuntime, 0},
		{"86.0.615.99", MinRuntime, -1},
		{"100.0.0.0", "99.9.9999.9999", 1},
		{"100.1.0.0", "100.0.9.9", 1},
	} {
		a, _ := ParseVersion(c.a)
		b, _ := ParseVersion(c.b)
		if got := a.Compare(b); got != c.want {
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
	g, err := ParseGUID("{4e8a3389-c9d8-4bd2-b6b5-124fee6cc14d}")
	if err != nil {
		t.Fatal(err)
	}
	want := GUID{0x4e8a3389, 0xc9d8, 0x4bd2, [8]byte{0xb6, 0xb5, 0x12, 0x4f, 0xee, 0x6c, 0xc1, 0x4d}}
	if g != want {
		t.Errorf("ParseGUID = %+v, want %+v", g, want)
	}
	if g2, err := ParseGUID("00000000-0000-0000-C000-000000000046"); err != nil || g2.Data4[0] != 0xC0 || g2.Data4[7] != 0x46 {
		t.Errorf("IUnknown = %+v %v", g2, err)
	}
	for _, bad := range []string{"", "{1234}", "4e8a3389-c9d8-4bd2-b6b5-124fee6cc14", "zz8a3389-c9d8-4bd2-b6b5-124fee6cc14d"} {
		if _, err := ParseGUID(bad); err == nil {
			t.Errorf("ParseGUID(%q) accepted", bad)
		}
	}
}
