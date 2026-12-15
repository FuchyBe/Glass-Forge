// Package ledout drives the LED outputs of a cockpit: Arduino boards
// running the Glass Forge LED firmware (firmware/glassforge-led), found by
// their HELLO on the serial ports, and given 20 times a second the bitmap
// of their outputs (FRAME).
//
// Protocol: docs/led-protocol.md. Rules (tester promise):
//   - a port that cannot be opened (another program has it) is skipped and
//     reported "in use";
//   - a port that does not answer HELLO is closed at once and never sent
//     anything else;
//   - nothing is opened while the "outputs" module is off.
package ledout

import (
	"encoding/binary"
	"errors"
	"fmt"
)

// Framing.
const (
	SOF = 0x7E

	THello  = 0x01
	TConfig = 0x02
	TFrame  = 0x03
	TTest   = 0x04
	TPing   = 0x05
	TNewID  = 0x06
	TReply  = 0x80 // reply = request | TReply
	TError  = 0x8E

	ProtoVersion = 1
	// MaxPayload is the longest payload (one length byte).
	MaxPayload = 255
	// TestAllOn / TestAllOff are the TEST indexes for every output.
	TestAllOn  = 0xFFFF
	TestAllOff = 0xFFFE
	// MaxChain is the number of MAX7219 the firmware drives (64 LEDs each).
	MaxChain = 4
	// MaxLEDs is the number of LEDs of one MAX7219.
	MaxLEDs = 64
)

// Board kinds (HELLO byte 5).
const (
	KindUno      = 1 // ATmega328P: Uno, Nano
	KindMega     = 2 // ATmega2560
	KindProMicro = 3 // ATmega32U4: Pro Micro 5 V, Leonardo
)

// KindName is the id of a board kind ("uno", "mega2560", "promicro"), as
// used for the firmware file and in the profile.
func KindName(k int) string {
	switch k {
	case KindUno:
		return "uno"
	case KindMega:
		return "mega2560"
	case KindProMicro:
		return "promicro"
	}
	return fmt.Sprintf("kind%d", k)
}

// KindLabel is the board name shown to the user.
func KindLabel(name string) string {
	switch name {
	case "uno":
		return "Arduino Uno / Nano"
	case "nano-old":
		return "Arduino Nano (old bootloader)"
	case "mega2560":
		return "Arduino Mega 2560"
	case "promicro":
		return "Pro Micro 5 V / Leonardo"
	}
	return name
}

// CRC8 is the CRC-8 of the protocol (polynomial 0x07, initial value 0).
func CRC8(crc byte, data ...byte) byte {
	for _, b := range data {
		crc ^= b
		for i := 0; i < 8; i++ {
			if crc&0x80 != 0 {
				crc = crc<<1 ^ 0x07
			} else {
				crc <<= 1
			}
		}
	}
	return crc
}

// Encode frames one message.
func Encode(typ byte, payload []byte) ([]byte, error) {
	if len(payload) > MaxPayload {
		return nil, fmt.Errorf("payload of %d bytes (max %d)", len(payload), MaxPayload)
	}
	out := make([]byte, 0, len(payload)+4)
	out = append(out, SOF, typ, byte(len(payload)))
	out = append(out, payload...)
	return append(out, CRC8(0, out[1:]...)), nil
}

// Msg is one received message.
type Msg struct {
	Type    byte
	Payload []byte
}

// Decoder rebuilds messages from a byte stream: noise before SOF is
// skipped, an unknown type ends the message at once, and when a CRC is
// wrong the bytes after that false start are searched again (a SOF byte
// inside a payload does not hide the next messages). BadCRC counts the
// dropped messages.
type Decoder struct {
	raw    []byte // bytes of the message being received, from SOF
	BadCRC int
}

// KnownType reports whether typ is a message of the protocol.
func KnownType(typ byte) bool {
	t := typ &^ TReply
	return (t >= THello && t <= TNewID) || typ == TError
}

// Feed adds bytes and returns the complete messages.
func (d *Decoder) Feed(data []byte) []Msg {
	var out []Msg
	for _, b := range data {
		out = d.feed(b, out)
	}
	return out
}

func (d *Decoder) feed(b byte, out []Msg) []Msg {
	if len(d.raw) == 0 {
		if b == SOF {
			d.raw = append(d.raw, b)
		}
		return out
	}
	d.raw = append(d.raw, b)
	if len(d.raw) == 2 && !KnownType(b) {
		return d.resync(out)
	}
	if len(d.raw) < 3 || len(d.raw) < 4+int(d.raw[2]) {
		return out
	}
	if CRC8(0, d.raw[1:len(d.raw)-1]...) != b {
		d.BadCRC++
		return d.resync(out)
	}
	out = append(out, Msg{Type: d.raw[1], Payload: append([]byte(nil), d.raw[3:len(d.raw)-1]...)})
	d.raw = d.raw[:0]
	return out
}

