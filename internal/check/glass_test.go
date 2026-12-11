package check

import (
	"strings"
	"testing"

	"glassforge/internal/keyfile"
)

func parse(t *testing.T, path, text string) *keyfile.File {
	t.Helper()
	kf, err := keyfile.Parse(strings.NewReader(text))
	if err != nil {
		t.Fatal(err)
	}
	kf.Path = path
	return kf
}

func glassFinding(r *Report) (Finding, bool) {
	for _, f := range r.Findings {
		if f.Code == "glass-keys" {
			return f, true
		}
	}
	return Finding{}, false
}

func TestGlassCommandsCheck(t *testing.T) {
	key := parse(t, "/x/BMS - Auto.key", "SimICPILS 0 0 0x3B 7 0 0 1 \"x\"\nSimICPTILS 0 0 0xFFFFFFFF 0 0 0 1 \"x\"\nSimDX 5 -1 -2 0 0x0 0\n")
	twin := parse(t, "/x/BMS - Auto-F15ABCD.key", "SimICPILS 0 0 0x3B 7 0 0 1 \"x\"\n")

	if _, ok := glassFinding(Run(Input{Key: key})); ok {
		t.Error("finding without Glass commands read")
	}
	r := Run(Input{Key: key, Glass: &GlassInput{F16: []string{"SimICPILS", "SimICPTILS", "SimDX", "SimNew"}, F15: []string{"SimICPILS", "SimEagle"}, Twin: twin}})
	f, ok := glassFinding(r)
	if !ok || f.Severity != Warning {
		t.Fatalf("%+v", f)
	}
	for _, want := range []string{"3 of 4 CPD", "SimICPTILS, SimDX, SimNew", "1 of 2 Eagle PAD", "SimEagle", "BMS - Auto-F15ABCD.key", "Use Glass Forge.key (Cockpit › Glass Forge.key) so Glass Forge gives them a key"} {
		if !strings.Contains(f.Detail, want) {
			t.Errorf("missing %q in %q", want, f.Detail)
		}
	}
	// no twin: the F-15C list is not checked
	r = Run(Input{Key: key, Glass: &GlassInput{F16: []string{"SimICPILS"}, F15: []string{"SimEagle"}}})
	if f, _ := glassFinding(r); f.Severity != OK {
		t.Errorf("no twin: %+v", f)
	}
	// Glass Forge.key itself: another advice
	own := parse(t, "/x/Glass Forge.key", "SimICPILS 0 0 0x3B 7 0 0 1 \"x\"\n")
	r = Run(Input{Key: own, Glass: &GlassInput{F16: []string{"SimICPILS", "SimNew"}}})
	if f, _ := glassFinding(r); f.Severity != Warning || !strings.Contains(f.Detail, "again") {
		t.Errorf("own key: %+v", f)
	}
	// the list is capped
	var many []string
	for i := 0; i < 30; i++ {
		many = append(many, "SimN"+string(rune('A'+i)))
	}
	r = Run(Input{Key: own, Glass: &GlassInput{F16: many}})
	if f, _ := glassFinding(r); !strings.Contains(f.Detail, "and 18 more") {
		t.Errorf("cap: %q", f.Detail)
	}
}
