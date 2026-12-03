// Package virt runs the virtual controls: rules that turn a physical input
// into vJoy buttons or keyboard keys, for what BMS cannot do from a plain
// button. They cover what cockpit builders did with Joystick Gremlin:
//
//   - Range: a vJoy button held while an axis is inside a range, optionally
//     only when the range is entered from above or from below (a
//     potentiometer read as the steps of a rotary knob, a switch at the end
//     of a potentiometer);
//   - Remap: a physical button mirrored on a vJoy button;
//   - Tempo: a short and a long press of one button send different outputs;
//   - Key: a physical button held as a keyboard key.
//
// The engine only drives outputs; the vJoy buttons are then learned and
// mapped like any other button (BMS sees the vJoy device as a board).
package virt

import (
	"fmt"
	"sync"
	"time"

	"glassforge/internal/vout"
)

// Kinds of rule.
const (
	Range = "range"
	Remap = "remap"
	Tempo = "tempo"
	Key   = "key"
)

// Output is one vJoy button or one keyboard key.
type Output struct {
	Button   int  `json:"button,omitempty"` // vJoy button 1..128
	Scan     int  `json:"scan,omitempty"`   // keyboard scan code
	Extended bool `json:"extended,omitempty"`
}

func (o Output) String() string {
	if o.Scan != 0 {
		return fmt.Sprintf("key %d", o.Scan)
	}
	return fmt.Sprintf("vJoy button %d", o.Button)
}

// Rule is one virtual control, stored in the profile.
type Rule struct {
	ID    string `json:"id"`
	Name  string `json:"name,omitempty"`
	Kind  string `json:"kind"`
	Board string `json:"board"` // live.Identity of the physical board
	Input string `json:"input"` // "axis" or "button"
	Index int    `json:"index"` // axis index (0-based) or button index (0-based)

	// Range: axis value from -1 to 1, as Joystick Gremlin counts it.
	Lo   float64 `json:"lo,omitempty"`
	Hi   float64 `json:"hi,omitempty"`
	// From, as Joystick Gremlin's direction: "" anywhere; "above": pressed
	// when the axis, inside the range, moves up; "below": when it moves down
	// (on entry, or later inside the range). Checked against a user's key
	// file and his word: a knob turned fully down enters [-1,-0.9] "below"
	// and switches the radio off; HMCS off on [0.85,1] "below" works because
	// the value moves down a little once at the end stop.
	From string `json:"from,omitempty"`

	Out Output `json:"out"` // Range, Remap, Key

	// Tempo: Short is sent when released before Delay, Long after.
	Short   []Output `json:"short,omitempty"`
	Long    []Output `json:"long,omitempty"`
	DelayMs int      `json:"delayMs,omitempty"`
	OnPress bool     `json:"onPress,omitempty"` // long fires when Delay is reached, not on release

	Note string `json:"note,omitempty"` // what the import could not carry over
}

// PulseLen is how long a Tempo output is held (Joystick Gremlin's default delay).
var PulseLen = 50 * time.Millisecond

// Engine applies the rules to the physical inputs.
type Engine struct {
	mu    sync.Mutex
	out   vout.Out
	rules []Rule
	st    map[string]*state // rule id
	on    map[Output]int    // outputs held, by number of rules holding them
	log   func(string)
}

type state struct {
	last   float64
	known  bool
	active bool
	down   time.Time
	fired  bool // tempo: long already sent (OnPress)
	timer  *time.Timer
}

// New returns an engine sending to out.
func New(out vout.Out, log func(string)) *Engine {
	if log == nil {
		log = func(string) {}
	}
	return &Engine{out: out, st: map[string]*state{}, on: map[Output]int{}, log: log}
}

// SetRules replaces the rules; every output held is released first.
func (e *Engine) SetRules(r []Rule) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.releaseAllLocked()
	e.rules = append([]Rule(nil), r...)
	e.st = map[string]*state{}
}

// Stop releases everything.
func (e *Engine) Stop() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.releaseAllLocked()
}

func (e *Engine) releaseAllLocked() {
	for _, s := range e.st {
		if s.timer != nil {
			s.timer.Stop()
		}
	}
	for o := range e.on {
		e.sendLocked(o, false)
	}
	e.on = map[Output]int{}
}

