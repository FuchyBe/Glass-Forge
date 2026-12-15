package avrflash

import (
	"bytes"
	"errors"
	"fmt"
	"time"

	"glassforge/internal/serialport"
)

// Target is a board kind and how to reach its bootloader.
type Target struct {
	Kind      string // "uno", "nano-old", "mega2560", "promicro"
	Protocol  string // "stk500v1", "stk500v2", "avr109"
	Baud      int
	PageSize  int
	MaxSize   int     // flash available to the sketch (below the bootloader)
	Signature [3]byte // device signature
}

// Targets lists the supported boards.
var Targets = map[string]Target{
	"uno":      {"uno", "stk500v1", 115200, 128, 32256, [3]byte{0x1E, 0x95, 0x0F}},
	"nano-old": {"nano-old", "stk500v1", 57600, 128, 30720, [3]byte{0x1E, 0x95, 0x0F}},
	"mega2560": {"mega2560", "stk500v2", 115200, 256, 253952, [3]byte{0x1E, 0x98, 0x01}},
	"promicro": {"promicro", "avr109", 57600, 128, 28672, [3]byte{0x1E, 0x95, 0x87}},
}

// Progress is told what happens: phase "reset", "write", "verify", "done",
// with done / total bytes.
type Progress func(phase string, done, total int)

// Options of a flash (tests shorten the waits).
type Options struct {
	// BootWait: how long the AVR109 bootloader port may take to appear.
	BootWait time.Duration
	// ResetPause: DTR pulse and the wait for the bootloader after it.
	ResetPause time.Duration
	// Tries: sync attempts.
	Tries int
}

// DefaultOptions are the real-board waits.
var DefaultOptions = Options{BootWait: 8 * time.Second, ResetPause: 100 * time.Millisecond, Tries: 10}

// Flash writes hexFile to the board on port, then reads it back. The port
// must not be open elsewhere (Glass Forge releases it first). For a Pro
// Micro the bootloader may come up on another COM port: the port it used
// is returned (empty when unchanged).
func Flash(prov serialport.Provider, port string, kind string, hexFile []byte, opt Options, prog Progress) (string, error) {
	t, ok := Targets[kind]
	if !ok {
		return "", fmt.Errorf("unknown board %q", kind)
	}
	if prog == nil {
		prog = func(string, int, int) {}
	}
	img, err := ParseHex(hexFile)
	if err != nil {
		return "", err
	}
	if len(img) > t.MaxSize {
		return "", fmt.Errorf("firmware of %d bytes: the board takes %d", len(img), t.MaxSize)
	}
	img = pad(img, t.PageSize)
	prog("reset", 0, len(img))
	switch t.Protocol {
	case "stk500v1":
		p, err := openReset(prov, port, t.Baud, opt)
		if err != nil {
			return "", err
		}
		defer p.Close()
		return "", (&stk500v1{p: p, t: t, opt: opt}).run(img, prog)
	case "stk500v2":
		p, err := openReset(prov, port, t.Baud, opt)
		if err != nil {
			return "", err
		}
		defer p.Close()
		return "", (&stk500v2{p: p, t: t, opt: opt}).run(img, prog)
	case "avr109":
		bport, err := touch1200(prov, port, opt)
		if err != nil {
			return "", err
		}
		p, err := prov.Open(bport, t.Baud)
		if err != nil {
			return bport, fmt.Errorf("bootloader port %s: %w", bport, err)
		}
		defer p.Close()
		if bport == port {
			bport = ""
		}
		return bport, (&avr109{p: p, t: t}).run(img, prog)
	}
	return "", errors.New("protocol " + t.Protocol)
}

// openReset opens the port and pulses DTR: the board resets into its
// bootloader (which waits about 1 s for the programmer).
func openReset(prov serialport.Provider, port string, baud int, opt Options) (serialport.Port, error) {
	p, err := prov.Open(port, baud)
	if err != nil {
		return nil, err
	}
	p.SetDTR(false)
	time.Sleep(opt.ResetPause)
	p.SetDTR(true)
	time.Sleep(opt.ResetPause / 2)
	p.Flush()
	return p, nil
}

