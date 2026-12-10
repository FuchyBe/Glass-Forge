package rtt

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const realINI = "../../testdata/bms/Tools/RTTRemote/RTTClient.ini"
const realCfg = "../../testdata/bms/User/Config/Falcon BMS User.cfg"

func readReal(t *testing.T, p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		t.Skip("testdata missing")
	}
	return string(b)
}

func TestRoundTripAndLayout(t *testing.T) {
	src := readReal(t, realINI)
	f := Parse(src)
	if f.String() != src {
		t.Fatal("round trip changed the file")
	}
	if f.EOL() != "\r\n" || !f.GeneratedByHelios() {
		t.Errorf("eol %q helios %v", f.EOL(), f.GeneratedByHelios())
	}
	r := f.Get("MFDRIGHT")
	if !r.Use || !r.OnTop || r.X != 539 || r.Y != 2266 || r.W != 630 || r.H != 628 || len(r.Missing) != 0 {
		t.Errorf("MFDRIGHT %+v", r)
	}
	if h := f.Get("HUD"); h.Use || h.W != 600 || len(h.Missing) != 0 {
		t.Errorf("HUD %+v", h)
	}
	in := f.Info()
	if in.Renderer != "0" || in.Networked || in.Host != "127.0.0.1" || in.Port != "44000" || in.FPS != "30" {
		t.Errorf("info %+v", in)
	}
	// setting the same values changes nothing
	for _, d := range f.Layout() {
		f.Set(d.Name, d.Use, d.Rect, d.OnTop)
	}
	if f.String() != src {
		t.Error("setting the current values changed the file")
	}
}

func TestSetMovesOnlyThoseLines(t *testing.T) {
	src := readReal(t, realINI)
	f := Parse(src)
	if err := f.Set("MFDLEFT", true, Rect{2560, 2255, 640, 639}, true); err != nil {
		t.Fatal(err)
	}
	out := f.String()
	d := Diff(src, out)
	want := []DiffLine{{"-", 21, "MFDLEFT_X = 2552"}, {"+", 21, "MFDLEFT_X = 2560"}, {"-", 23, "MFDLEFT_W = 633"}, {"+", 23, "MFDLEFT_W = 640"}}
	if len(d) != len(want) {
		t.Fatalf("diff %v", d)
	}
	for i := range want {
		if d[i] != want[i] {
			t.Errorf("diff %d: %v want %v", i, d[i], want[i])
		}
	}
	if strings.Count(out, "\r\n") != strings.Count(src, "\r\n") || strings.Contains(strings.ReplaceAll(out, "\r\n", ""), "\n") {
		t.Error("line endings changed")
	}
	i := strings.Index(out, "# BMS-CPD")
	j := strings.Index(src, "# BMS-CPD")
	if i < 0 || out[i:] != src[j:] {
		t.Error("BMS-CPD block changed")
	}
	if strings.Contains(out, Section) {
		t.Error("section added though no key was missing")
	}
	if Parse(out).Get("MFDLEFT").X != 2560 {
		t.Error("value not read back")
	}
	if err := f.Set("FOO", true, Rect{}, false); err == nil {
		t.Error("unknown display accepted")
	}
}

func TestMissingKeysAppended(t *testing.T) {
	src := "RENDERER = 0\nUSE_MFDLEFT = 1\nMFDLEFT_X = 10" // LF, no final newline
	f := Parse(src)
	f.Set("MFDLEFT", true, Rect{10, 20, 300, 300}, false)
	f.Set("HUD", false, Rect{0, 0, 600, 600}, false) // unused and absent: nothing added
	want := "RENDERER = 0\nUSE_MFDLEFT = 1\nMFDLEFT_X = 10\n# Glass Forge\nMFDLEFT_Y = 20\nMFDLEFT_W = 300\nMFDLEFT_H = 300\nMFDLEFT_ONTOP = 0\n"
	if got := f.String(); got != want {
		t.Errorf("got %q", got)
	}
	// a new file is written with CRLF
	n := Parse("")
	n.Set("DED", true, Rect{1, 2, 3, 4}, true)
	if !strings.HasPrefix(n.String(), "# Glass Forge\r\nUSE_DED = 1\r\n") {
		t.Errorf("new file %q", n.String())
	}
}

func TestFind(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "tools", "rttremote"), 0o755)
	os.WriteFile(filepath.Join(dir, "tools", "rttremote", "rttclient.INI"), []byte("x"), 0o644)
	if p, ok := Find(dir); !ok || filepath.Base(p) != "rttclient.INI" {
		t.Errorf("find %q %v", p, ok)
	}
	if p, ok := Find(t.TempDir()); ok || filepath.Base(p) != "RTTClient.ini" {
		t.Errorf("missing %q %v", p, ok)
	}
}

func TestUserCfgReal(t *testing.T) {
	src := readReal(t, realCfg)
	st := ReadCfg(src)
	if !st.Marker || st.Above != "" || st.Below != "1" || st.Effective != "1" {
		t.Errorf("state %+v", st)
	}
	// the only line is below the marker: one is added above, below unchanged
	out, ch := EnableExport(src)
	if !ch {
		t.Fatal("not changed")
	}
	mi := strings.Index(out, "// LAUNCHER OVERRIDES")
	ai := strings.Index(out, "set g_bExportRTTTextures 1 // Glass Forge")
	if ai < 0 || ai > mi {
		t.Fatalf("line not above the marker:\n%s", out)
	}
	if out[mi:] != src[strings.Index(src, "// LAUNCHER OVERRIDES"):] {
		t.Error("lines below the marker changed")
	}
	if !strings.Contains(out, "RTT displays\r\n// LAUNCHER") {
		t.Error("CRLF not kept")
	}
	if d := Diff(src, out); len(d) != 1 || d[0].Op != "+" || d[0].Line != 13 {
		t.Errorf("diff %v", d)
	}
	if again, ch := EnableExport(out); ch || again != out {
		t.Error("second call changed the file")
	}
}

func TestUserCfgCases(t *testing.T) {
	// a 0 above the marker becomes 1, its comment is kept
	src := "set a 1\n  set g_bExportRTTTextures 0 // mine\nset b 2\n// LAUNCHER OVERRIDES BEGIN HERE - DO NOT EDIT\nset g_bExportRTTTextures 0 // LAUNCHER OVERRIDE\n"
	out, ch := EnableExport(src)
	want := "set a 1\n  set g_bExportRTTTextures 1 // mine\nset b 2\n// LAUNCHER OVERRIDES BEGIN HERE - DO NOT EDIT\nset g_bExportRTTTextures 0 // LAUNCHER OVERRIDE\n"
	if !ch || out != want {
		t.Errorf("got %q", out)
	}
	if st := ReadCfg(out); st.Above != "1" || st.Below != "0" || st.Effective != "0" {
		t.Errorf("state %+v", st)
	}
	// no marker, no final newline: appended at the end
	out, _ = EnableExport("set a 1")
	if out != "set a 1\r\nset g_bExportRTTTextures 1 // Glass Forge: RTT displays\r\n" {
		t.Errorf("no marker %q", out)
	}
	// empty or missing file
	out, _ = EnableExport("")
	if !strings.HasPrefix(out, "set g_bExportRTTTextures 1") {
		t.Errorf("empty %q", out)
	}
	// commented line does not count
	if st := ReadCfg("// set g_bExportRTTTextures 1\n"); st.Effective != "" {
		t.Errorf("comment read %+v", st)
	}
}
