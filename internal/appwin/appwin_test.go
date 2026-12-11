package appwin

import (
	"image"
	"testing"

	"glassforge/internal/overlay"
)

func TestScaleAndMinTrack(t *testing.T) {
	if got := scale(900, 96); got != 900 {
		t.Errorf("scale 96 = %d", got)
	}
	if got := scale(900, 144); got != 1350 {
		t.Errorf("scale 144 = %d", got)
	}
	if got := scale(600, 0); got != 600 {
		t.Errorf("scale 0 dpi = %d", got)
	}
	if got := minTrack(120, image.Rectangle{}); got != image.Pt(1125, 750) {
		t.Errorf("minTrack 120 = %v", got)
	}
	// Never larger than a small monitor.
	if got := minTrack(144, image.Rect(0, 0, 1280, 680)); got != image.Pt(1280, 680) {
		t.Errorf("minTrack small screen = %v", got)
	}
}

func mons() []overlay.Monitor {
	return []overlay.Monitor{
		{Rect: image.Rect(-1920, 0, 0, 1080), Work: image.Rect(-1920, 0, 0, 1080)},
		{Rect: image.Rect(0, 0, 2560, 1440), Work: image.Rect(0, 0, 2560, 1400), Primary: true},
	}
}

func TestPlaceRectDefault(t *testing.T) {
	got := placeRect(image.Rectangle{}, mons(), 96)
	want := image.Rect(580, 250, 1980, 1150) // 1400 × 900 centred on the primary work area
	if got != want {
		t.Errorf("default = %v, want %v", got, want)
	}
	// Scaled, then clamped to 95 % of a small work area.
	got = placeRect(image.Rectangle{}, []overlay.Monitor{{Work: image.Rect(0, 0, 1920, 1040), Primary: true}}, 144)
	if got.Dx() != 1824 || got.Dy() != 988 || got.Min.X != 48 || got.Min.Y != 26 {
		t.Errorf("clamped default = %v", got)
	}
	// No monitor known.
	got = placeRect(image.Rectangle{}, nil, 96)
	if got.Dx() != 1400 || got.Dy() != 900 {
		t.Errorf("no monitor = %v", got)
	}
}

func TestPlaceRectRemembered(t *testing.T) {
	r := image.Rect(-1800, 100, -400, 1000) // on the left monitor
	if got := placeRect(r, mons(), 96); got != r {
		t.Errorf("remembered = %v, want %v", got, r)
	}
	// Too small: grown to the minimum, top-left kept.
	if got := placeRect(image.Rect(100, 100, 300, 200), mons(), 96); got != image.Rect(100, 100, 1000, 700) {
		t.Errorf("grown = %v", got)
	}
	// Title bar off every monitor (monitor unplugged): default.
	if got := placeRect(image.Rect(5000, 100, 6400, 1000), mons(), 96); got != image.Rect(580, 250, 1980, 1150) {
		t.Errorf("off-screen = %v", got)
	}
	// Title bar above the desktop: default.
	if got := placeRect(image.Rect(100, -900, 1500, 0), mons(), 96); got != image.Rect(580, 250, 1980, 1150) {
		t.Errorf("above = %v", got)
	}
	// Monitors unknown: trusted.
	if got := placeRect(image.Rect(5000, 100, 6400, 1000), nil, 96); got != image.Rect(5000, 100, 6400, 1000) {
		t.Errorf("unknown monitors = %v", got)
	}
}

func TestClassify(t *testing.T) {
	base := "http://127.0.0.1:8765/"
	for _, c := range []struct {
		url  string
		want linkKind
	}{
		{"http://127.0.0.1:8765/manual/", linkInternal},
		{"http://127.0.0.1:8765/manual/fr/#ch8", linkInternal},
		{"HTTP://127.0.0.1:8765/api/debug.zip", linkInternal},
		{"http://127.0.0.1:8766/", linkExternal},
		{"http://localhost:8765/", linkExternal},
		{"https://127.0.0.1:8765/", linkExternal},
		{"https://github.com/FuchyBe/glass-forge/releases", linkExternal},
		{"mailto:someone@example.com", linkExternal},
		{"about:blank", linkOther},
		{"blob:http://127.0.0.1:8765/1f2e", linkOther},
		{"data:text/plain,hi", linkOther},
		{"", linkOther},
	} {
		if got := classify(base, c.url); got != c.want {
			t.Errorf("classify(%q) = %d, want %d", c.url, got, c.want)
		}
	}
	// Default ports.
	if classify("http://127.0.0.1/", "http://127.0.0.1:80/x") != linkInternal {
		t.Error("default port 80 not matched")
	}
}
