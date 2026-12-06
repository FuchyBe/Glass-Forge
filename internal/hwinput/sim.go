package hwinput

import (
	"sync"
	"time"
)

// Sim is a simulated Source, for the tests and the demo on systems without
// Raw Input. Every call emits the matching events stamped with time.Now().
// Calls on an unknown device, or on a device that is unplugged, do nothing.
type Sim struct {
	mu      sync.Mutex
	order   []string
	devices map[string]*simDevice
	keys    *keyTracker
	q       *eventQueue
}

type simDevice struct {
	dev     Device
	pressed []bool
	hats    []int
	axes    []int
}

var _ Source = (*Sim)(nil)

// NewSim returns an empty simulated source.
func NewSim() *Sim {
	return &Sim{devices: map[string]*simDevice{}, keys: newKeyTracker(), q: newEventQueue(EventBuffer)}
}

func (s *Sim) emit(id string, k Kind, index, value int) {
	s.q.push(Event{Time: time.Now(), DeviceID: id, Kind: k, Index: index, Value: value})
}

// Plug connects a device (Connected is forced to true) and emits Connect.
// Re-plugging a known ID updates its description and keeps its place in
// Devices(). Plugging a device already connected does nothing.
func (s *Sim) Plug(d Device) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d.Connected = true
	sd, ok := s.devices[d.ID]
	if ok && sd.dev.Connected {
		return
	}
	if !ok {
		s.order = append(s.order, d.ID)
	}
	hats := make([]int, d.Hats)
	for i := range hats {
		hats[i] = -1
	}
	axes := make([]int, d.Axes)
	for i := range axes {
		axes[i] = -1
	}
	s.devices[d.ID] = &simDevice{dev: d, pressed: make([]bool, d.Buttons), hats: hats, axes: axes}
	s.emit(d.ID, Connect, 0, 0)
}

// SimPoKeys57U describes a simulated PoKeys57U whose keyboard interface
// sends keystrokes (demo values for VID/PID and path), to Plug in the demo.
func SimPoKeys57U() Device {
	return Device{
		ID:           "sim-pokeys57u",
		Path:         `\\?\HID#VID_1DC3&PID_1001&MI_00#7&sim&0&0000#{884b96c3-56ef-11d1-bc8c-00a0c91405dd}`,
		VID:          0x1DC3,
		PID:          0x1001,
		Product:      "PoKeys57U",
		Manufacturer: "PoLabs",
		Serial:       "31234",
		Keyboard:     true,
		Connected:    true,
	}
}

// Key sends a keystroke from a device: scan is a DirectInput scan code
// (DIK_*, 0..255). A down on a key already down (auto-repeat) and an up on a
// key not down emit nothing; otherwise Key is emitted with the modifiers
// held on all the simulated keyboards after the change.
func (s *Sim) Key(id string, scan int, down bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sd, ok := s.devices[id]
	if !ok || !sd.dev.Connected || scan < 0 || scan > 0xFF {
		return
	}
	emit, mods := s.keys.set(id, scan, down)
	if !emit {
		return
	}
	v := 0
	if down {
		v = 1
	}
	s.q.push(Event{Time: time.Now(), DeviceID: id, Kind: Key, Index: scan, Value: v, Mods: mods})
}

// Unplug disconnects a device: it stays in Devices() with Connected false,
// its buttons and keys are reset to released (without Button or Key events)
// and Disconnect is emitted.
func (s *Sim) Unplug(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sd, ok := s.devices[id]
	if !ok || !sd.dev.Connected {
		return
	}
	sd.dev.Connected = false
	for i := range sd.pressed {
		sd.pressed[i] = false
	}
	s.keys.reset(id)
	s.emit(id, Disconnect, 0, 0)
}

func (s *Sim) setButton(id string, btn int, down bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sd, ok := s.devices[id]
	if !ok || !sd.dev.Connected || btn < 0 {
		return
	}
	if btn >= len(sd.pressed) { // the sim grows on demand
		sd.pressed = append(sd.pressed, make([]bool, btn+1-len(sd.pressed))...)
		sd.dev.Buttons = len(sd.pressed)
	}
	if sd.pressed[btn] == down {
		return
	}
	sd.pressed[btn] = down
	v := 0
	if down {
		v = 1
	}
	s.emit(id, Button, btn, v)
}

// Press presses a button (0-based); emits Button 1 if it was released.
func (s *Sim) Press(id string, btn int) { s.setButton(id, btn, true) }

// Release releases a button; emits Button 0 if it was pressed.
func (s *Sim) Release(id string, btn int) { s.setButton(id, btn, false) }

// SetHat moves a hat to an angle in 1/100 degree, or -1 to centre it; emits
// Hat when the angle changes.
func (s *Sim) SetHat(id string, hat, angle int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sd, ok := s.devices[id]
	if !ok || !sd.dev.Connected || hat < 0 {
		return
	}
	if angle < 0 || angle > 35999 {
		angle = -1
	}
	for hat >= len(sd.hats) {
		sd.hats = append(sd.hats, -1)
		sd.dev.Hats = len(sd.hats)
	}
	if sd.hats[hat] == angle {
		return
	}
	sd.hats[hat] = angle
	s.emit(id, Hat, hat, angle)
}

// SetAxis moves an axis to a value in 0..65535 (clamped); emits Axis when the
// value changes (no threshold in the sim).
func (s *Sim) SetAxis(id string, axis, value int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sd, ok := s.devices[id]
	if !ok || !sd.dev.Connected || axis < 0 {
		return
	}
	value = min(max(value, 0), AxisMax)
	for axis >= len(sd.axes) {
		sd.axes = append(sd.axes, -1)
		sd.dev.Axes = len(sd.axes)
	}
	if sd.axes[axis] == value {
		return
	}
	sd.axes[axis] = value
	s.emit(id, Axis, axis, value)
}

// Devices lists the devices plugged since NewSim, in plug order.
func (s *Sim) Devices() []Device {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Device, 0, len(s.order))
	for _, id := range s.order {
		out = append(out, s.devices[id].dev)
	}
	return out
}

// Events returns the event channel, closed by Close.
func (s *Sim) Events() <-chan Event { return s.q.ch }

// State returns a copy of the pressed buttons of a device (nil if unknown),
// or for a keyboard its keys down by scan code (256 entries).
func (s *Sim) State(id string) []bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	sd, ok := s.devices[id]
	if !ok {
		return nil
	}
	if sd.dev.Keyboard {
		return keyState(s.keys, id)
	}
	return append([]bool(nil), sd.pressed...)
}

// Close closes the Events channel. Later calls do nothing.
func (s *Sim) Close() error {
	s.q.close()
	return nil
}
