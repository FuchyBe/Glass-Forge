package tray

import (
	"strings"
	"testing"
	"unicode/utf16"
)

func TestClip(t *testing.T) {
	short := utf16.Encode([]rune("Glass Forge"))
	if got := clip(short); len(got) != len(short) {
		t.Fatalf("short tip changed: %d", len(got))
	}
	long := utf16.Encode([]rune(strings.Repeat("a", 200)))
	if got := clip(long); len(got) != maxTip {
		t.Fatalf("long tip is %d units, want %d", len(got), maxTip)
	}
	// A surrogate pair straddling the limit is dropped whole.
	pair := utf16.Encode([]rune(strings.Repeat("a", maxTip-1) + "\U0001F680"))
	got := clip(pair)
	if len(got) != maxTip-1 {
		t.Fatalf("pair not dropped: %d units", len(got))
	}
}
