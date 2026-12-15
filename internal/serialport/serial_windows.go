//go:build windows

package serialport

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

var (
	kernel32                = syscall.NewLazyDLL("kernel32.dll")
	procGetCommState        = kernel32.NewProc("GetCommState")
	procSetCommState        = kernel32.NewProc("SetCommState")
	procSetCommTimeouts     = kernel32.NewProc("SetCommTimeouts")
	procEscapeCommFunction  = kernel32.NewProc("EscapeCommFunction")
	procPurgeComm           = kernel32.NewProc("PurgeComm")
	procSetupComm           = kernel32.NewProc("SetupComm")
	advapi32                = syscall.NewLazyDLL("advapi32.dll")
	procRegOpenKeyExW       = advapi32.NewProc("RegOpenKeyExW")
	procRegEnumValueW       = advapi32.NewProc("RegEnumValueW")
	procRegCloseKey         = advapi32.NewProc("RegCloseKey")
	errSharingViolation     = syscall.Errno(32)
	errAccessDenied         = syscall.Errno(5)
	errFileNotFound         = syscall.Errno(2)
	errPathNotFound         = syscall.Errno(3)
	errNoMoreItems          = uintptr(259)
	hkeyLocalMachine        = uintptr(0x80000002)
	keyRead                 = uintptr(0x20019)
	regSZ                   = uint32(1)
	setDTR, clrDTR          = uintptr(5), uintptr(6)
	setRTS, clrRTS          = uintptr(3), uintptr(4)
	purgeRxClear            = uintptr(0x0008)
	purgeRxAbort            = uintptr(0x0002)
	dcbBinary               = uint32(0x1)
	dcbDtrEnable            = uint32(0x1 << 4)
	dcbRtsEnable            = uint32(0x1 << 12)
	maxDword                = uint32(0xFFFFFFFF)
	defaultWriteTimeoutMsec = uint32(1000)
)

// dcb is the Win32 DCB (28 bytes).
type dcb struct {
	DCBlength  uint32
	BaudRate   uint32
	Flags      uint32
	wReserved  uint16
	XonLim     uint16
	XoffLim    uint16
	ByteSize   byte
	Parity     byte
	StopBits   byte
	XonChar    byte
	XoffChar   byte
	ErrorChar  byte
	EofChar    byte
	EvtChar    byte
	wReserved1 uint16
}

type commTimeouts struct {
	ReadIntervalTimeout         uint32
	ReadTotalTimeoutMultiplier  uint32
	ReadTotalTimeoutConstant    uint32
	WriteTotalTimeoutMultiplier uint32
	WriteTotalTimeoutConstant   uint32
}

// list reads HKLM\HARDWARE\DEVICEMAP\SERIALCOMM: one value per port
// present now (name = kernel device, data = "COMn").
func list() ([]Info, error) {
	sk, _ := syscall.UTF16PtrFromString(`HARDWARE\DEVICEMAP\SERIALCOMM`)
	var h uintptr
	if r, _, _ := procRegOpenKeyExW.Call(hkeyLocalMachine, uintptr(unsafe.Pointer(sk)), 0, keyRead, uintptr(unsafe.Pointer(&h))); r != 0 {
		return nil, nil // no serial port at all: the key does not exist
	}
	defer procRegCloseKey.Call(h)
	var out []Info
	for i := uint32(0); i < 256; i++ {
		name := make([]uint16, 256)
		nlen := uint32(len(name))
		data := make([]uint16, 128)
		dlen := uint32(len(data) * 2)
		var typ uint32
		r, _, _ := procRegEnumValueW.Call(h, uintptr(i), uintptr(unsafe.Pointer(&name[0])), uintptr(unsafe.Pointer(&nlen)), 0,
			uintptr(unsafe.Pointer(&typ)), uintptr(unsafe.Pointer(&data[0])), uintptr(unsafe.Pointer(&dlen)))
		if r == errNoMoreItems {
			break
		}
		if r != 0 || typ != regSZ {
			continue
		}
		com := strings.TrimSpace(syscall.UTF16ToString(data[:dlen/2]))
		if com == "" {
			continue
		}
		out = append(out, Info{Name: com, Device: syscall.UTF16ToString(name[:nlen])})
	}
	SortInfos(out)
	return out, nil
}

type winPort struct {
	name string
	mu   sync.Mutex
	h    syscall.Handle
}

