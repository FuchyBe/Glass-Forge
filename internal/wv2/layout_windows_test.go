package wv2

import (
	"testing"
	"unsafe"
)

// Compile-time checks (GOOS=windows go vet fails if a size is wrong).
var (
	_ [16 - unsafe.Sizeof(GUID{})]byte
	_ [unsafe.Sizeof(GUID{}) - 16]byte
	_ [16 - unsafe.Sizeof(Rect{})]byte
	_ [unsafe.Sizeof(Rect{}) - 16]byte
	// The vtable pointer must be the first word of a Go COM object.
	_ [0 - unsafe.Offsetof(Handler{}.vtbl)]byte
	_ [0 - unsafe.Offsetof(envOptions{}.vtbl)]byte
)

func TestLayouts(t *testing.T) {
	if got := unsafe.Offsetof(GUID{}.Data4); got != 8 {
		t.Errorf("GUID.Data4 is %d, Windows expects 8", got)
	}
}

// TestQueryInterface checks the IUnknown of the Go COM objects.
func TestQueryInterface(t *testing.T) {
	h := NewHandler(IIDNavStartingHandler, func(a, b uintptr) uintptr { return a + b })
	// Heap objects: their addresses stay valid as plain uintptrs.
	iid, out := new(GUID), new(uintptr)
	for _, c := range []struct {
		iid  GUID
		want uintptr
	}{
		{IIDUnknown, SOK},
		{IIDNavStartingHandler, SOK},
		{IIDNewWindowHandler, ENoInterface},
	} {
		*iid, *out = c.iid, 1
		hr := handlerQueryInterface(h.Ref(), uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(out)))
		if hr != c.want {
			t.Errorf("QI %+v = 0x%X, want 0x%X", c.iid, hr, c.want)
		}
		if (hr == SOK) != (*out == h.Ref()) {
			t.Errorf("QI %+v wrote %x", c.iid, *out)
		}
	}
	if got := handlerInvoke(h.Ref(), 2, 3); got != 5 {
		t.Errorf("Invoke = %d", got)
	}
	h.Detach()
	if got := handlerInvoke(h.Ref(), 2, 3); got != SOK {
		t.Errorf("Invoke after Detach = %d", got)
	}
	p := NewHandler(IIDUnknown, func(a, b uintptr) uintptr { panic("boom") })
	if got := handlerInvoke(p.Ref(), 0, 0); got != EFail {
		t.Errorf("Invoke after panic = 0x%X", got)
	}
	initVtables()
	s := new(uintptr)
	if hr := optionsTargetVersion(options.ref(), uintptr(unsafe.Pointer(s))); hr != SOK || *s == 0 {
		t.Fatalf("TargetCompatibleBrowserVersion: 0x%X", hr)
	}
	procCoTaskMemFree.Call(*s)
}

// TestAvailable only checks that the lookup runs on this PC.
func TestAvailable(t *testing.T) {
	dll, v, err := FindRuntime()
	t.Logf("WebView2 Runtime: %q %v %v", dll, v, err)
}
