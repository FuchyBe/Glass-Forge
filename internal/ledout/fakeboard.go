package ledout

import (
	"encoding/binary"
	"sync"
	"time"

	"glassforge/internal/serialport"
)

// FakeBoard behaves like a board running the Glass Forge LED firmware, on a
// fake port: the tests and the demo (-sim) use it. It resets (and sends its
// HELLO after BootDelay) each time its port is opened, keeps its serial id,
// and turns everything off when no FRAME came for 2 s.
type FakeBoard struct {
	Kind      int
	Serial    [8]byte
	BootDelay time.Duration
	// Silent: the board never answers (an Arduino with another sketch).
	Silent bool
	// NoBootHello: no HELLO at start (a Pro Micro: no reset on open).
	NoBootHello bool
	// CRCErrors: the CRC errors the board reports in PONG (tests).
	CRCErrors int
	// BrownOut: the board restarts when every output is lit (a weak supply).
	BrownOut bool

	mu      sync.Mutex
	cfg     Config
	out     []bool
	last    time.Time
	frames  int
	opened  int
	boot    time.Time
	got     []byte // every byte received (tests: "nothing was sent")
	current *serialport.End
}

// NewFakeBoard returns an Uno-like board with the given serial id.
func NewFakeBoard(kind int, serial uint64) *FakeBoard {
	b := &FakeBoard{Kind: kind, BootDelay: 300 * time.Millisecond}
	binary.BigEndian.PutUint64(b.Serial[:], serial)
	return b
}

// Attach declares the board on a fake provider under a port name.
func (b *FakeBoard) Attach(f *serialport.Fake, name string) {
	f.Add(serialport.Info{Name: name, Device: `\Device\FakeSerial-` + name}, func(baud int) (serialport.Port, error) {
		host, dev := serialport.Pipe(name)
		b.mu.Lock()
		b.opened++
		b.current = dev
		b.cfg, b.out = Config{}, nil // reset: RAM configuration lost
		b.boot = time.Now()
		b.mu.Unlock()
		go b.run(dev)
		return host, nil
	})
}

func (b *FakeBoard) hello() Hello {
	maxDirect, pins := 18, 20
	switch b.Kind {
	case KindMega:
		maxDirect, pins = 68, 70
	case KindProMicro:
		maxDirect, pins = 30, 31
	}
	return Hello{Proto: ProtoVersion, Kind: b.Kind, Caps: CapDirect | CapMAX7219 | CapActiveLow | CapNewID, DigitalPin: pins, MaxDirect: maxDirect, MaxChain: MaxChain, Outputs: b.cfg.Outputs()}
}

func (b *FakeBoard) reply(dev *serialport.End, typ byte, p []byte) {
	if m, err := Encode(typ, p); err == nil {
		dev.Write(m)
	}
}

func (b *FakeBoard) run(dev *serialport.End) {
	if b.Silent {
		buf := make([]byte, 64)
		for !dev.Closed() {
			n, _ := dev.Read(buf)
			b.mu.Lock()
			b.got = append(b.got, buf[:n]...)
			b.mu.Unlock()
		}
		return
	}
	time.Sleep(b.BootDelay)
	if !b.NoBootHello {
		b.mu.Lock()
		h := b.hello()
		b.mu.Unlock()
		b.reply(dev, THello|TReply, EncodeHello(h, b.Serial, [3]byte{1, 0, 0}))
	}
	var d Decoder
	buf := make([]byte, 256)
	dev.SetReadTimeout(50 * time.Millisecond)
	for !dev.Closed() {
		n, err := dev.Read(buf)
		if err != nil {
			break
		}
		b.mu.Lock()
		b.got = append(b.got, buf[:n]...)
		if len(b.out) > 0 && time.Since(b.last) > 2*time.Second { // watchdog
			for i := range b.out {
				b.out[i] = false
			}
		}
		b.mu.Unlock()
		for _, m := range d.Feed(buf[:n]) {
			b.handle(dev, m)
		}
	}
	b.mu.Lock()
	for i := range b.out { // the port closed: the watchdog turns all off
		b.out[i] = false
	}
	b.mu.Unlock()
}

func (b *FakeBoard) handle(dev *serialport.End, m Msg) {
	b.mu.Lock()
	defer b.mu.Unlock()
	switch m.Type {
	case THello:
		b.reply(dev, THello|TReply, EncodeHello(b.hello(), b.Serial, [3]byte{1, 0, 0}))
	case TConfig:
		c, err := DecodeConfig(m.Payload)
		st, bad := byte(StOK), byte(0xFF)
		if err != nil {
			st = StLength
		} else if err := c.Check(b.hello()); err != nil {
			st = StBadPin
		} else {
			b.cfg = c
			b.out = make([]bool, c.Outputs())
		}
		n := b.cfg.Outputs()
		b.reply(dev, TConfig|TReply, []byte{st, bad, byte(n), byte(n >> 8)})
	case TFrame:
		b.out = Unpack(m.Payload, b.cfg.Outputs())
		b.last = time.Now()
		b.frames++
	case TTest:
		i := int(binary.LittleEndian.Uint16(m.Payload))
		for k := range b.out {
			b.out[k] = i == TestAllOn || k == i
		}
		b.last = time.Now()
		if b.BrownOut && i == TestAllOn && len(b.out) > 0 {
			b.boot = time.Now().Add(time.Second) // restarted under the load
		}
		st := byte(StOK)
		if i < TestAllOff && i >= len(b.out) {
			st = StBadPin
		}
		b.reply(dev, TTest|TReply, []byte{st})
	case TPing:
		up := 0
		if d := time.Since(b.boot); d > 0 {
			up = int(d / time.Second)
		}
		b.reply(dev, TPing|TReply, []byte{byte(b.frames), byte(b.frames >> 8), byte(b.CRCErrors), byte(b.CRCErrors >> 8), byte(up), byte(up >> 8)})
	case TNewID:
		b.Serial[7]++
		b.reply(dev, THello|TReply, EncodeHello(b.hello(), b.Serial, [3]byte{1, 0, 0}))
	default:
		b.reply(dev, TError, []byte{2, m.Type})
	}
}

// Outputs returns the current state of the board's outputs.
func (b *FakeBoard) Outputs() []bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]bool(nil), b.out...)
}

// Config returns the configuration the board received.
func (b *FakeBoard) Config() Config {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.cfg
}

// Received returns every byte the board received.
func (b *FakeBoard) Received() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]byte(nil), b.got...)
}

// Frames is the number of FRAME messages received.
func (b *FakeBoard) Frames() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.frames
}

// Unplug closes the board's side (the host sees a dead port).
func (b *FakeBoard) Unplug() {
	b.mu.Lock()
	d := b.current
	b.mu.Unlock()
	if d != nil {
		d.Close()
	}
}
