// Finding and loading the WebView2 Runtime without WebView2Loader.dll.
//
// The approach (read the EdgeUpdate registry keys, load
// EBWebView\<arch>\EmbeddedBrowserWebView.dll from the runtime folder, call
// its CreateWebViewEnvironmentWithOptionsInternal export) follows the
// pure-Go loader of go-webview2 and of its Wails fork:
//
//	go-webview2 — MIT License
//	Copyright (c) 2020 John Chadwick
//	Some portions Copyright (c) 2017 Serge Zaitsev
//	webviewloader (Wails fork) — ISC License
//	Copyright (c) 2020 John Chadwick
//	Copyright (c) 2022 Wails Project Developers
//
//	Permission is hereby granted, free of charge, to any person obtaining a
//	copy of this software and associated documentation files (the
//	"Software"), to deal in the Software without restriction, including
//	without limitation the rights to use, copy, modify, merge, publish,
//	distribute, sublicense, and/or sell copies of the Software, and to permit
//	persons to whom the Software is furnished to do so, subject to the
//	following conditions: The above copyright notice and this permission
//	notice shall be included in all copies or substantial portions of the
//	Software. THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND.
//	(ISC: permission to use, copy, modify, and/or distribute this software
//	for any purpose with or without fee is hereby granted, provided that the
//	above copyright notice and this permission notice appear in all copies.)
//
// This file is part of Glass Forge (GPL-3.0); the code is written anew.
// (Moved from internal/appwin to internal/wv2, unchanged in substance.)

package wv2

import (
	"errors"
	"fmt"
	"log"
	"os"
	"runtime"
	"sync"
	"syscall"
	"unsafe"
)

const (
	keyWow64_32 = 0x0200 // KEY_WOW64_32KEY: the WOW6432Node view
	keyWow64_64 = 0x0100 // KEY_WOW64_64KEY

	loadWithAlteredSearchPath = 0x00000008
)

var (
	kernel = syscall.NewLazyDLL("kernel32.dll")

	procLoadLibraryEx  = kernel.NewProc("LoadLibraryExW")
	procGetProcAddress = kernel.NewProc("GetProcAddress")
)

// ErrNoRuntime: no usable WebView2 Runtime on this PC.
var ErrNoRuntime = errors.New("WebView2 Runtime not installed")

// readReg is the regReader of this PC.
func readReg(hkcu bool, path, name string) string {
	root := syscall.Handle(syscall.HKEY_LOCAL_MACHINE)
	if hkcu {
		root = syscall.HKEY_CURRENT_USER
	}
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return ""
	}
	n, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return ""
	}
	for _, view := range []uint32{keyWow64_32, keyWow64_64} {
		var k syscall.Handle
		if syscall.RegOpenKeyEx(root, p, 0, syscall.KEY_READ|view, &k) != nil {
			continue
		}
		var typ, size uint32
		if syscall.RegQueryValueEx(k, n, nil, &typ, nil, &size) == nil &&
			(typ == syscall.REG_SZ || typ == syscall.REG_EXPAND_SZ) && size >= 2 && size < 64<<10 {
			buf := make([]uint16, size/2+1)
			if syscall.RegQueryValueEx(k, n, nil, &typ, (*byte)(unsafe.Pointer(&buf[0])), &size) == nil {
				syscall.RegCloseKey(k)
				s := syscall.UTF16ToString(buf)
				if typ == syscall.REG_EXPAND_SZ {
					s = os.ExpandEnv(s)
				}
				if s != "" {
					return s
				}
				continue
			}
		}
		syscall.RegCloseKey(k)
	}
	return ""
}

// FindRuntime returns the runtime DLL to load and its version.
func FindRuntime() (string, Version, error) {
	lowest, _ := ParseVersion(MinRuntime)
	for _, dir := range runtimeDirs(readReg, os.Getenv) {
		v, ok := ParseVersion(winBase(dir))
		if !ok || v.Compare(lowest) < 0 {
			continue
		}
		dll, err := clientDLL(dir, runtime.GOARCH)
		if err != nil {
			return "", Version{}, err
		}
		if st, err := os.Stat(dll); err == nil && !st.IsDir() {
			return dll, v, nil
		}
	}
	return "", Version{}, ErrNoRuntime
}

// Available reports whether the WebView2 Runtime (Evergreen, per-machine
// or per-user) is installed.
func Available() bool {
	_, _, err := FindRuntime()
	return err == nil
}

var (
	loadMu sync.Mutex
	loaded = map[string]uintptr{} // DLL path → CreateWebViewEnvironmentWithOptionsInternal
	symbol = []byte("CreateWebViewEnvironmentWithOptionsInternal\x00")
)

// CreateProc loads the runtime DLL (kept for the life of the process) and
// returns its environment factory. v is only logged.
func CreateProc(dll string, v Version) (uintptr, error) {
	loadMu.Lock()
	defer loadMu.Unlock()
	if p, ok := loaded[dll]; ok {
		return p, nil
	}
	name, err := syscall.UTF16PtrFromString(dll)
	if err != nil {
		return 0, err
	}
	// Altered search path: the DLL's own folder is searched for its
	// dependencies.
	h, _, e := procLoadLibraryEx.Call(uintptr(unsafe.Pointer(name)), 0, loadWithAlteredSearchPath)
	if h == 0 {
		return 0, fmt.Errorf("loading %s: %v", dll, e)
	}
	p, _, e := procGetProcAddress.Call(h, uintptr(unsafe.Pointer(&symbol[0])))
	if p == 0 {
		return 0, fmt.Errorf("%s has no CreateWebViewEnvironmentWithOptionsInternal: %v", dll, e)
	}
	loaded[dll] = p
	log.Printf("wv2: WebView2 Runtime %s (%s)", v, dll)
	return p, nil
}

// CreateEnvironment asks the runtime in dll (loaded by CreateProc) for an
// environment using the user data folder udf; done (an
// ICoreWebView2CreateCoreWebView2EnvironmentCompletedHandler, IID
// IIDEnvCompletedHandler) receives it on the calling thread, which must be
// an STA thread with a message loop.
func CreateEnvironment(dll, udf string, done *Handler) error {
	create, err := CreateProc(dll, Version{})
	if err != nil {
		return err
	}
	p, err := syscall.UTF16PtrFromString(udf)
	if err != nil {
		return err
	}
	initVtables()
	const checkRuntimeVersion, runtimeInstalled = 1, 0
	hr, _, _ := syscall.SyscallN(create, checkRuntimeVersion, runtimeInstalled,
		uintptr(unsafe.Pointer(p)), options.ref(), done.Ref())
	runtime.KeepAlive(p)
	if Failed(hr) {
		return fmt.Errorf("WebView2 environment: HRESULT 0x%08X", uint32(hr))
	}
	return nil
}
