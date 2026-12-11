package keyassign

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"glassforge/internal/keyfile"
)

func lines(s ...string) []byte { return []byte(strings.Join(s, "\r\n") + "\r\n") }

func find(items []Item, cb string) (Item, bool) {
	for _, it := range items {
		if it.Callback == cb {
			return it, true
		}
	}
	return Item{}, false
}

func TestKeyName(t *testing.T) {
	if got := KeyName(0x3D, 7); got != "Ctrl+Alt+Shift+F3" {
		t.Error(got)
	}
	if got := KeyName(0x2C, 3); got != "Ctrl+Shift+Z" {
		t.Error(got)
	}
	if got := (Combo{Scan: 0x25, Mods: 2, ComboScan: 0x02, ComboMods: 0}).String(); got != "1 › Ctrl+K" {
		t.Error(got)
	}
	if len(CandidatePool) != 174 {
		t.Errorf("pool %d", len(CandidatePool))
	}
}

// A pair F-16 / F-15C: callbacks of both lists, F-16 only callbacks, a file
// that already uses the first combinations of the pool.
func pairInput() Input {
	f16 := lines(
		"# F-16 key file",
		"SimICPTILS 115 0 0xFFFFFFFF 0 0 0 1 \"ICP: TILS\"",         // unbound line: filled in place
		"SimICPILS 115 0 0x3B 7 0 0 1 \"ICP: ILS\"",                 // Ctrl+Alt+Shift+F1 used
		"SimRWRHandoff 0 0 0X3C 7 0 0 1 \"RWR\"",                    // Ctrl+Alt+Shift+F2 used
		"SimCommonBound 0 0 0X1E 0 0 0 1 \"common, bound in F-16\"", // plain A
		"SimF16Only -1 -1 -2 0 0x0 0",                               // a DX line: not a keyboard line
	)
	f15 := lines(
		"SimICPILS 115 0 0x3B 7 0 0 1 \"ICP: ILS\"",
		"SimCommonBound 0 0 0xFFFFFFFF 0 0 0 1 \"common, no key in F-15C\"",
		"SimEagleOnlyUsed 0 0 0x3D 7 0 0 1 \"F-15C uses Ctrl+Alt+Shift+F3\"",
		"SimCommonNeedsKey 0 0 0xFFFFFFFF 0 0 0 1 \"common, no key anywhere\"",
	)
	return Input{
		Data16: f16, Data15: f15,
		Cbs16: []string{"SimICPTILS", "SimICPILS", "SimCommonBound", "SimCommonNeedsKey", "SimF16Only", "SimF16New"},
		Cbs15: []string{"SimICPILS", "SimCommonBound", "SimCommonNeedsKey", "SimEagleNew"},
	}
}

func TestPlanPair(t *testing.T) {
	in := pairInput()
	r := Plan(in)
	if len(r.Skipped) != 0 {
		t.Fatalf("skipped %+v", r.Skipped)
	}
	// never a combination used by a line of either file
	used := map[[2]int]string{}
	for _, d := range [][]byte{in.Data16, in.Data15} {
		for k := range indexOf(d).used {
			used[k] = "file"
		}
	}
	for _, list := range [][]Item{r.F16, r.F15} {
		for _, it := range list {
			if used[[2]int{int(it.Scan), it.Mods}] == "file" && !it.Copied {
				t.Errorf("%s takes a used combination %s", it.Callback, it.Key)
			}
		}
	}
	// the common callback bound in the F-16 file is copied to the F-15C file
	c, ok := find(r.F15, "SimCommonBound")
	if !ok || !c.Copied || c.Scan != 0x1E || c.Mods != 0 {
		t.Errorf("SimCommonBound in F-15C: %+v", c)
	}
	if _, ok := find(r.F16, "SimCommonBound"); ok {
		t.Error("SimCommonBound already bound in the F-16 file")
	}
	// the F-16 file gets nothing for SimICPILS (bound in both)
	if _, ok := find(r.F16, "SimICPILS"); ok {
		t.Error("SimICPILS planned in the F-16 file")
	}
	// common and unbound everywhere: the same combination in both files
	a, ok1 := find(r.F16, "SimCommonNeedsKey")
	b, ok2 := find(r.F15, "SimCommonNeedsKey")
	if !ok1 || !ok2 || a.Combo != b.Combo || a.Key == "" {
		t.Errorf("SimCommonNeedsKey: %+v / %+v", a, b)
	}
	// F1 and F2 are used by the F-16 file, F3 by the F-15C file: SimICPTILS
	// (first of the list) takes F4, SimCommonNeedsKey the next free one
	if it, _ := find(r.F16, "SimICPTILS"); it.Key != "Ctrl+Alt+Shift+F4" || a.Key != "Ctrl+Alt+Shift+F5" {
		t.Errorf("first free combinations: %s", a.Key)
	}
	// existing unbound line is replaced, the others are appended
	if it, _ := find(r.F16, "SimICPTILS"); it.Action != "replace" {
		t.Errorf("SimICPTILS: %+v", it)
	}
	if it, _ := find(r.F16, "SimF16Only"); it.Action != "append" {
		t.Errorf("SimF16Only (DX line only): %+v", it)
	}
	// no combination twice in one file, none shared between two callbacks
	for _, list := range [][]Item{r.F16, r.F15} {
		seen := map[Combo]string{}
		for _, it := range list {
			if p, dup := seen[it.Combo]; dup && !it.Copied {
				t.Errorf("%s and %s share %s", p, it.Callback, it.Key)
			}
			seen[it.Combo] = it.Callback
		}
	}
	// F-16 only callbacks take a combination free in both files too
	f := map[string]Item{}
	for _, it := range r.F16 {
		f[it.Callback] = it
	}
	if f["SimF16Only"].Combo == f["SimICPTILS"].Combo || f["SimF16Only"].Combo == a.Combo {
		t.Error("F-16 only callback shares a key")
	}
	if e, ok := find(r.F15, "SimEagleNew"); !ok || e.Combo == a.Combo || e.Combo == f["SimF16New"].Combo {
		t.Errorf("SimEagleNew: %+v", e)
	}
}

