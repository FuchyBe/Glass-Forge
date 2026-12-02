package tiffx

import "errors"

// lzwDecode decodes one TIFF LZW stream (MSB-first, "early change": the code
// width grows one code before the table is full) into dst. It returns the
// number of bytes written; decoding stops when dst is full, at EOI, or when
// src is exhausted. compress/lzw of the standard library cannot do this.
//
// A decoder holds its tables so one can be reused for many strips.
type lzwState struct {
	prefix [4096]uint16
	suffix [4096]byte
	first  [4096]byte
	length [4096]uint16
}

var errLZW = errors.New("tiffx: corrupt LZW data")

func newLZW() *lzwState {
	s := new(lzwState)
	for i := 0; i < 256; i++ {
		s.suffix[i] = byte(i)
		s.first[i] = byte(i)
		s.length[i] = 1
	}
	return s
}

func (s *lzwState) decode(src, dst []byte) (int, error) {
	const (
		clearCode = 256
		eoiCode   = 257
	)
	var (
		next  = 258
		width = uint(9)
		old   = -1
		acc   uint32
		nacc  uint
		pos   int
		si    int
	)
	for pos < len(dst) {
		for nacc < width {
			if si >= len(src) {
				return pos, nil // ran out of input: treat as end
			}
			acc = acc<<8 | uint32(src[si])
			si++
			nacc += 8
		}
		code := int(acc>>(nacc-width)) & (1<<width - 1)
		nacc -= width

		if code == eoiCode {
			break
		}
		if code == clearCode {
			next, width, old = 258, 9, -1
			continue
		}
		if old < 0 {
			if code >= 256 {
				return pos, errLZW
			}
			dst[pos] = byte(code)
			pos++
			old = code
			continue
		}
		var fc byte
		switch {
		case code < next:
			fc = s.first[code]
		case code == next:
			fc = s.first[old]
		default:
			return pos, errLZW
		}
		if next < 4096 {
			s.prefix[next] = uint16(old)
			s.suffix[next] = fc
			s.first[next] = s.first[old]
			s.length[next] = s.length[old] + 1
			next++
			if next == 1<<width-1 && width < 12 {
				width++
			}
		} else if code >= next {
			return pos, errLZW
		}
		// emit string(code)
		n := int(s.length[code])
		if pos+n <= len(dst) {
			p := pos + n - 1
			c := code
			for {
				dst[p] = s.suffix[c]
				if s.length[c] == 1 {
					break
				}
				c = int(s.prefix[c])
				p--
			}
			pos += n
		} else {
			// last string overflows the expected size: keep what fits
			var tmp [4096]byte
			p := n - 1
			c := code
			for {
				tmp[p] = s.suffix[c]
				if s.length[c] == 1 {
					break
				}
				c = int(s.prefix[c])
				p--
			}
			pos += copy(dst[pos:], tmp[:n])
		}
		old = code
	}
	return pos, nil
}

// packBitsDecode decodes PackBits (compression 32773) into dst.
func packBitsDecode(src, dst []byte) (int, error) {
	pos, i := 0, 0
	for i < len(src) && pos < len(dst) {
		n := int(int8(src[i]))
		i++
		switch {
		case n >= 0:
			c := n + 1
			if i+c > len(src) {
				c = len(src) - i
			}
			if c > len(dst)-pos {
				c = len(dst) - pos
			}
			copy(dst[pos:], src[i:i+c])
			pos += c
			i += n + 1
		case n != -128:
			if i >= len(src) {
				return pos, errors.New("tiffx: corrupt PackBits data")
			}
			c := 1 - n
			if c > len(dst)-pos {
				c = len(dst) - pos
			}
			b := src[i]
			i++
			for k := 0; k < c; k++ {
				dst[pos+k] = b
			}
			pos += c
		}
	}
	return pos, nil
}
