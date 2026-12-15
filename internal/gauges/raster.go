package gauges

// A small anti-aliased vector rasteriser for opaque instruments: filled
// polygons (non-zero winding by signed-area accumulation, exact coverage
// per pixel), strokes, discs, annuli and sectors, circle / rectangle
// clipping and a 2-D transform (translate, rotate). The stroke geometry
// idea (capsules, virtual 1000 x 1000 units) is adapted from internal/rwr,
// but drawing is a normal "over" blend, not the phosphor "lighten" of the
// RWR.
//
// The accumulation method (signed area per cell, then a running sum along
// the scanline) is the one of font-rs / stb_truetype v2.

import (
	"image"
	"math"
)

type rgb [3]float64 // 0..255

// minStrokePx: strokes are never thinner than this (small renders stay
// readable).
const minStrokePx = 1.15

type mat struct{ a, b, c, d, e, f float64 }

func (m mat) apply(x, y float64) (float64, float64) {
	return m.a*x + m.c*y + m.e, m.b*x + m.d*y + m.f
}

type polyRef struct {
	start, end int // indexes into canvas.pts (floats, x y pairs)
	dir        float64
}

type canvas struct {
	img    *image.RGBA
	m      mat
	sc     float64 // uniform scale of m (stroke widths)
	stack  []mat
	bright float64 // colour scale
	alpha  float64 // opacity of the next fills (default 1)

	clip  image.Rectangle // device clip rectangle
	mask  []float32       // optional coverage mask over clip (row major), nil = none
	maskB []float32       // storage of mask

	// scratch
	acc        []float32
	rmin, rmax []int32
	fS, fH     int
	pts        []float64
	polys      []polyRef
	tmp        []float64
}

func newCanvas() *canvas { return &canvas{alpha: 1, bright: 1} }

// reset binds the canvas to dst with the virtual unit mapped to scale
// pixels, virtual (0,0) at pixel (ox, oy).
func (c *canvas) reset(dst *image.RGBA, ox, oy, scale, bright float64) {
	c.img = dst
	c.m = mat{scale, 0, 0, scale, ox, oy}
	c.sc = scale
	c.stack = c.stack[:0]
	c.bright = bright
	c.alpha = 1
	c.clip = dst.Rect
	c.mask = nil
	c.pts = c.pts[:0]
	c.polys = c.polys[:0]
}

// ---------------------------------------------------------------- transform

func (c *canvas) push() { c.stack = append(c.stack, c.m) }
func (c *canvas) pop() {
	c.m = c.stack[len(c.stack)-1]
	c.stack = c.stack[:len(c.stack)-1]
	c.sc = math.Hypot(c.m.a, c.m.b)
}

// scale enlarges (k > 1) or shrinks the following drawing around the
// current origin; it also scales stroke widths.
func (c *canvas) scale(k float64) {
	c.m.a *= k
	c.m.b *= k
	c.m.c *= k
	c.m.d *= k
	c.sc *= k
}

func (c *canvas) translate(tx, ty float64) {
	c.m.e += c.m.a*tx + c.m.c*ty
	c.m.f += c.m.b*tx + c.m.d*ty
}

// rotate turns the following drawing by deg degrees, clockwise on screen.
func (c *canvas) rotate(deg float64) {
	s, co := math.Sincos(deg * math.Pi / 180)
	m := c.m
	c.m.a = m.a*co + m.c*s
	c.m.b = m.b*co + m.d*s
	c.m.c = -m.a*s + m.c*co
	c.m.d = -m.b*s + m.d*co
}

// ------------------------------------------------------------------- clip

func (c *canvas) clearClip() {
	c.clip = c.img.Rect
	c.mask = nil
}

