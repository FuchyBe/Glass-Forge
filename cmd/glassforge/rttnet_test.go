package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"glassforge/internal/safewrite"
)

// A display PC without BMS: only a copy of the RTTRemote folder. Glass Forge
// places its RTT displays there and points RTTClient at the main PC with the
// shared memory mirror; the main PC opens RTTServer to the network.
func TestRTTNetworkDisplayAndMainPC(t *testing.T) {
	const src = "../../testdata/bms"
	if _, err := os.Stat(filepath.Join(src, "Tools", "RTTRemote", "RTTServer.ini")); err != nil {
		t.Skip("testdata missing")
	}
	j, err := safewrite.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	newS := func() (*server, func(string, any) *httptest.ResponseRecorder) {
		s := newServer(t.TempDir(), "")
		s.learn = newLearner(s, j)
		h := s.routes()
		return s, func(path string, body any) *httptest.ResponseRecorder {
			m, b := http.MethodGet, []byte(nil)
			if body != nil {
				m, b = http.MethodPost, mustJSON(body)
			}
			rw := httptest.NewRecorder()
			h.ServeHTTP(rw, httptest.NewRequest(m, path, bytes.NewReader(b)))
			return rw
		}
	}

	// display PC
	rdir := t.TempDir()
	orig, _ := os.ReadFile(filepath.Join(src, "Tools", "RTTRemote", "RTTClient.ini"))
	os.WriteFile(filepath.Join(rdir, "RTTClient.ini"), orig, 0o644)
	_, call := newS()
	if rw := call("/api/screens", nil); !strings.Contains(rw.Body.String(), "RTTRemote folder") {
		t.Fatalf("no folder: %s", rw.Body)
	}
	if rw := call("/api/rttnet/dir", map[string]string{"dir": t.TempDir()}); rw.Code == 200 {
		t.Fatal("empty folder accepted")
	}
	if rw := call("/api/rttnet/dir", map[string]string{"dir": rdir}); rw.Code != 200 {
		t.Fatalf("dir: %d %s", rw.Code, rw.Body)
	}
	rw := call("/api/screens", nil)
	var sc struct {
		DisplayPC bool `json:"displayPC"`
		Cfg       any  `json:"cfg"`
		RTT       struct{ Path string }
	}
	json.Unmarshal(rw.Body.Bytes(), &sc)
	if !sc.DisplayPC || sc.Cfg != nil || !strings.HasPrefix(sc.RTT.Path, rdir) {
		t.Fatalf("screens on a display PC: %s", rw.Body)
	}
	body := map[string]any{"client": map[string]any{"networked": true, "host": "192.168.1.20", "port": 44000, "mirror": true}}
	rw = call("/api/rttnet/preview", body)
	if rw.Code != 200 || !strings.Contains(rw.Body.String(), "HOST = 192.168.1.20") {
		t.Fatalf("preview: %d %s", rw.Code, rw.Body)
	}
	if now, _ := os.ReadFile(filepath.Join(rdir, "RTTClient.ini")); !bytes.Equal(now, orig) {
		t.Fatal("preview wrote the file")
	}
	if rw = call("/api/rttnet/apply", body); rw.Code != 200 {
		t.Fatalf("apply: %d %s", rw.Code, rw.Body)
	}
	now, _ := os.ReadFile(filepath.Join(rdir, "RTTClient.ini"))
	for _, want := range []string{"NETWORKED = 1", "HOST = 192.168.1.20", "DATA_F4 = 1", "DATA_BMS = 1", "STRING_STR = 1"} {
		if !strings.Contains(string(now), want) {
			t.Errorf("missing %q", want)
		}
	}
	if !strings.Contains(string(now), "MFDLEFT_X = 2552") {
		t.Error("display positions lost")
	}
	if rw = call("/api/rttnet/apply", map[string]any{"client": map[string]any{"networked": true, "host": "", "port": 44000}}); rw.Code == 200 {
		t.Error("empty host accepted")
	}
	if rw = call("/api/rttnet/apply", map[string]any{"server": map[string]any{"port": 44000}}); rw.Code == 200 {
		t.Error("RTTServer.ini on a display PC")
	}

	// main PC with BMS: RTTServer listening on localhost only
	base := t.TempDir()
	copyTree(t, src, base)
	sp := filepath.Join(base, "Tools", "RTTRemote", "RTTServer.ini")
	sb, _ := os.ReadFile(sp)
	os.WriteFile(sp, []byte(strings.Replace(string(sb), "HOST = 0.0.0.0", "HOST = 127.0.0.1", 1)), 0o644)
	s2, call2 := newS()
	s2.set.BMSDir = base
	rw = call2("/api/rttnet", nil)
	if !strings.Contains(rw.Body.String(), `"local":true`) {
		t.Fatalf("server local not seen: %s", rw.Body)
	}
	if rw = call2("/api/rttnet/apply", map[string]any{"server": map[string]any{"port": 44000}}); rw.Code != 200 {
		t.Fatalf("server apply: %d %s", rw.Code, rw.Body)
	}
	now, _ = os.ReadFile(sp)
	if !strings.Contains(string(now), "HOST = 0.0.0.0") || !strings.Contains(string(now), "MULTICAST_HOST_v4 = 224.0.0.44") {
		t.Errorf("server ini:\n%s", now)
	}
	// both files are in the journal (Restore, Undo everything)
	if n := len(j.Entries()); n != 2 {
		t.Errorf("journal: %d entries", n)
	}
}

func mustJSON(v any) []byte { b, _ := json.Marshal(v); return b }

func TestCleanGlassURL(t *testing.T) {
	for in, want := range map[string]string{"": DefaultGlassURL, "192.168.1.20": "http://192.168.1.20:8740/", "pc:9000": "http://pc:9000/", "http://localhost:8740": "http://localhost:8740/", "https://x/y": "https://x/y"} {
		if got, ok := cleanGlassURL(in); !ok || got != want {
			t.Errorf("%q: %q %v", in, got, ok)
		}
	}
	for _, bad := range []string{"ftp://x", "http://u:p@x/", "javascript:alert(1)"} {
		if _, ok := cleanGlassURL(bad); ok {
			t.Errorf("accepted %q", bad)
		}
	}
}
