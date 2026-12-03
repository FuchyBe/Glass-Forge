package vout

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"unsafe"
)

// Win drives the real vJoy driver through vJoyInterface.dll, and the keyboard
// through SendInput.
type Win struct {
	mu  sync.Mutex
	dll *syscall.DLL
	st  Status
	fn  map[string]*syscall.Proc
}

// New returns the Windows output. The vJoy DLL is looked for in the vJoy
// install folder; without it, buttons are refused but keys still work.
func New() Out { return &Win{} }

func (w *Win) load() error {
	if w.dll != nil {
		return nil
	}
	var cands []string
	for _, env := range []string{"ProgramFiles", "ProgramW6432"} {
		if p := os.Getenv(env); p != "" {
			cands = append(cands, filepath.Join(p, "vJoy", "x64", "vJoyInterface.dll"))
		}
	}
	cands = append(cands, "vJoyInterface.dll")
	var last error
	for _, c := range cands {
		d, err := syscall.LoadDLL(c)
		if err == nil {
			w.dll = d
			w.fn = map[string]*syscall.Proc{}
			for _, n := range []string{"vJoyEnabled", "GetVJDStatus", "AcquireVJD", "RelinquishVJD", "SetBtn", "GetVJDButtonNumber", "ResetVJD"} {
				p, err := d.FindProc(n)
				if err != nil {
					return fmt.Errorf("vJoyInterface.dll: %v", err)
				}
				w.fn[n] = p
			}
			return nil
		}
		last = err
	}
	return fmt.Errorf("vJoy is not installed (vJoyInterface.dll not found: %v)", last)
}

var vjdStates = map[uintptr]string{0: "own", 1: "free", 2: "busy", 3: "missing"}

func (w *Win) Open(dev int) Status {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.st = Status{Device: dev, State: "off"}
	if err := w.load(); err != nil {
		w.st.Error = err.Error()
		return w.st
	}
	if r, _, _ := w.fn["vJoyEnabled"].Call(); r == 0 {
		w.st.Error = "vJoy is installed but disabled (enable it in Configure vJoy)"
		return w.st
	}
	w.st.Driver = true
	r, _, _ := w.fn["GetVJDStatus"].Call(uintptr(dev))
	w.st.State = vjdStates[r]
	switch w.st.State {
	case "busy":
		w.st.Error = fmt.Sprintf("vJoy device %d is used by another program (Joystick Gremlin?). Close it, or pick another vJoy device.", dev)
		return w.st
	case "missing", "":
		w.st.State = "missing"
		w.st.Error = fmt.Sprintf("vJoy device %d does not exist: add it in Configure vJoy.", dev)
		return w.st
	}
	if w.st.State == "free" {
		if r, _, _ := w.fn["AcquireVJD"].Call(uintptr(dev)); r == 0 {
			w.st.State = "busy"
			w.st.Error = fmt.Sprintf("vJoy device %d could not be acquired.", dev)
			return w.st
		}
		w.st.State = "own"
	}
	w.fn["ResetVJD"].Call(uintptr(dev))
	n, _, _ := w.fn["GetVJDButtonNumber"].Call(uintptr(dev))
	w.st.Buttons = int(int32(n))
	return w.st
}

func (w *Win) Status() Status {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.st
}

func (w *Win) Button(n int, on bool) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.st.State != "own" {
		return fmt.Errorf("vJoy device not acquired")
	}
	if n < 1 || n > w.st.Buttons {
		return fmt.Errorf("vJoy device %d has %d buttons, not %d", w.st.Device, w.st.Buttons, n)
	}
	v := uintptr(0)
	if on {
		v = 1
	}
	if r, _, _ := w.fn["SetBtn"].Call(v, uintptr(w.st.Device), uintptr(n)); r == 0 {
		return fmt.Errorf("vJoy SetBtn %d failed", n)
	}
	return nil
}

var sendInput = syscall.NewLazyDLL("user32.dll").NewProc("SendInput")

// keybdInput is INPUT with a KEYBDINPUT, 40 bytes on amd64.
type keybdInput struct {
	typ   uint32
	_     uint32
	vk    uint16
	scan  uint16
	flags uint32
	time  uint32
	_     uint32
	extra uintptr
	_     [8]byte
}

func (w *Win) Key(scan int, ext, on bool) error {
	in := keybdInput{typ: 1, scan: uint16(scan), flags: 0x0008} // KEYEVENTF_SCANCODE
	if ext {
		in.flags |= 0x0001
	}
	if !on {
		in.flags |= 0x0002
	}
	if r, _, err := sendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in)); r != 1 {
		return fmt.Errorf("SendInput: %v", err)
	}
	return nil
}

func (w *Win) Close() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.st.State == "own" {
		w.fn["ResetVJD"].Call(uintptr(w.st.Device))
		w.fn["RelinquishVJD"].Call(uintptr(w.st.Device))
	}
	w.st.State = "off"
}
