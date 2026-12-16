package ledout

import (
	"errors"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
	"time"

	"glassforge/internal/serialport"
)

// Timing of the discovery: listen for the HELLO a board sends when it
// starts (an Uno / Nano / Mega resets when its port opens: bootloader, then
// the firmware), ask with a HELLO request after Ask (a Pro Micro does not
// reset), ask again every Retry, give up after Total.
type Timing struct {
	Ask, Retry, Total time.Duration
}

// DefaultTiming covers the bootloaders (Optiboot ~1 s, old Nano ~1.5 s).
var DefaultTiming = Timing{Ask: 1700 * time.Millisecond, Retry: 600 * time.Millisecond, Total: 4 * time.Second}

// Conn is a port whose board answered HELLO.
type Conn struct {
	port  serialport.Port
	Hello Hello

	wmu     sync.Mutex // one writer
	rmu     sync.Mutex // one request at a time
	replies chan Msg
	done    chan struct{}

	closing atomic.Bool // Close asked: the reader stops before the port closes
	mu      sync.Mutex
	err     error
	errs    int // T_ERROR received
	lastErr string
	badCRC  int
	opened  time.Time // the port was opened (most Arduinos restart then)
}

// Probe opens a port and waits for a Glass Forge board. Only a HELLO
// request is ever sent before the board answered. The port is closed
// unless a board answered (busy: serialport.ErrBusy).
func Probe(prov serialport.Provider, name string, t Timing) (*Conn, error) {
	p, err := prov.Open(name, 115200)
	if err != nil {
		return nil, err
	}
	c := &Conn{port: p, replies: make(chan Msg, 32), done: make(chan struct{}), opened: time.Now()}
	go c.read()
	start := time.Now()
	next := t.Ask
	for {
		wait := next - time.Since(start)
		if left := t.Total - time.Since(start); left < wait {
			wait = left
		}
		if wait < 0 {
			wait = 0
		}
		select {
		case m := <-c.replies:
			if m.Type == THello|TReply {
				if h, err := ParseHello(m.Payload); err == nil {
					c.Hello = h
					return c, nil
				}
			}
			continue
		case <-c.done:
			c.Close()
			return nil, c.Err()
		case <-time.After(wait):
		}
		if time.Since(start) >= t.Total {
			c.Close()
			return nil, errNoAnswer
		}
		if time.Since(start) >= next {
			c.send(THello, nil)
			next += t.Retry
		}
	}
}

var errNoAnswer = errors.New("no answer (not a Glass Forge LED board)")

// IsNoAnswer: the port opened but no Glass Forge board answered.
func IsNoAnswer(err error) bool { return errors.Is(err, errNoAnswer) }

func (c *Conn) read() {
	defer close(c.done)
	var d Decoder
	buf := make([]byte, 256)
	c.port.SetReadTimeout(100 * time.Millisecond)
	quiet := time.Now()
	for !c.closing.Load() {
		n, err := c.port.Read(buf)
		if err != nil {
			c.mu.Lock()
			if c.err == nil {
				c.err = err
			}
			c.mu.Unlock()
			return
		}
		if n == 0 {
			if time.Since(quiet) > 100*time.Millisecond {
				d.Reset() // same byte gap rule as the firmware
			}
			continue
		}
		quiet = time.Now()
		for _, m := range d.Feed(buf[:n]) {
			if m.Type == TError {
				c.mu.Lock()
				c.errs++
				c.lastErr = fmt.Sprintf("% X", m.Payload)
				c.mu.Unlock()
			}
			select {
			case c.replies <- m:
			default: // nobody waits: drop the oldest
				select {
				case <-c.replies:
				default:
				}
				c.replies <- m
			}
		}
		c.mu.Lock()
		c.badCRC = d.BadCRC
		c.mu.Unlock()
	}
}

