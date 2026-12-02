// Package hwinput reads the game controllers (joysticks, button boxes,
// cockpit boards) of the PC, without taking them from other programs: BMS,
// Helios and the rest keep receiving their inputs.
//
// Windows: Raw Input (RIDEV_INPUTSINK, never exclusive) on a message-only
// window, HID reports decoded with hid.dll; up to 128 buttons (and more),
// hats and axes; USB serial number when the board has one; hot plug.
// Other systems and tests: Sim, a simulated source.
package hwinput

import "time"

// Device is one controller.
type Device struct {
	ID           string `json:"id"`   // stable while plugged: the device interface path
	Path         string `json:"path"` // \\?\HID#VID_xxxx&PID_yyyy#...
	VID          uint16 `json:"vid"`
	PID          uint16 `json:"pid"`
	Product      string `json:"product"`
	Manufacturer string `json:"manufacturer"`
	Serial       string `json:"serial"` // "" when the board has none
	Buttons      int    `json:"buttons"`
	Hats         int    `json:"hats"`
	Axes         int    `json:"axes"`
	// AxisSlots[i] is the DirectInput place of axis i (0 X, 1 Y, 2 Z, 3 Rx,
	// 4 Ry, 5 Rz, 6 Slider 0, 7 Slider 1, -1 beyond): the axis number BMS
	// and axismapping.dat use. Nil means 0, 1, 2… in order.
	AxisSlots []int `json:"axisSlots,omitempty"`
	Connected bool  `json:"connected"`
}

// Kind of event.
type Kind int

const (
	Button     Kind = iota // Index = button (0-based, DirectInput order), Value 1 pressed / 0 released
	Hat                    // Index = hat (0-based), Value = angle in 1/100 degree (0..35999) or -1 centred
	Axis                   // Index = axis (0-based), Value 0..65535
	Connect                // a device arrived (DeviceID)
	Disconnect             // a device left (DeviceID)
)

func (k Kind) String() string {
	return [...]string{"button", "hat", "axis", "connect", "disconnect"}[k]
}

// Event is one change on one device.
type Event struct {
	Time     time.Time `json:"time"`
	DeviceID string    `json:"device"`
	Kind     Kind      `json:"kind"`
	Index    int       `json:"index"`
	Value    int       `json:"value"`
}

// Source delivers the devices and their events.
type Source interface {
	// Devices lists the controllers known since the start (connected or not).
	Devices() []Device
	// Events is closed by Close.
	Events() <-chan Event
	// State returns the pressed buttons of a device (nil if unknown).
	State(deviceID string) []bool
	Close() error
}