// clipCircle restricts drawing to the disc (virtual units, uniform
// transform), with an anti-aliased edge.
func (c *canvas) clipCircle(cx, cy, r float64) {
	px, py := c.m.apply(cx, cy)
	pr := r * c.sc
	rect := image.Rect(int(math.Floor(px-pr-1)), int(math.Floor(py-pr-1)), int(math.Ceil(px+pr+1)), int(math.Ceil(py+pr+1))).Intersect(c.img.Rect)
	c.clip = rect
	if rect.Empty() {
		c.mask = nil
		return
	}
	w, h := rect.Dx(), rect.Dy()
	m := c.growMask(w * h)
	for i := range m {
		m[i] = 0
	}
	for y := 0; y < h; y++ {
		dy := float64(rect.Min.Y+y) + 0.5 - py
		ro := pr + 0.5
		if dy > ro || dy < -ro {
			continue
		}
		row := m[y*w : (y+1)*w]
		hi := math.Sqrt(math.Max(0, ro*ro-dy*dy))
		inner := 0.0
		if pr-0.5 > math.Abs(dy) {
			inner = math.Sqrt((pr-0.5)*(pr-0.5) - dy*dy)
		}
		xs := max(int(math.Floor(px-hi-float64(rect.Min.X))), 0)
		xe := min(int(math.Ceil(px+hi-float64(rect.Min.X))), w-1)
		i0 := int(math.Ceil(px - inner - float64(rect.Min.X) - 0.5))
		i1 := int(math.Floor(px + inner - float64(rect.Min.X) - 0.5))
		for x := xs; x <= xe; {
			if inner > 0 && i0 <= i1 && x == i0 {
				for ; x <= i1 && x <= xe; x++ {
					row[x] = 1
				}
				continue
			}
			row[x] = circCov(float64(rect.Min.X+x)+0.5-px, dy, pr)
			x++
		}
	}
	c.mask = m
}

func circCov(dx, dy, r float64) float32 {
	v := r + 0.5 - math.Hypot(dx, dy)
	if v <= 0 {
		return 0
	}
	if v >= 1 {
		return 1
	}
	return float32(v)
}

// clipRect restricts drawing to an axis-aligned rectangle (virtual units,
// no rotation), anti-aliased at the edges.
func (c *canvas) clipRect(x0, y0, x1, y1 float64) {
	ax, ay := c.m.apply(x0, y0)
	bx, by := c.m.apply(x1, y1)
	if ax > bx {
		ax, bx = bx, ax
	}
	if ay > by {
		ay, by = by, ay
	}
	rect := image.Rect(int(math.Floor(ax)), int(math.Floor(ay)), int(math.Ceil(bx)), int(math.Ceil(by))).Intersect(c.img.Rect)
	c.clip = rect
	if rect.Empty() {
		c.mask = nil
		return
	}
	w, h := rect.Dx(), rect.Dy()
	m := c.growMask(w * h)
	cov := func(i int, lo, hi float64) float32 {
		v := math.Min(float64(i+1), hi) - math.Max(float64(i), lo)
		return float32(math.Max(0, math.Min(1, v)))
	}
	for y := 0; y < h; y++ {
		cy := cov(rect.Min.Y+y, ay, by)
		for x := 0; x < w; x++ {
			m[y*w+x] = cy * cov(rect.Min.X+x, ax, bx)
		}
	}
	c.mask = m
}

func (c *canvas) growMask(n int) []float32 {
	if cap(c.maskB) < n {
		c.maskB = make([]float32, n)
	}
	return c.maskB[:n]
}

// ------------------------------------------------------------- polygon queue

// segsFor returns how many segments a full circle of pixel radius rp needs
// so that the chord error stays under ~0.06 px.
func segsFor(rp float64) int {
	if rp < 1.5 {
		return 8
	}
	n := int(math.Ceil(math.Pi / math.Acos(math.Max(0, 1-0.06/rp))))
	if n < 8 {
		n = 8
	}
	if n > 400 {
		n = 400
	}
	return n
}

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

// qPoly queues a polygon given in virtual units. dir +1: counted
// positively whatever its winding; -1: a hole.
func (c *canvas) qPoly(pts []float64, dir float64) {
	start := len(c.pts)
	for i := 0; i+1 < len(pts); i += 2 {
		x, y := c.m.apply(pts[i], pts[i+1])
		if !finite(x) || !finite(y) {
			c.pts = c.pts[:start]
			return
		}
		c.pts = append(c.pts, x, y)
	}
	c.endPoly(start, dir)
}