func (c *Conn) send(typ byte, payload []byte) error {
	b, err := Encode(typ, payload)
	if err != nil {
		return err
	}
	c.wmu.Lock()
	defer c.wmu.Unlock()
	if _, err := c.port.Write(b); err != nil {
		c.mu.Lock()
		if c.err == nil {
			c.err = err
		}
		c.mu.Unlock()
		return err
	}
	return nil
}

// request sends a message and waits for its reply.
func (c *Conn) request(typ byte, payload []byte, want byte, timeout time.Duration) (Msg, error) {
	c.rmu.Lock()
	defer c.rmu.Unlock()
	for len(c.replies) > 0 { // stale replies
		<-c.replies
	}
	if err := c.send(typ, payload); err != nil {
		return Msg{}, err
	}
	end := time.After(timeout)
	for {
		select {
		case m := <-c.replies:
			if m.Type == want {
				return m, nil
			}
		case <-c.done:
			return Msg{}, c.Err()
		case <-end:
			return Msg{}, errors.New("the board did not answer")
		}
	}
}

// Configure sends the wiring and returns the board's verdict.
func (c *Conn) Configure(cfg Config) error {
	m, err := c.request(TConfig, cfg.Encode(), TConfig|TReply, time.Second)
	if err != nil {
		return err
	}
	if len(m.Payload) < 4 {
		return errors.New("short CONFIG reply")
	}
	if err := AckError(m.Payload[0], m.Payload[1]); err != nil {
		return err
	}
	c.Hello.Outputs = int(m.Payload[2]) | int(m.Payload[3])<<8
	return nil
}

// Frame sends the state of every output (no reply).
func (c *Conn) Frame(bitmap []byte) error { return c.send(TFrame, bitmap) }

// Test lights output i only (TestAllOn: all, TestAllOff: none) until the
// next Frame or Test, or the 2 s watchdog of the board.
func (c *Conn) Test(i int) error {
	m, err := c.request(TTest, TestPayload(i), TTest|TReply, time.Second)
	if err != nil {
		return err
	}
	if len(m.Payload) < 1 || m.Payload[0] != StOK {
		return fmt.Errorf("output %d does not exist on this board", i)
	}
	return nil
}

// Ping returns the frames received and the CRC errors seen by the board.
func (c *Conn) Ping() (frames, crcErrors, uptime int, err error) {
	m, err := c.request(TPing, nil, TPing|TReply, time.Second)
	if err != nil {
		return 0, 0, 0, err
	}
	if len(m.Payload) < 6 {
		return 0, 0, 0, errors.New("short PONG")
	}
	p := m.Payload
	return int(p[0]) | int(p[1])<<8, int(p[2]) | int(p[3])<<8, int(p[4]) | int(p[5])<<8, nil
}

// NewID asks the board for a new random serial id (two boards with the
// same id: copied EEPROM).
func (c *Conn) NewID() error {
	m, err := c.request(TNewID, nil, THello|TReply, 2*time.Second)
	if err != nil {
		return err
	}
	h, err := ParseHello(m.Payload)
	if err != nil {
		return err
	}
	c.Hello = h
	return nil
}

// Err is the error that ended the connection (nil while alive).
func (c *Conn) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err
}

// Alive: the port still works.
func (c *Conn) Alive() bool {
	select {
	case <-c.done:
		return false
	default:
		return c.Err() == nil
	}
}

// Close closes the port (the board turns everything off 2 s later). The
// reader stops first (one read timeout at most), so the handle is never
// closed under a pending read.
func (c *Conn) Close() error {
	c.mu.Lock()
	if c.err == nil {
		c.err = io.ErrClosedPipe
	}
	c.mu.Unlock()
	c.closing.Store(true)
	<-c.done
	return c.port.Close()
}

// Port is the port name.
func (c *Conn) Port() string { return c.port.Name() }

// Errors returns the T_ERROR messages received and the last one.
func (c *Conn) Errors() (int, string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.errs, c.lastErr
}
