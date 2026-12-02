package layout

import (
	"encoding/json"
	"image"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	_ "image/jpeg"
)

func bmsBase(t *testing.T) string {
	t.Helper()
	b, _ := filepath.Abs(filepath.Join("..", "..", "testdata", "bms"))
	if _, err := os.Stat(filepath.Join(b, "Docs")); err != nil {
		t.Skip("testdata/bms not available")
	}
	return b
}

func TestFind(t *testing.T) {
	ls := Find(bmsBase(t))
	f16, f15 := 0, 0
	byID := map[string]Layout{}
	for _, l := range ls {
		byID[l.ID] = l
		switch l.Aircraft {
		case "F-16":
			f16++
			if l.W != 4220 || l.H != 5200 {
				t.Errorf("%s: size %dx%d", l.ID, l.W, l.H)
			}
		case "F-15C":
			f15++
		}
	}
	if f16 != 8 {
		t.Errorf("%d F-16 layouts, want 8: %+v", f16, ls)
	}
	// the F-15C folder of the test data may be empty (files not copied)
	t.Logf("F-15C layouts: %d", f15)
	for id, name := range map[string]string{
		"f16a_mlu_be": "F-16A MLU (Belgium)", "f16c_b30": "F-16C Block 30", "f16c_b40o": "F-16C Block 40 (OCU)",
	} {
		if byID[id].Name != name {
			t.Errorf("%s name %q, want %q", id, byID[id].Name, name)
		}
	}
	if len(ls) > 0 && ls[0].ID != "f16a_mlu" {
		t.Errorf("first is %s", ls[0].ID)
	}
}

func TestFindCaseInsensitiveAndPNG(t *testing.T) {
	base := t.TempDir()
	mk := func(parts ...string) string {
		p := filepath.Join(append([]string{base}, parts...)...)
		os.MkdirAll(p, 0o755)
		return p
	}
	d16 := mk("DOCS", "02 aircraft manuals & checklists", "01 F-16", "f-16 cockpit layouts")
	d15 := mk("DOCS", "02 aircraft manuals & checklists", "02 F-15C", "F-15C Cockpit Layout")
	// PNG made with the image package
	writeImg(t, filepath.Join(d15, "f15c_cockpit.png"), 30, 20)
	writeImg(t, filepath.Join(d16, "extra.png"), 10, 12)
	ls := Find(base)
	if len(ls) != 2 || ls[0].ID != "extra" || ls[0].Name != "F-16 extra" || ls[1].Aircraft != "F-15C" || ls[1].Name != "F-15C" || ls[1].W != 30 || ls[1].H != 20 {
		t.Fatalf("%+v", ls)
	}
	// PNG goes through the cache too
	c := &Cache{Dir: filepath.Join(t.TempDir(), "cache")}
	p, err := c.Image(ls[1], 2)
	if err != nil {
		t.Fatal(err)
	}
	checkJPEG(t, p, 15, 10)
	p, _ = c.Image(ls[1], 4)
	checkJPEG(t, p, 8, 5) // rounded up
}

func writeImg(t *testing.T, path string, w, h int) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = byte(i * 7)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := encodePNG(f, img); err != nil {
		t.Fatal(err)
	}
}

func checkJPEG(t *testing.T, path string, w, h int) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	cfg, format, err := image.DecodeConfig(f)
	if err != nil || format != "jpeg" || cfg.Width != w || cfg.Height != h {
		t.Fatalf("%s: %v %s %dx%d, want jpeg %dx%d", path, err, format, cfg.Width, cfg.Height, w, h)
	}
}

func TestCacheAndHandler(t *testing.T) {
	base := bmsBase(t)
	ls := Find(base)
	if len(ls) == 0 {
		t.Skip("no layouts")
	}
	l := ls[1] // f16a_mlu_be
	c := &Cache{Dir: filepath.Join(t.TempDir(), "cache")}

	t0 := time.Now()
	p1, err := c.Image(l, 4)
	first := time.Since(t0)
	if err != nil {
		t.Fatal(err)
	}
	t0 = time.Now()
	p2, err := c.Image(l, 4)
	second := time.Since(t0)
	if err != nil || p1 != p2 {
		t.Fatal(err, p1, p2)
	}
	t.Logf("first call %v, second %v", first, second)
	if second > 50*time.Millisecond {
		t.Errorf("second call took %v", second)
	}
	checkJPEG(t, p1, 1055, 1300)
	for s, w := range map[int][2]int{1: {4220, 5200}, 2: {2110, 2600}} {
		p, err := c.Image(l, s)
		if err != nil {
			t.Fatal(err)
		}
		checkJPEG(t, p, w[0], w[1])
	}
	ents, _ := os.ReadDir(c.Dir)
	if len(ents) != 3 {
		t.Errorf("%d files in cache, want 3", len(ents))
	}
	for _, e := range ents {
		st, _ := e.Info()
		t.Logf("%s %d KB", e.Name(), st.Size()/1024)
	}
	// stale files of the same id are removed, other ids kept
	os.WriteFile(filepath.Join(c.Dir, l.ID+"-1-2-4.jpg"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(c.Dir, "other-1-2-4.jpg"), []byte("x"), 0o644)
	os.Remove(p1)
	if _, err := c.Image(l, 4); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(c.Dir, l.ID+"-1-2-4.jpg")); err == nil {
		t.Error("stale file not removed")
	}
	if _, err := os.Stat(filepath.Join(c.Dir, "other-1-2-4.jpg")); err != nil {
		t.Error("other id's file removed")
	}

	h := Handler(c, func() string { return base })
	srv := httptest.NewServer(h)
	defer srv.Close()
	get := func(q string, hdr ...string) *http.Response {
		req, _ := http.NewRequest("GET", srv.URL+"/?"+q, nil)
		for i := 0; i+1 < len(hdr); i += 2 {
			req.Header.Set(hdr[i], hdr[i+1])
		}
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	r := get("id=f16a_mlu_be&scale=4")
	r.Body.Close()
	if r.StatusCode != 200 || r.Header.Get("Content-Type") != "image/jpeg" || r.Header.Get("Cache-Control") != "max-age=86400" || r.Header.Get("ETag") == "" {
		t.Errorf("image response: %d %v", r.StatusCode, r.Header)
	}
	r2 := get("id=f16a_mlu_be&scale=4", "If-None-Match", r.Header.Get("ETag"))
	r2.Body.Close()
	if r2.StatusCode != 304 {
		t.Errorf("If-None-Match: %d", r2.StatusCode)
	}
	if r := get("id=nope&scale=2"); r.StatusCode != 404 {
		t.Errorf("unknown id: %d", r.StatusCode)
	}
	if r := get("id=f16a_mlu_be&scale=3"); r.StatusCode != 400 {
		t.Errorf("bad scale: %d", r.StatusCode)
	}
	r = get("list=1")
	defer r.Body.Close()
	var got []Layout
	if err := json.NewDecoder(r.Body).Decode(&got); err != nil || len(got) != len(ls) || got[1].ID != "f16a_mlu_be" || got[1].W != 4220 {
		t.Errorf("list: %v %+v", err, got)
	}
}

func encodePNG(f *os.File, img image.Image) error { return pngEncode(f, img) }