func open(name string, baud int) (Port, error) {
	if !strings.HasPrefix(strings.ToUpper(name), "COM") {
		return nil, fmt.Errorf("%s: not a COM port", name)
	}
	path, _ := syscall.UTF16PtrFromString(`\\.\` + name)
	h, err := syscall.CreateFile(path, syscall.GENERIC_READ|syscall.GENERIC_WRITE, 0, nil, syscall.OPEN_EXISTING, 0, 0)
	if err != nil {
		switch {
		case errors.Is(err, errAccessDenied), errors.Is(err, errSharingViolation):
			return nil, ErrBusy
		case errors.Is(err, errFileNotFound), errors.Is(err, errPathNotFound):
			return nil, ErrNotFound
		}
		return nil, err
	}
	p := &winPort{name: name, h: h}
	procSetupComm.Call(uintptr(h), 4096, 4096)
	if err := p.SetBaud(baud); err != nil {
		syscall.CloseHandle(h)
		return nil, err
	}
	if err := p.SetReadTimeout(100 * time.Millisecond); err != nil {
		syscall.CloseHandle(h)
		return nil, err
	}
	return p, nil
}

func (p *winPort) Name() string { return p.name }

func (p *winPort) handle() (syscall.Handle, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.h == syscall.InvalidHandle {
		return 0, errors.New("port closed")
	}
	return p.h, nil
}

func (p *winPort) SetBaud(baud int) error {
	h, err := p.handle()
	if err != nil {
		return err
	}
	var d dcb
	d.DCBlength = uint32(unsafe.Sizeof(d))
	if r, _, e := procGetCommState.Call(uintptr(h), uintptr(unsafe.Pointer(&d))); r == 0 {
		return fmt.Errorf("GetCommState: %v", e)
	}
	d.BaudRate = uint32(baud)
	d.Flags = dcbBinary | dcbDtrEnable | dcbRtsEnable // no flow control, DTR and RTS on
	d.ByteSize, d.Parity, d.StopBits = 8, 0, 0        // 8N1
	if r, _, e := procSetCommState.Call(uintptr(h), uintptr(unsafe.Pointer(&d))); r == 0 {
		return fmt.Errorf("SetCommState: %v", e)
	}
	return nil
}

func (p *winPort) SetReadTimeout(t time.Duration) error {
	h, err := p.handle()
	if err != nil {
		return err
	}
	ms := uint32(t / time.Millisecond)
	if ms == 0 {
		ms = 1
	}
	if ms >= maxDword-1 {
		ms = maxDword - 2
	}
	// Return at once with what is there; else wait up to ms for the
	// first byte.
	ct := commTimeouts{ReadIntervalTimeout: maxDword, ReadTotalTimeoutMultiplier: maxDword, ReadTotalTimeoutConstant: ms, WriteTotalTimeoutConstant: defaultWriteTimeoutMsec}
	if r, _, e := procSetCommTimeouts.Call(uintptr(h), uintptr(unsafe.Pointer(&ct))); r == 0 {
		return fmt.Errorf("SetCommTimeouts: %v", e)
	}
	return nil
}

func (p *winPort) SetDTR(on bool) error {
	h, err := p.handle()
	if err != nil {
		return err
	}
	d, r := clrDTR, clrRTS
	if on {
		d, r = setDTR, setRTS
	}
	if ok, _, e := procEscapeCommFunction.Call(uintptr(h), d); ok == 0 {
		return fmt.Errorf("DTR: %v", e)
	}
	procEscapeCommFunction.Call(uintptr(h), r)
	return nil
}

func (p *winPort) Flush() error {
	h, err := p.handle()
	if err != nil {
		return err
	}
	procPurgeComm.Call(uintptr(h), purgeRxClear|purgeRxAbort)
	return nil
}

func (p *winPort) Read(b []byte) (int, error) {
	h, err := p.handle()
	if err != nil {
		return 0, err
	}
	var n uint32
	if err := syscall.ReadFile(h, b, &n, nil); err != nil {
		return int(n), err
	}
	return int(n), nil
}

func (p *winPort) Write(b []byte) (int, error) {
	h, err := p.handle()
	if err != nil {
		return 0, err
	}
	var n uint32
	if err := syscall.WriteFile(h, b, &n, nil); err != nil {
		return int(n), err
	}
	if int(n) < len(b) {
		return int(n), errors.New("write timeout (the board does not read)")
	}
	return int(n), nil
}

func (p *winPort) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.h == syscall.InvalidHandle {
		return nil
	}
	err := syscall.CloseHandle(p.h)
	p.h = syscall.InvalidHandle
	return err
}