// touch1200 opens the port at 1200 baud and closes it with DTR off: the
// 32U4 core restarts into the Caterina bootloader, which shows its own port
// for 8 s. It returns that port.
func touch1200(prov serialport.Provider, port string, opt Options) (string, error) {
	before := map[string]bool{}
	if l, err := prov.List(); err == nil {
		for _, in := range l {
			before[in.Name] = true
		}
	}
	p, err := prov.Open(port, 1200)
	if err != nil {
		return "", err
	}
	p.SetDTR(false)
	p.Close()
	end := time.Now().Add(opt.BootWait)
	gone := false
	for time.Now().Before(end) {
		time.Sleep(opt.ResetPause)
		l, _ := prov.List()
		now := map[string]bool{}
		for _, in := range l {
			now[in.Name] = true
			if !before[in.Name] {
				time.Sleep(opt.ResetPause) // let the driver settle
				return in.Name, nil
			}
		}
		if !now[port] {
			gone = true
		} else if gone {
			time.Sleep(opt.ResetPause)
			return port, nil // came back under the same name
		}
	}
	if !gone {
		// some drivers keep the name and never show it gone: try it
		return port, nil
	}
	return "", errors.New("the bootloader did not show up (press the reset button twice quickly, then Flash again)")
}

func read(p serialport.Port, n int, timeout time.Duration) ([]byte, error) {
	b := make([]byte, n)
	if err := serialport.ReadFull(p, b, timeout); err != nil {
		return nil, err
	}
	return b, nil
}

func verifyErr(addr int, want, got []byte) error {
	for i := range want {
		if i >= len(got) || want[i] != got[i] {
			return fmt.Errorf("verify failed at %#x: wrote %02X, read %02X", addr+i, want[i], at(got, i))
		}
	}
	return nil
}

func at(b []byte, i int) byte {
	if i < len(b) {
		return b[i]
	}
	return 0
}

// --- STK500v1 (Optiboot) ------------------------------------------------

const (
	v1OK      = 0x10
	v1InSync  = 0x14
	v1EOP     = 0x20
	v1Sync    = 0x30
	v1Enter   = 0x50
	v1Leave   = 0x51
	v1LoadAdr = 0x55
	v1Prog    = 0x64
	v1Read    = 0x74
	v1Sign    = 0x75
)

type stk500v1 struct {
	p   serialport.Port
	t   Target
	opt Options
}

func (s *stk500v1) cmd(b []byte, n int) ([]byte, error) {
	if _, err := s.p.Write(append(b, v1EOP)); err != nil {
		return nil, err
	}
	r, err := read(s.p, n+2, time.Second)
	if err != nil {
		return nil, fmt.Errorf("bootloader: %w", err)
	}
	if r[0] != v1InSync || r[len(r)-1] != v1OK {
		return nil, fmt.Errorf("bootloader out of sync (% X)", r)
	}
	return r[1 : len(r)-1], nil
}

func (s *stk500v1) sync() error {
	for i := 0; i < s.opt.Tries; i++ {
		s.p.Write([]byte{v1Sync, v1EOP})
		b := make([]byte, 2)
		if err := serialport.ReadFull(s.p, b, 250*time.Millisecond); err == nil && b[0] == v1InSync && b[1] == v1OK {
			s.p.Flush()
			return nil
		}
		s.p.Flush()
	}
	return errors.New("no answer from the bootloader: wrong board type (try \"Nano (old bootloader)\"), or the board is not an Arduino")
}

