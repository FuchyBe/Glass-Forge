// Package learn infers the BMS key file lines of a physical switch from the
// button events the user produces by moving it, and writes them into a copy
// of the user's key file ("Glass Forge.key"; the user's own file is never
// touched, the writer only returns text).
//
// Inference rules (see Session):
//   - a press of button B while moving to a position: that position = press B;
//   - a position reached without any new press (Next clicked, or only releases
//     seen) is the RELEASE position: release (0x42) of every button pressed in
//     the other positions. At most one position per switch can be that one;
//   - chatter (release+press of one button within 30 ms of its press) is one
//     press; a button captured for two positions is an error.
package learn

import (
	"errors"
	"fmt"
	"sort"
	"time"
)

// Mode of the control being learned.
type Mode int

const (
	// Latching: 2..N positions (toggle, 3-position switch, rotary).
	Latching Mode = iota
	// Momentary: one position (press = command), plus an optional release
	// command.
	Momentary
)

// Position is one explicit position of the family, in panel order.
type Position struct {
	Label    string `json:"label"`
	Callback string `json:"callback"`
}

// Config creates a Session. For Momentary, Positions[0] is the press command
// and Positions[1], if present, the command sent on release.
type Config struct {
	Family    string
	Mode      Mode
	Positions []Position
}

// Binding is one DX line to write.
type Binding struct {
	Callback string
	BMS      int  // BMS button number (slot*ButtonsPerDev + button)
	Release  bool // true: 0x42 (button released), false: press
	Position string
	Family   string // family name, used by Merge for the block header
}

// Errors reported by Session.Err (wrapped with details; use errors.Is).
var (
	ErrDuplicateButton  = errors.New("the same button is captured for two positions")
	ErrNoPress          = errors.New("no position produced a button press")
	ErrAmbiguousRelease = errors.New("several positions send no press and cannot be told apart")
	ErrBadConfig        = errors.New("a switch needs the right number of positions")
)

// Phase of a session.
type Phase int

const (
	Waiting     Phase = iota // waiting for the move to the current position
	ReleaseSeen              // only releases seen: click Next to confirm "no press" position
	Done                     // all positions captured, Result is valid
	Failed                   // Err is set; Back or Reset to retry
)

// Tuning constants.
const (
	// ChatterWindow: release+press of one button within this time of its
	// press is contact bounce, one press.
	ChatterWindow = 30 * time.Millisecond
	// TurnWindow: after AtFirst, a button held from before the session and
	// released this soon before the first press is the first position.
	TurnWindow = 600 * time.Millisecond
	// ChordWindow: other buttons pressed this soon after the one captured
	// are ignored (reported in Warnings), BMS maps one position to one button.
	ChordWindow = 50 * time.Millisecond
)

type capture struct {
	release bool // no press: release position, resolved at the end
	button  int  // press button (press positions)
	relBtns []int
	// momentary only: second step
}

// Session learns one family.
type Session struct {
	cfg  Config
	cur  int
	caps []capture
	err  error
	done bool

	// current step
	releasesSeen []int        // buttons released during this step (kept in order)
	ignored      map[int]bool // buttons of an ignored chord: their release is ignored too

	atFirst     bool // the user said the switch is already in the first position
	held        map[int]bool
	preRel      map[int]time.Time // buttons held from before the session, and when they were released
	lastPress   map[int]time.Time
	tentative   map[int]bool // release recorded within chatter window of the press
	lastCapture time.Time
	lastCapBtn  int
	hasCapture  bool

	warnings []string
}

// NewSession checks the configuration and starts at the first position.
func NewSession(cfg Config) (*Session, error) {
	n := len(cfg.Positions)
	switch cfg.Mode {
	case Momentary:
		if n < 1 || n > 2 {
			return nil, fmt.Errorf("%w: momentary needs 1 position (+ optional release command), got %d", ErrBadConfig, n)
		}
	default:
		if n < 2 {
			return nil, fmt.Errorf("%w: latching needs at least 2 positions, got %d", ErrBadConfig, n)
		}
	}
	s := &Session{cfg: cfg}
	s.Reset()
	return s, nil
}

// Reset starts over.
func (s *Session) Reset() {
	s.cur, s.caps, s.err, s.done = 0, nil, nil, false
	s.held = map[int]bool{}
	s.preRel = map[int]time.Time{}
	s.lastPress = map[int]time.Time{}
	s.tentative = map[int]bool{}
	s.ignored = map[int]bool{}
	s.hasCapture = false
	s.warnings = nil
	s.atFirst = false
	s.newStep()
}

// AtFirst tells the session the switch is already in its first position:
// the next turn of one notch gives the first two positions at once.
func (s *Session) AtFirst() {
	if s.cfg.Mode != Momentary && s.cur == 0 && len(s.caps) == 0 && s.err == nil {
		s.atFirst = true
	}
}

// AtFirstSet reports whether AtFirst is pending.
func (s *Session) AtFirstSet() bool { return s.atFirst }

