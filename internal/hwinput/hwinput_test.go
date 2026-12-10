package hwinput

import (
	"runtime"
	"slices"
	"testing"
	"time"
)

func TestApplyButtonUsages(t *testing.T) {
	state := make([]bool, 160)
	ch := applyButtonUsages(state, []uint16{1, 129, 160}, nil)
	want := []ButtonChange{{0, true}, {128, true}, {159, true}}
	if !slices.Equal(ch, want) {
		t.Fatalf("press: got %v want %v", ch, want)
	}
	// Same report again: nothing changes.
	if ch := applyButtonUsages(state, []uint16{160, 1, 129}, nil); len(ch) != 0 {
		t.Fatalf("repeat: got %v", ch)
	}
	// Release 1, keep 129 and 160, press 2; usage 0 and 999 ignored.
	ch = applyButtonUsages(state, []uint16{0, 2, 129, 160, 999}, nil)
	want = []ButtonChange{{0, false}, {1, true}}
	if !slices.Equal(ch, want) {
		t.Fatalf("diff: got %v want %v", ch, want)
	}
}

func TestApplyButtonUsagesMask(t *testing.T) {
	// Report A carries buttons 1-4, report B buttons 5-8.
	state := make([]bool, 8)
	maskA := []bool{true, true, true, true, false, false, false, false}
	maskB := []bool{false, false, false, false, true, true, true, true}
	applyButtonUsages(state, []uint16{1, 6}, maskA) // 6 not in A: ignored
	applyButtonUsages(state, []uint16{6}, maskB)
	if !slices.Equal(state, []bool{true, false, false, false, false, true, false, false}) {
		t.Fatalf("state %v", state)
	}
	// An empty report B must not release button 1 (report A).
	ch := applyButtonUsages(state, nil, maskB)
	if !slices.Equal(ch, []ButtonChange{{5, false}}) || !state[0] {
		t.Fatalf("got %v, state %v", ch, state)
	}
}

func TestHatAngle(t *testing.T) {
	cases := []struct {
		v, min, max int64
		want        int
	}{
		{0, 0, 7, 0}, {1, 0, 7, 4500}, {2, 0, 7, 9000}, {7, 0, 7, 31500},
		{8, 0, 7, -1}, {15, 0, 7, -1}, {-1, 0, 7, -1}, // null state
		{1, 1, 8, 0}, {3, 1, 8, 9000}, {0, 1, 8, -1}, // 1-based hats
		{1, 0, 3, 9000}, {3, 0, 3, 27000}, {4, 0, 3, -1}, // 4-way
		{0, 5, 2, -1}, // broken range
	}
	for _, c := range cases {
		if got := HatAngle(c.v, c.min, c.max); got != c.want {
			t.Errorf("HatAngle(%d, %d, %d) = %d, want %d", c.v, c.min, c.max, got, c.want)
		}
	}
}

func TestScaleAxis(t *testing.T) {
	cases := []struct {
		v, min, max int64
		want        int
	}{
		{0, 0, 1023, 0}, {1023, 0, 1023, 65535}, {512, 0, 1023, 32800}, {511, 0, 1023, 32735},
		{-32768, -32768, 32767, 0}, {32767, -32768, 32767, 65535}, {0, -32768, 32767, 32768},
		{-5, 0, 255, 0}, {300, 0, 255, 65535}, // clamped
		{7, 3, 3, 0}, // empty range
		{4294967295, 0, 4294967295, 65535}, {2147483648, 0, 4294967295, 32768},
	}
	for _, c := range cases {
		if got := ScaleAxis(c.v, c.min, c.max); got != c.want {
			t.Errorf("ScaleAxis(%d, %d, %d) = %d, want %d", c.v, c.min, c.max, got, c.want)
		}
	}
}

func TestLogicalRangeAndRaw(t *testing.T) {
	// "Logical Maximum 0xFFFF" in a 2-byte item, read as -1.
	if lo, hi := logicalRange(0, -1, 16); lo != 0 || hi != 65535 {
		t.Fatalf("unsigned 16-bit repair: %d..%d", lo, hi)
	}
	if lo, hi := logicalRange(-512, 511, 10); lo != -512 || hi != 511 {
		t.Fatalf("signed range changed: %d..%d", lo, hi)
	}
	if v := rawToLogical(0x3FF, -512, 10); v != -1 {
		t.Fatalf("sign extension: %d", v)
	}
	if v := rawToLogical(0x1FF, -512, 10); v != 511 {
		t.Fatalf("positive signed: %d", v)
	}
	if v := rawToLogical(0xFFFF, 0, 16); v != 65535 {
		t.Fatalf("unsigned: %d", v)
	}
	if v := rawToLogical(0xFFFFFFFF, -1, 32); v != -1 {
		t.Fatalf("32-bit signed: %d", v)
	}
}

func TestAxisMoved(t *testing.T) {
	cases := []struct {
		last, v int
		want    bool
	}{
		{-1, 1000, true}, {1000, 1000, false}, {1000, 1256, false}, {1000, 1257, true},
		{1000, 743, true}, {100, 0, true}, {65400, 65535, true}, {0, 0, false},
	}
	for _, c := range cases {
		if got := axisMoved(c.last, c.v); got != c.want {
			t.Errorf("axisMoved(%d, %d) = %v", c.last, c.v, got)
		}
	}
}