func (s *stk500v1) run(img []byte, prog Progress) error {
	if err := s.sync(); err != nil {
		return err
	}
	sig, err := s.cmd([]byte{v1Sign}, 3)
	if err != nil {
		return err
	}
	if !bytes.Equal(sig, s.t.Signature[:]) {
		return fmt.Errorf("this is not the chosen board (signature % X, expected % X)", sig, s.t.Signature)
	}
	if _, err := s.cmd([]byte{v1Enter}, 0); err != nil {
		return err
	}
	ps := s.t.PageSize
	for a := 0; a < len(img); a += ps {
		prog("write", a, len(img))
		if _, err := s.cmd([]byte{v1LoadAdr, byte(a / 2), byte(a / 2 >> 8)}, 0); err != nil {
			return err
		}
		c := append([]byte{v1Prog, byte(ps >> 8), byte(ps), 'F'}, img[a:a+ps]...)
		if _, err := s.cmd(c, 0); err != nil {
			return err
		}
	}
	for a := 0; a < len(img); a += ps {
		prog("verify", a, len(img))
		if _, err := s.cmd([]byte{v1LoadAdr, byte(a / 2), byte(a / 2 >> 8)}, 0); err != nil {
			return err
		}
		got, err := s.cmd([]byte{v1Read, byte(ps >> 8), byte(ps), 'F'}, ps)
		if err != nil {
			return err
		}
		if err := verifyErr(a, img[a:a+ps], got); err != nil {
			return err
		}
	}
	s.cmd([]byte{v1Leave}, 0) // the board starts the new firmware
	prog("done", len(img), len(img))
	return nil
}

// --- STK500v2 (Mega 2560) ------------------------------------------------

const (
	v2Start      = 0x1B
	v2Token      = 0x0E
	v2SignOn     = 0x01
	v2LoadAdr    = 0x06
	v2Enter      = 0x10
	v2Leave      = 0x11
	v2ProgFlash  = 0x13
	v2ReadFlash  = 0x14
	v2ReadSig    = 0x1B
	v2StatusOK   = 0x00
	v2MaxMessage = 275
)

type stk500v2 struct {
	p   serialport.Port
	t   Target
	opt Options
	seq byte
}

func v2Frame(seq byte, body []byte) []byte {
	m := []byte{v2Start, seq, byte(len(body) >> 8), byte(len(body)), v2Token}
	m = append(m, body...)
	var x byte
	for _, c := range m {
		x ^= c
	}
	return append(m, x)
}

func (s *stk500v2) cmd(body []byte, timeout time.Duration) ([]byte, error) {
	s.seq++
	if _, err := s.p.Write(v2Frame(s.seq, body)); err != nil {
		return nil, err
	}
	h, err := read(s.p, 5, timeout)
	if err != nil {
		return nil, fmt.Errorf("bootloader: %w", err)
	}
	if h[0] != v2Start || h[4] != v2Token || h[1] != s.seq {
		return nil, fmt.Errorf("bootloader out of sync (% X)", h)
	}
	n := int(h[2])<<8 | int(h[3])
	if n < 2 || n > v2MaxMessage {
		return nil, fmt.Errorf("bootloader: message of %d bytes", n)
	}
	rest, err := read(s.p, n+1, timeout)
	if err != nil {
		return nil, fmt.Errorf("bootloader: %w", err)
	}
	var x byte
	for _, c := range append(h, rest...) {
		x ^= c
	}
	if x != 0 {
		return nil, errors.New("bootloader: checksum")
	}
	r := rest[:n]
	if r[0] != body[0] || r[1] != v2StatusOK {
		return nil, fmt.Errorf("bootloader refused command %#x (status %#x)", body[0], r[1])
	}
	return r, nil
}

