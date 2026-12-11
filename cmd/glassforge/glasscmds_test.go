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

	"glassforge/internal/app"
	"glassforge/internal/keyassign"
	"glassforge/internal/profile"
	"glassforge/internal/safewrite"
)

// fakeGlass answers like BMS Glass: GET api/callbacks?aircraft=f16|f15.
func fakeGlass(t *testing.T, status int) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/callbacks" {
			http.NotFound(w, r)
			return
		}
		if status != 200 {
			w.WriteHeader(status)
			w.Write([]byte(`{"ok":false,"pairing":true,"error":"tablette non appairée"}`))
			return
		}
		switch r.URL.Query().Get("aircraft") {
		case "f15":
			w.Write([]byte(`{"keyFile":"x","aircraft":"f15","bound":["SimICPILS"],"unbound":["SimCommon","SimEagleOnly"],"absent":["SimEagleNoLine"],"mode":"real"}`))
		default:
			w.Write([]byte(`{"keyFile":"x","aircraft":"f16","bound":["SimICPILS"],"unbound":["SimICPTILS","SimCommon","SimICPILS"],"absent":["SimF16NoLine"],"mode":"real"}`))
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

const keyF16 = "# user file\r\n" +
	"SimICPILS 115 0 0x3B 7 0 0 1 \"ICP: ILS\"\r\n" +
	"SimICPTILS 115 0 0xFFFFFFFF 0 0 0 1 \"ICP: TILS\"\r\n" +
	"SimMainPowerBatt 310 0 0xFFFFFFFF 0 0 0 1 \"ELEC\"\r\n" +
	"SimDX 592 -1 -2 0 0x0 310\r\n"

const keyF15 = "SimICPILS 115 0 0x3B 7 0 0 1 \"ICP: ILS\"\r\n" +
	"SimEagleOnly 0 0 0x3C 7 0 0 1 \"uses F2\"\r\n"

// newGlassServer: a BMS folder with the user's key file (and optionally its
// twin), a server with an empty profile, and its router.
func newGlassServer(t *testing.T, twin bool) (*server, string, func(string, any) *httptest.ResponseRecorder) {
	t.Helper()
	bms := t.TempDir()
	cfg := filepath.Join(bms, "User", "Config")
	os.MkdirAll(cfg, 0o755)
	os.WriteFile(filepath.Join(cfg, "BMS - Auto.key"), []byte(keyF16), 0o644)
	if twin {
		os.WriteFile(filepath.Join(cfg, "bms - auto-F15ABCD.key"), []byte(keyF15), 0o644)
	}
	s := newServer(t.TempDir(), "")
	s.set.BMSDir = bms
	var err error
	if s.prof, err = profile.Open(t.TempDir(), "test"); err != nil {
		t.Fatal(err)
	}
	j, err := safewrite.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s.learn = newLearner(s, j)
	s.last = app.Analyze(bms, "")
	h := s.routes()
	return s, cfg, func(path string, body any) *httptest.ResponseRecorder {
		m, b := http.MethodGet, []byte(nil)
		if body != nil {
			m, b = http.MethodPost, mustJSON(body)
		}
		rw := httptest.NewRecorder()
		h.ServeHTTP(rw, httptest.NewRequest(m, path, bytes.NewReader(b)))
		return rw
	}
}

func TestGlassCmdsRead(t *testing.T) {
	s, _, call := newGlassServer(t, false)
	if rw := call("/api/glasscmds", nil); !strings.Contains(rw.Body.String(), `"cmds":null`) {
		t.Fatalf("before: %s", rw.Body)
	}
	g := fakeGlass(t, 200)
	s.set.Glass.URL = g.URL + "/"
	rw := call("/api/glasscmds/read", struct{}{})
	if rw.Code != 200 {
		t.Fatalf("%d %s", rw.Code, rw.Body)
	}
	var v struct {
		F16, F15, Common int
		URL              string
		Cmds             *profile.GlassCmds
	}
	json.Unmarshal(rw.Body.Bytes(), &v)
	// union of bound, unbound, absent; duplicates dropped
	if v.F16 != 4 || v.F15 != 4 || v.Common != 2 || v.URL != g.URL+"/" || v.Cmds == nil {
		t.Fatalf("%+v", v)
	}
	got := s.prof.Get().GlassCmds
	if got == nil || len(got.F16) != 4 || got.From != g.URL+"/" || got.At.IsZero() || got.F15[3] != "SimEagleNoLine" {
		t.Fatalf("not stored: %+v", got)
	}
	rw = call("/api/glasscmds", nil)
	if !strings.Contains(rw.Body.String(), "SimICPTILS") || !strings.Contains(rw.Body.String(), `"f16":4`) {
		t.Fatalf("GET: %s", rw.Body)
	}
}

func TestGlassCmdsReadErrors(t *testing.T) {
	s, _, call := newGlassServer(t, false)
	// nobody there
	dead := httptest.NewServer(http.NotFoundHandler())
	url := dead.URL + "/"
	dead.Close()
	s.set.Glass.URL = url
	rw := call("/api/glasscmds/read", struct{}{})
	if rw.Code != 400 || !strings.Contains(rw.Body.String(), "does not answer") {
		t.Fatalf("down: %d %s", rw.Code, rw.Body)
	}
	// 401: this PC is not paired
	g := fakeGlass(t, 401)
	s.set.Glass.URL = g.URL + "/"
	rw = call("/api/glasscmds/read", struct{}{})
	if rw.Code != 400 || !strings.Contains(rw.Body.String(), "pair this PC first") {
		t.Fatalf("401: %d %s", rw.Code, rw.Body)
	}
	// not BMS Glass
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("<html>")) }))
	defer web.Close()
	s.set.Glass.URL = web.URL + "/"
	if rw = call("/api/glasscmds/read", struct{}{}); rw.Code != 400 || !strings.Contains(rw.Body.String(), "is not BMS Glass") {
		t.Fatalf("html: %d %s", rw.Code, rw.Body)
	}
	if s.prof.Get().GlassCmds != nil {
		t.Error("a failed read stored something")
	}
	if rw = call("/api/glasscmds/read", nil); rw.Code != 405 {
		t.Errorf("GET on read: %d", rw.Code)
	}
}

