package overlay

import (
	"testing"
	"unsafe"
)

// Compile-time checks: GOOS=windows go vet fails if a size is wrong, even
// without a Windows machine to run the test.
var (
	_ [40 - unsafe.Sizeof(bitmapInfoHeader{})]byte
	_ [unsafe.Sizeof(bitmapInfoHeader{}) - 40]byte
	_ [104 - unsafe.Sizeof(monitorInfoEx{})]byte
	_ [unsafe.Sizeof(monitorInfoEx{}) - 104]byte
	_ [48 - unsafe.Sizeof(msg{})]byte
	_ [unsafe.Sizeof(msg{}) - 48]byte
	_ [80 - unsafe.Sizeof(wndClassEx{})]byte
	_ [unsafe.Sizeof(wndClassEx{}) - 80]byte
	_ [72 - unsafe.Sizeof(paintStruct{})]byte
	_ [unsafe.Sizeof(paintStruct{}) - 72]byte
)

func TestLayouts(t *testing.T) {
	for _, c := range []struct {
		name      string
		got, want uintptr
	}{
		{"BITMAPINFOHEADER", unsafe.Sizeof(bitmapInfoHeader{}), 40},
		{"BITMAPINFO", unsafe.Sizeof(bitmapInfo{}), 44},
		{"MONITORINFOEXW", unsafe.Sizeof(monitorInfoEx{}), 104},
		{"MONITORINFOEXW.rcWork", unsafe.Offsetof(monitorInfoEx{}.Work), 20},
		{"MONITORINFOEXW.dwFlags", unsafe.Offsetof(monitorInfoEx{}.Flags), 36},
		{"MONITORINFOEXW.szDevice", unsafe.Offsetof(monitorInfoEx{}.Device), 40},
		{"MSG", unsafe.Sizeof(msg{}), 48},
		{"MSG.pt", unsafe.Offsetof(msg{}.Pt), 36},
		{"WNDCLASSEXW", unsafe.Sizeof(wndClassEx{}), 80},
		{"PAINTSTRUCT", unsafe.Sizeof(paintStruct{}), 72},
		{"PAINTSTRUCT.rcPaint", unsafe.Offsetof(paintStruct{}.Paint), 12},
		{"PAINTSTRUCT.rgbReserved", unsafe.Offsetof(paintStruct{}.Reserved), 36},
	} {
		if c.got != c.want {
			t.Errorf("%s is %d, Windows expects %d", c.name, c.got, c.want)
		}
	}
}
