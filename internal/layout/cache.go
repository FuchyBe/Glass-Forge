package layout

import (
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

// Scales are the divisors a cached layout is produced at.
var Scales = []int{1, 2, 4}

const jpegQuality = 88

// Cache turns the big BMS layout images into JPEGs of 1/1, 1/2 and 1/4 size
// in Dir, once per source file version (name carries size and mtime). The
// zero value with a Dir is ready to use; it is safe for concurrent use.
type Cache struct {
	Dir string

	mu    sync.Mutex
	locks map[string]*sync.Mutex
	sem   chan struct{}
}

func (c *Cache) idLock(id string) *sync.Mutex {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.locks == nil {
		c.locks = map[string]*sync.Mutex{}
		c.sem = make(chan struct{}, 2) // at most two full decodes at once (88 MB each)
	}
	m := c.locks[id]
	if m == nil {
		m = new(sync.Mutex)
		c.locks[id] = m
	}
	return m
}

func validScale(s int) bool { return s == 1 || s == 2 || s == 4 }

func cacheName(l Layout, size, mtime int64, scale int) string {
	return fmt.Sprintf("%s-%d-%d-%d.jpg", l.ID, size, mtime, scale)
}

// Image returns the path of the JPEG of layout l at 1/scale size (1, 2 or
// 4), generating all three scales from one decode if they are not there yet.
func (c *Cache) Image(l Layout, scale int) (string, error) {
	if !validScale(scale) {
		return "", fmt.Errorf("layout: bad scale %d", scale)
	}
	if c.Dir == "" {
		return "", errors.New("layout: cache directory not set")
	}
	st, err := os.Stat(l.Path)
	if err != nil {
		return "", err
	}
	size, mtime := st.Size(), st.ModTime().Unix()
	want := filepath.Join(c.Dir, cacheName(l, size, mtime, scale))

	lk := c.idLock(l.ID)
	lk.Lock()
	defer lk.Unlock()
	if fileOK(want) {
		return want, nil
	}
	if err := os.MkdirAll(c.Dir, 0o755); err != nil {
		return "", err
	}
	c.sem <- struct{}{}
	defer func() { <-c.sem }()

	src, err := Load(l.Path)
	if err != nil {
		return "", fmt.Errorf("layout %s: %w", l.ID, err)
	}
	rgba, ok := src.(*image.RGBA)
	if !ok {
		b := src.Bounds()
		rgba = image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
		draw.Draw(rgba, rgba.Bounds(), src, b.Min, draw.Src)
	}
	src = nil

	type result struct {
		scale int
		tmp   string
		err   error
	}
	res := make(chan result, len(Scales))
	for _, s := range Scales {
		go func(s int) {
			img := image.Image(rgba)
			if s > 1 {
				img = downscale(rgba, s)
			}
			tmp, err := writeJPEG(c.Dir, img)
			res <- result{s, tmp, err}
		}(s)
	}
	var first error
	tmps := map[int]string{}
	for range Scales {
		r := <-res
		if r.err != nil && first == nil {
			first = r.err
		}
		if r.tmp != "" {
			tmps[r.scale] = r.tmp
		}
	}
	if first != nil {
		for _, t := range tmps {
			os.Remove(t)
		}
		return "", first
	}
	for s, t := range tmps {
		if err := os.Rename(t, filepath.Join(c.Dir, cacheName(l, size, mtime, s))); err != nil {
			os.Remove(t)
			return "", err
		}
	}
	c.removeOld(l, size, mtime)
	return want, nil
}

func fileOK(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular() && st.Size() > 0
}

func writeJPEG(dir string, img image.Image) (string, error) {
	f, err := os.CreateTemp(dir, ".tmp-*.jpg")
	if err != nil {
		return "", err
	}
	err = jpeg.Encode(f, img, &jpeg.Options{Quality: jpegQuality})
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

var oldRe = regexp.MustCompile(`^\d+-\d+-[124]\.jpg$`)

// removeOld deletes the cache files of the same id made for another version
// of the source file.
func (c *Cache) removeOld(l Layout, size, mtime int64) {
	ents, err := os.ReadDir(c.Dir)
	if err != nil {
		return
	}
	cur := fmt.Sprintf("%s-%d-%d-", l.ID, size, mtime)
	for _, e := range ents {
		n := e.Name()
		if !strings.HasPrefix(n, l.ID+"-") || strings.HasPrefix(n, cur) {
			continue
		}
		if oldRe.MatchString(strings.TrimPrefix(n, l.ID+"-")) {
			os.Remove(filepath.Join(c.Dir, n))
		}
	}
}

// downscale shrinks img by an integer factor with a box filter (average of
// the s x s source pixels; edge blocks are averaged over what exists).
func downscale(img *image.RGBA, s int) *image.RGBA {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	dw, dh := (w+s-1)/s, (h+s-1)/s
	out := image.NewRGBA(image.Rect(0, 0, dw, dh))
	var wg sync.WaitGroup
	const band = 64
	for y0 := 0; y0 < dh; y0 += band {
		y1 := y0 + band
		if y1 > dh {
			y1 = dh
		}
		wg.Add(1)
		go func(y0, y1 int) {
			defer wg.Done()
			for dy := y0; dy < y1; dy++ {
				sy1 := (dy + 1) * s
				if sy1 > h {
					sy1 = h
				}
				for dx := 0; dx < dw; dx++ {
					sx1 := (dx + 1) * s
					if sx1 > w {
						sx1 = w
					}
					var r, g, bl, n uint32
					for sy := dy * s; sy < sy1; sy++ {
						row := img.Pix[sy*img.Stride:]
						for sx := dx * s; sx < sx1; sx++ {
							p := row[sx*4 : sx*4+3]
							r += uint32(p[0])
							g += uint32(p[1])
							bl += uint32(p[2])
							n++
						}
					}
					o := out.Pix[dy*out.Stride+dx*4:]
					o[0], o[1], o[2], o[3] = byte((r+n/2)/n), byte((g+n/2)/n), byte((bl+n/2)/n), 255
				}
			}
		}(y0, y1)
	}
	wg.Wait()
	return out
}