func TestGlassCmdsTimeout(t *testing.T) {
	if testing.Short() {
		t.Skip()
	}
	s, _, call := newGlassServer(t, false)
	block := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-block }))
	defer slow.Close()
	defer close(block)
	s.set.Glass.URL = slow.URL + "/"
	rw := call("/api/glasscmds/read", struct{}{})
	if rw.Code != 400 || !strings.Contains(rw.Body.String(), "does not answer") {
		t.Fatalf("%d %s", rw.Code, rw.Body)
	}
}

func setGlass(s *server) {
	s.prof.Update(func(p *profile.Profile) bool {
		p.GlassCmds = &profile.GlassCmds{
			F16:  []string{"SimICPILS", "SimICPTILS", "SimCommon", "SimF16Only"},
			F15:  []string{"SimICPILS", "SimCommon", "SimEagleOnly", "SimEagleNew"},
			From: "http://localhost:8740/",
		}
		return true
	})
}

// With Glass commands and no switch learned yet, Glass Forge.key still gets
// the keyboard lines; the user's file is untouched; Apply writes both files
// through the journal and Undo everything puts everything back.
func TestOwnKeyWithGlassCommandsAndTwin(t *testing.T) {
	s, cfg, call := newGlassServer(t, true)
	if rw := call("/api/keyfile/preview", nil); !strings.Contains(rw.Body.String(), `"error"`) {
		t.Fatalf("nothing to build should say so: %s", rw.Body)
	}
	setGlass(s)
	b, err := s.ownKey()
	if err != nil {
		t.Fatal(err)
	}
	if b.Twin == nil || b.NoTwin != "" {
		t.Fatalf("twin: %+v", b)
	}
	// F-16 text: the unbound line is filled in place, SimICPILS keeps its key
	f16 := keyassign.ComboOf([]byte(b.Text), "SimICPTILS")
	common := keyassign.ComboOf([]byte(b.Text), "SimCommon")
	if f16.IsZero() || common.IsZero() || f16 == common {
		t.Fatalf("keys: %v %v\n%s", f16, common, b.Text)
	}
	if keyassign.ComboOf([]byte(b.Text), "SimICPILS").String() != "Ctrl+Alt+Shift+F1" {
		t.Error("existing key changed")
	}
	if !strings.HasPrefix(b.Text, "# Glass Forge.key") || !strings.Contains(b.Text, keyassign.Header+"\r\n") || !strings.Contains(b.Text, "SimDX 592 -1 -2 0 0x0 310\r\n") {
		t.Errorf("text:\n%s", b.Text)
	}
	// F-15C text: same combination for the common callback, SimEagleOnly untouched
	tw := []byte(b.Twin.Text)
	if keyassign.ComboOf(tw, "SimCommon") != common {
		t.Errorf("common callback has another key in the twin: %v vs %v", keyassign.ComboOf(tw, "SimCommon"), common)
	}
	if keyassign.ComboOf(tw, "SimEagleOnly").String() != "Ctrl+Alt+Shift+F2" || keyassign.ComboOf(tw, "SimEagleNew").IsZero() {
		t.Errorf("twin:\n%s", tw)
	}
	if !strings.HasPrefix(b.Twin.Text, "# "+OwnTwin) || b.Twin.Base != "bms - auto-F15ABCD.key" {
		t.Errorf("twin header/base: %q %q", b.Twin.Text[:40], b.Twin.Base)
	}
	// never a combination of either file, never shared by two callbacks
	seen := map[string]string{}
	for _, l := range append(append([]glassLine{}, b.Glass...), b.Twin.Glass...) {
		if l.Key == "Ctrl+Alt+Shift+F1" || l.Key == "Ctrl+Alt+Shift+F2" {
			t.Errorf("%s took a used key %s", l.Callback, l.Key)
		}
		if o, dup := seen[l.Key]; dup && o != l.Callback {
			t.Errorf("%s and %s share %s", o, l.Callback, l.Key)
		}
		seen[l.Key] = l.Callback
	}
	if len(b.Glass) != 3 || len(b.Twin.Glass) != 2 {
		t.Errorf("lines: %+v / %+v", b.Glass, b.Twin.Glass)
	}
	// the user's files are untouched
	if d, _ := os.ReadFile(filepath.Join(cfg, "BMS - Auto.key")); string(d) != keyF16 {
		t.Error("user key file changed")
	}

	rw := call("/api/keyfile/preview", nil)
	var pv struct {
		Error  string
		Target string
		Glass  []glassLine
		Twin   struct {
			Target string
			Glass  []glassLine
			Diff   []struct{ Op, Text string }
		}
		Diff []struct{ Op, Text string }
	}
	json.Unmarshal(rw.Body.Bytes(), &pv)
	if pv.Error != "" || len(pv.Glass) != 3 || len(pv.Twin.Glass) != 2 || !strings.HasSuffix(pv.Twin.Target, OwnTwin) || len(pv.Twin.Diff) == 0 {
		t.Fatalf("preview: %s", rw.Body)
	}
	hasReplace := false
	for _, d := range pv.Diff {
		if d.Op == "-" && strings.HasPrefix(d.Text, "SimICPTILS") {
			hasReplace = true
		}
	}
	if !hasReplace {
		t.Errorf("the replaced line is not in the diff: %+v", pv.Diff)
	}
	if _, err := os.Stat(filepath.Join(cfg, OwnKey)); err == nil {
		t.Fatal("Preview wrote a file")
	}

	if rw = call("/api/keyfile/apply", struct{}{}); rw.Code != 200 {
		t.Fatalf("apply: %d %s", rw.Code, rw.Body)
	}
	for _, n := range []string{OwnKey, OwnTwin} {
		if _, err := os.Stat(filepath.Join(cfg, n)); err != nil {
			t.Errorf("%s not written", n)
		}
	}
	if n := len(s.learn.journal.Entries()); n != 2 {
		t.Errorf("journal: %d entries", n)
	}
	// a rebuild on the written files keeps their keys: the report no longer lists them
	s.last = app.AnalyzeGlass(s.set.BMSDir, OwnKey, s.prof.Get().GlassCmds.F16, s.prof.Get().GlassCmds.F15)
	for _, f := range s.last.Report.Findings {
		if f.Code == "glass-keys" && f.Severity != "ok" {
			t.Errorf("Glass Forge.key still lacks keys: %s", f.Detail)
		}
	}
	if rw = call("/api/backups", map[string]string{"action": "undoall"}); rw.Code != 200 {
		t.Fatalf("undo: %s", rw.Body)
	}
	for _, n := range []string{OwnKey, OwnTwin} {
		if _, err := os.Stat(filepath.Join(cfg, n)); err == nil {
			t.Errorf("%s still there after Undo everything", n)
		}
	}
}

