package webwin

import (
	"encoding/json"
	"image"
	"math"
	"strings"
	"testing"
	"time"
)

func TestNormalize(t *testing.T) {
	o, err := normalize(Options{
		URL:  " http://192.168.1.20:8740/?pad=1 ",
		Rect: image.Rect(3840, 1080, 1920, 0), // reversed: canonicalised
		Zoom: -2,
	})
	if err != nil {
		t.Fatal(err)
	}
	if o.URL != "http://192.168.1.20:8740/?pad=1" || o.Rect != image.Rect(1920, 0, 3840, 1080) ||
		o.Zoom != 1 || o.Title != defaultTitle {
		t.Errorf("normalize = %+v", o)
	}
	o, err = normalize(Options{Title: " CPD ", URL: "https://localhost:8740/", Rect: image.Rect(-1024, 0, 0, 768), Zoom: 1.25})
	if err != nil || o.Title != "CPD" || o.Zoom != 1.25 || o.Rect.Min.X != -1024 {
		t.Errorf("normalize = %+v, %v", o, err)
	}
	for _, bad := range []Options{
		{URL: "", Rect: image.Rect(0, 0, 10, 10)},
		{URL: "localhost:8740", Rect: image.Rect(0, 0, 10, 10)},
		{URL: "file:///C:/x.html", Rect: image.Rect(0, 0, 10, 10)},
		{URL: "javascript:alert(1)", Rect: image.Rect(0, 0, 10, 10)},
		{URL: "http://localhost:8740/", Rect: image.Rect(0, 0, 0, 10)},
		{URL: "http://localhost:8740/"},
	} {
		if _, err := normalize(bad); err == nil {
			t.Errorf("normalize(%+v) accepted", bad)
		}
	}
}

func TestZoom(t *testing.T) {
	for _, c := range []struct{ in, want float64 }{
		{0, 1}, {-1, 1}, {math.NaN(), 1}, {1, 1}, {1.5, 1.5}, {0.1, minZoom}, {12, maxZoom}, {math.Inf(1), maxZoom},
	} {
		if got := normZoom(c.in); got != c.want {
			t.Errorf("normZoom(%v) = %v, want %v", c.in, got, c.want)
		}
	}
}

func TestWaitingHTML(t *testing.T) {
	u := `http://evil/"><script>alert(1)</script>&x=<b>`
	h := waitingHTML(u, `page not loaded: <cannot connect> & "x"`)
	if strings.Contains(h, "<script>") || strings.Contains(h, "<b>") || strings.Contains(h, "<cannot") {
		t.Errorf("not escaped: %s", h)
	}
	for _, want := range []string{
		"Waiting for BMS Glass at",
		"http://evil/&#34;&gt;&lt;script&gt;alert(1)&lt;/script&gt;&amp;x=&lt;b&gt;",
		"&lt;cannot connect&gt; &amp; &#34;x&#34;",
		"#0d1013",
		`<meta charset="utf-8">`,
	} {
		if !strings.Contains(h, want) {
			t.Errorf("missing %q in %s", want, h)
		}
	}
	if strings.Contains(waitingHTML("http://localhost:8740/", ""), `class="e"`) {
		t.Error("empty error still shown")
	}
}

func TestNavRetry(t *testing.T) {
	t0 := time.Date(2026, 12, 11, 20, 0, 0, 0, time.UTC)
	var s navState
	if a := s.load("http://localhost:8740/"); a != navLoad {
		t.Fatalf("load = %v", a)
	}
	// BMS Glass not running: waiting page, error kept, retry 5 s later.
	if a := s.completed(false, 12, t0); a != navShowWaiting || s.err == "" || !strings.Contains(s.err, "cannot connect") {
		t.Fatalf("failure = %v %q", a, s.err)
	}
	// The waiting page's own completion is ignored.
	if a := s.completed(true, 0, t0.Add(100*time.Millisecond)); a != navNone || s.err == "" {
		t.Fatalf("waiting page completion = %v %q", a, s.err)
	}
	for _, d := range []time.Duration{time.Second, 4 * time.Second, 4999 * time.Millisecond} {
		if a := s.tick(t0.Add(d)); a != navNone {
			t.Fatalf("tick %v = %v", d, a)
		}
	}
	if a := s.tick(t0.Add(retryEvery)); a != navLoad {
		t.Fatalf("tick 5 s = %v", a)
	}
	if a := s.tick(t0.Add(retryEvery + time.Second)); a != navNone {
		t.Fatalf("tick after retry = %v", a) // one try at a time
	}
	// Still down (a TCP timeout may take long): next retry 5 s after it.
	t1 := t0.Add(30 * time.Second)
	if a := s.completed(false, 7, t1); a != navShowWaiting || !strings.Contains(s.err, "timeout") {
		t.Fatalf("second failure = %v %q", a, s.err)
	}
	if a := s.tick(t1.Add(retryEvery - time.Millisecond)); a != navNone {
		t.Fatalf("early tick = %v", a)
	}
	if a := s.tick(t1.Add(retryEvery)); a != navLoad {
		t.Fatalf("second retry = %v", a)
	}
	// Up: error cleared, no more retries.
	if a := s.completed(true, 0, t1.Add(6*time.Second)); a != navNone || s.err != "" {
		t.Fatalf("success = %v %q", a, s.err)
	}
	if a := s.tick(t1.Add(time.Hour)); a != navNone {
		t.Fatalf("tick when loaded = %v", a)
	}
	// A navigation replaced by another is no error.
	if a := s.completed(false, statusCanceled, t1); a != navNone || s.err != "" {
		t.Fatalf("canceled = %v %q", a, s.err)
	}
	// Unknown status: still a failure, with its number.
	if a := s.completed(false, 99, t1); a != navShowWaiting || !strings.Contains(s.err, "99") {
		t.Fatalf("unknown status = %v %q", a, s.err)
	}
	// A new URL while waiting: loaded at once.
	if a := s.load("http://192.168.1.20:8740/"); a != navLoad || s.waiting || s.url != "http://192.168.1.20:8740/" {
		t.Fatalf("load while waiting = %v %+v", a, s)
	}
}

