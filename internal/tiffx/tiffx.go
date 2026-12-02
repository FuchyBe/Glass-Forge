// Package tiffx decodes the baseline TIFF files shipped with Falcon BMS
// (cockpit layouts): little- or big-endian, first IFD only, 8-bit grey /
// palette / RGB (extra samples ignored), strips or tiles, compression none,
// LZW (TIFF flavour) and PackBits, with horizontal-differencing predictor.
// The standard library has no TIFF decoder and its compress/lzw cannot read
// the TIFF "early change" flavour, hence this package. Standard library only.
package tiffx

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"io"
	"runtime"
	"sync"
)

// Header is the information read without decoding any pixel.
type Header struct {
	Width, Height int
	Compression   int
	Predictor     int
	Samples       int
	Tiled         bool
}

type info struct {
	Header
	bo          binary.ByteOrder
	photometric int
	rps         int // rows per strip
	tw, th      int
	offsets     []uint32
	counts      []uint32
	cmap        []uint16
	r           io.ReaderAt
}

// ReadHeader parses the first IFD of the file; cheap (a few reads).
func ReadHeader(r io.ReaderAt) (Header, error) {
	in, err := parse(r)
	if err != nil {
		return Header{}, err
	}
	return in.Header, nil
}

// Decode decodes a TIFF held in memory.
func Decode(data []byte) (image.Image, error) {
	return DecodeReaderAt(bytes.NewReader(data))
}

// DecodeReaderAt decodes a TIFF from r. The result is an opaque *image.RGBA.
func DecodeReaderAt(r io.ReaderAt) (image.Image, error) {
	in, err := parse(r)
	if err != nil {
		return nil, err
	}
	return in.decode()
}

func rd(r io.ReaderAt, off int64, n int) ([]byte, error) {
	b := make([]byte, n)
	m, err := r.ReadAt(b, off)
	if m == n {
		return b, nil
	}
	if err == nil || err == io.EOF {
		err = io.ErrUnexpectedEOF
	}
	return nil, err
}

