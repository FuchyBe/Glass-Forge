package dinput

import (
	"fmt"
	"sync"
	"syscall"
	"unsafe"
)

var (
	dinput8        = syscall.NewLazyDLL("dinput8.dll")
	procCreate     = dinput8.NewProc("DirectInput8Create")
	procModuleH    = syscall.NewLazyDLL("kernel32.dll").NewProc("GetModuleHandleW")
	iidDirectInput = guid{0xBF798031, 0x483A, 0x4DA2, [8]byte{0xAA, 0x99, 0x5D, 0x64, 0xED, 0x36, 0x97, 0x00}}

	enumMu   sync.Mutex
	enumBuf  []rawInstance
	enumCB   uintptr
	enumOnce sync.Once
)

type guid struct {
	D1 uint32
	D2 uint16
	D3 uint16
	D4 [8]byte
}

func (g guid) String() string {
	return fmt.Sprintf("%08X-%04X-%04X-%02X%02X-%02X%02X%02X%02X%02X%02X",
		g.D1, g.D2, g.D3, g.D4[0], g.D4[1], g.D4[2], g.D4[3], g.D4[4], g.D4[5], g.D4[6], g.D4[7])
}

// diDeviceInstanceW, as Windows lays it out.
type diDeviceInstanceW struct {
	Size         uint32
	Instance     guid
	Product      guid
	DevType      uint32
	InstanceName [260]uint16
	ProductName  [260]uint16
	FFDriver     guid
	UsagePage    uint16
	Usage        uint16
}

type rawInstance struct {
	inst, prod guid
	name       string
}

// diPropGUIDAndPath: DIPROPHEADER + GUID + WCHAR[MAX_PATH].
type diPropGUIDAndPath struct {
	Size, HeaderSize, Obj, How uint32
	Class                      guid
	Path                       [260]uint16
}

const (
	di8DevClassGameCtrl = 4
	diedflAttachedOnly  = 1
	dipropGUIDAndPath   = 12
)

// at turns an address Windows gave into a pointer (memory Windows owns).
func at(u uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&u)) }

// comCall calls method i of the COM object obj.
func comCall(obj uintptr, i int, args ...uintptr) uintptr {
	vtbl := *(*uintptr)(at(obj))
	fn := *(*uintptr)(at(vtbl + uintptr(i)*unsafe.Sizeof(uintptr(0))))
	r, _, _ := syscall.SyscallN(fn, append([]uintptr{obj}, args...)...)
	return r
}

func enumCallback(ddi, _ uintptr) uintptr {
	d := (*diDeviceInstanceW)(at(ddi))
	enumBuf = append(enumBuf, rawInstance{inst: d.Instance, prod: d.Product, name: syscall.UTF16ToString(d.ProductName[:])})
	return 1 // DIENUM_CONTINUE
}

// Enumerate lists the attached game controllers in DirectInput's order.
func Enumerate() ([]Instance, error) {
	if err := dinput8.Load(); err != nil {
		return nil, err
	}
	enumOnce.Do(func() { enumCB = syscall.NewCallback(enumCallback) })
	enumMu.Lock()
	defer enumMu.Unlock()
	hinst, _, _ := procModuleH.Call(0)
	var di uintptr
	if hr, _, _ := procCreate.Call(hinst, 0x0800, uintptr(unsafe.Pointer(&iidDirectInput)), uintptr(unsafe.Pointer(&di)), 0); hr != 0 || di == 0 {
		return nil, fmt.Errorf("DirectInput8Create: 0x%08X", uint32(hr))
	}
	defer comCall(di, 2) // Release
	enumBuf = nil
	if hr := comCall(di, 4, di8DevClassGameCtrl, enumCB, 0, diedflAttachedOnly); hr != 0 {
		return nil, fmt.Errorf("EnumDevices: 0x%08X", uint32(hr))
	}
	out := make([]Instance, 0, len(enumBuf))
	for _, r := range enumBuf {
		in := Instance{GUID: r.inst.String(), Product: r.prod.String(), Name: r.name}
		var dev uintptr
		g := r.inst
		if hr := comCall(di, 3, uintptr(unsafe.Pointer(&g)), uintptr(unsafe.Pointer(&dev)), 0); hr == 0 && dev != 0 {
			p := diPropGUIDAndPath{HeaderSize: 16}
			p.Size = uint32(unsafe.Sizeof(p))
			if comCall(dev, 5, dipropGUIDAndPath, uintptr(unsafe.Pointer(&p))) == 0 {
				in.Path = Norm(syscall.UTF16ToString(p.Path[:]))
			}
			comCall(dev, 2)
		}
		out = append(out, in)
	}
	return out, nil
}
