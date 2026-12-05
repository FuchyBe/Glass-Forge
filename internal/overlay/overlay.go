// Package overlay shows a picture (the RWR scope, an instrument…) in a
// borderless window of its own on the cockpit monitors. The window never
// takes the focus: Falcon BMS keeps the keyboard and the mouse at all times.
//
// Rectangles are virtual-desktop pixels; call EnableDPI early in main so
// that Windows does not scale them. Outside Windows, New returns an error and
// Monitors returns nil.
package overlay

import "image"

// Monitor is one display of the virtual desktop.
type Monitor struct {
	Name    string          // \\.\DISPLAY1…
	Rect    image.Rectangle // whole monitor, virtual-desktop pixels
	Work    image.Rectangle // without the taskbar
	Primary bool
}

// fit returns a usable window rectangle: at least 1 × 1 pixel.
func fit(r image.Rectangle) image.Rectangle {
	r = r.Canon()
	if r.Dx() < 1 {
		r.Max.X = r.Min.X + 1
	}
	if r.Dy() < 1 {
		r.Max.Y = r.Min.Y + 1
	}
	return r
}

// scaleBGRA writes src into dst, a top-down 32-bit BGRA bitmap of dw × dh
// pixels (len(dst) >= dw*dh*4), as a GDI DIB section expects it. Each
// destination pixel is the average of the source pixels it covers (box
// filter): when shrinking every source pixel counts, when enlarging it is a
// nearest-neighbour copy. Alpha is kept but GDI ignores it.
func scaleBGRA(dst []byte, dw, dh int, src *image.RGBA) {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if dw <= 0 || dh <= 0 {
		return
	}
	if sw <= 0 || sh <= 0 {
		clear(dst[:dw*dh*4])
		return
	}
	if sw == dw && sh == dh {
		for y := 0; y < dh; y++ {
			s := src.Pix[src.PixOffset(b.Min.X, b.Min.Y+y):]
			d := dst[y*dw*4 : (y+1)*dw*4]
			for i := 0; i < len(d); i += 4 {
				d[i], d[i+1], d[i+2], d[i+3] = s[i+2], s[i+1], s[i], s[i+3]
			}
		}
		return
	}
	for dy := 0; dy < dh; dy++ {
		y0, y1 := span(dy, dh, sh)
		for dx := 0; dx < dw; dx++ {
			x0, x1 := span(dx, dw, sw)
			var r, g, bl, a, n uint32
			for y := y0; y < y1; y++ {
				s := src.Pix[src.PixOffset(b.Min.X+x0, b.Min.Y+y):]
				for x := 0; x < (x1-x0)*4; x += 4 {
					r += uint32(s[x])
					g += uint32(s[x+1])
					bl += uint32(s[x+2])
					a += uint32(s[x+3])
				}
				n += uint32(x1 - x0)
			}
			d := dst[(dy*dw+dx)*4:]
			h := n / 2 // round to nearest
			d[0], d[1], d[2], d[3] = byte((bl+h)/n), byte((g+h)/n), byte((r+h)/n), byte((a+h)/n)
		}
	}
}

// span gives the source pixels [s0, s1) covered by destination pixel i of n,
// for a source of m pixels: never empty.
func span(i, n, m int) (int, int) {
	s0 := i * m / n
	s1 := (i + 1) * m / n
	if s1 <= s0 {
		s1 = s0 + 1
	}
	if s1 > m {
		s1 = m
	}
	return s0, s1
}
