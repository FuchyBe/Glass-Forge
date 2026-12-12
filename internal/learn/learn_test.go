package learn

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"glassforge/internal/keyfile"
)

var t0 = time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)

// clock hands out increasing event times, 1 s apart unless told otherwise.
type clock struct{ t time.Time }

func (c *clock) tick() time.Time { c.t = c.t.Add(time.Second); return c.t }

func newSess(t *testing.T, mode Mode, labels ...string) *Session {
	t.Helper()
	var ps []Position
	for _, l := range labels {
		ps = append(ps, Position{Label: l, Callback: "Cb" + l})
	}
	s, err := NewSession(Config{Family: "TEST: Sw", Mode: mode, Positions: ps})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func (c *clock) press(s *Session, b int)   { s.Feed(b, true, c.tick()) }
func (c *clock) release(s *Session, b int) { s.Feed(b, false, c.tick()) }

type want struct {
	cb  string
	bms int
	rel bool
}

func check(t *testing.T, s *Session, w ...want) {
	t.Helper()
	if s.Err() != nil {
		t.Fatalf("unexpected error: %v", s.Err())
	}
	if s.Phase() != Done {
		t.Fatalf("phase = %v, want Done", s.Phase())
	}
	var got []want
	for _, b := range s.Result() {
		got = append(got, want{b.Callback, b.BMS, b.Release})
	}
	if !reflect.DeepEqual(got, w) {
		t.Fatalf("result\n got %v\nwant %v", got, w)
	}
}

func TestTwoPositionOneButton(t *testing.T) {
	// ON = press 10, OFF = release 10
	var c clock
	s := newSess(t, Latching, "ON", "OFF")
	c.press(s, 10)
	if p, i, _ := s.Current(); p.Label != "OFF" || i != 1 {
		t.Fatalf("current = %v %d", p, i)
	}
	c.release(s, 10)
	if s.Phase() != ReleaseSeen {
		t.Fatalf("phase = %v, want ReleaseSeen", s.Phase())
	}
	s.Next()
	check(t, s, want{"CbON", 10, false}, want{"CbOFF", 10, true})
}

func TestTwoPositionOffFirst(t *testing.T) {
	// OFF learned first: Next with nothing, then ON = press 10
	var c clock
	s := newSess(t, Latching, "OFF", "ON")
	s.Next()
	c.press(s, 10)
	check(t, s, want{"CbOFF", 10, true}, want{"CbON", 10, false})
}

func TestThreePositionTwoButtons(t *testing.T) {
	// UP = press A, CENTRE = release A and B, DOWN = press B
	var c clock
	s := newSess(t, Latching, "UP", "CENTRE", "DOWN")
	c.press(s, 592)
	c.release(s, 592)
	s.Next()
	c.press(s, 593)
	check(t, s, want{"CbUP", 592, false}, want{"CbCENTRE", 592, true}, want{"CbCENTRE", 593, true}, want{"CbDOWN", 593, false})
}

func TestThreePositionCentreHasButton(t *testing.T) {
	var c clock
	s := newSess(t, Latching, "UP", "CENTRE", "DOWN")
	c.press(s, 1)
	c.release(s, 1)
	c.press(s, 2)
	c.release(s, 2)
	c.press(s, 3)
	check(t, s, want{"CbUP", 1, false}, want{"CbCENTRE", 2, false}, want{"CbDOWN", 3, false})
}

func TestRotary(t *testing.T) {
	var c clock
	s := newSess(t, Latching, "P1", "P2", "P3", "P4")
	for b := 100; b < 104; b++ {
		if b > 100 {
			c.release(s, b-1)
		}
		c.press(s, b)
	}
	check(t, s, want{"CbP1", 100, false}, want{"CbP2", 101, false}, want{"CbP3", 102, false}, want{"CbP4", 103, false})
}

func TestTwoPositionBothButtons(t *testing.T) {
	var c clock
	s := newSess(t, Latching, "ON", "OFF")
	c.press(s, 7)
	c.release(s, 7)
	c.press(s, 8)
	check(t, s, want{"CbON", 7, false}, want{"CbOFF", 8, false})
}

func TestMomentary(t *testing.T) {
	var c clock
	s := newSess(t, Momentary, "PUSH")
	c.press(s, 5)
	check(t, s, want{"CbPUSH", 5, false})

	s = newSess(t, Momentary, "PUSH", "RELEASE")
	c.press(s, 5)
	if s.Phase() == Done {
		t.Fatal("must wait for the release")
	}
	c.release(s, 6) // another button: ignored
	c.release(s, 5)
	check(t, s, want{"CbPUSH", 5, false}, want{"CbRELEASE", 5, true})

	s = newSess(t, Momentary, "PUSH", "RELEASE")
	c.press(s, 5)
	s.Next()
	check(t, s, want{"CbPUSH", 5, false}, want{"CbRELEASE", 5, true})
}

func TestChatter(t *testing.T) {
	// press, release+press 10 ms later: one press
	s := newSess(t, Latching, "UP", "CENTRE", "DOWN")
	at := t0
	s.Feed(1, true, at)
	s.Feed(1, false, at.Add(10*time.Millisecond))
	s.Feed(1, true, at.Add(20*time.Millisecond))
	if _, i, _ := s.Current(); i != 1 {
		t.Fatalf("chatter moved the session to position %d", i)
	}
	if s.Err() != nil {
		t.Fatal(s.Err())
	}
	// moving away later still releases 1
	s.Feed(1, false, at.Add(2*time.Second))
	s.Next()
	s.Feed(2, true, at.Add(4*time.Second))
	check(t, s, want{"CbUP", 1, false}, want{"CbCENTRE", 1, true}, want{"CbCENTRE", 2, true}, want{"CbDOWN", 2, false})

	// chatter while moving to the release position: release stays a release
	s = newSess(t, Latching, "ON", "OFF")
	s.Feed(1, true, at)
	s.Feed(1, false, at.Add(time.Second))
	s.Feed(1, true, at.Add(time.Second+5*time.Millisecond)) // later than 30 ms after the press: a real press
	if !errors.Is(s.Err(), ErrDuplicateButton) {
		t.Fatalf("err = %v, want duplicate", s.Err())
	}
}

func TestChord(t *testing.T) {
	s := newSess(t, Latching, "A", "B")
	s.Feed(1, true, t0)
	s.Feed(2, true, t0.Add(10*time.Millisecond)) // same movement, ignored
	if _, i, _ := s.Current(); i != 1 {
		t.Fatalf("position = %d", i)
	}
	if len(s.Warnings()) != 1 {
		t.Fatalf("warnings = %v", s.Warnings())
	}
	s.Feed(1, false, t0.Add(time.Second))
	s.Feed(2, false, t0.Add(time.Second))
	s.Feed(3, true, t0.Add(2*time.Second))
	check(t, s, want{"CbA", 1, false}, want{"CbB", 3, false})
}

func TestIgnoreStrayWhileCaptured(t *testing.T) {
	// a stray press while a press is already waiting for the next position
	// belongs to the next position; but repeated presses of a held button
	// and presses of the captured button are ignored
	var c clock
	s := newSess(t, Latching, "UP", "CENTRE", "DOWN")
	c.press(s, 1)
	c.press(s, 1) // already held
	if _, i, _ := s.Current(); i != 1 {
		t.Fatalf("position = %d", i)
	}
	c.release(s, 1)
	s.Next()
	c.press(s, 2)
	c.release(s, 2)
	c.release(s, 2) // repeated release
	check(t, s, want{"CbUP", 1, false}, want{"CbCENTRE", 1, true}, want{"CbCENTRE", 2, true}, want{"CbDOWN", 2, false})
}

func TestDuplicateButton(t *testing.T) {
	var c clock
	s := newSess(t, Latching, "ON", "OFF")
	c.press(s, 4)
	c.release(s, 4)
	c.press(s, 4) // same button again for the second position
	if s.Phase() != Failed || !errors.Is(s.Err(), ErrDuplicateButton) {
		t.Fatalf("phase %v err %v", s.Phase(), s.Err())
	}
	if s.Result() != nil {
		t.Fatal("Result must be nil on error")
	}
	s.Feed(9, true, t0) // frozen
	s.Back()
	if s.Err() != nil {
		t.Fatal("Back must clear the error")
	}
	if _, i, _ := s.Current(); i != 1 {
		t.Fatalf("Back: position %d", i)
	}
	c.press(s, 5)
	check(t, s, want{"CbON", 4, false}, want{"CbOFF", 5, false})
}

func TestAmbiguousAndNoPress(t *testing.T) {
	var c clock
	s := newSess(t, Latching, "A", "B", "C")
	s.Next()
	c.press(s, 1)
	s.Next()
	if !errors.Is(s.Err(), ErrAmbiguousRelease) {
		t.Fatalf("err = %v", s.Err())
	}
	s = newSess(t, Latching, "A", "B")
	s.Next()
	s.Next()
	if !errors.Is(s.Err(), ErrNoPress) {
		t.Fatalf("err = %v", s.Err())
	}
	if _, err := NewSession(Config{Mode: Latching, Positions: []Position{{"A", "a"}}}); !errors.Is(err, ErrBadConfig) {
		t.Fatal("one position latching must be refused")
	}
}

func TestParseNewLines(t *testing.T) {
	for _, b := range []Binding{{Callback: "X", BMS: 592}, {Callback: "X", BMS: 593, Release: true}} {
		l := keyfile.ParseLine(1, FormatLine(b, 0))
		if l.Kind != keyfile.DX || l.Callback != "X" || l.Button != b.BMS || l.Release != b.Release || l.Invoke != -1 {
			t.Fatalf("%q parsed as %+v", FormatLine(b, 0), l)
		}
	}
	if got := FormatLine(Binding{Callback: "X", BMS: 5, Release: true}, 310); got != "X 5 -1 -2 0x42 0x0 310" {
		t.Fatal(got)
	}
}

const baseKey = "SimA 10 0 0x1 0 0 0 1 \"ELEC: Sw - ON\"\r\n" +
	"# comment\r\n" +
	"SimOn 3 -1 -2 0 0x0 0\r\n" +
	"SimOld 99 -1 -2 0 0x0 0\r\n" +
	"SimOff 4 -1 -2 0 0x0 0\r\n" +
	"SimPov 0 -1 -3 4 0x0 -1\r\n" +
	"SimOther 7 -1 -2 0 0x0 0\r\n" +
	"SimLast 8 0 0x2 0 0 0 1 \"x\"\r\n"

func TestMergeSynthetic(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.key")
	if err := os.WriteFile(path, []byte(baseKey), 0o644); err != nil {
		t.Fatal(err)
	}
	base, err := keyfile.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	now = func() time.Time { return t0 }
	defer func() { now = time.Now }()
	bs := []Binding{
		{Callback: "SimOn", BMS: 20, Position: "ON", Family: "ELEC: Sw"},
		{Callback: "SimOff", BMS: 20, Release: true, Position: "OFF", Family: "ELEC: Sw"},
		{Callback: "SimOld", BMS: 21, Family: "ELEC: Sw2"},
	}
	out, diff := Merge(base, bs, 0)
	if strings.Contains(strings.ReplaceAll(out, "\r\n", ""), "\n") {
		t.Fatal("line endings not CRLF")
	}
	lines := strings.Split(strings.TrimSuffix(out, "\r\n"), "\r\n")
	want := []string{
		"SimA 10 0 0x1 0 0 0 1 \"ELEC: Sw - ON\"",
		"# comment",
		"SimPov 0 -1 -3 4 0x0 -1",
		"SimOther 7 -1 -2 0 0x0 0",
		"# --- Glass Forge: ELEC: Sw (learned 2026-12-02) ---",
		"SimOn 20 -1 -2 0 0x0 0",
		"SimOff 20 -1 -2 0x42 0x0 0",
		"# --- Glass Forge: ELEC: Sw2 (learned 2026-12-02) ---",
		"SimOld 21 -1 -2 0 0x0 0",
		"SimLast 8 0 0x2 0 0 0 1 \"x\"",
	}
	if !reflect.DeepEqual(lines, want) {
		t.Fatalf("got\n%s", strings.Join(lines, "\n"))
	}
	var plus, minus int
	for _, d := range diff {
		if d.Op == "+" {
			plus++
			if lines[d.No-1] != d.Text {
				t.Fatalf("diff + line %d = %q, file has %q", d.No, d.Text, lines[d.No-1])
			}
		} else {
			minus++
		}
	}
	if plus != 5 || minus != 3 {
		t.Fatalf("diff +%d -%d", plus, minus)
	}
	// relearning: the old block header goes away, no duplicate
	p2 := filepath.Join(t.TempDir(), "b.key")
	os.WriteFile(p2, []byte(out), 0o644)
	b2, _ := keyfile.ReadFile(p2)
	out2, _ := Merge(b2, bs[:2], 0)
	if strings.Count(out2, "Glass Forge: ELEC: Sw (") != 1 || strings.Count(out2, "SimOn ") != 1 {
		t.Fatalf("relearn duplicated lines:\n%s", out2)
	}
}

func TestMergeLF(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.key")
	os.WriteFile(path, []byte(strings.ReplaceAll(baseKey, "\r\n", "\n")), 0o644)
	base, _ := keyfile.ReadFile(path)
	out, _ := Merge(base, []Binding{{Callback: "SimOn", BMS: 1, Family: "F"}}, 0)
	if strings.Contains(out, "\r") {
		t.Fatal("LF base must stay LF")
	}
}

func TestMergeNoDX(t *testing.T) {
	base, _ := keyfile.Parse(strings.NewReader("# only\r\nSimKey 1 0 0x1 0 0 0 1\r\n"))
	out, diff := Merge(base, []Binding{{Callback: "SimOn", BMS: 1, Family: "F"}}, 0)
	if !strings.HasSuffix(out, "SimOn 1 -1 -2 0 0x0 0\r\n") || len(diff) != 2 || diff[1].No != 4 {
		t.Fatalf("%q %v", out, diff)
	}
}

func TestMergeMainPwrRealFile(t *testing.T) {
	path := filepath.Join("..", "..", "testdata", "bms", "User", "Config", "BMS - Auto.key")
	if _, err := os.Stat(path); err != nil {
		t.Skip("testdata missing")
	}
	base, err := keyfile.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// learn OFF / BATT / MAIN on buttons 592 / 593 (centre = release of both)
	s, err := NewSession(Config{Family: "ELEC: MAIN PWR Switch", Mode: Latching, Positions: []Position{
		{"OFF", "SimMainPowerOff"}, {"BATT", "SimMainPowerBatt"}, {"MAIN", "SimMainPowerMain"}}})
	if err != nil {
		t.Fatal(err)
	}
	var c clock
	c.press(s, 592)
	c.release(s, 592)
	c.press(s, 593)
	c.release(s, 593)
	s.Next()
	l := s.Learned()
	if s.Phase() != Done || len(l.Bindings) != 4 {
		t.Fatalf("phase %v bindings %v err %v", s.Phase(), l.Bindings, s.Err())
	}
	// ON/BATT: BATT must be 593 press; MAIN releases of 592 and 593
	out, diff := MergeAll(base, []Learned{l}, 310)

	isMain := func(cb string) bool {
		return cb == "SimMainPowerOff" || cb == "SimMainPowerBatt" || cb == "SimMainPowerMain"
	}
	removed := 0
	for _, ln := range base.Lines {
		if (ln.Kind == keyfile.DX || ln.Kind == keyfile.POV) && isMain(ln.Callback) {
			removed++
		}
	}
	if removed == 0 {
		t.Fatal("test file has no old SimMainPower DX line")
	}
	re, err := keyfile.Parse(strings.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := len(re.Lines), len(base.Lines)-removed+5; got != want {
		t.Fatalf("lines %d, want %d", got, want)
	}
	var dx []keyfile.Line
	for _, ln := range re.Lines {
		if ln.Kind == keyfile.DX && isMain(ln.Callback) {
			dx = append(dx, ln)
		}
	}
	if len(dx) != 4 {
		t.Fatalf("%d main power DX lines", len(dx))
	}
	for i, w := range []struct {
		cb  string
		btn int
		rel bool
	}{{"SimMainPowerOff", 592, false}, {"SimMainPowerBatt", 593, false}, {"SimMainPowerMain", 592, true}, {"SimMainPowerMain", 593, true}} {
		if dx[i].Callback != w.cb || dx[i].Button != w.btn || dx[i].Release != w.rel {
			t.Fatalf("line %d = %+v", i, dx[i])
		}
	}
	// keyboard lines of the family and all other lines untouched
	keys := func(f *keyfile.File) (n int) {
		for _, ln := range f.Lines {
			if ln.Kind == keyfile.Key {
				n++
			}
		}
		return
	}
	if keys(re) != keys(base) {
		t.Fatalf("keyboard lines %d -> %d", keys(base), keys(re))
	}
	var rest []string
	for _, ln := range re.Lines {
		if !(ln.Kind == keyfile.DX && isMain(ln.Callback)) && !strings.HasPrefix(ln.Raw, "# --- Glass Forge:") {
			rest = append(rest, ln.Raw)
		}
	}
	var orig []string
	for _, ln := range base.Lines {
		if !((ln.Kind == keyfile.DX || ln.Kind == keyfile.POV) && isMain(ln.Callback)) {
			orig = append(orig, ln.Raw)
		}
	}
	if !reflect.DeepEqual(rest, orig) {
		t.Fatal("other lines changed")
	}
	if len(diff) != removed+5 {
		t.Fatalf("diff %d lines", len(diff))
	}
}

// A rotary already in P1 when learning starts: button 100 is held from
// before. Turning it one notch releases 100 and presses 101 at once: P1 is
// 100, P2 is 101, and learning goes on with P3.
func TestRotaryAlreadyInPosition(t *testing.T) {
	s := newSess(t, Latching, "P1", "P2", "P3", "P4")
	at := func(ms int) time.Time { return t0.Add(time.Duration(ms) * time.Millisecond) }
	s.AtFirst()
	s.Feed(100, false, at(1000)) // leaves P1
	s.Feed(101, true, at(1040))  // reaches P2
	if p, i, _ := s.Current(); i != 2 || p.Label != "P3" {
		t.Fatalf("now at %d %q, want P3", i, p.Label)
	}
	s.Feed(101, false, at(3000))
	s.Feed(102, true, at(3040))
	s.Feed(102, false, at(5000))
	s.Feed(103, true, at(5040))
	check(t, s, want{"CbP1", 100, false}, want{"CbP2", 101, false}, want{"CbP3", 102, false}, want{"CbP4", 103, false})
	// without AtFirst, moving from P2 to P1 is the normal flow: P1 = 101
	s2 := newSess(t, Latching, "P1", "P2")
	s2.Feed(102, false, at(1000))
	s2.Feed(101, true, at(1040))
	s2.Feed(101, false, at(3000))
	s2.Feed(102, true, at(3040))
	check(t, s2, want{"CbP1", 101, false}, want{"CbP2", 102, false})
	// AtFirst, but P1 has no contact (OFF): turning gives a press only
	s3 := newSess(t, Latching, "OFF", "ON")
	s3.AtFirst()
	s3.Feed(7, true, at(1000))
	check(t, s3, want{"CbOFF", 7, true}, want{"CbON", 7, false})
}

// Keep: the base lines of a callback that another control shares stay.
func TestMergeKeepsSharedCallback(t *testing.T) {
	base, err := keyfile.Parse(strings.NewReader("CbShared 300 -1 -2 0 0x0 0\r\nCbOwn 301 -1 -2 0 0x0 0\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	l := Learned{Family: "X", Purge: []string{"CbShared", "CbOwn"}, Keep: []string{"CbShared"},
		Bindings: []Binding{{Callback: "CbShared", BMS: 400}, {Callback: "CbOwn", BMS: 401}}}
	out, diff := MergeAll(base, []Learned{l}, 0)
	if !strings.Contains(out, "CbShared 300 ") || strings.Contains(out, "CbOwn 301 ") || !strings.Contains(out, "CbShared 400 ") {
		t.Fatalf("%s\n%v", out, diff)
	}
	for _, d := range diff {
		if d.Op == "-" && strings.Contains(d.Text, "CbShared") {
			t.Errorf("purged: %+v", d)
		}
	}
}
