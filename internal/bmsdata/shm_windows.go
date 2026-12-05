//go:build windows

package bmsdata

// Adapted from BMS Glass (FuchyBe/BMS-CPD) internal/bms/source_windows.go.

import (
	"errors"
	"syscall"
	"unsafe"
)

var (
	kernel32             = syscall.NewLazyDLL("kernel32.dll")
	procOpenFileMappingW = kernel32.NewProc("OpenFileMappingW")
	procMapViewOfFile    = kernel32.NewProc("MapViewOfFile")
	procUnmapViewOfFile  = kernel32.NewProc("UnmapViewOfFile")
	procVirtualQuery     = kernel32.NewProc("VirtualQuery")
	procCloseHandle      = kernel32.NewProc("CloseHandle")
)

const fileMapRead = 0x0004

// memoryBasicInformation mirrors MEMORY_BASIC_INFORMATION (64-bit layout,
// amd64/arm64 only, which is what Glass Forge ships).
type memoryBasicInformation struct {
	BaseAddress       uintptr
	AllocationBase    uintptr
	AllocationProtect uint32
	PartitionID       uint16
	RegionSize        uintptr
	State             uint32
	Protect           uint32
	Type              uint32
}

type winArea struct {
	h    uintptr
	addr uintptr
	view []byte
}

func (a *winArea) Bytes() []byte { return a.view }

func (a *winArea) Close() {
	if a.addr != 0 {
		procUnmapViewOfFile.Call(a.addr)
		a.addr = 0
	}
	if a.h != 0 {
		procCloseHandle.Call(a.h)
		a.h = 0
	}
	a.view = nil
}

// openWinArea maps a named area READ ONLY (FILE_MAP_READ).
func openWinArea(name string) (shmArea, error) {
	p, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return nil, err
	}
	h, _, _ := procOpenFileMappingW.Call(fileMapRead, 0, uintptr(unsafe.Pointer(p)))
	if h == 0 {
		return nil, errors.New("shared memory area not found: " + name)
	}
	addr, _, _ := procMapViewOfFile.Call(h, fileMapRead, 0, 0, 0)
	if addr == 0 {
		procCloseHandle.Call(h)
		return nil, errors.New("MapViewOfFile failed: " + name)
	}
	var mbi memoryBasicInformation
	r, _, _ := procVirtualQuery.Call(addr, uintptr(unsafe.Pointer(&mbi)), unsafe.Sizeof(mbi))
	size := int(mbi.RegionSize)
	if r == 0 || size <= 0 {
		procUnmapViewOfFile.Call(addr)
		procCloseHandle.Call(h)
		return nil, errors.New("VirtualQuery failed: " + name)
	}
	a := &winArea{h: h, addr: addr}
	// []byte view over the mapping (read-only pages: never written).
	ptr := *(*unsafe.Pointer)(unsafe.Pointer(&a.addr))
	a.view = unsafe.Slice((*byte)(ptr), size)
	return a, nil
}

// Open polls the BMS shared memory pollHz times a second (default 30, max
// 120), reopening the areas when BMS starts or stops.
func Open(pollHz int) Source {
	p := newPoller(openWinArea)
	p.start(pollHz)
	return p
}