// resync drops the SOF of a false start and searches the bytes after it.
func (d *Decoder) resync(out []Msg) []Msg {
	rest := append([]byte(nil), d.raw[1:]...)
	d.raw = d.raw[:0]
	for _, c := range rest {
		out = d.feed(c, out)
	}
	return out
}

// Reset drops a half-received message.
func (d *Decoder) Reset() { d.raw = d.raw[:0] }

// Hello is what a board says about itself.
type Hello struct {
	Proto      int    `json:"proto"`
	Kind       int    `json:"kind"`
	Board      string `json:"board"` // KindName
	Firmware   string `json:"firmware"`
	Caps       byte   `json:"caps"`
	DigitalPin int    `json:"digitalPins"` // NUM_DIGITAL_PINS
	MaxDirect  int    `json:"maxDirect"`
	MaxChain   int    `json:"maxChain"`
	Serial     string `json:"serial"` // 16 hex digits, kept in the board's EEPROM
	Outputs    int    `json:"outputs"`
}

// Capabilities.
const (
	CapDirect    = 0x01
	CapMAX7219   = 0x02
	CapActiveLow = 0x04
	CapNewID     = 0x08
)

var errNotHello = errors.New("not a Glass Forge LED board")

// ParseHello reads a HELLO reply payload.
func ParseHello(p []byte) (Hello, error) {
	if len(p) < 23 || string(p[:4]) != "GFLD" {
		return Hello{}, errNotHello
	}
	h := Hello{
		Proto:      int(p[4]),
		Kind:       int(p[5]),
		Firmware:   fmt.Sprintf("%d.%d.%d", p[6], p[7], p[8]),
		Caps:       p[9],
		DigitalPin: int(p[10]),
		MaxDirect:  int(p[11]),
		MaxChain:   int(p[12]),
		Serial:     fmt.Sprintf("%X", p[13:21]),
		Outputs:    int(binary.LittleEndian.Uint16(p[21:23])),
	}
	h.Board = KindName(h.Kind)
	return h, nil
}

// EncodeHello is the reverse of ParseHello (fake boards, tests).
func EncodeHello(h Hello, serial [8]byte, fw [3]byte) []byte {
	p := []byte{'G', 'F', 'L', 'D', byte(h.Proto), byte(h.Kind), fw[0], fw[1], fw[2], h.Caps, byte(h.DigitalPin), byte(h.MaxDirect), byte(h.MaxChain)}
	p = append(p, serial[:]...)
	return binary.LittleEndian.AppendUint16(p, uint16(h.Outputs))
}

// Pin is one direct output.
type Pin struct {
	Pin int  `json:"pin"`
	Low bool `json:"low,omitempty"` // active low (LED to +5 V, or a driver that inverts)
}

// Config is the wiring of a board: direct pins (outputs 0…len-1) then a
// chain of MAX7219 (output len + 64×device + 8×digit + segment).
type Config struct {
	Direct    []Pin `json:"direct"`
	MaxCount  int   `json:"maxCount"` // 0..4
	MaxDIN    int   `json:"maxDin"`
	MaxCLK    int   `json:"maxClk"`
	MaxCS     int   `json:"maxCs"`
	Intensity int   `json:"intensity"` // 0..15
}

// Outputs is the number of outputs of the configuration.
func (c Config) Outputs() int { return len(c.Direct) + MaxLEDs*c.MaxCount }

// Check validates the configuration against a board: pins exist, are not
// the serial pins 0/1 of an Uno / Mega, are not used twice.
func (c Config) Check(h Hello) error {
	if h.MaxDirect > 0 && len(c.Direct) > h.MaxDirect {
		return fmt.Errorf("%d direct pins: this board drives %d at most", len(c.Direct), h.MaxDirect)
	}
	if c.MaxCount < 0 || c.MaxCount > MaxChain || (h.MaxChain > 0 && c.MaxCount > h.MaxChain) {
		return fmt.Errorf("%d MAX7219: 0 to %d", c.MaxCount, MaxChain)
	}
	if c.Intensity < 0 || c.Intensity > 15 {
		return fmt.Errorf("MAX7219 brightness %d: 0 to 15", c.Intensity)
	}
	used := map[int]string{}
	pins := make([][2]any, 0, len(c.Direct)+3)
	for _, p := range c.Direct {
		pins = append(pins, [2]any{p.Pin, "output"})
	}
	if c.MaxCount > 0 {
		pins = append(pins, [2]any{c.MaxDIN, "MAX7219 DIN"}, [2]any{c.MaxCLK, "MAX7219 CLK"}, [2]any{c.MaxCS, "MAX7219 CS"})
	}
	for _, pp := range pins {
		p, what := pp[0].(int), pp[1].(string)
		if p < 0 || (h.DigitalPin > 0 && p >= h.DigitalPin) || p > 255 {
			return fmt.Errorf("pin %d (%s) does not exist on this board", p, what)
		}
		if h.Kind != KindProMicro && (p == 0 || p == 1) {
			return fmt.Errorf("pin %d (%s) is the USB serial link of this board", p, what)
		}
		if u, ok := used[p]; ok {
			return fmt.Errorf("pin %d is used twice (%s and %s)", p, u, what)
		}
		used[p] = what
	}
	return nil
}

