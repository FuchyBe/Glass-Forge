package gauges

// Stroke font: adapted from internal/rwr (same 4 x 6 glyph grid, y down,
// polylines separated by ";"), extended with 'x' (lower case multiply sign),
// the degree sign and a few punctuation marks. Strokes are drawn with round
// caps and joins.

import (
	"strconv"
	"strings"
	"unicode"
)

const (
	glyphW   = 4.0
	glyphH   = 6.0
	glyphAdv = 6.0 // advance, grid units
)

var glyphSrc = map[rune]string{
	'0': "1,0 3,0 4,1 4,5 3,6 1,6 0,5 0,1 1,0",
	'1': "1,1 2,0 2,6; 1,6 3,6",
	'2': "0,1 1,0 3,0 4,1 4,2 0,6 4,6",
	'3': "0,1 1,0 3,0 4,1 4,2 3,3 1.5,3; 3,3 4,4 4,5 3,6 1,6 0,5",
	'4': "3,6 3,0 0,4 4,4",
	'5': "4,0 0,0 0,3 3,3 4,4 4,5 3,6 0,6",
	'6': "3.5,0 1,0 0,1 0,5 1,6 3,6 4,5 4,4 3,3 0,3",
	'7': "0,0 4,0 1.5,6",
	'8': "1,0 3,0 4,1 4,2 3,3 1,3 0,2 0,1 1,0; 1,3 0,4 0,5 1,6 3,6 4,5 4,4 3,3",
	'9': "4,3 1,3 0,2 0,1 1,0 3,0 4,1 4,5 3,6 0.5,6",
	'A': "0,6 2,0 4,6; 0.7,4 3.3,4",
	'B': "0,3 0,0 3,0 4,1 4,2 3,3 0,3 0,6 3,6 4,5 4,4 3,3",
	'C': "4,1 3,0 1,0 0,1 0,5 1,6 3,6 4,5",
	'D': "0,0 0,6 2.5,6 4,4.5 4,1.5 2.5,0 0,0",
	'E': "4,0 0,0 0,6 4,6; 0,3 3,3",
	'F': "4,0 0,0 0,6; 0,3 3,3",
	'G': "4,1 3,0 1,0 0,1 0,5 1,6 3,6 4,5 4,3 2,3",
	'H': "0,0 0,6; 4,0 4,6; 0,3 4,3",
	'I': "1,0 3,0; 2,0 2,6; 1,6 3,6",
	'J': "4,0 4,5 3,6 1,6 0,5",
	'K': "0,0 0,6; 4,0 0,4; 1.5,2.5 4,6",
	'L': "0,0 0,6 4,6",
	'M': "0,6 0,0 2,3 4,0 4,6",
	'N': "0,6 0,0 4,6 4,0",
	'O': "1,0 3,0 4,1 4,5 3,6 1,6 0,5 0,1 1,0",
	'P': "0,6 0,0 3,0 4,1 4,2 3,3 0,3",
	'Q': "1,0 3,0 4,1 4,5 3,6 1,6 0,5 0,1 1,0; 2.5,4.5 4,6",
	'R': "0,6 0,0 3,0 4,1 4,2 3,3 0,3; 2,3 4,6",
	'S': "4,1 3,0 1,0 0,1 0,2 1,3 3,3 4,4 4,5 3,6 1,6 0,5",
	'T': "0,0 4,0; 2,0 2,6",
	'U': "0,0 0,5 1,6 3,6 4,5 4,0",
	'V': "0,0 2,6 4,0",
	'W': "0,0 1,6 2,3 3,6 4,0",
	'X': "0,0 4,6; 4,0 0,6",
	'Y': "0,0 2,3 4,0; 2,3 2,6",
	'Z': "0,0 4,0 0,6 4,6",
	'.': "2,5.7 2,6",
	'|': "2,-0.3 2,6.3",
	'-': "0.5,3 3.5,3",
	'+': "0.5,3 3.5,3; 2,1.5 2,4.5",
	'/': "0,6 4,0",
	'^': "0,2.5 2,0 4,2.5",
	'?': "0,1 1,0 3,0 4,1 4,2 2,3.5 2,4.5; 2,5.7 2,6",
	' ': "",
	'x': "0.3,2.5 3.7,6; 3.7,2.5 0.3,6",
	'°': "1,0 2,0 2.8,0.7 2.8,1.5 2,2.2 1,2.2 0.2,1.5 0.2,0.7 1,0",
	'%': "0.3,0 1.3,0 1.6,0.4 1.6,1.4 1.3,1.8 0.3,1.8 0,1.4 0,0.4 0.3,0; 0,6 4,0; 2.7,4.2 3.7,4.2 4,4.6 4,5.6 3.7,6 2.7,6 2.4,5.6 2.4,4.6 2.7,4.2",
	':': "2,1.8 2,2.1; 2,4.1 2,4.4",
}

var glyphs = parseGlyphs()

func parseGlyphs() map[rune][][]float64 {
	m := make(map[rune][][]float64, len(glyphSrc))
	for r, src := range glyphSrc {
		var g [][]float64
		for _, pl := range strings.Split(src, ";") {
			var pts []float64
			for _, p := range strings.Fields(pl) {
				xy := strings.SplitN(p, ",", 2)
				x, _ := strconv.ParseFloat(xy[0], 64)
				y, _ := strconv.ParseFloat(xy[1], 64)
				pts = append(pts, x, y)
			}
			if len(pts) >= 4 {
				g = append(g, pts)
			}
		}
		m[r] = g
	}
	return m
}

type align int

const (
	alignC align = iota // centred on x
	alignL              // x is the left edge
	alignR              // x is the right edge
)

// textWidth is the width in virtual units of s at cap height h.
func textWidth(s string, h float64) float64 {
	n := len([]rune(s))
	if n == 0 {
		return 0
	}
	return (float64(n)*glyphAdv - (glyphAdv - glyphW)) * h / glyphH
}

// text draws s centred on (x, y), cap height h; stroke width is h * 0.14.
func (c *canvas) text(s string, x, y, h float64, col rgb) { c.textA(s, x, y, h, alignC, col) }

// textA draws s with the given horizontal alignment; y is the vertical
// centre. Lower case is drawn as upper case except 'x'; unknown characters
// as "?".
func (c *canvas) textA(s string, x, y, h float64, al align, col rgb) {
	rs := []rune(s)
	if len(rs) == 0 {
		return
	}
	k := h / glyphH
	w := h * 0.14
	switch al {
	case alignC:
		x -= textWidth(s, h) / 2
	case alignR:
		x -= textWidth(s, h)
	}
	y0 := y - h/2
	buf := make([]float64, 0, 32)
	for i, r := range rs {
		if r != 'x' {
			r = unicode.ToUpper(r)
		}
		g, ok := glyphs[r]
		if !ok {
			g = glyphs['?']
		}
		gx := x + float64(i)*glyphAdv*k
		for _, pl := range g {
			buf = buf[:0]
			for j := 0; j+1 < len(pl); j += 2 {
				buf = append(buf, gx+pl[j]*k, y0+pl[j+1]*k)
			}
			c.qStroke(buf, false, w, true)
		}
	}
	c.flush(col)
}
