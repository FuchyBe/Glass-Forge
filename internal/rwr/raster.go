package rwr

import (
	"image"
	"math"
)

// canvas draws anti-aliased thick strokes into an *image.RGBA with a
// "lighten" blend (each channel keeps the brightest value), which is what
// a phosphor does: crossing strokes do not add up, they stay one green.
// Coordinates are virtual units (the scope is 1000 x 1000), mapped to
// pixels by scale and offset.
type canvas struct {
	img       *image.RGBA
	scale     float64 // pixels per virtual unit
	ox, oy    float64 // pixel position of virtual (0, 0)
	glow      float64 // halo width in pixels (0 = none)
	glowLevel float64 // halo intensity at the edge of the stroke (0..1)
}

type rgb [3]float64 // 0..255

// px converts virtual units to pixels.
func (c *canvas) px(x, y float64) (float64, float64) { return c.ox + x*c.scale, c.oy + y*c.scale }

// width returns the half width in pixels of a stroke w virtual units wide
// (never thinner than 1.3 px so small renders stay readable).
func (c *canvas) half(w float64) float64 {
	return math.Max(w*c.scale, 1.3) / 2
}

// line draws a capsule from (x0,y0) to (x1,y1), virtual units.
func (c *canvas) line(x0, y0, x1, y1, w float64, col rgb) {
	ax, ay := c.px(x0, y0)
	bx, by := c.px(x1, y1)
	c.seg(ax, ay, bx, by, c.half(w), col)
}

// poly draws a polyline (closed: back to the first point).
func (c *canvas) poly(pts []float64, closed bool, w float64, col rgb) {
	n := len(pts) / 2
	for i := 0; i+1 < n; i++ {
		c.line(pts[2*i], pts[2*i+1], pts[2*i+2], pts[2*i+3], w, col)
	}
	if closed && n > 2 {
		c.line(pts[2*n-2], pts[2*n-1], pts[0], pts[1], w, col)
	}
}

// circle draws a ring; dash/gap > 0 draw it dashed (lengths in virtual
// units along the circle).
func (c *canvas) circle(cx, cy, r, w float64, col rgb, dash, gap float64) {
	if r <= 0 {
		return
	}
	if dash > 0 && gap > 0 {
		per := dash + gap
		n := int(2 * math.Pi * r / per)
		if n < 1 {
			n = 1
		}
		step := 2 * math.Pi / float64(n)
		da := step * dash / per
		for i := 0; i < n; i++ {
			c.arc(cx, cy, r, float64(i)*step, float64(i)*step+da, w, col)
		}
		return
	}
	c.arc(cx, cy, r, 0, 2*math.Pi, w, col)
}

// arc draws a circle arc from a0 to a1 (radians, 0 = up, clockwise).
func (c *canvas) arc(cx, cy, r, a0, a1, w float64, col rgb) {
	// segments short enough that the chord error stays < 0.15 px
	rp := r * c.scale
	n := int(math.Ceil((a1 - a0) / (2 * math.Acos(math.Max(0, 1-0.15/math.Max(rp, 1))))))
	if n < 2 {
		n = 2
	}
	hw := c.half(w)
	step := (a1 - a0) / float64(n)
	px0, py0 := c.px(cx+r*math.Sin(a0), cy-r*math.Cos(a0))
	for i := 1; i <= n; i++ {
		a := a0 + step*float64(i)
		px1, py1 := c.px(cx+r*math.Sin(a), cy-r*math.Cos(a))
		c.seg(px0, py0, px1, py1, hw, col)
		px0, py0 = px1, py1
	}
}

// seg rasterises a capsule in pixel space: coverage from the distance of
// each pixel centre to the segment (1 px anti-aliasing ramp), plus a faint
// halo.
func (c *canvas) seg(ax, ay, bx, by, hw float64, col rgb) {
	b := c.img.Rect
	pad := hw + 1 + c.glow
	minX := int(math.Floor(math.Min(ax, bx) - pad))
	maxX := int(math.Ceil(math.Max(ax, bx) + pad))
	minY := int(math.Floor(math.Min(ay, by) - pad))
	maxY := int(math.Ceil(math.Max(ay, by) + pad))
	if minX < b.Min.X {
		minX = b.Min.X
	}
	if minY < b.Min.Y {
		minY = b.Min.Y
	}
	if maxX > b.Max.X {
		maxX = b.Max.X
	}
	if maxY > b.Max.Y {
		maxY = b.Max.Y
	}
	if minX >= maxX || minY >= maxY {
		return
	}
	dx, dy := bx-ax, by-ay
	l2 := dx*dx + dy*dy
	inv := 0.0
	if l2 > 1e-12 {
		inv = 1 / l2
	}
	pad2 := pad * pad
	pix, stride := c.img.Pix, c.img.Stride
	for y := minY; y < maxY; y++ {
		fy := float64(y) + 0.5 - ay
		row := (y-b.Min.Y)*stride - b.Min.X*4
		for x := minX; x < maxX; x++ {
			fx := float64(x) + 0.5 - ax
			t := (fx*dx + fy*dy) * inv
			if t < 0 {
				t = 0
			} else if t > 1 {
				t = 1
			}
			ex, ey := fx-t*dx, fy-t*dy
			d2 := ex*ex + ey*ey
			if d2 >= pad2 {
				continue
			}
			d := math.Sqrt(d2)
			cov := hw + 0.5 - d
			if cov >= 1 {
				cov = 1
			} else {
				if cov < 0 {
					cov = 0
				}
				if c.glow > 0 {
					if g := c.glowLevel * (1 - (d-hw)/c.glow); g > cov {
						cov = g
					}
				}
				if cov <= 0 {
					continue
				}
			}
			i := row + x*4
			for k := 0; k < 3; k++ {
				v := uint8(col[k]*cov + 0.5)
				if v > pix[i+k] {
					pix[i+k] = v
				}
			}
		}
	}
}