func next(t *testing.T, ch <-chan Event) Event {
	t.Helper()
	select {
	case e, ok := <-ch:
		if !ok {
			t.Fatal("channel closed")
		}
		return e
	case <-time.After(time.Second):
		t.Fatal("no event")
	}
	return Event{}
}

func TestSim(t *testing.T) {
	s := NewSim()
	var src Source = s
	ev := src.Events()
	box := Device{ID: "box", VID: 0x2341, PID: 0x8036, Product: "Button box", Buttons: 160, Hats: 1}

	s.Plug(box)
	if e := next(t, ev); e.Kind != Connect || e.DeviceID != "box" || e.Time.IsZero() {
		t.Fatalf("plug: %+v", e)
	}
	s.Press("box", 131)
	s.Press("box", 131) // already pressed: no event
	s.Release("box", 131)
	s.SetHat("box", 0, 9000)
	s.SetHat("box", 0, -1)
	s.SetAxis("box", 2, 70000)
	want := []Event{
		{Kind: Button, Index: 131, Value: 1},
		{Kind: Button, Index: 131, Value: 0},
		{Kind: Hat, Index: 0, Value: 9000},
		{Kind: Hat, Index: 0, Value: -1},
		{Kind: Axis, Index: 2, Value: 65535},
	}
	for _, w := range want {
		e := next(t, ev)
		if e.DeviceID != "box" || e.Kind != w.Kind || e.Index != w.Index || e.Value != w.Value {
			t.Fatalf("got %+v want %+v", e, w)
		}
	}
	s.Press("box", 3)
	next(t, ev)
	if st := src.State("box"); len(st) != 160 || !st[3] || st[131] {
		t.Fatalf("state %v", st)
	}
	if src.State("nope") != nil {
		t.Fatal("unknown device should give nil")
	}

	s.Unplug("box")
	if e := next(t, ev); e.Kind != Disconnect {
		t.Fatalf("unplug: %+v", e)
	}
	d := src.Devices()
	if len(d) != 1 || d[0].Connected || d[0].Product != "Button box" {
		t.Fatalf("devices after unplug: %+v", d)
	}
	if st := src.State("box"); st[3] {
		t.Fatal("unplug should release the buttons")
	}
	s.Press("box", 1) // unplugged: ignored
	s.Plug(box)
	if e := next(t, ev); e.Kind != Connect {
		t.Fatalf("replug: %+v", e)
	}
	if d := src.Devices(); len(d) != 1 || !d[0].Connected {
		t.Fatalf("devices after replug: %+v", d)
	}

	src.Close()
	src.Close()
	if _, ok := <-ev; ok {
		t.Fatal("events should be closed")
	}
}

func TestQueueDropsAxesNotButtons(t *testing.T) {
	q := newEventQueue(4)
	q.push(Event{Kind: Axis, Index: 0})
	q.push(Event{Kind: Button, Index: 1})
	q.push(Event{Kind: Axis, Index: 2})
	q.push(Event{Kind: Hat, Index: 3})
	q.push(Event{Kind: Button, Index: 4}) // full: oldest axis (0) goes
	q.push(Event{Kind: Button, Index: 5}) // full: axis 2 goes
	q.push(Event{Kind: Axis, Index: 6})   // full, no axis queued: incoming dropped
	if n := q.droppedCount(); n != 3 {
		t.Fatalf("dropped %d", n)
	}
	var got []int
	for range 4 {
		got = append(got, (<-q.ch).Index)
	}
	if !slices.Equal(got, []int{1, 3, 4, 5}) {
		t.Fatalf("order %v", got)
	}

	// Only buttons queued: push waits for the reader, then delivers.
	for i := range 4 {
		q.push(Event{Kind: Button, Index: i})
	}
	done := make(chan struct{})
	go func() { q.push(Event{Kind: Button, Index: 4}); close(done) }()
	runtime.Gosched()
	got = got[:0]
	for range 5 {
		got = append(got, (<-q.ch).Index)
	}
	<-done
	if !slices.Equal(got, []int{0, 1, 2, 3, 4}) {
		t.Fatalf("buttons %v", got)
	}

	// A push blocked on a full queue is released by close.
	for i := range 4 {
		q.push(Event{Kind: Button, Index: i})
	}
	blocked := make(chan struct{})
	go func() { q.push(Event{Kind: Button}); close(blocked) }()
	time.Sleep(20 * time.Millisecond)
	q.close()
	select {
	case <-blocked:
	case <-time.After(time.Second):
		t.Fatal("close did not release push")
	}
	q.push(Event{}) // after close: ignored, no panic
}

func TestDIAxisSlots(t *testing.T) {
	// ICP without Z: X Y Rx Ry keep 0 1 3 4. Throttle: everything + 2 sliders + a dial (dropped).
	if got := DIAxisSlots([]uint16{0x30, 0x31, 0x33, 0x34}); !slices.Equal(got, []int{0, 1, 3, 4}) {
		t.Fatalf("icp %v", got)
	}
	if got := DIAxisSlots([]uint16{0x30, 0x31, 0x32, 0x33, 0x34, 0x35, 0x36, 0x36, 0x37}); !slices.Equal(got, []int{0, 1, 2, 3, 4, 5, 6, 7, -1}) {
		t.Fatalf("throttle %v", got)
	}
	d := Device{}
	if d.AxisSlot(3) != 3 || d.AxisSlot(9) != -1 {
		t.Fatal("default slots")
	}
}
