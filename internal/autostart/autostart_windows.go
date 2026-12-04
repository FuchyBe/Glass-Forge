package autostart

import (
	"errors"
	"fmt"
	"syscall"
	"unsafe"
)

var (
	advapi32          = syscall.NewLazyDLL("advapi32.dll")
	procRegOpenKeyEx  = advapi32.NewProc("RegOpenKeyExW")
	procRegCreateKey  = advapi32.NewProc("RegCreateKeyExW")
	procRegSetValue   = advapi32.NewProc("RegSetValueExW")
	procRegDeleteVal  = advapi32.NewProc("RegDeleteValueW")
	procRegQueryValue = advapi32.NewProc("RegQueryValueExW")
	procRegCloseKey   = advapi32.NewProc("RegCloseKey")
)

const (
	keyQueryValue = 0x0001
	keySetValue   = 0x0002
	regSZ         = 1
	errNotFound   = 2 // ERROR_FILE_NOT_FOUND
)

// regErr turns an LSTATUS (returned, not in GetLastError) into an error.
func regErr(what string, r uintptr) error {
	if r == 0 {
		return nil
	}
	return fmt.Errorf("%s: %w", what, syscall.Errno(r))
}

func open(access uint32) (uintptr, error) {
	var k uintptr
	r, _, _ := procRegOpenKeyEx.Call(uintptr(syscall.HKEY_CURRENT_USER),
		uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr(runKey))), 0, uintptr(access), uintptr(unsafe.Pointer(&k)))
	return k, regErr("RegOpenKeyExW", r)
}

// Enabled reports whether the "Glass Forge" Run value exists.
func Enabled() (bool, error) {
	k, err := open(keyQueryValue)
	if errors.Is(err, syscall.Errno(errNotFound)) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer procRegCloseKey.Call(k)
	var typ, size uint32
	r, _, _ := procRegQueryValue.Call(k, uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr(valueName))), 0,
		uintptr(unsafe.Pointer(&typ)), 0, uintptr(unsafe.Pointer(&size)))
	if r == errNotFound {
		return false, nil
	}
	if err := regErr("RegQueryValueExW", r); err != nil {
		return false, err
	}
	return true, nil
}

// Set writes the Run value (quoted exe path plus args) or, with on false,
// deletes it; a value already gone is not an error.
func Set(on bool, exe string, args ...string) error {
	if !on {
		k, err := open(keySetValue)
		if errors.Is(err, syscall.Errno(errNotFound)) {
			return nil
		}
		if err != nil {
			return err
		}
		defer procRegCloseKey.Call(k)
		r, _, _ := procRegDeleteVal.Call(k, uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr(valueName))))
		if r == errNotFound {
			return nil
		}
		return regErr("RegDeleteValueW", r)
	}
	if exe == "" {
		return errors.New("start with Windows: no exe path")
	}
	data, err := syscall.UTF16FromString(command(exe, args))
	if err != nil {
		return err
	}
	var k uintptr
	r, _, _ := procRegCreateKey.Call(uintptr(syscall.HKEY_CURRENT_USER),
		uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr(runKey))), 0, 0, 0,
		keySetValue|keyQueryValue, 0, uintptr(unsafe.Pointer(&k)), 0)
	if err := regErr("RegCreateKeyExW", r); err != nil {
		return err
	}
	defer procRegCloseKey.Call(k)
	r, _, _ = procRegSetValue.Call(k, uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr(valueName))), 0, regSZ,
		uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)*2))
	return regErr("RegSetValueExW", r)
}