func (s *stk500v2) run(img []byte, prog Progress) error {
	var err error
	for i := 0; i < s.opt.Tries; i++ {
		if _, err = s.cmd([]byte{v2SignOn}, 300*time.Millisecond); err == nil {
			break
		}
		s.p.Flush()
	}
	if err != nil {
		return errors.New("no answer from the bootloader: wrong board type, or the board is not an Arduino Mega 2560")
	}
	var sig [3]byte
	for i := 0; i < 3; i++ {
		r, err := s.cmd([]byte{v2ReadSig, 4, 0x30, 0, byte(i), 0}, time.Second)
		if err != nil {
			return err
		}
		if len(r) < 3 {
			return errors.New("bootloader: short signature")
		}
		sig[i] = r[2]
	}
	if sig != s.t.Signature {
		return fmt.Errorf("this is not the chosen board (signature % X, expected % X)", sig, s.t.Signature)
	}
	if _, err := s.cmd([]byte{v2Enter, 200, 100, 25, 32, 0, 0x53, 3, 0xAC, 0x53, 0, 0}, time.Second); err != nil {
		return err
	}
	ps := s.t.PageSize
	load := func(a int) error {
		w := uint32(a/2) | 0x80000000 // as avrdude for chips over 128 KB
		_, err := s.cmd([]byte{v2LoadAdr, byte(w >> 24), byte(w >> 16), byte(w >> 8), byte(w)}, time.Second)
		return err
	}
	for a := 0; a < len(img); a += ps {
		prog("write", a, len(img))
		if err := load(a); err != nil {
			return err
		}
		c := append([]byte{v2ProgFlash, byte(ps >> 8), byte(ps), 0xC1, 10, 0x40, 0x4C, 0x20, 0, 0}, img[a:a+ps]...)
		if _, err := s.cmd(c, 2*time.Second); err != nil {
			return err
		}
	}
	for a := 0; a < len(img); a += ps {
		prog("verify", a, len(img))
		if err := load(a); err != nil {
			return err
		}
		r, err := s.cmd([]byte{v2ReadFlash, byte(ps >> 8), byte(ps), 0x20}, time.Second)
		if err != nil {
			return err
		}
		if err := verifyErr(a, img[a:a+ps], r[2:]); err != nil {
			return err
		}
	}
	s.cmd([]byte{v2Leave, 1, 1}, time.Second)
	prog("done", len(img), len(img))
	return nil
}

// --- AVR109 (Caterina) ---------------------------------------------------

type avr109 struct {
	p serialport.Port
	t Target
}

func (s *avr109) cmd(b []byte, n int) ([]byte, error) {
	if _, err := s.p.Write(b); err != nil {
		return nil, err
	}
	r, err := read(s.p, n, 2*time.Second)
	if err != nil {
		return nil, fmt.Errorf("bootloader: %w", err)
	}
	return r, nil
}

func (s *avr109) ok(b []byte) error {
	r, err := s.cmd(b, 1)
	if err != nil {
		return err
	}
	if r[0] != '\r' {
		return fmt.Errorf("bootloader refused %q (%#x)", b[0], r[0])
	}
	return nil
}

func (s *avr109) run(img []byte, prog Progress) error {
	id, err := s.cmd([]byte{'S'}, 7)
	if err != nil {
		return errors.New("no answer from the bootloader: wrong board type, or press the reset button twice quickly and Flash again")
	}
	if !bytes.HasPrefix(id, []byte("CATERIN")) && !bytes.HasPrefix(id, []byte("LUFACDC")) && !bytes.HasPrefix(id, []byte("AVRBOOT")) {
		return fmt.Errorf("unexpected bootloader %q", id)
	}
	sig, err := s.cmd([]byte{'s'}, 3)
	if err != nil {
		return err
	}
	if sig[0] != s.t.Signature[2] || sig[1] != s.t.Signature[1] || sig[2] != s.t.Signature[0] {
		return fmt.Errorf("this is not the chosen board (signature % X)", []byte{sig[2], sig[1], sig[0]})
	}
	if err := s.ok([]byte{'P'}); err != nil {
		return err
	}
	if err := s.ok([]byte{'e'}); err != nil {
		return err
	}
	ps := s.t.PageSize
	for a := 0; a < len(img); a += ps {
		prog("write", a, len(img))
		if err := s.ok([]byte{'A', byte(a / 2 >> 8), byte(a / 2)}); err != nil {
			return err
		}
		if err := s.ok(append([]byte{'B', byte(ps >> 8), byte(ps), 'F'}, img[a:a+ps]...)); err != nil {
			return err
		}
	}
	for a := 0; a < len(img); a += ps {
		prog("verify", a, len(img))
		if err := s.ok([]byte{'A', byte(a / 2 >> 8), byte(a / 2)}); err != nil {
			return err
		}
		got, err := s.cmd([]byte{'g', byte(ps >> 8), byte(ps), 'F'}, ps)
		if err != nil {
			return err
		}
		if err := verifyErr(a, img[a:a+ps], got); err != nil {
			return err
		}
	}
	s.ok([]byte{'L'})
	s.ok([]byte{'E'}) // the board starts the new firmware
	prog("done", len(img), len(img))
	return nil
}