func (c *canvas) endPoly(start int, dir float64) {
	if len(c.pts)-start < 6 {
		c.pts = c.pts[:start]
		return
	}
	c.polys = append(c.polys, polyRef{start, len(c.pts), dir})
}

// qDisc queues a disc given in device pixels.
func (c *canvas) qDiscPx(x, y, r, dir float64) {
	n := segsFor(r)
	s, co := math.Sincos(2 * math.Pi / float64(n))
	start := len(c.pts)
	dx, dy := r, 0.0
	for i := 0; i < n; i++ {
		c.pts = append(c.pts, x+dx, y+dy)
		dx, dy = dx*co-dy*s, dx*s+dy*co
	}
	c.endPoly(start, dir)
}

func (c *canvas) qCircle(cx, cy, r, dir float64) {
	px, py := c.m.apply(cx, cy)
	if !finite(px) || !finite(py) || r <= 0 {
		return
	}
	c.qDiscPx(px, py, r*c.sc, dir)
}

// qSector queues the annular sector between radii r0 and r1 (r0 may be 0)
// from clock angle a0 to a1 (degrees, 0 = up, clockwise).
func (c *canvas) qSector(cx, cy, r0, r1, a0, a1 float64) {
	if r1 <= r0 && r0 > 0 || a1 == a0 {
		return
	}
	span := (a1 - a0) * math.Pi / 180
	n := int(math.Ceil(math.Abs(span) / (2 * math.Pi) * float64(segsFor(r1*c.sc))))
	if n < 1 {
		n = 1
	}
	st := span / float64(n)
	ar := a0 * math.Pi / 180
	buf := c.tmp[:0]
	for i := 0; i <= n; i++ {
		s, co := math.Sincos(ar + st*float64(i))
		buf = append(buf, cx+r1*s, cy-r1*co)
	}
	if r0 > 0 {
		for i := n; i >= 0; i-- {
			s, co := math.Sincos(ar + st*float64(i))
			buf = append(buf, cx+r0*s, cy-r0*co)
		}
	} else {
		buf = append(buf, cx, cy)
	}
	c.tmp = buf
	c.qPoly(buf, 1)
}

// qStroke queues a polyline of width w (virtual units) with butt or round
// ends and round joins where the path turns.
func (c *canvas) qStroke(pts []float64, closed bool, w float64, round bool) {
	hw := math.Max(w*c.sc, minStrokePx) / 2
	// device points, without repeated ones
	dev := make([]float64, 0, len(pts))
	for i := 0; i+1 < len(pts); i += 2 {
		x, y := c.m.apply(pts[i], pts[i+1])
		if !finite(x) || !finite(y) {
			return
		}
		if n := len(dev); n >= 2 && math.Abs(dev[n-2]-x) < 1e-9 && math.Abs(dev[n-1]-y) < 1e-9 {
			continue
		}
		dev = append(dev, x, y)
	}
	n := len(dev) / 2
	if closed && n > 2 && math.Abs(dev[0]-dev[2*n-2]) < 1e-9 && math.Abs(dev[1]-dev[2*n-1]) < 1e-9 {
		n--
		dev = dev[:2*n]
	}
	if n == 0 {
		return
	}
	if n == 1 {
		if round {
			c.qDiscPx(dev[0], dev[1], hw, 1)
		}
		return
	}
	segs := n - 1
	if closed && n > 2 {
		segs = n
	}
	var pdx, pdy float64 // previous direction
	var fdx, fdy float64 // first direction
	for i := 0; i < segs; i++ {
		ax, ay := dev[2*i], dev[2*i+1]
		j := (i + 1) % n
		bx, by := dev[2*j], dev[2*j+1]
		dx, dy := bx-ax, by-ay
		l := math.Hypot(dx, dy)
		dx, dy = dx/l, dy/l
		nx, ny := -dy*hw, dx*hw
		start := len(c.pts)
		c.pts = append(c.pts, ax+nx, ay+ny, bx+nx, by+ny, bx-nx, by-ny, ax-nx, ay-ny)
		c.endPoly(start, 1)
		if i == 0 {
			fdx, fdy = dx, dy
		} else if dx*pdx+dy*pdy < 0.985 { // turn > ~10 degrees
			c.qDiscPx(ax, ay, hw, 1)
		}
		pdx, pdy = dx, dy
	}
	if closed && n > 2 {
		if fdx*pdx+fdy*pdy < 0.985 {
			c.qDiscPx(dev[0], dev[1], hw, 1)
		}
	} else if round {
		c.qDiscPx(dev[0], dev[1], hw, 1)
		c.qDiscPx(dev[2*n-2], dev[2*n-1], hw, 1)
	}
}

