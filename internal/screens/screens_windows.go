//go:build windows

package screens

import (
	"errors"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"unsafe"
)

var (
	modUser32  = syscall.NewLazyDLL("user32.dll")
	modShcore  = syscall.NewLazyDLL("shcore.dll")
	procEnum   = modUser32.NewProc("EnumDisplayMonitors")
	procInfo   = modUser32.NewProc("GetMonitorInfoW")
	procDpiCtx = modUser32.NewProc("SetThreadDpiAwarenessContext") // Windows 10 1607+
	procDpi    = modShcore.NewProc("GetDpiForMonitor")             // Windows 8.1+
)

type rect struct{ Left, Top, Right, Bottom int32 }

// monitorInfoExW is MONITORINFOEXW.
type monitorInfoExW struct {
	cbSize    uint32
	rcMonitor rect
	rcWork    rect
	dwFlags   uint32
	szDevice  [32]uint16
}

const monitorInfoFPrimary = 1

// DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2: real pixels, as BMS and the
// RTT client place their windows, whatever the Windows scaling.
const dpiPerMonitorV2 = ^uintptr(3) // (DPI_AWARENESS_CONTEXT)-4

// Compile-time layout checks (see internal/hwinput).
var (
	_ = [1]byte{}[unsafe.Sizeof(rect{})-16]
	_ = [1]byte{}[unsafe.Sizeof(monitorInfoExW{})-104]
	_ = [1]byte{}[unsafe.Offsetof(monitorInfoExW{}.rcWork)-20]
	_ = [1]byte{}[unsafe.Offsetof(monitorInfoExW{}.dwFlags)-36]
	_ = [1]byte{}[unsafe.Offsetof(monitorInfoExW{}.szDevice)-40]
)

var (
	enumMu   sync.Mutex
	enumOnce sync.Once
	enumCB   uintptr
	handles  []uintptr
)

func list() ([]Monitor, error) {
	enumMu.Lock()
	defer enumMu.Unlock()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if procDpiCtx.Find() == nil {
		if old, _, _ := procDpiCtx.Call(dpiPerMonitorV2); old != 0 {
			defer procDpiCtx.Call(old)
		}
	}
	enumOnce.Do(func() {
		enumCB = syscall.NewCallback(func(hmon, hdc, lprc, lparam uintptr) uintptr {
			handles = append(handles, hmon)
			return 1
		})
	})
	handles = handles[:0]
	if r, _, e := procEnum.Call(0, 0, enumCB, 0); r == 0 {
		return nil, errors.New("EnumDisplayMonitors: " + e.Error())
	}
	var out []Monitor
	for _, h := range handles {
		var mi monitorInfoExW
		mi.cbSize = uint32(unsafe.Sizeof(mi))
		if r, _, _ := procInfo.Call(h, uintptr(unsafe.Pointer(&mi))); r == 0 {
			continue
		}
		m := Monitor{
			Name: strings.TrimPrefix(syscall.UTF16ToString(mi.szDevice[:]), `\\.\`),
			X:    int(mi.rcMonitor.Left), Y: int(mi.rcMonitor.Top),
			W: int(mi.rcMonitor.Right - mi.rcMonitor.Left), H: int(mi.rcMonitor.Bottom - mi.rcMonitor.Top),
			Primary: mi.dwFlags&monitorInfoFPrimary != 0,
			WorkX:   int(mi.rcWork.Left), WorkY: int(mi.rcWork.Top),
			WorkW: int(mi.rcWork.Right - mi.rcWork.Left), WorkH: int(mi.rcWork.Bottom - mi.rcWork.Top),
		}
		if procDpi.Find() == nil {
			var dx, dy uint32
			if r, _, _ := procDpi.Call(h, 0, uintptr(unsafe.Pointer(&dx)), uintptr(unsafe.Pointer(&dy))); r == 0 && dx > 0 {
				m.Scale = int(dx) * 100 / 96
			}
		}
		out = append(out, m)
	}
	if len(out) == 0 {
		return nil, errors.New("no monitor found")
	}
	return out, nil
}
