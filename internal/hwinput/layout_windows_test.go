//go:build windows

package hwinput

import (
	"testing"
	"unsafe"
)

// Raw Input structures read from WM_INPUT: a wrong size breaks the decoding
// silently, so the sizes are checked at compile time (array lengths) and here.
var (
	_ [16 - unsafe.Sizeof(rawKeyboard{})]byte
	_ [unsafe.Sizeof(rawKeyboard{}) - 16]byte
	_ [8 + 2*unsafe.Sizeof(uintptr(0)) - unsafe.Sizeof(rawInputHeader{})]byte
	_ [unsafe.Sizeof(rawInputHeader{}) - 8 - 2*unsafe.Sizeof(uintptr(0))]byte
)

func TestRawLayouts(t *testing.T) {
	if n := unsafe.Sizeof(rawKeyboard{}); n != 16 {
		t.Fatalf("RAWKEYBOARD %d bytes, want 16", n)
	}
	want := uintptr(16) // 386
	if unsafe.Sizeof(uintptr(0)) == 8 {
		want = 24 // amd64, arm64
	}
	if n := unsafe.Sizeof(rawInputHeader{}); n != want {
		t.Fatalf("RAWINPUTHEADER %d bytes, want %d", n, want)
	}
	if o := unsafe.Offsetof(rawKeyboard{}.VKey); o != 6 {
		t.Fatalf("RAWKEYBOARD.VKey at %d, want 6", o)
	}
	if o := unsafe.Offsetof(rawKeyboard{}.ExtraInformation); o != 12 {
		t.Fatalf("RAWKEYBOARD.ExtraInformation at %d, want 12", o)
	}
}