// ----------------------------------------------------------------- flush

// flush renders the queued polygons with colour col (scaled by the
// brightness and the current alpha), then empties the queue.
func (c *canvas) flush(col rgb) {
	polys, pts := c.polys, c.pts
	c.polys, c.pts = c.polys[:0], c.pts[:0]
	if len(polys) == 0 {
		return
	}
	minx, miny := math.Inf(1), math.Inf(1)
	maxx, maxy := math.Inf(-1), math.Inf(-1)
	for _, p := range polys {
		for i := p.start; i < p.end; i += 2 {
			x, y := pts[i], pts[i+1]
			minx, maxx = math.Min(minx, x), math.Max(maxx, x)
			miny, maxy = math.Min(miny, y), math.Max(maxy, y)
		}
	}
	const lim = 1 << 20
	if maxx < -lim || maxy < -lim || minx > lim || miny > lim {
		return
	}
	r := image.Rect(int(math.Floor(math.Max(minx, -lim))), int(math.Floor(math.Max(miny, -lim))),
		int(math.Ceil(math.Min(maxx, lim))), int(math.Ceil(math.Min(maxy, lim)))).Intersect(c.clip)
	if r.Empty() {
		return
	}
	W, H := r.Dx(), r.Dy()
	S := W + 2
	if len(c.acc) < S*H {
		c.acc = make([]float32, S*H)
	}
	if len(c.rmin) < H {
		c.rmin = make([]int32, H)
		c.rmax = make([]int32, H)
	}
	for i := 0; i < H; i++ {
		c.rmin[i] = math.MaxInt32
		c.rmax[i] = -1
	}
	c.fS, c.fH = S, H
	ox, oy := float64(r.Min.X), float64(r.Min.Y)
	for _, p := range polys {
		n := (p.end - p.start) / 2
		area := 0.0
		for i := 0; i < n; i++ {
			j := (i + 1) % n
			area += pts[p.start+2*i]*pts[p.start+2*j+1] - pts[p.start+2*j]*pts[p.start+2*i+1]
		}
		if area == 0 {
			continue
		}
		dir := p.dir
		if area < 0 {
			dir = -dir
		}
		for i := 0; i < n; i++ {
			j := (i + 1) % n
			c.edge(pts[p.start+2*i]-ox, pts[p.start+2*i+1]-oy, pts[p.start+2*j]-ox, pts[p.start+2*j+1]-oy, W, H, dir)
		}
	}
	// colour
	br := c.bright
	cr, cg, cb := float32(col[0]*br), float32(col[1]*br), float32(col[2]*br)
	r8, g8, b8 := uint8(cr+0.5), uint8(cg+0.5), uint8(cb+0.5)
	alpha := float32(c.alpha)
	pix := c.img.Pix
	mask := c.mask
	cw := c.clip.Dx()
	for y := 0; y < H; y++ {
		if c.rmax[y] < 0 {
			continue
		}
		var acc float32
		x0, x1 := int(c.rmin[y]), int(c.rmax[y])
		if x1 >= S {
			x1 = S - 1
		}
		base := y * S
		po := c.img.PixOffset(r.Min.X, r.Min.Y+y)
		mo := (r.Min.Y+y-c.clip.Min.Y)*cw + r.Min.X - c.clip.Min.X
		for x := x0; x <= x1; x++ {
			acc += c.acc[base+x]
			c.acc[base+x] = 0
			if x >= W {
				continue
			}
			cov := acc
			if cov < 0 {
				cov = -cov
			}
			if cov < 1.0/512 {
				continue
			}
			if cov > 1 {
				cov = 1
			}
			if mask != nil {
				cov *= mask[mo+x]
				if cov < 1.0/512 {
					continue
				}
			}
			cov *= alpha
			o := po + x*4
			if cov >= 0.998 {
				pix[o], pix[o+1], pix[o+2] = r8, g8, b8
			} else {
				d := float32(pix[o])
				pix[o] = uint8(d + (cr-d)*cov + 0.5)
				d = float32(pix[o+1])
				pix[o+1] = uint8(d + (cg-d)*cov + 0.5)
				d = float32(pix[o+2])
				pix[o+2] = uint8(d + (cb-d)*cov + 0.5)
			}
			pix[o+3] = 255
		}
	}
}

