// Package avrflash writes the Glass Forge LED firmware into an Arduino
// through its bootloader, the way the Arduino IDE (avrdude) does:
//   - STK500v1 (Optiboot: Uno, Nano; old Nano bootloader at 57600 baud),
//   - STK500v2 (Mega 2560),
//   - AVR109 (Caterina: Pro Micro, Leonardo), after the 1200-baud touch.
//
// Every page is read back and compared after the write. Only run when the
// user clicks Flash on the Outputs page: the sketch that was on the board
// is replaced.
package avrflash

import (
	"bufio"
	"bytes"
	"encoding/hex"
	"fmt"
	"strings"
)

// ParseHex reads an Intel HEX file into a flash image starting at address
// 0 (gaps filled with 0xFF, the erased value).
func ParseHex(b []byte) ([]byte, error) {
	var img []byte
	var base uint32
	sc := bufio.NewScanner(bytes.NewReader(b))
	line := 0
	eof := false
	for sc.Scan() {
		line++
		s := strings.TrimSpace(sc.Text())
		if s == "" {
			continue
		}
		if s[0] != ':' {
			return nil, fmt.Errorf("hex line %d: no ':'", line)
		}
		raw, err := hex.DecodeString(s[1:])
		if err != nil || len(raw) < 5 {
			return nil, fmt.Errorf("hex line %d: %v", line, err)
		}
		n := int(raw[0])
		if len(raw) != n+5 {
			return nil, fmt.Errorf("hex line %d: length", line)
		}
		var sum byte
		for _, c := range raw {
			sum += c
		}
		if sum != 0 {
			return nil, fmt.Errorf("hex line %d: checksum", line)
		}
		addr := uint32(raw[1])<<8 | uint32(raw[2])
		data := raw[4 : 4+n]
		switch raw[3] {
		case 0x00:
			a := base + addr
			if a+uint32(n) > 1<<20 {
				return nil, fmt.Errorf("hex line %d: address %#x too high", line, a)
			}
			for uint32(len(img)) < a+uint32(n) {
				img = append(img, 0xFF)
			}
			copy(img[a:], data)
		case 0x01:
			eof = true
		case 0x02:
			if n != 2 {
				return nil, fmt.Errorf("hex line %d: segment", line)
			}
			base = (uint32(data[0])<<8 | uint32(data[1])) << 4
		case 0x04:
			if n != 2 {
				return nil, fmt.Errorf("hex line %d: linear address", line)
			}
			base = (uint32(data[0])<<8 | uint32(data[1])) << 16
		case 0x03, 0x05: // start address: not used by AVR bootloaders
		default:
			return nil, fmt.Errorf("hex line %d: record type %d", line, raw[3])
		}
		if eof {
			break
		}
	}
	if !eof {
		return nil, fmt.Errorf("hex file has no end record")
	}
	if len(img) == 0 {
		return nil, fmt.Errorf("hex file is empty")
	}
	return img, nil
}

// pad rounds the image up to whole pages.
func pad(img []byte, page int) []byte {
	out := append([]byte(nil), img...)
	for len(out)%page != 0 {
		out = append(out, 0xFF)
	}
	return out
}
