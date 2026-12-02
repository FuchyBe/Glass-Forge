//go:build windows

package bmsdir

import (
	"path/filepath"
	"syscall"
	"unsafe"
)

var (
	advapi32             = syscall.NewLazyDLL("advapi32.dll")
	procRegOpenKeyExW    = advapi32.NewProc("RegOpenKeyExW")
	procRegQueryValueExW = advapi32.NewProc("RegQueryValueExW")
	procRegCloseKey      = advapi32.NewProc("RegCloseKey")
)

const (
	hkeyLocalMachine = 0x80000002
	keyRead          = 0x20019
	keyWow6464Key    = 0x0100
	regSZ            = 1
	regExpandSZ      = 2
)

func regString(subkey, value string) string {
	sk, err := syscall.UTF16PtrFromString(subkey)
	if err != nil {
		return ""
	}
	vn, err := syscall.UTF16PtrFromString(value)
	if err != nil {
		return ""
	}
	var h uintptr
	r, _, _ := procRegOpenKeyExW.Call(hkeyLocalMachine, uintptr(unsafe.Pointer(sk)), 0, keyRead|keyWow6464Key, uintptr(unsafe.Pointer(&h)))
	if r != 0 {
		return ""
	}
	defer procRegCloseKey.Call(h)
	var typ uint32
	buf := make([]uint16, 1024)
	size := uint32(len(buf) * 2)
	r, _, _ = procRegQueryValueExW.Call(h, uintptr(unsafe.Pointer(vn)), 0,
		uintptr(unsafe.Pointer(&typ)), uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)))
	if r != 0 || (typ != regSZ && typ != regExpandSZ) {
		return ""
	}
	return syscall.UTF16ToString(buf[:size/2])
}

// detectRegistry: HKLM\SOFTWARE\WOW6432Node\Benchmark Sims\Falcon BMS 4.38,
// value baseDir (written by the BMS installer), then 4.37.
func detectRegistry() string {
	for _, v := range []string{"Falcon BMS 4.38", "Falcon BMS 4.37"} {
		for _, root := range []string{`SOFTWARE\WOW6432Node\Benchmark Sims\`, `SOFTWARE\Benchmark Sims\`} {
			if d := regString(root+v, "baseDir"); d != "" {
				return filepath.Clean(d)
			}
		}
	}
	return ""
}