func TestPlanReusesBindingOfTheOtherFile(t *testing.T) {
	// F-15C binds the callback with a combination that is free in the F-16 file.
	in := Input{
		Data16: lines("SimX 0 0 0xFFFFFFFF 0 0 0 1 \"x\""),
		Data15: lines("SimX 0 0 0x1F 3 0 0 1 \"x\""),
		Cbs16:  []string{"SimX"}, Cbs15: []string{"SimX"},
	}
	r := Plan(in)
	it, ok := find(r.F16, "SimX")
	if !ok || !it.Copied || it.Scan != 0x1F || it.Mods != 3 || len(r.F15) != 0 {
		t.Fatalf("%+v", r)
	}
	// ... and not when the F-16 file uses it for another command
	in.Data16 = lines("SimX 0 0 0xFFFFFFFF 0 0 0 1 \"x\"", "SimOther 0 0 0x1F 3 0 0 1 \"other\"")
	r = Plan(in)
	it, ok = find(r.F16, "SimX")
	if !ok || it.Copied || (it.Scan == 0x1F && it.Mods == 3) {
		t.Fatalf("took the key of another command: %+v", it)
	}
}

func TestPlanNoTwin(t *testing.T) {
	in := pairInput()
	in.Data15 = nil
	r := Plan(in)
	if len(r.F15) != 0 {
		t.Errorf("F-15C items without a twin: %+v", r.F15)
	}
	if _, ok := find(r.F16, "SimEagleNew"); ok {
		t.Error("F-15C callback added to the F-16 file")
	}
	if _, ok := find(r.F16, "SimF16New"); !ok {
		t.Error("F-16 callback missing")
	}
}

func TestPlanComboFirstStrokeIsReserved(t *testing.T) {
	// "Ctrl+Alt+Shift+F1" is the first stroke of a combo: it must not be taken.
	in := Input{
		Data16: lines("SimCombo 0 0 0x1E 0 0x3B 7 1 \"combo\""),
		Cbs16:  []string{"SimNew"},
	}
	r := Plan(in)
	if it, _ := find(r.F16, "SimNew"); it.Key != "Ctrl+Alt+Shift+F2" {
		t.Errorf("%+v", it)
	}
}

func TestPlanExhaustedPool(t *testing.T) {
	var sb strings.Builder
	for i, c := range CandidatePool {
		sb.WriteString("SimUsed" + string(rune('A'+i%26)) + string(rune('a'+i/26)) + " 0 0 " + hexScan("0X", c.Scan) + " " + string(rune('0'+c.Mods)) + " 0 0 1 \"u\"\r\n")
	}
	r := Plan(Input{Data16: []byte(sb.String()), Cbs16: []string{"SimNew"}})
	if len(r.F16) != 0 || len(r.Skipped) != 1 {
		t.Fatalf("%+v", r)
	}
}