func (s *Session) newStep() { s.releasesSeen = nil }

// Back clears an error raised while capturing the current position and asks
// for it again; otherwise (Done, or an error found once all positions were
// captured) it drops the last captured position and asks for that one.
func (s *Session) Back() {
	if !(s.err != nil && s.cur < len(s.cfg.Positions)) && len(s.caps) > 0 {
		s.caps = s.caps[:len(s.caps)-1]
	}
	s.cur = len(s.caps)
	s.err, s.done = nil, false
	s.hasCapture = false
	s.newStep()
}

// Err returns the error state, nil if none.
func (s *Session) Err() error { return s.err }

// Phase returns the current phase.
func (s *Session) Phase() Phase {
	switch {
	case s.err != nil:
		return Failed
	case s.done:
		return Done
	case s.cfg.Mode == Latching && len(s.releasesSeen) > 0:
		return ReleaseSeen
	}
	return Waiting
}

// Current returns the position being asked for ("move the switch to ..."),
// and its index; ok is false when finished or failed.
func (s *Session) Current() (p Position, index int, ok bool) {
	if s.done || s.err != nil || s.cur >= len(s.cfg.Positions) {
		return Position{}, s.cur, false
	}
	return s.cfg.Positions[s.cur], s.cur, true
}

// Warnings lists non-fatal remarks (ignored chords).
func (s *Session) Warnings() []string { return append([]string(nil), s.warnings...) }

// Feed delivers one explained button event.
func (s *Session) Feed(bms int, pressed bool, t time.Time) {
	if s.err != nil || s.done {
		return
	}
	if !pressed {
		s.release(bms, t)
		return
	}
	// duplicate press of a button already down: ignore
	if s.held[bms] {
		return
	}
	// chatter: press within the window of the previous press of this button
	if lp, ok := s.lastPress[bms]; ok && t.Sub(lp) < ChatterWindow && t.Sub(lp) >= 0 && s.tentative[bms] {
		s.held[bms] = true
		delete(s.tentative, bms)
		s.dropRelease(bms)
		return
	}
	s.held[bms] = true
	s.lastPress[bms] = t
	delete(s.tentative, bms)

	if s.cfg.Mode == Momentary {
		s.pressMomentary(bms, t)
		return
	}
	// other button of a chord, right after the capture
	if s.hasCapture && bms != s.lastCapBtn && t.Sub(s.lastCapture) < ChordWindow && t.Sub(s.lastCapture) >= 0 {
		s.ignored[bms] = true
		s.warnings = append(s.warnings, fmt.Sprintf("button %d pressed together with %d: ignored (BMS maps one position to one button)", bms, s.lastCapBtn))
		return
	}
	for i, c := range s.caps {
		if !c.release && c.button == bms {
			s.fail(fmt.Errorf("%w: button %d is already %q, now also %q", ErrDuplicateButton, bms, s.cfg.Positions[i].Label, s.cfg.Positions[s.cur].Label))
			return
		}
	}
	// "Already in the first position": the user turned it one notch. The
	// button it left (held since before the session) is the first
	// position; none released means the first position sends no press.
	if s.atFirst && s.cur == 0 && len(s.caps) == 0 {
		s.atFirst = false
		if x, ok := s.turnedFrom(bms, t); ok {
			s.caps = append(s.caps, capture{button: x})
			delete(s.preRel, x)
			s.dropRelease(x)
			s.warnings = append(s.warnings, fmt.Sprintf("%q: button %d, the one the switch left", s.cfg.Positions[0].Label, x))
		} else {
			s.caps = append(s.caps, capture{release: true, relBtns: append([]int(nil), s.releasesSeen...)})
		}
		s.advance()
		if s.done || s.cur >= len(s.cfg.Positions) {
			return
		}
	}
	s.caps = append(s.caps, capture{button: bms})
	s.lastCapture, s.lastCapBtn, s.hasCapture = t, bms, true
	s.advance()
}

// turnedFrom finds the button held from before the session and released
// just before this press: the position the switch was turned away from.
func (s *Session) turnedFrom(bms int, t time.Time) (int, bool) {
	best, bt := 0, time.Time{}
	for x, rt := range s.preRel {
		if x == bms || t.Sub(rt) < 0 || t.Sub(rt) > TurnWindow || !contains(s.releasesSeen, x) {
			continue
		}
		dup := false
		for _, c := range s.caps {
			if !c.release && c.button == x {
				dup = true
			}
		}
		if !dup && rt.After(bt) {
			best, bt = x, rt
		}
	}
	return best, !bt.IsZero()
}

func (s *Session) pressMomentary(bms int, t time.Time) {
	if s.cur != 0 || len(s.caps) != 0 {
		return
	}
	s.caps = append(s.caps, capture{button: bms})
	s.lastCapture, s.lastCapBtn, s.hasCapture = t, bms, true
	if len(s.cfg.Positions) < 2 {
		s.cur = 1
		s.done = true
		return
	}
	s.cur = 1 // wait for the release
	s.newStep()
}

