package serialport

import (
	"errors"
	"sort"
	"sync"
	"time"
)

// Pipe returns the two ends of an in-memory serial link: what one end
// writes, the other reads. The host end is given to the code under test,
// the device end to a fake board (or bootloader). Baud and DTR changes of
// the host end are reported to OnLine of the device end.
func Pipe(name string) (host, device *End) {
	a := &end{c: make(chan struct{}, 1)}
	b := &end{c: make(chan struct{}, 1)}
	sh := &shared{}
	host = &End{name: name, in: a, out: b, sh: sh, rt: time.Second}
	device = &End{name: name + "-device", in: b, out: a, sh: sh, rt: time.Second}
	host.peer, device.peer = device, host
	return host, device
}

type end struct {
	mu  sync.Mutex
	buf []byte
	c   chan struct{} // signalled on write
}

type shared struct {
	mu     sync.Mutex
	closed bool
}

// End is one end of a Pipe. It implements Port.
type End struct {
	name    string
	in, out *end
	sh      *shared
	peer    *End
	mu      sync.Mutex
	rt      time.Duration
	baud    int
	dtr     bool
	// OnLine is called (on the device end) when the host end changes its
	// baud rate or DTR line.
	OnLine func(baud int, dtr bool)
}

func (e *End) Name() string { return e.name }

func (e *End) isClosed() bool {
	e.sh.mu.Lock()
	defer e.sh.mu.Unlock()
	return e.sh.closed
}

// Closed reports whether either end was closed.
func (e *End) Closed() bool { return e.isClosed() }

func (e *End) Read(b []byte) (int, error) {
	e.mu.Lock()
	rt := e.rt
	e.mu.Unlock()
	end := time.Now().Add(rt)
	for {
		if e.isClosed() {
			return 0, errors.New("port closed")
		}
		e.in.mu.Lock()
		if len(e.in.buf) > 0 {
			n := copy(b, e.in.buf)
			e.in.buf = e.in.buf[n:]
			e.in.mu.Unlock()
			return n, nil
		}
		e.in.mu.Unlock()
		left := time.Until(end)
		if left <= 0 {
			return 0, nil
		}
		if left > 20*time.Millisecond {
			left = 20 * time.Millisecond
		}
		select {
		case <-e.in.c:
		case <-time.After(left):
		}
	}
}

func (e *End) Write(b []byte) (int, error) {
	if e.isClosed() {
		return 0, errors.New("port closed")
	}
	e.out.mu.Lock()
	e.out.buf = append(e.out.buf, b...)
	e.out.mu.Unlock()
	select {
	case e.out.c <- struct{}{}:
	default:
	}
	return len(b), nil
}

func (e *End) Close() error {
	e.sh.mu.Lock()
	e.sh.closed = true
	e.sh.mu.Unlock()
	return nil
}

func (e *End) SetReadTimeout(d time.Duration) error {
	e.mu.Lock()
	e.rt = d
	e.mu.Unlock()
	return nil
}

func (e *End) line() {
	e.mu.Lock()
	baud, dtr := e.baud, e.dtr
	e.mu.Unlock()
	if p := e.peer; p != nil && p.OnLine != nil {
		p.OnLine(baud, dtr)
	}
}

func (e *End) SetBaud(baud int) error {
	e.mu.Lock()
	e.baud = baud
	e.mu.Unlock()
	e.line()
	return nil
}

func (e *End) SetDTR(on bool) error {
	e.mu.Lock()
	e.dtr = on
	e.mu.Unlock()
	e.line()
	return nil
}

func (e *End) Flush() error {
	e.in.mu.Lock()
	e.in.buf = nil
	e.in.mu.Unlock()
	return nil
}

// Fake is a Provider of fake ports: each name opens through its function
// (which may return ErrBusy). Safe for concurrent use.
type Fake struct {
	mu    sync.Mutex
	ports map[string]fakePort
	opens map[string]int
}

type fakePort struct {
	info Info
	open func(baud int) (Port, error)
}

// Add declares a port.
func (f *Fake) Add(info Info, open func(baud int) (Port, error)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.ports == nil {
		f.ports = map[string]fakePort{}
	}
	f.ports[info.Name] = fakePort{info, open}
}

// Remove unplugs a port.
func (f *Fake) Remove(name string) {
	f.mu.Lock()
	delete(f.ports, name)
	f.mu.Unlock()
}

// Opens is the number of Open calls on a port (busy or not).
func (f *Fake) Opens(name string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.opens[name]
}

func (f *Fake) List() ([]Info, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]Info, 0, len(f.ports))
	for _, p := range f.ports {
		out = append(out, p.info)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	SortInfos(out)
	return out, nil
}

func (f *Fake) Open(name string, baud int) (Port, error) {
	f.mu.Lock()
	p, ok := f.ports[name]
	if f.opens == nil {
		f.opens = map[string]int{}
	}
	f.opens[name]++
	f.mu.Unlock()
	if !ok {
		return nil, ErrNotFound
	}
	return p.open(baud)
}