func parse(r io.ReaderAt) (*info, error) {
	h, err := rd(r, 0, 8)
	if err != nil {
		return nil, fmt.Errorf("tiffx: header: %w", err)
	}
	in := &info{r: r}
	switch string(h[:2]) {
	case "II":
		in.bo = binary.LittleEndian
	case "MM":
		in.bo = binary.BigEndian
	default:
		return nil, errors.New("tiffx: not a TIFF (bad byte order mark)")
	}
	if in.bo.Uint16(h[2:]) != 42 {
		return nil, errors.New("tiffx: not a classic TIFF (BigTIFF is not supported)")
	}
	ifd := int64(in.bo.Uint32(h[4:]))
	nb, err := rd(r, ifd, 2)
	if err != nil {
		return nil, fmt.Errorf("tiffx: IFD: %w", err)
	}
	n := int(in.bo.Uint16(nb))
	ents, err := rd(r, ifd+2, n*12)
	if err != nil {
		return nil, fmt.Errorf("tiffx: IFD: %w", err)
	}
	vals := map[uint16][]uint32{}
	for i := 0; i < n; i++ {
		e := ents[i*12 : i*12+12]
		tag, typ, cnt := in.bo.Uint16(e), in.bo.Uint16(e[2:]), int(in.bo.Uint32(e[4:]))
		var sz int
		switch typ {
		case 1, 2, 6, 7:
			sz = 1
		case 3, 8:
			sz = 2
		case 4, 9, 11:
			sz = 4
		default:
			continue // rationals, doubles: not needed
		}
		if cnt < 0 || cnt > 1<<24 {
			continue
		}
		var raw []byte
		if sz*cnt <= 4 {
			raw = e[8 : 8+sz*cnt]
		} else {
			raw, err = rd(r, int64(in.bo.Uint32(e[8:])), sz*cnt)
			if err != nil {
				return nil, fmt.Errorf("tiffx: tag %d: %w", tag, err)
			}
		}
		v := make([]uint32, cnt)
		for k := range v {
			switch sz {
			case 1:
				v[k] = uint32(raw[k])
			case 2:
				v[k] = uint32(in.bo.Uint16(raw[k*2:]))
			case 4:
				v[k] = in.bo.Uint32(raw[k*4:])
			}
		}
		vals[tag] = v
	}
	one := func(tag uint16, def int) int {
		if v := vals[tag]; len(v) > 0 {
			return int(v[0])
		}
		return def
	}
	in.Width, in.Height = one(256, 0), one(257, 0)
	if in.Width <= 0 || in.Height <= 0 || in.Width*in.Height > 1<<29 {
		return nil, fmt.Errorf("tiffx: bad size %dx%d", in.Width, in.Height)
	}
	in.Compression = one(259, 1)
	in.photometric = one(262, 2)
	in.Samples = one(277, 1)
	in.Predictor = one(317, 1)
	bps := vals[258]
	if len(bps) == 0 {
		return nil, errors.New("tiffx: BitsPerSample missing")
	}
	for _, b := range bps {
		if b != 8 {
			return nil, fmt.Errorf("tiffx: only 8-bit samples are supported (got %d)", b)
		}
	}
	if one(284, 1) != 1 && in.Samples > 1 {
		return nil, errors.New("tiffx: planar (separate) configuration is not supported")
	}
	switch in.Compression {
	case 1, 5, 32773:
	default:
		return nil, fmt.Errorf("tiffx: unsupported compression %d", in.Compression)
	}
	if in.Predictor != 1 && in.Predictor != 2 {
		return nil, fmt.Errorf("tiffx: unsupported predictor %d", in.Predictor)
	}
	switch in.photometric {
	case 0, 1:
		if in.Samples < 1 {
			return nil, errors.New("tiffx: bad SamplesPerPixel")
		}
	case 2:
		if in.Samples < 3 {
			return nil, errors.New("tiffx: RGB needs at least 3 samples")
		}
	case 3:
		if in.Samples != 1 {
			return nil, errors.New("tiffx: palette needs 1 sample")
		}
		cm := vals[320]
		if len(cm) != 3*256 {
			return nil, errors.New("tiffx: bad ColorMap")
		}
		in.cmap = make([]uint16, len(cm))
		for i, v := range cm {
			in.cmap[i] = uint16(v)
		}
	default:
		return nil, fmt.Errorf("tiffx: unsupported PhotometricInterpretation %d", in.photometric)
	}
	if t := vals[322]; len(t) > 0 {
		in.Tiled = true
		in.tw, in.th = one(322, 0), one(323, 0)
		if in.tw <= 0 || in.th <= 0 {
			return nil, errors.New("tiffx: bad tile size")
		}
		in.offsets, in.counts = vals[324], vals[325]
	} else {
		in.rps = one(278, in.Height)
		if in.rps <= 0 || in.rps > in.Height {
			in.rps = in.Height
		}
		in.offsets, in.counts = vals[273], vals[279]
	}
	if len(in.offsets) == 0 {
		return nil, errors.New("tiffx: no strip/tile offsets")
	}
	if len(in.counts) != len(in.offsets) {
		if len(in.offsets) == 1 && in.Compression == 1 {
			in.counts = []uint32{0} // unknown: read the expected size
		} else {
			return nil, errors.New("tiffx: strip byte counts missing")
		}
	}
	return in, nil
}