func (e *Engine) sendLocked(o Output, on bool) {
	var err error
	if o.Scan != 0 {
		err = e.out.Key(o.Scan, o.Extended, on)
	} else if o.Button > 0 {
		err = e.out.Button(o.Button, on)
	}
	if err != nil {
		e.log(fmt.Sprintf("virtual control: %s: %v", o, err))
	}
}

// hold counts holders so two rules on one output (Gremlin allows it) do not
// release each other.
func (e *Engine) holdLocked(o Output, on bool) {
	if on {
		e.on[o]++
		if e.on[o] == 1 {
			e.sendLocked(o, true)
		}
		return
	}
	if e.on[o] == 0 {
		return
	}
	e.on[o]--
	if e.on[o] == 0 {
		delete(e.on, o)
		e.sendLocked(o, false)
	}
}

func (e *Engine) pulseLocked(outs []Output) {
	for _, o := range outs {
		e.holdLocked(o, true)
	}
	time.AfterFunc(PulseLen, func() {
		e.mu.Lock()
		defer e.mu.Unlock()
		for _, o := range outs {
			e.holdLocked(o, false)
		}
	})
}

func (e *Engine) stateLocked(id string) *state {
	s := e.st[id]
	if s == nil {
		s = &state{}
		e.st[id] = s
	}
	return s
}

// Axis feeds a value of axis i of board (0..65535).
func (e *Engine) Axis(board string, i, v int, t time.Time) {
	x := float64(v)/32767.5 - 1 // -1..1, as Gremlin
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, r := range e.rules {
		if r.Board != board || r.Input != "axis" || r.Index != i || r.Kind != Range {
			continue
		}
		s := e.stateLocked(r.ID)
		lo, hi := min(r.Lo, r.Hi), max(r.Lo, r.Hi)
		in := x >= lo && x <= hi
		switch {
		case in && !s.active:
			// As Joystick Gremlin: inside the range and not pressed yet, press
			// when the axis moves the right way (on entry, or later inside it).
			ok := r.From == "" || (s.known &&
				((r.From == "above" && x > s.last) || (r.From == "below" && x < s.last)))
			if ok {
				s.active = true
				e.holdLocked(r.Out, true)
			}
		case !in && s.active:
			s.active = false
			e.holdLocked(r.Out, false)
		case !in && s.known:
			// Jumped over the range between two reports (a narrow step
			// turned fast): count it as passing through it.
			up, down := s.last < lo && x > hi, s.last > hi && x < lo
			if (up && r.From != "below") || (down && r.From != "above") {
				e.pulseLocked([]Output{r.Out})
			}
		}
		s.last = x
		s.known = true
	}
}

// Button feeds a press or release of button i (0-based) of board.
func (e *Engine) Button(board string, i int, pressed bool, t time.Time) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, r := range e.rules {
		if r.Board != board || r.Input != "button" || r.Index != i {
			continue
		}
		s := e.stateLocked(r.ID)
		switch r.Kind {
		case Remap, Key:
			if pressed != s.active {
				s.active = pressed
				e.holdLocked(r.Out, pressed)
			}
		case Tempo:
			d := time.Duration(r.DelayMs) * time.Millisecond
			if pressed && !s.active {
				s.active, s.down, s.fired = true, t, false
				if r.OnPress && len(r.Long) > 0 {
					rr, ss := r, s
					s.timer = time.AfterFunc(d, func() {
						e.mu.Lock()
						defer e.mu.Unlock()
						if ss.active && !ss.fired {
							ss.fired = true
							e.pulseLocked(rr.Long)
						}
					})
				}
			} else if !pressed && s.active {
				s.active = false
				if s.timer != nil {
					s.timer.Stop()
					s.timer = nil
				}
				switch {
				case s.fired:
				case t.Sub(s.down) < d:
					e.pulseLocked(r.Short)
				default:
					e.pulseLocked(r.Long)
				}
			}
		}
	}
}

// Held lists the outputs currently held (for the page).
func (e *Engine) Held() []Output {
	e.mu.Lock()
	defer e.mu.Unlock()
	var out []Output
	for o := range e.on {
		out = append(out, o)
	}
	return out
}

// Active reports, by rule id, the rules whose output is held.
func (e *Engine) Active() map[string]bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	m := map[string]bool{}
	for id, s := range e.st {
		if s.active {
			m[id] = true
		}
	}
	return m
}
