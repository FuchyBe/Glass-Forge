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

func copyTree(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.Walk(src, func(p string, fi os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		if fi.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		if !strings.Contains(rel, "Config") && !strings.Contains(rel, "RTTRemote") {
			return nil // only the files the Screens page reads
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestScreensPreviewApplyUndo(t *testing.T) {
	const src = "../../testdata/bms"
	if _, err := os.Stat(filepath.Join(src, "Tools", "RTTRemote", "RTTClient.ini")); err != nil {
		t.Skip("testdata missing")
	}
	base := t.TempDir()
	copyTree(t, src, base)
	ini := filepath.Join(base, "Tools", "RTTRemote", "RTTClient.ini")
	orig, _ := os.ReadFile(ini)
	cfgOrig, _ := os.ReadFile(filepath.Join(base, "User", "Config", "Falcon BMS User.cfg"))

	s := newServer(t.TempDir(), "")
	s.set.BMSDir = base
	j, err := safewrite.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s.learn = newLearner(s, j)
	h := s.routes()
	call := func(path string, body any) *httptest.ResponseRecorder {
		var b []byte
		if body != nil {
			b, _ = json.Marshal(body)
		}
		m := http.MethodGet
		if body != nil {
			m = http.MethodPost
		}
		rq := httptest.NewRequest(m, path, bytes.NewReader(b))
		rw := httptest.NewRecorder()
		h.ServeHTTP(rw, rq)
		return rw
	}
	t.Setenv("GLASSFORGE_MONITORS", "0,0,3840,2160;447,2160,800,800")
	var st struct {
		Monitors []struct{ X, W int }
		RTT      struct {
			Layout []screenDisplay
		}
		Cfg cfgInfo
	}
	json.Unmarshal(call("/api/screens", nil).Body.Bytes(), &st)
	if len(st.Monitors) != 2 || len(st.RTT.Layout) != 7 || !st.Cfg.OK {
		t.Fatalf("state %+v", st)
	}
	lay := st.RTT.Layout
	for i := range lay {
		if lay[i].Name == "MFDRIGHT" {
			lay[i].X += 10
		}
	}
	body := map[string]any{"displays": lay}
	var pv struct {
		RTT struct {
			Changed bool
			Diff    []struct{ Op, Text string }
		}
		Cfg *struct{}
	}
	rw := call("/api/screens/preview", body)
	json.Unmarshal(rw.Body.Bytes(), &pv)
	if !pv.RTT.Changed || len(pv.RTT.Diff) != 2 || pv.RTT.Diff[1].Text != "MFDRIGHT_X = 549" || pv.Cfg != nil {
		t.Fatalf("preview %s", rw.Body.String())
	}
	if b, _ := os.ReadFile(ini); !bytes.Equal(b, orig) {
		t.Fatal("preview wrote the file")
	}
	ex := call("/api/screens/export", body)
	if !strings.Contains(ex.Body.String(), "MFDRIGHT_X = 549\r\n") || !strings.Contains(ex.Header().Get("Content-Disposition"), "RTTClient.ini") {
		t.Error("export")
	}
	if b, _ := os.ReadFile(ini); !bytes.Equal(b, orig) {
		t.Fatal("export wrote the file")
	}
	if rw := call("/api/screens/apply", body); rw.Code != 200 {
		t.Fatalf("apply %d %s", rw.Code, rw.Body.String())
	}
	b, _ := os.ReadFile(ini)
	if !strings.Contains(string(b), "MFDRIGHT_X = 549\r\n") || !bytes.HasSuffix(b, orig[bytes.Index(orig, []byte("# BMS-CPD")):]) {
		t.Errorf("applied file:\n%s", b)
	}
	if len(j.Entries()) != 1 || j.Entries()[0].Reason != "RTT layout from the Screens page" {
		t.Errorf("journal %+v", j.Entries())
	}
	if c, _ := os.ReadFile(filepath.Join(base, "User", "Config", "Falcon BMS User.cfg")); !bytes.Equal(c, cfgOrig) {
		t.Error("User.cfg changed though RTT export is on")
	}
	if rw := call("/api/backups", map[string]string{"action": "undoall"}); rw.Code != 200 {
		t.Fatal(rw.Body.String())
	}
	if b, _ := os.ReadFile(ini); !bytes.Equal(b, orig) {
		t.Error("undo did not restore the file byte for byte")
	}
	// bad input
	if rw := call("/api/screens/preview", map[string]any{"displays": []screenDisplay{{Name: "MFDLEFT", Use: true}}}); rw.Code != 400 {
		t.Error("empty size accepted")
	}
}

func TestScreensEnablesExport(t *testing.T) {
	const src = "../../testdata/bms"
	if _, err := os.Stat(filepath.Join(src, "Tools", "RTTRemote", "RTTClient.ini")); err != nil {
		t.Skip("testdata missing")
	}
	base := t.TempDir()
	copyTree(t, src, base)
	cfg := filepath.Join(base, "User", "Config", "Falcon BMS User.cfg")
	old, _ := os.ReadFile(cfg)
	os.WriteFile(cfg, bytes.Replace(old, []byte("g_bExportRTTTextures 1"), []byte("g_bExportRTTTextures 0"), 1), 0o644)
	s := newServer(t.TempDir(), "")
	s.set.BMSDir = base
	j, _ := safewrite.Open(t.TempDir())
	s.learn = newLearner(s, j)
	ini, cc, err := s.screensPlan(screensBody{Displays: []screenDisplay{{Name: "MFDLEFT", Use: true, X: 2552, Y: 2255, W: 633, H: 639, OnTop: true}}})
	if err != nil {
		t.Fatal(err)
	}
	if ini.Changed || cc == nil || !cc.Changed || len(cc.Diff) != 1 || cc.Diff[0].Op != "+" || !strings.Contains(cc.Note, "launcher") {
		t.Fatalf("ini %+v cfg %+v", ini, cc)
	}
}
