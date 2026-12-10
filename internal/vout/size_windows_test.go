package vout

import (
	"testing"
	"unsafe"
)

func TestInputSize(t *testing.T) {
	if s := unsafe.Sizeof(keybdInput{}); s != 40 {
		t.Fatalf("INPUT is %d bytes, Windows expects 40", s)
	}
}