// edge accumulates one polygon edge (device coordinates relative to the
// render rectangle), clipped to [0,H] vertically and clamped to [0,W]
// horizontally (what is left of the rectangle still counts).
func (c *canvas) edge(x0, y0, x1, y1 float64, W, H int, dir float64) {
	if y0 == y1 {
		return
	}
	if y0 > y1 {
		x0, y0, x1, y1 = x1, y1, x0, y0
		dir = -dir
	}
	fh := float64(H)
	if y1 <= 0 || y0 >= fh {
		return
	}
	dxdy := (x1 - x0) / (y1 - y0)
	if y0 < 0 {
		x0 -= y0 * dxdy
		y0 = 0
	}
	if y1 > fh {
		x1 = x0 + (fh-y0)*dxdy
		y1 = fh
	}
	fw := float64(W)
	if x0 >= 0 && x0 <= fw && x1 >= 0 && x1 <= fw {
		c.accLine(x0, y0, x1, y1, dir)
		return
	}
	// split where the edge crosses x = 0 or x = W, clamp the pieces
	var ys [4]float64
	n := 1
	ys[0] = y0
	if dxdy != 0 {
		ya := y0 + (0-x0)/dxdy
		yb := y0 + (fw-x0)/dxdy
		if ya > yb {
			ya, yb = yb, ya
		}
		if ya > y0 && ya < y1 {
			ys[n] = ya
			n++
		}
		if yb > y0 && yb < y1 && yb != ya {
			ys[n] = yb
			n++
		}
	}
	ys[n] = y1
	n++
	for i := 0; i+1 < n; i++ {
		ya, yb := ys[i], ys[i+1]
		xa := clampf(x0+(ya-y0)*dxdy, 0, fw)
		xb := clampf(x0+(yb-y0)*dxdy, 0, fw)
		c.accLine(xa, ya, xb, yb, dir)
	}
}

