package axes

import (
	"fmt"
	"sync"
	"time"
)

// Full is the axis scale (hwinput.AxisMax).
const Full = 65535

// Thresholds of the detectors, in axis units or events.
const (
	noiseStep      = Full * 3 / 100 // a noise step is smaller than 3 %
	noiseSpan      = Full * 5 / 100 // and the noise stays within 5 %
	noiseReversals = 6              // direction reversals within noiseWindow
	noiseWindow    = time.Second
	jumpStep       = Full * 25 / 100 // 25 % in one step…
	jumpTime       = 10 * time.Millisecond
	bigJumpStep    = Full * 45 / 100 // …or 45 % within jumpTimeLong
	jumpTimeLong   = 30 * time.Millisecond
	rangeExercised = Full * 65 / 100 // travel needed before judging the ends: more than a centred stick pushed one way
	endMargin      = Full * 2 / 100  // 0 % / 100 % reached within 2 %
	historyLen     = 64
)

// Issue codes.
const (
	Noisy    = "noisy"
	NoZero   = "no-zero" // never reaches 0 %
	NoFull   = "no-full" // never reaches 100 %
	Jump     = "jump"
	Inverted = "inverted" // set by the direction check (UI), not here
)

// Stat is what is known of one axis.
type Stat struct {
	Device string    `json:"device"`
	Index  int       `json:"index"` // hwinput axis index
	Value  int       `json:"value"`
	Min    int       `json:"min"`
	Max    int       `json:"max"`
	Noise  int       `json:"noise"` // widest noise seen, axis units (0: none)
	Noisy  int       `json:"noisy"` // noise bursts seen
	Jumps  int       `json:"jumps"`
	Issues []string  `json:"issues"`
	Seen   time.Time `json:"seen"`

	hist []sample
	last time.Time // last noise burst counted
}

type sample struct {
	t time.Time
	v int
}

// Watch tracks every axis.
type Watch struct {
	mu    sync.Mutex
	axes  map[string]*Stat // device|index
	dirty map[string]bool
}

// NewWatch returns an empty watcher.
func NewWatch() *Watch { return &Watch{axes: map[string]*Stat{}, dirty: map[string]bool{}} }

func key(dev string, i int) string { return fmt.Sprintf("%s|%d", dev, i) }

// Feed records a new value of axis i of device dev at time t.
func (w *Watch) Feed(dev string, i, v int, t time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	k := key(dev, i)
	s := w.axes[k]
	if s == nil {
		s = &Stat{Device: dev, Index: i, Min: v, Max: v, Value: v, Issues: []string{}}
		w.axes[k] = s
		s.hist = append(s.hist, sample{t, v})
		s.Seen = t
		w.dirty[k] = true
		return
	}
	prev := s.hist[len(s.hist)-1]
	s.Value, s.Seen = v, t
	s.Min, s.Max = min(s.Min, v), max(s.Max, v)
	s.hist = append(s.hist, sample{t, v})
	if len(s.hist) > historyLen {
		s.hist = s.hist[len(s.hist)-historyLen:]
	}
	// Sudden jump: a big step in almost no time (a hand cannot do it; a
	// worn track or a bad contact does).
	d, dt := abs(v-prev.v), t.Sub(prev.t)
	if (d >= jumpStep && dt <= jumpTime) || (d >= bigJumpStep && dt <= jumpTimeLong) {
		s.Jumps++
	}
	// Noise: the value goes back and forth by small steps, many times a
	// second, without going anywhere.
	if n := s.noise(t); n > 0 && t.Sub(s.last) > noiseWindow {
		s.Noisy++
		s.last = t
		s.Noise = max(s.Noise, n)
	}
	s.Issues = s.issues()
	w.dirty[k] = true
}

// noise returns the width of the noise in the last window, 0 if none.
func (s *Stat) noise(now time.Time) int {
	from := len(s.hist) - 1
	for from > 0 && now.Sub(s.hist[from-1].t) <= noiseWindow {
		from--
	}
	h := s.hist[from:]
	if len(h) < noiseReversals+2 {
		return 0
	}
	lo, hi, rev, dir := h[0].v, h[0].v, 0, 0
	for j := 1; j < len(h); j++ {
		d := h[j].v - h[j-1].v
		if abs(d) > noiseStep {
			return 0 // a real movement
		}
		lo, hi = min(lo, h[j].v), max(hi, h[j].v)
		nd := sign(d)
		if nd != 0 && dir != 0 && nd != dir {
			rev++
		}
		if nd != 0 {
			dir = nd
		}
	}
	if rev < noiseReversals || hi-lo > noiseSpan {
		return 0
	}
	return hi - lo
}

func (s *Stat) issues() []string {
	out := []string{}
	if s.Noisy >= 2 { // once can be a hand on the stick
		out = append(out, Noisy)
	}
	if s.Max-s.Min >= rangeExercised {
		if s.Min > endMargin {
			out = append(out, NoZero)
		}
		if s.Max < Full-endMargin {
			out = append(out, NoFull)
		}
	}
	if s.Jumps > 0 {
		out = append(out, Jump)
	}
	return out
}

// Get returns a copy of every axis.
func (w *Watch) Get() []Stat {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := make([]Stat, 0, len(w.axes))
	for _, s := range w.axes {
		c := *s
		c.hist = nil
		out = append(out, c)
	}
	return out
}

// Changed returns a copy of the axes changed since the last call.
func (w *Watch) Changed() []Stat {
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []Stat
	for k := range w.dirty {
		c := *w.axes[k]
		c.hist = nil
		out = append(out, c)
	}
	clear(w.dirty)
	return out
}

// Reset forgets the ends, the noise and the jumps (the values stay).
func (w *Watch) Reset() {
	w.mu.Lock()
	defer w.mu.Unlock()
	for k, s := range w.axes {
		*s = Stat{Device: s.Device, Index: s.Index, Value: s.Value, Min: s.Value, Max: s.Value, Issues: []string{}, Seen: s.Seen,
			hist: []sample{{s.Seen, s.Value}}}
		w.dirty[k] = true
	}
}

// Forget drops the axes of a device (unplugged).
func (w *Watch) Forget(dev string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for k, s := range w.axes {
		if s.Device == dev {
			delete(w.axes, k)
			delete(w.dirty, k)
		}
	}
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

func sign(x int) int {
	switch {
	case x > 0:
		return 1
	case x < 0:
		return -1
	}
	return 0
}
