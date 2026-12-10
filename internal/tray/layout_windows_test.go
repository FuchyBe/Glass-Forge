package tray

import (
	"testing"
	"unsafe"
)

// Compile-time checks: GOOS=windows go vet fails if a size is wrong, even
// without a Windows machine to run the test.
var (
	_ [976 - unsafe.Sizeof(notifyIconData{})]byte
	_ [unsafe.Sizeof(notifyIconData{}) - 976]byte
	_ [80 - unsafe.Sizeof(wndClassEx{})]byte
	_ [unsafe.Sizeof(wndClassEx{}) - 80]byte
	_ [48 - unsafe.Sizeof(msg{})]byte
	_ [unsafe.Sizeof(msg{}) - 48]byte
)

func TestLayouts(t *testing.T) {
	var n notifyIconData
	for _, c := range []struct {
		name      string
		got, want uintptr
	}{
		{"NOTIFYICONDATAW", unsafe.Sizeof(n), 976},
		{"NOTIFYICONDATAW.hIcon", unsafe.Offsetof(n.Icon), 32},
		{"NOTIFYICONDATAW.szTip", unsafe.Offsetof(n.Tip), 40},
		{"NOTIFYICONDATAW.szInfo", unsafe.Offsetof(n.Info), 304},
		{"NOTIFYICONDATAW.guidItem", unsafe.Offsetof(n.GUIDItem), 952},
		{"NOTIFYICONDATAW.hBalloonIcon", unsafe.Offsetof(n.BalloonIcon), 968},
		{"WNDCLASSEXW", unsafe.Sizeof(wndClassEx{}), 80},
		{"MSG", unsafe.Sizeof(msg{}), 48},
		{"MSG.pt", unsafe.Offsetof(msg{}.Pt), 36},
	} {
		if c.got != c.want {
			t.Errorf("%s is %d, Windows expects %d", c.name, c.got, c.want)
		}
	}
}