func clampf(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// accLine adds the signed-area contribution of an edge with y0 < y1,
// 0 <= y <= H and 0 <= x <= W.
func (c *canvas) accLine(x0, y0, x1, y1, dir float64) {
	if y1 <= y0 {
		return
	}
	dxdy := (x1 - x0) / (y1 - y0)
	fw := float64(c.fS - 2)
	x := x0
	yEnd := int(math.Ceil(y1))
	if yEnd > c.fH {
		yEnd = c.fH
	}
	a := c.acc
	for y := int(y0); y < yEnd; y++ {
		dy := math.Min(float64(y+1), y1) - math.Max(float64(y), y0)
		xn := clampf(x+dxdy*dy, 0, fw)
		d := dy * dir
		xl, xr := x, xn
		if xl > xr {
			xl, xr = xr, xl
		}
		xlf := math.Floor(xl)
		xli := int(xlf)
		xrc := math.Ceil(xr)
		xri := int(xrc)
		row := y * c.fS
		if xri <= xli+1 {
			xmf := 0.5*(x+xn) - xlf
			a[row+xli] += float32(d - d*xmf)
			a[row+xli+1] += float32(d * xmf)
			c.touch(y, xli, xli+1)
		} else {
			s := 1 / (xr - xl)
			xlfrac := xl - xlf
			a0 := 0.5 * s * (1 - xlfrac) * (1 - xlfrac)
			xrfrac := xr - xrc + 1
			am := 0.5 * s * xrfrac * xrfrac
			a[row+xli] += float32(d * a0)
			if xri == xli+2 {
				a[row+xli+1] += float32(d * (1 - a0 - am))
			} else {
				a1 := s * (1.5 - xlfrac)
				a[row+xli+1] += float32(d * (a1 - a0))
				for xi := xli + 2; xi < xri-1; xi++ {
					a[row+xi] += float32(d * s)
				}
				a2 := a1 + float64(xri-xli-3)*s
				a[row+xri-1] += float32(d * (1 - a2 - am))
			}
			a[row+xri] += float32(d * am)
			c.touch(y, xli, xri)
		}
		x = xn
	}
}

func (c *canvas) touch(y, lo, hi int) {
	if int32(lo) < c.rmin[y] {
		c.rmin[y] = int32(lo)
	}
	if int32(hi) > c.rmax[y] {
		c.rmax[y] = int32(hi)
	}
}

// -------------------------------------------------------------- shortcuts

func (c *canvas) fillPoly(pts []float64, col rgb) {
	c.qPoly(pts, 1)
	c.flush(col)
}

func (c *canvas) fillRect(x0, y0, x1, y1 float64, col rgb) {
	c.qPoly([]float64{x0, y0, x1, y0, x1, y1, x0, y1}, 1)
	c.flush(col)
}

func (c *canvas) fillCircle(cx, cy, r float64, col rgb) {
	c.qCircle(cx, cy, r, 1)
	c.flush(col)
}

// ring fills the annulus between r0 and r1.
func (c *canvas) ring(cx, cy, r0, r1 float64, col rgb) {
	c.qCircle(cx, cy, r1, 1)
	c.qCircle(cx, cy, r0, -1)
	c.flush(col)
}

// sector fills an annular sector (clock angles in degrees).
func (c *canvas) sector(cx, cy, r0, r1, a0, a1 float64, col rgb) {
	c.qSector(cx, cy, r0, r1, a0, a1)
	c.flush(col)
}

// frame draws a rectangle outline of width w centred on the rectangle.
func (c *canvas) frame(x0, y0, x1, y1, w float64, col rgb) {
	h := w / 2
	c.qPoly([]float64{x0 - h, y0 - h, x1 + h, y0 - h, x1 + h, y1 + h, x0 - h, y1 + h}, 1)
	c.qPoly([]float64{x0 + h, y0 + h, x1 - h, y0 + h, x1 - h, y1 - h, x0 + h, y1 - h}, -1)
	c.flush(col)
}

// line draws a segment with butt ends.
func (c *canvas) line(x0, y0, x1, y1, w float64, col rgb) {
	c.qStroke([]float64{x0, y0, x1, y1}, false, w, false)
	c.flush(col)
}

// lineR draws a segment with round ends.
func (c *canvas) lineR(x0, y0, x1, y1, w float64, col rgb) {
	c.qStroke([]float64{x0, y0, x1, y1}, false, w, true)
	c.flush(col)
}

func (c *canvas) polyline(pts []float64, closed bool, w float64, col rgb) {
	c.qStroke(pts, closed, w, !closed)
	c.flush(col)
}

// arc strokes a circle arc (clock angles in degrees) with butt ends.
func (c *canvas) arc(cx, cy, r, w, a0, a1 float64, col rgb) {
	c.sector(cx, cy, r-w/2, r+w/2, a0, a1, col)
}

// polar returns the point at clock angle a (degrees, 0 = up, clockwise)
// and radius r around (cx, cy).
func polar(cx, cy, r, a float64) (float64, float64) {
	s, co := math.Sincos(a * math.Pi / 180)
	return cx + r*s, cy - r*co
}