// Encode is the CONFIG payload.
func (c Config) Encode() []byte {
	p := []byte{byte(len(c.Direct))}
	for _, d := range c.Direct {
		f := byte(0)
		if d.Low {
			f = 1
		}
		p = append(p, byte(d.Pin), f)
	}
	return append(p, byte(c.MaxCount), byte(c.MaxDIN), byte(c.MaxCLK), byte(c.MaxCS), byte(c.Intensity))
}

// DecodeConfig is the reverse of Encode (fake boards).
func DecodeConfig(p []byte) (Config, error) {
	if len(p) < 6 {
		return Config{}, errors.New("short CONFIG")
	}
	n := int(p[0])
	if len(p) != 1+2*n+5 {
		return Config{}, errors.New("CONFIG length")
	}
	c := Config{}
	for i := 0; i < n; i++ {
		c.Direct = append(c.Direct, Pin{Pin: int(p[1+2*i]), Low: p[2+2*i]&1 != 0})
	}
	m := p[1+2*n:]
	c.MaxCount, c.MaxDIN, c.MaxCLK, c.MaxCS, c.Intensity = int(m[0]), int(m[1]), int(m[2]), int(m[3]), int(m[4])
	return c, nil
}

// Config ACK status.
const (
	StOK = iota
	StLength
	StBadPin
	StPinTwice
	StReservedPin
	StTooMany
)

// AckError explains a CONFIG_ACK status.
func AckError(st, pin byte) error {
	switch st {
	case StOK:
		return nil
	case StLength:
		return errors.New("the board refused the configuration (length)")
	case StBadPin:
		return fmt.Errorf("the board has no pin %d", pin)
	case StPinTwice:
		return fmt.Errorf("pin %d is used twice", pin)
	case StReservedPin:
		return fmt.Errorf("pin %d is the USB serial link of the board", pin)
	case StTooMany:
		return errors.New("too many outputs for this board")
	}
	return fmt.Errorf("the board refused the configuration (status %d)", st)
}

// Bitmap packs output states, output i = byte i/8, bit i%8 (LSB first).
func Bitmap(states []bool) []byte {
	b := make([]byte, (len(states)+7)/8)
	for i, on := range states {
		if on {
			b[i>>3] |= 1 << (i & 7)
		}
	}
	return b
}

// Unpack is the reverse of Bitmap for n outputs (missing bytes = off).
func Unpack(b []byte, n int) []bool {
	out := make([]bool, n)
	for i := range out {
		out[i] = i>>3 < len(b) && b[i>>3]&(1<<(i&7)) != 0
	}
	return out
}

// TestPayload is the TEST payload for output i (or TestAllOn / TestAllOff).
func TestPayload(i int) []byte {
	return binary.LittleEndian.AppendUint16(nil, uint16(i))
}

// Output names one output of a configuration for the user: "D7" (direct
// pin 7) or "MAX1 DIG3 SEG B" (first MAX7219, digit 3, segment B). The
// segments of a digit are DP, A, B, C, D, E, F, G (bit 7 to bit 0).
func (c Config) Output(i int) string {
	if i < 0 || i >= c.Outputs() {
		return fmt.Sprintf("#%d", i)
	}
	if i < len(c.Direct) {
		return fmt.Sprintf("D%d", c.Direct[i].Pin)
	}
	i -= len(c.Direct)
	d, r, s := i/MaxLEDs, (i/8)%8, i%8
	return fmt.Sprintf("MAX%d DIG%d SEG %s", d+1, r, Segments[s])
}

// Segments are the MAX7219 columns, col 0..7 = register bit 7..0.
var Segments = []string{"DP", "A", "B", "C", "D", "E", "F", "G"}