func (in *info) decode() (image.Image, error) {
	w, h, spp := in.Width, in.Height, in.Samples
	img := image.NewRGBA(image.Rect(0, 0, w, h))

	uw, uh := w, in.rps // unit (strip or tile) data geometry
	var nx, ny int
	if in.Tiled {
		uw, uh = in.tw, in.th
		nx, ny = (w+uw-1)/uw, (h+uh-1)/uh
	} else {
		nx, ny = 1, (h+uh-1)/uh
	}
	if len(in.offsets) < nx*ny {
		return nil, fmt.Errorf("tiffx: %d strips/tiles, need %d", len(in.offsets), nx*ny)
	}
	jobs := make(chan int, nx*ny)
	for i := 0; i < nx*ny; i++ {
		jobs <- i
	}
	close(jobs)

	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		ferr error
	)
	workers := runtime.GOMAXPROCS(0)
	if workers > nx*ny {
		workers = nx * ny
	}
	for k := 0; k < workers; k++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var lz *lzwState
			if in.Compression == 5 {
				lz = newLZW()
			}
			var raw, buf []byte
			for j := range jobs {
				mu.Lock()
				bad := ferr != nil
				mu.Unlock()
				if bad {
					return
				}
				tx, ty := j%nx, j/nx
				x0, y0 := tx*uw, ty*uh
				rows := uh
				if !in.Tiled && y0+rows > h {
					rows = h - y0 // last strip is shorter
				}
				stride := uw * spp
				need := rows * stride
				if cap(buf) < need {
					buf = make([]byte, need)
				}
				buf = buf[:need]
				var err error
				raw, err = in.unit(j, raw, buf, lz)
				if err != nil {
					mu.Lock()
					if ferr == nil {
						ferr = fmt.Errorf("tiffx: strip/tile %d: %w", j, err)
					}
					mu.Unlock()
					return
				}
				if in.Predictor == 2 {
					for r := 0; r < rows; r++ {
						row := buf[r*stride : (r+1)*stride]
						for i := spp; i < len(row); i++ {
							row[i] += row[i-spp]
						}
					}
				}
				in.paint(img, buf, x0, y0, uw, rows)
			}
		}()
	}
	wg.Wait()
	if ferr != nil {
		return nil, ferr
	}
	return img, nil
}

// unit reads and decompresses strip/tile j into buf (len(buf) = expected size).
func (in *info) unit(j int, raw, buf []byte, lz *lzwState) ([]byte, error) {
	need := len(buf)
	cnt := int(in.counts[j])
	if in.Compression == 1 && (cnt == 0 || cnt > need) {
		cnt = need
	}
	if cnt == 0 {
		return raw, errors.New("empty strip")
	}
	if cap(raw) < cnt {
		raw = make([]byte, cnt)
	}
	raw = raw[:cnt]
	if n, err := in.r.ReadAt(raw, int64(in.offsets[j])); n < cnt {
		if err == nil || err == io.EOF {
			err = io.ErrUnexpectedEOF
		}
		return raw, err
	}
	var n int
	var err error
	switch in.Compression {
	case 1:
		n = copy(buf, raw)
	case 5:
		n, err = lz.decode(raw, buf)
	case 32773:
		n, err = packBitsDecode(raw, buf)
	}
	if err != nil {
		return raw, err
	}
	if n < need {
		return raw, fmt.Errorf("short data (%d of %d bytes)", n, need)
	}
	return raw, nil
}

// paint converts decoded samples (unit of width uw, `rows` rows, origin
// x0,y0) to RGBA, clipping to the image.
func (in *info) paint(img *image.RGBA, buf []byte, x0, y0, uw, rows int) {
	spp, w, h := in.Samples, in.Width, in.Height
	cw := uw
	if x0+cw > w {
		cw = w - x0
	}
	if y0+rows > h {
		rows = h - y0
	}
	for r := 0; r < rows; r++ {
		src := buf[r*uw*spp:]
		dst := img.Pix[(y0+r)*img.Stride+x0*4:]
		switch {
		case in.photometric == 2:
			for x := 0; x < cw; x++ {
				s, d := src[x*spp:x*spp+3], dst[x*4:x*4+4]
				d[0], d[1], d[2], d[3] = s[0], s[1], s[2], 255
			}
		case in.photometric == 3:
			for x := 0; x < cw; x++ {
				i, d := int(src[x*spp]), dst[x*4:x*4+4]
				d[0], d[1], d[2], d[3] = byte(in.cmap[i]>>8), byte(in.cmap[256+i]>>8), byte(in.cmap[512+i]>>8), 255
			}
		default: // grey; photometric 0 = white is zero
			inv := in.photometric == 0
			for x := 0; x < cw; x++ {
				v := src[x*spp]
				if inv {
					v = 255 - v
				}
				d := dst[x*4 : x*4+4]
				d[0], d[1], d[2], d[3] = v, v, v, 255
			}
		}
	}
}