func TestNavProcessFailed(t *testing.T) {
	t0 := time.Date(2026, 12, 11, 20, 0, 0, 0, time.UTC)
	var s navState
	s.load("http://localhost:8740/")
	s.completed(true, 0, t0)

	// Page process: waiting page, then the URL again.
	if a := s.failed("page process ended", false, t0); a != navShowWaiting || s.err != "page process ended" {
		t.Fatalf("render failed = %v %q", a, s.err)
	}
	if a := s.tick(t0.Add(retryEvery)); a != navLoad {
		t.Fatalf("retry after render failure = %v", a)
	}
	s.completed(true, 0, t0.Add(6*time.Second))

	// Browser process: nothing to show it in; a new WebView2 5 s later,
	// again every 5 s until one starts.
	t1 := t0.Add(time.Minute)
	if a := s.failed("browser gone", true, t1); a != navNone {
		t.Fatalf("browser failed = %v", a)
	}
	if a := s.completed(false, 12, t1); a != navNone {
		t.Fatalf("completion during rebuild = %v", a)
	}
	if a := s.tick(t1.Add(time.Second)); a != navNone {
		t.Fatalf("early tick = %v", a)
	}
	if a := s.tick(t1.Add(retryEvery)); a != navRebuild {
		t.Fatalf("tick = %v, want rebuild", a)
	}
	if a := s.tick(t1.Add(retryEvery + time.Second)); a != navNone {
		t.Fatalf("tick during rebuild = %v", a)
	}
	if a := s.tick(t1.Add(2 * retryEvery)); a != navRebuild {
		t.Fatalf("second rebuild = %v", a)
	}
	// A URL given during the rebuild is the one loaded after it.
	if a := s.load("http://192.168.1.20:8740/"); a != navNone {
		t.Fatalf("load during rebuild = %v", a)
	}
	if a := s.rebuilt(); a != navLoad || s.url != "http://192.168.1.20:8740/" || s.waiting || s.rebuild {
		t.Fatalf("rebuilt = %v %+v", a, s)
	}
	if a := s.completed(true, 0, t1.Add(time.Minute)); a != navNone || s.err != "" {
		t.Fatalf("loaded after rebuild = %v %q", a, s.err)
	}
}

func TestNormalizePt(t *testing.T) {
	r := rect{Left: -1024, Top: 0, Right: 0, Bottom: 768} // monitor left of the primary
	for _, c := range []struct {
		p    point
		x, y float64
	}{
		{point{-1024, 0}, 0.0005, 0.0007},
		{point{-1, 767}, 0.9995, 0.9993},
		{point{-512, 384}, 0.5005, 0.5007},
		{point{-5000, 9000}, 0, 1}, // clamped
	} {
		x, y := normalizePt(c.p, r)
		if x != c.x || y != c.y {
			t.Errorf("normalizePt(%v) = %v,%v want %v,%v", c.p, x, y, c.x, c.y)
		}
	}
	if x, y := normalizePt(point{1, 1}, rect{}); x != 0 || y != 0 {
		t.Errorf("empty rect = %v,%v", x, y)
	}
	if got := toRect(image.Rect(-1024, 0, 0, 768)); got != r {
		t.Errorf("toRect = %+v", got)
	}
}

func TestTouchJSON(t *testing.T) {
	var m struct {
		T struct {
			Phase string  `json:"phase"`
			X     float64 `json:"x"`
			Y     float64 `json:"y"`
		} `json:"glassForgeTouch"`
	}
	for _, ph := range []string{phaseDown, phaseMove, phaseUp, phaseCancel} {
		s := touchJSON(ph, 0.25, 1)
		if err := json.Unmarshal([]byte(s), &m); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
		if m.T.Phase != ph || m.T.X != 0.25 || m.T.Y != 1 {
			t.Errorf("%s decoded as %+v", s, m)
		}
		if !strings.Contains(bridgeJS, "'"+ph+"'") {
			t.Errorf("the bridge script does not handle %q", ph)
		}
	}
	if !strings.Contains(bridgeJS, "glassForgeTouch") {
		t.Error("bridge script does not read glassForgeTouch")
	}
}

func TestTouchSignature(t *testing.T) {
	if !isTouchSignature(0xFF515780) || !isTouchSignature(0xFF515700) {
		t.Error("touch signature not seen")
	}
	if isTouchSignature(0) || isTouchSignature(0xFF525700) {
		t.Error("false touch signature")
	}
}
