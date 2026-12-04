package dinput

import (
	"testing"
	"unsafe"
)

func TestLayouts(t *testing.T) {
	var d diDeviceInstanceW
	if o := unsafe.Offsetof(d.ProductName); o != 560 {
		t.Fatalf("ProductName at %d, want 560", o)
	}
	if s := unsafe.Sizeof(diPropGUIDAndPath{}); s != 552 {
		t.Fatalf("DIPROPGUIDANDPATH is %d bytes, want 552", s)
	}
	g := guid{0x93A714C0, 0xBC79, 0x11EF, [8]byte{0x80, 0x01, 0x44, 0x45, 0x53, 0x54, 0x00, 0x00}}
	if g.String() != "93A714C0-BC79-11EF-8001-444553540000" {
		t.Fatal(g.String())
	}
}