func TestOwnKeyNoTwin(t *testing.T) {
	s, cfg, call := newGlassServer(t, false)
	setGlass(s)
	b, err := s.ownKey()
	if err != nil {
		t.Fatal(err)
	}
	if b.Twin != nil || !strings.Contains(b.NoTwin, "BMS uses your F-15C keys as they are") || !strings.Contains(b.NoTwin, "BMS - Auto-F15ABCD.key") {
		t.Fatalf("%+v", b)
	}
	if keyassign.ComboOf([]byte(b.Text), "SimEagleNew").String() != "" {
		t.Error("an F-15C command was added to the F-16 file")
	}
	if rw := call("/api/keyfile/apply", struct{}{}); rw.Code != 200 {
		t.Fatalf("%s", rw.Body)
	}
	if _, err := os.Stat(filepath.Join(cfg, OwnTwin)); err == nil {
		t.Error("a twin was written for a user without one")
	}
}

// The learned switches win: their DX lines are in the text first, and the
// Glass lines come after; the profile fields are kept.
func TestOwnKeyLearnedAndGlass(t *testing.T) {
	s, _, _ := newGlassServer(t, false)
	s.prof.Update(func(p *profile.Profile) bool {
		p.SetLearned(profile.LearnedSwitch{Family: "ELEC: MAIN PWR Switch", Bindings: []profile.LearnedInput{{Position: "BATT", Callback: "SimMainPowerBatt", BMS: 700, Button: 3}}})
		return true
	})
	setGlass(s)
	b, err := s.ownKey()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.Text, "# --- Glass Forge: ELEC: MAIN PWR Switch (learned") || !strings.Contains(b.Text, "SimMainPowerBatt 700 -1 -2 0 0x0 310") {
		t.Errorf("learned lines:\n%s", b.Text)
	}
	if strings.Index(b.Text, "SimMainPowerBatt 700") > strings.Index(b.Text, keyassign.Header) {
		t.Error("Glass lines before the learned lines")
	}
	if len(b.Glass) != 3 {
		t.Errorf("%+v", b.Glass)
	}
}