func TestEditByteForByte(t *testing.T) {
	in := pairInput()
	r := Plan(in)
	out, err := Edit(in.Data16, r.F16)
	if err != nil {
		t.Fatal(err)
	}
	want := string(in.Data16)
	// the unbound line is filled in place, same prefix style (0x), nothing else touched
	got := string(out)
	it, _ := find(r.F16, "SimICPTILS")
	wantLine := fmt.Sprintf("SimICPTILS 115 0 0x%x 7 0 0 1 \"ICP: TILS\"", it.Scan)
	if !strings.Contains(got, wantLine+"\r\n") {
		t.Errorf("line not filled in place:\n%s", got)
	}
	got2 := strings.Replace(got, wantLine, "SimICPTILS 115 0 0xFFFFFFFF 0 0 0 1 \"ICP: TILS\"", 1)
	if !strings.HasPrefix(got2, want) {
		t.Errorf("bytes changed outside the edit:\n%s", got)
	}
	tail := got2[len(want):]
	if !strings.HasPrefix(tail, Header+"\r\n") || strings.Contains(strings.ReplaceAll(tail, "\r\n", ""), "\n") {
		t.Errorf("tail (CRLF file): %q", tail)
	}
	// the result parses and every callback has its key
	kf, _ := keyfile.Parse(strings.NewReader(got))
	bound := map[string]keyfile.Line{}
	for _, l := range kf.Lines {
		if l.Kind == keyfile.Key && l.Bound {
			bound[l.Callback] = l
		}
	}
	for _, it := range r.F16 {
		l, ok := bound[it.Callback]
		if !ok || l.Scan != it.Scan || l.Mods != it.Mods {
			t.Errorf("%s: %+v", it.Callback, l)
		}
	}
	if m := Missing(out, in.Cbs16); len(m) != 0 {
		t.Errorf("still missing: %v", m)
	}
	if m := Missing(in.Data16, in.Cbs16); len(m) != 4 {
		t.Errorf("missing before: %v", m)
	}
}

func TestEditLFFileAndNoNewline(t *testing.T) {
	data := []byte("SimA 0 0 0X1E 0 0 0 1 \"a\"") // LF-only file without a final newline
	out, err := Edit(data, []Item{{Callback: "SimB", Combo: Combo{Scan: 0x3B, Mods: 7}}})
	if err != nil {
		t.Fatal(err)
	}
	want := "SimA 0 0 0X1E 0 0 0 1 \"a\"\n" + Header + "\nSimB -1 0 0X3B 7 0 0 1 \"BMS Glass\"\n"
	if string(out) != want {
		t.Errorf("%q", out)
	}
	if _, err := Edit(data, []Item{{Callback: "SimA", Combo: Combo{Scan: 0x3B, Mods: 7}}}); err == nil {
		t.Error("callback already bound accepted")
	}
	if _, err := Edit(data, []Item{{Callback: "Sim A", Combo: Combo{Scan: 0x3B, Mods: 7}}}); err == nil {
		t.Error("bad name accepted")
	}
}

func TestEditClearsStaleCombo(t *testing.T) {
	data := []byte("SimA 5 0 0xFFFFFFFF 0 0x1E 2 1 \"a\"\r\n")
	out, err := Edit(data, []Item{{Callback: "SimA", Combo: Combo{Scan: 0x3B, Mods: 7}}})
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != "SimA 5 0 0x3b 7 0 0 1 \"a\"\r\n" {
		t.Errorf("%q", out)
	}
}

func TestTwin(t *testing.T) {
	d := t.TempDir()
	base := filepath.Join(d, "BMS - Auto.key")
	os.WriteFile(base, []byte("x"), 0o644)
	if TwinPath(base) != "" {
		t.Error("twin found")
	}
	os.WriteFile(filepath.Join(d, "bms - auto-f15abcd.KEY"), []byte("x"), 0o644)
	if p := TwinPath(base); filepath.Base(p) != "bms - auto-f15abcd.KEY" {
		t.Errorf("%q", p)
	}
	if TwinName("Glass Forge.key") != "Glass Forge-F15ABCD.key" || !IsTwin("a/BMS-F15ABCD.key") || IsTwin(base) {
		t.Error("names")
	}
	if TwinPath(filepath.Join(d, "x-F15ABCD.key")) != "" {
		t.Error("twin of a twin")
	}
}