func (s *Session) release(bms int, t time.Time) {
	wasHeld := s.held[bms]
	delete(s.held, bms)
	if _, pressedHere := s.lastPress[bms]; !wasHeld && !pressedHere {
		s.preRel[bms] = t // held since before the session
	}
	if s.ignored[bms] {
		delete(s.ignored, bms)
		return
	}
	if lp, ok := s.lastPress[bms]; ok && wasHeld && t.Sub(lp) < ChatterWindow {
		s.tentative[bms] = true
	}
	if s.cfg.Mode == Momentary {
		if s.cur == 1 && len(s.caps) == 1 && bms == s.caps[0].button {
			s.caps = append(s.caps, capture{release: true, button: bms})
			s.cur = 2
			s.done = true
		}
		return
	}
	for _, b := range s.releasesSeen {
		if b == bms {
			return
		}
	}
	s.releasesSeen = append(s.releasesSeen, bms)
}

func (s *Session) dropRelease(bms int) {
	for i, b := range s.releasesSeen {
		if b == bms {
			s.releasesSeen = append(s.releasesSeen[:i], s.releasesSeen[i+1:]...)
			return
		}
	}
}

// Next confirms that the switch is in a position that sends no press (centre
// of a 3-position switch, OFF of a 2-position one). For a Momentary control
// with a release command it confirms the release of the captured button.
func (s *Session) Next() {
	if s.err != nil || s.done {
		return
	}
	if s.cfg.Mode == Momentary {
		if s.cur == 1 && len(s.caps) == 1 {
			s.caps = append(s.caps, capture{release: true, button: s.caps[0].button})
			s.cur = 2
			s.done = true
		}
		return
	}
	c := capture{release: true, relBtns: append([]int(nil), s.releasesSeen...)}
	s.caps = append(s.caps, c)
	s.hasCapture = false
	s.advance()
}

func (s *Session) advance() {
	s.cur++
	s.newStep()
	if s.cur >= len(s.cfg.Positions) {
		s.finish()
	}
}

func (s *Session) fail(err error) { s.err = err }

// finish checks the whole mapping once every position is captured.
func (s *Session) finish() {
	var rel, press []int
	for i, c := range s.caps {
		if c.release {
			rel = append(rel, i)
		} else {
			press = append(press, i)
		}
	}
	switch {
	case len(press) == 0:
		s.fail(ErrNoPress)
	case len(rel) > 1:
		var names []string
		for _, i := range rel {
			names = append(names, s.cfg.Positions[i].Label)
		}
		s.fail(fmt.Errorf("%w: %v", ErrAmbiguousRelease, names))
	default:
		s.done = true
	}
}

// Result returns the bindings in panel order (nil unless the session is Done).
// A release position yields one release binding per button pressed in the
// other positions (plus buttons seen released while moving to it).
func (s *Session) Result() []Binding {
	if !s.done || s.err != nil {
		return nil
	}
	fam := s.cfg.Family
	var out []Binding
	if s.cfg.Mode == Momentary {
		p := s.cfg.Positions[0]
		out = append(out, Binding{Callback: p.Callback, BMS: s.caps[0].button, Position: p.Label, Family: fam})
		if len(s.caps) > 1 {
			r := s.cfg.Positions[1]
			out = append(out, Binding{Callback: r.Callback, BMS: s.caps[0].button, Release: true, Position: r.Label, Family: fam})
		}
		return out
	}
	// buttons pressed in the press positions, in panel order
	var pressed []int
	for _, c := range s.caps {
		if !c.release {
			pressed = append(pressed, c.button)
		}
	}
	for i, c := range s.caps {
		p := s.cfg.Positions[i]
		if !c.release {
			out = append(out, Binding{Callback: p.Callback, BMS: c.button, Position: p.Label, Family: fam})
			continue
		}
		btns := append([]int(nil), pressed...)
		for _, b := range c.relBtns { // released while moving here, never pressed: held from before
			if !contains(btns, b) {
				btns = append(btns, b)
			}
		}
		sort.Ints(btns)
		for _, b := range btns {
			out = append(out, Binding{Callback: p.Callback, BMS: b, Release: true, Position: p.Label, Family: fam})
		}
	}
	return out
}

// Purge returns every callback of the learned positions (for Merge: their old
// DX lines are removed even on other buttons).
func (s *Session) Purge() []string {
	var out []string
	for _, p := range s.cfg.Positions {
		out = append(out, p.Callback)
	}
	return out
}

// Learned bundles the result of this session for MergeAll.
func (s *Session) Learned() Learned {
	return Learned{Family: s.cfg.Family, Purge: s.Purge(), Bindings: s.Result()}
}

func contains(l []int, v int) bool {
	for _, x := range l {
		if x == v {
			return true
		}
	}
	return false
}
