package app

import (
	"os"
	"strings"
	"testing"

	"glassforge/internal/check"
)

// testdata/bms holds Fabian's real files (BMS 4.38.2, 6 devices, 128 buttons
// per device, shift +768).
const base = "../../testdata/bms"

func TestMain(m *testing.M) {
	if _, err := os.Stat(base); err != nil {
		println("testdata/bms missing: tests on real files skipped")
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func titles(r *check.Report, sev check.Severity) []string {
	var out []string
	for _, f := range r.Findings {
		if f.Severity == sev {
			out = append(out, f.Title)
		}
	}
	return out
}

func TestAutoKeyF16(t *testing.T) {
	res := Analyze(base, "BMS - Auto.key")
	if res.Error != "" {
		t.Fatal(res.Error)
	}
	r := res.Report
	if r.ButtonsPerDev != 128 || r.ShiftMagnitude != 768 || len(r.Devices) != 6 {
		t.Fatalf("layout: %d %d %d", r.ButtonsPerDev, r.ShiftMagnitude, len(r.Devices))
	}
	if r.Devices[4].First != 512 || r.Devices[4].Mapped != 59 {
		t.Errorf("throttle range: %+v", r.Devices[4])
	}
	want := []string{
		"MAIN PWR Switch — MAIN has no command",
		"PARKING BRAKE Switch — OFF has no command",
		"HMSC Knob — OFF has no command",
		"ENG CONT Switch — toggle command on a button",
		"Safety Lever — toggle command on a button",
		"EXT FUEL TRANS Switch — toggle command on a button",
	}
	got := titles(r, check.Warning)
	if len(got) != len(want) {
		t.Errorf("warnings:\n%s", strings.Join(got, "\n"))
	}
	for _, w := range want {
		found := false
		for _, g := range got {
			if g == w {
				found = true
			}
		}
		if !found {
			t.Errorf("missing warning %q", w)
		}
	}
	if e := titles(r, check.Error); len(e) != 0 {
		t.Errorf("errors: %v", e)
	}
	if len(titles(r, check.OK)) != 4 {
		t.Errorf("ok: %v", titles(r, check.OK))
	}
}

func TestAutoKeyF15Clean(t *testing.T) {
	r := Analyze(base, "BMS - Auto-F15ABCD.key").Report
	if w := titles(r, check.Warning); len(w) != 0 {
		t.Errorf("F-15 warnings: %v", w)
	}
}

func TestDefaultKeyIsAuto(t *testing.T) {
	if r := Analyze(base, "").Report; r.KeyFile != "BMS - Auto.key" {
		t.Errorf("default key: %s", r.KeyFile)
	}
}

func TestNotBMS(t *testing.T) {
	if r := Analyze(t.TempDir(), ""); r.Error == "" {
		t.Error("expected an error for a folder without User\\Config")
	}
}

func TestCatalogMergesSources(t *testing.T) {
	res := Analyze(base, "")
	// official list (1509) + callbacks only found in key files / 3dButtons
	if res.Callbacks < 1600 || res.Cockpits < 1 { // F-16 testdata, plus F-15C cockpits when present
		t.Errorf("callbacks %d cockpits %d", res.Callbacks, res.Cockpits)
	}
}
