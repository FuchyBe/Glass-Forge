package webwin

import (
	"testing"
	"unsafe"
)

// Compile-time checks (GOOS=windows go vet fails if a size is wrong):
// structures whose size does not depend on the architecture.
var (
	_ [16 - unsafe.Sizeof(rect{})]byte
	_ [unsafe.Sizeof(rect{}) - 16]byte
	_ [8 - unsafe.Sizeof(point{})]byte
	_ [unsafe.Sizeof(point{}) - 8]byte
)

func TestLayouts(t *testing.T) {
	// 386: Go's MSG keeps lPrivate (32 bytes; Windows writes 28).
	wc, m := uintptr(48), uintptr(32)
	if unsafe.Sizeof(uintptr(0)) == 8 {
		wc, m = 80, 48
	}
	if got := unsafe.Sizeof(wndClassEx{}); got != wc {
		t.Errorf("WNDCLASSEXW is %d, Windows expects %d", got, wc)
	}
	if got := unsafe.Sizeof(msg{}); got != m {
		t.Errorf("MSG is %d, Windows expects %d", got, m)
	}
	if got := unsafe.Offsetof(msg{}.Pt); got != 4*unsafe.Sizeof(uintptr(0))+4 {
		t.Errorf("MSG.pt at %d", got)
	}
}
