// Package serialport opens serial (COM) ports: the USB serial of the
// Arduino boards that drive the LED outputs, and their bootloaders when the
// user flashes them.
//
// Windows: CreateFile on \\.\COMn (always exclusive: a port another program
// holds cannot be opened, Open returns ErrBusy), SetCommState and
// SetCommTimeouts; the ports are listed from HKLM\HARDWARE\DEVICEMAP\
// SERIALCOMM. Other systems: no port (List is empty), for the tests and the
// demo use Fake / Pipe.
package serialport

import (
	"errors"
	"io"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ErrBusy: the port is open in another program (MobiFlight, SimHub, the
// Arduino IDE, a terminal…). Glass Forge leaves it alone.
var ErrBusy = errors.New("in use by another program")

// ErrNotFound: no such port (unplugged).
var ErrNotFound = errors.New("no such port")

// Info is one serial port of the PC.
type Info struct {
	Name   string `json:"name"`   // "COM5"
	Device string `json:"device"` // kernel device ("\Device\USBSER000"), for the user
}

// Bluetooth reports whether the port is a Bluetooth serial link: opening
// one may hang for many seconds (it tries to reach the paired device), so
// the LED discovery skips them.
func (i Info) Bluetooth() bool {
	d := strings.ToLower(i.Device)
	return strings.Contains(d, "bth") || strings.Contains(d, "bluetooth")
}

// Port is an open serial port. Read returns what came within the read
// timeout: (0, nil) when nothing came.
type Port interface {
	io.ReadWriteCloser
	Name() string
	SetReadTimeout(d time.Duration) error
	SetBaud(baud int) error
	// SetDTR drives the DTR line (and RTS with it): an Uno / Nano / Mega
	// resets when it goes from off to on.
	SetDTR(on bool) error
	// Flush drops what was received and not read yet.
	Flush() error
}

// Provider lists and opens ports: System, or a fake for tests and -sim.
type Provider interface {
	List() ([]Info, error)
	Open(name string, baud int) (Port, error)
}

// System is the ports of this PC.
var System Provider = systemProvider{}

type systemProvider struct{}

func (systemProvider) List() ([]Info, error)                    { return list() }
func (systemProvider) Open(name string, baud int) (Port, error) { return open(name, baud) }

// SortInfos sorts COM2 before COM10.
func SortInfos(l []Info) {
	sort.Slice(l, func(i, j int) bool {
		a, b := comNum(l[i].Name), comNum(l[j].Name)
		if a != b {
			return a < b
		}
		return l[i].Name < l[j].Name
	})
}

func comNum(n string) int {
	u := strings.ToUpper(n)
	if strings.HasPrefix(u, "COM") {
		if v, err := strconv.Atoi(u[3:]); err == nil {
			return v
		}
	}
	return 1 << 30
}

// ReadFull reads exactly len(b) bytes or fails after timeout.
func ReadFull(p Port, b []byte, timeout time.Duration) error {
	end := time.Now().Add(timeout)
	got := 0
	for got < len(b) {
		left := time.Until(end)
		if left <= 0 {
			return errors.New("timeout")
		}
		if left > 200*time.Millisecond {
			left = 200 * time.Millisecond
		}
		p.SetReadTimeout(left)
		n, err := p.Read(b[got:])
		got += n
		if err != nil {
			return err
		}
	}
	return nil
}
