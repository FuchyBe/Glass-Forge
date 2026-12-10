package bmsdata

import (
	"bytes"
	"sync"
	"time"
)

// Adapted from BMS Glass (FuchyBe/BMS-CPD) internal/bms/source.go (polling,
// BMS restart detection).

// shmArea is an open, read-only view of a named shared memory area. Bytes
// returns the LIVE mapping (never written, not kept after Close).
type shmArea interface {
	Bytes() []byte
	Close()
}

// shmOpener opens a named shared memory area (Windows: OpenFileMappingW).
type shmOpener func(name string) (shmArea, error)

// frozenAfter: a FlightData area that has not changed for this long means
// BMS is gone (the mapping outlives the process while we hold a handle) or
// not flying: Running goes false and the handles are reopened.
const frozenAfter = 3 * time.Second

type poller struct {
	open shmOpener

	mu   sync.RWMutex
	snap Snapshot

	// poll goroutine only
	fd, fd2    shmArea
	fd2Try     time.Time
	lastFD     []byte
	lastChange time.Time
	lastReopen time.Time

	stop chan struct{}
	done chan struct{}
	once sync.Once
}

func newPoller(open shmOpener) *poller {
	return &poller{open: open, stop: make(chan struct{}), done: make(chan struct{})}
}

func (p *poller) start(pollHz int) {
	if pollHz <= 0 {
		pollHz = 30
	}
	if pollHz > 120 {
		pollHz = 120
	}
	go p.run(time.Second / time.Duration(pollHz))
}

func (p *poller) Get() Snapshot {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.snap
}

func (p *poller) Close() {
	p.once.Do(func() {
		close(p.stop)
		<-p.done
	})
}

func (p *poller) run(every time.Duration) {
	defer close(p.done)
	defer p.closeAreas()
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		p.safePoll(time.Now())
		select {
		case <-p.stop:
			return
		case <-t.C:
		}
	}
}

// safePoll runs one poll; a panic (unexpected data) drops the handles
// (reopened next round) and publishes "not running".
func (p *poller) safePoll(now time.Time) {
	defer func() {
		if recover() != nil {
			p.closeAreas()
			p.publish(Snapshot{Time: now})
		}
	}()
	p.poll(now)
}

func (p *poller) closeAreas() {
	if p.fd != nil {
		p.fd.Close()
		p.fd = nil
	}
	if p.fd2 != nil {
		p.fd2.Close()
		p.fd2 = nil
	}
}

func (p *poller) publish(s Snapshot) {
	p.mu.Lock()
	p.snap = s
	p.mu.Unlock()
}

func copyN(a shmArea, n int) []byte {
	if a == nil {
		return nil
	}
	b := a.Bytes()
	if len(b) > n {
		b = b[:n]
	}
	out := make([]byte, len(b))
	copy(out, b)
	return out
}

func (p *poller) poll(now time.Time) {
	if p.fd == nil {
		a, err := p.open(areaFlightData)
		if err != nil || a == nil {
			p.lastFD = nil
			p.publish(Snapshot{Time: now})
			return
		}
		p.fd = a
	}
	if p.fd2 == nil && now.Sub(p.fd2Try) >= time.Second {
		p.fd2Try = now
		if a, err := p.open(areaFlightData2); err == nil && a != nil {
			p.fd2 = a
		}
	}
	fd := copyN(p.fd, fdSize)
	fd2 := copyN(p.fd2, fd2ReadSize)

	if !bytes.Equal(fd, p.lastFD) {
		p.lastFD = fd
		p.lastChange = now
	}
	alive := now.Sub(p.lastChange) <= frozenAfter
	if !alive && now.Sub(p.lastReopen) > frozenAfter {
		// maybe BMS restarted or quit: reopen on the next round (cheap,
		// fails cleanly when BMS is gone)
		p.closeAreas()
		p.lastReopen = now
	}
	s := Snapshot{Time: now}
	if alive {
		if r, ok := decodeRWR(fd, fd2); ok {
			s.Running, s.RWR = true, r
		}
		if f, ok := decodeFlight(fd, fd2); ok {
			s.Flight = f
		}
	}
	p.publish(s)
}

// nullSource: BMS not available (other OS).
type nullSource struct{}

func (nullSource) Get() Snapshot { return Snapshot{Time: time.Now()} }
func (nullSource) Close()        {}
