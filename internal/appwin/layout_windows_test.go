package appwin

import (
	"testing"
	"unsafe"
)

// Compile-time checks (GOOS=windows go vet fails if a size is wrong):
// structures whose size does not depend on the architecture.
var (
	_ [16 - unsafe.Sizeof(guid{})]byte
	_ [unsafe.Sizeof(guid{}) - 16]byte
	_ [16 - unsafe.Sizeof(rect{})]byte
	_ [unsafe.Sizeof(rect{}) - 16]byte
	_ [40 - unsafe.Sizeof(minMaxInfo{})]byte
	_ [unsafe.Sizeof(minMaxInfo{}) - 40]byte
	_ [40 - unsafe.Sizeof(monitorInfo{})]byte
	_ [unsafe.Sizeof(monitorInfo{}) - 40]byte
	// The vtable pointer must be the first word of a Go COM object.
	_ [0 - unsafe.Offsetof(handler{}.vtbl)]byte
	_ [0 - unsafe.Offsetof(envOptions{}.vtbl)]byte
)

func TestLayouts(t *testing.T) {
	ptr := unsafe.Sizeof(uintptr(0))
	// 386: Go's MSG keeps lPrivate (32 bytes; Windows writes 28).
	wc, m := uintptr(48), uintptr(32)
	if ptr == 8 {
		wc, m = 80, 48
	}
	var mi minMaxInfo
	var mon monitorInfo
	for _, c := range []struct {
		name      string
		got, want uintptr
	}{
		{"WNDCLASSEXW", unsafe.Sizeof(wndClassEx{}), wc},
		{"MSG", unsafe.Sizeof(msg{}), m},
		{"MINMAXINFO.ptMinTrackSize", unsafe.Offsetof(mi.MinTrackSize), 24},
		{"MONITORINFO.rcWork", unsafe.Offsetof(mon.Work), 20},
		{"GUID.Data4", unsafe.Offsetof(guid{}.Data4), 8},
	} {
		if c.got != c.want {
			t.Errorf("%s is %d, Windows expects %d", c.name, c.got, c.want)
		}
	}
}

// TestQueryInterface checks the IUnknown of the Go COM objects.
func TestQueryInterface(t *testing.T) {
	h := newHandler(iidNavStartingHandler, func(a, b uintptr) uintptr { return a + b })
	// Heap objects: their addresses stay valid as plain uintptrs.
	iid, out := new(guid), new(uintptr)
	for _, c := range []struct {
		iid  guid
		want uintptr
	}{
		{iidIUnknown, sOK},
		{iidNavStartingHandler, sOK},
		{iidNewWindowHandler, eNoInterface},
	} {
		*iid, *out = c.iid, 1
		hr := handlerQueryInterface(h.ref(), uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(out)))
		if hr != c.want {
			t.Errorf("QI %+v = 0x%X, want 0x%X", c.iid, hr, c.want)
		}
		if (hr == sOK) != (*out == h.ref()) {
			t.Errorf("QI %+v wrote %x", c.iid, *out)
		}
	}
	if got := handlerInvoke(h.ref(), 2, 3); got != 5 {
		t.Errorf("Invoke = %d", got)
	}
	p := newHandler(iidIUnknown, func(a, b uintptr) uintptr { panic("boom") })
	if got := handlerInvoke(p.ref(), 0, 0); got != eFail {
		t.Errorf("Invoke after panic = 0x%X", got)
	}
	initVtables()
	s := new(uintptr)
	if hr := optionsTargetVersion(options.ref(), uintptr(unsafe.Pointer(s))); hr != sOK || *s == 0 {
		t.Fatalf("TargetCompatibleBrowserVersion: 0x%X", hr)
	}
	procCoTaskMemFree.Call(*s)
}

// TestAvailable only checks that the lookup runs on this PC.
func TestAvailable(t *testing.T) {
	dll, v, err := findRuntime()
	t.Logf("WebView2 Runtime: %q %v %v", dll, v, err)
}
