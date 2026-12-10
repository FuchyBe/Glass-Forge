// Package vout sends virtual inputs: buttons of a vJoy virtual joystick and
// keyboard keys. It is used by the virtual controls (internal/virt), which
// replace the Joystick Gremlin rules a cockpit builder used (a potentiometer
// read as rotary steps, short and long presses, a button sent as a key…).
//
// vJoy is a free virtual joystick driver, installed by the user (Joystick
// Gremlin needs it too). Glass Forge only drives a vJoy device it could
// acquire: when another program (Gremlin) holds it, Glass Forge says so and
// sends nothing.
package vout

import (
	"fmt"
	"sync"
)

// Status of the vJoy driver and of one of its devices.
type Status struct {
	Driver  bool   `json:"driver"`            // vJoyInterface.dll found and vJoy enabled
	Device  int    `json:"device"`            // vJoy device driven (1..16)
	State   string `json:"state"`             // own, free, busy, missing, off
	Buttons int    `json:"buttons,omitempty"` // buttons of that device
	Error   string `json:"error,omitempty"`
}

// Out is where virtual inputs go.
type Out interface {
	// Open acquires vJoy device dev (1..16).
	Open(dev int) Status
	Status() Status
	// Button presses (on) or releases vJoy button n (1..128) of the open device.
	Button(n int, on bool) error
	// Key presses or releases a keyboard key by scan code.
	Key(scan int, extended, on bool) error
	Close()
}

// Sim records what would be sent (tests, -sim, Linux builds).
type Sim struct {
	mu   sync.Mutex
	st   Status
	Btn  map[int]bool
	Keys map[int]bool
	Log  []string
}

// NewSim returns a simulated vJoy with device 1..16 free.
func NewSim() *Sim { return &Sim{Btn: map[int]bool{}, Keys: map[int]bool{}} }

func (s *Sim) Open(dev int) Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.st = Status{Driver: true, Device: dev, State: "own", Buttons: 128}
	return s.st
}

func (s *Sim) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.st
}

func (s *Sim) Button(n int, on bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.st.State != "own" {
		return fmt.Errorf("vJoy device not acquired")
	}
	s.Btn[n] = on
	s.Log = append(s.Log, fmt.Sprintf("btn %d %v", n, on))
	return nil
}

func (s *Sim) Key(scan int, ext, on bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Keys[scan] = on
	s.Log = append(s.Log, fmt.Sprintf("key %d %v", scan, on))
	return nil
}

func (s *Sim) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.st.State = "off"
}

// Snapshot returns a copy of the log and clears it.
func (s *Sim) Snapshot() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	l := s.Log
	s.Log = nil
	return l
}
