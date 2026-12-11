package appwin

import (
	"testing"
	"unsafe"
)

// Compile-time checks (GOOS=windows go vet fails if a size is wrong):
// structures whose size does not depend on the architecture. The COM
// structures are checked in internal/wv2.
var (
	_ [16 - unsafe.Sizeof(rect{})]byte
	_ [unsafe.Sizeof(rect{}) - 16]byte
	_ [40 - unsafe.Sizeof(minMaxInfo{})]byte
	_ [unsafe.Sizeof(minMaxInfo{}) - 40]byte
	_ [40 - unsafe.Sizeof(monitorInfo{})]byte
	_ [unsafe.Sizeof(monitorInfo{}) - 40]byte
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
	} {
		if c.got != c.want {
			t.Errorf("%s is %d, Windows expects %d", c.name, c.got, c.want)
		}
	}
}
