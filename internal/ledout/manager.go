package ledout

import (
	"bytes"
	"errors"
	"log"
	"reflect"
	"sync"
	"time"

	"glassforge/internal/serialport"
)

// Port statuses.
const (
	StatusBoard     = "board"     // a Glass Forge LED board answered
	StatusProbing   = "probing"   // being asked
	StatusBusy      = "in use"    // another program has the port
	StatusNoAnswer  = "no answer" // opened, nobody answered HELLO: closed again
	StatusBluetooth = "bluetooth" // skipped (opening may hang)
	StatusError     = "error"
	StatusFlashing  = "flashing"
	StatusLost      = "lost" // the board stopped answering (unplugged?)
	// StatusIdle: a port never asked. Opening a serial port resets most
	// Arduinos, so a port is asked only when a Glass Forge board was found
	// on it before, or when the user clicks Find boards.
	StatusIdle = "not asked"
)

// KeepAlive: a frame is sent at least this often even when nothing
// changed (the board's watchdog turns all off after 2 s).
const KeepAlive = 500 * time.Millisecond

// PortState is one serial port as the Outputs page shows it.
type PortState struct {
	Name        string `json:"name"`
	Device      string `json:"device"`
	Status      string `json:"status"`
	Error       string `json:"error,omitempty"`
	Hello       *Hello `json:"hello,omitempty"`
	ConfigError string `json:"configError,omitempty"`
	SameIDAs    string `json:"sameIdAs,omitempty"` // another port has a board with the same serial id
	Seen        bool   `json:"-"`
}

type board struct {
	mu        sync.Mutex // Push / Test / StopTest
	conn      *Conn
	cfg       *Config // applied to the board
	cfgErr    string
	sent      []byte
	sentAt    time.Time
	testUntil time.Time
}

// Manager finds the boards and sends them their frames.
type Manager struct {
	prov   serialport.Provider
	timing Timing

	mu       sync.Mutex
	ports    map[string]*PortState
	boards   map[string]*board // by port name
	scanning bool
	closed   bool
	// known: ports where a Glass Forge board answered before (kept in the
	// settings); OnBoard is called when a board answers on a port.
	known   map[string]bool
	OnBoard func(port string)
}

// SetKnown sets the ports where a Glass Forge board answered before: the
// only ports an automatic scan opens.
func (m *Manager) SetKnown(ports []string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.known = map[string]bool{}
	for _, p := range ports {
		m.known[p] = true
	}
}

// NewManager returns a manager; nothing is opened before Scan.
func NewManager(prov serialport.Provider, t Timing) *Manager {
	return &Manager{prov: prov, timing: t, ports: map[string]*PortState{}, boards: map[string]*board{}}
}

// Scanning reports whether a scan runs.
func (m *Manager) Scanning() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.scanning
}

// Scan lists the ports and asks them for a board, in parallel. all=true
// (the user clicked Find boards) asks every free port. all=false (automatic)
// asks only the ports where a Glass Forge board answered before and that
// are not connected now: any other port may be someone else's Arduino
// (MobiFlight, BMSAIT…) and opening it would reset it.
// Connected boards and ports being flashed are left alone. It returns when
// every port answered or gave up.
func (m *Manager) Scan(all bool) {
	m.mu.Lock()
	if m.scanning || m.closed {
		m.mu.Unlock()
		return
	}
	m.scanning = true
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		m.scanning = false
		m.mu.Unlock()
	}()
	list, err := m.prov.List()
	if err != nil {
		log.Printf("outputs: ports: %v", err)
	}
	present := map[string]bool{}
	var todo []serialport.Info
	m.mu.Lock()
	for _, in := range list {
		present[in.Name] = true
		ps := m.ports[in.Name]
		if ps == nil {
			ps = &PortState{Name: in.Name, Device: in.Device}
			m.ports[in.Name] = ps
		}
		if in.Bluetooth() {
			ps.Status = StatusBluetooth
			continue
		}
		switch {
		case m.boards[in.Name] != nil && m.boards[in.Name].conn.Alive():
		case ps.Status == StatusFlashing:
		case all || m.known[in.Name]:
			ps.Status, ps.Error = StatusProbing, ""
			todo = append(todo, in)
		case !ps.Seen:
			ps.Status = StatusIdle
		}
		ps.Seen = true
	}
	for name, ps := range m.ports { // unplugged
		if !present[name] && ps.Status != StatusFlashing {
			if b := m.boards[name]; b != nil {
				go b.conn.Close()
				delete(m.boards, name)
			}
			delete(m.ports, name)
		}
	}
	m.mu.Unlock()

	var wg sync.WaitGroup
	for _, in := range todo {
		wg.Add(1)
		go func(in serialport.Info) {
			defer wg.Done()
			c, err := Probe(m.prov, in.Name, m.timing)
			m.mu.Lock()
			defer m.mu.Unlock()
			ps := m.ports[in.Name]
			if ps == nil || m.closed {
				if c != nil {
					go c.Close()
				}
				return
			}
			switch {
			case err == nil:
				h := c.Hello
				ps.Status, ps.Error, ps.Hello = StatusBoard, "", &h
				if old := m.boards[in.Name]; old != nil {
					go old.conn.Close()
				}
				m.boards[in.Name] = &board{conn: c}
				if m.known == nil {
					m.known = map[string]bool{}
				}
				if !m.known[in.Name] {
					m.known[in.Name] = true
					if m.OnBoard != nil {
						go m.OnBoard(in.Name)
					}
				}
				log.Printf("outputs: %s: %s board, firmware %s, id %s", in.Name, KindLabel(h.Board), h.Firmware, h.Serial)
			case errors.Is(err, serialport.ErrBusy):
				ps.Status, ps.Error, ps.Hello = StatusBusy, "", nil
			case IsNoAnswer(err):
				ps.Status, ps.Error, ps.Hello = StatusNoAnswer, "", nil
			default:
				ps.Status, ps.Error, ps.Hello = StatusError, err.Error(), nil
			}
		}(in)
	}
	wg.Wait()
	m.markSameIDs()
}

func (m *Manager) markSameIDs() {
	m.mu.Lock()
	defer m.mu.Unlock()
	first := map[string]string{}
	for _, ps := range m.sortedLocked() {
		ps.SameIDAs = ""
		if ps.Status != StatusBoard || ps.Hello == nil {
			continue
		}
		if f, ok := first[ps.Hello.Serial]; ok {
			ps.SameIDAs = f
		} else {
			first[ps.Hello.Serial] = ps.Name
		}
	}
}

func (m *Manager) sortedLocked() []*PortState {
	l := make([]serialport.Info, 0, len(m.ports))
	for n := range m.ports {
		l = append(l, serialport.Info{Name: n})
	}
	serialport.SortInfos(l)
	out := make([]*PortState, len(l))
	for i, in := range l {
		out[i] = m.ports[in.Name]
	}
	return out
}

// Ports returns the state of every port, COM1 first.
func (m *Manager) Ports() []PortState {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.checkAliveLocked()
	var out []PortState
	for _, ps := range m.sortedLocked() {
		c := *ps
		if b := m.boards[ps.Name]; b != nil {
			c.ConfigError = b.cfgErr
		}
		out = append(out, c)
	}
	return out
}

func (m *Manager) checkAliveLocked() {
	for name, b := range m.boards {
		if !b.conn.Alive() {
			if ps := m.ports[name]; ps != nil && ps.Status == StatusBoard {
				ps.Status = StatusLost
				if err := b.conn.Err(); err != nil {
					ps.Error = err.Error()
				}
			}
			go b.conn.Close()
			delete(m.boards, name)
		}
	}
}

// boardBySerial finds the connected board with that serial id (the first
// port when two share it).
func (m *Manager) boardBySerial(serial string) (string, *board) {
	m.checkAliveLocked()
	for _, ps := range m.sortedLocked() {
		if b := m.boards[ps.Name]; b != nil && ps.Hello != nil && ps.Hello.Serial == serial && ps.SameIDAs == "" {
			return ps.Name, b
		}
	}
	return "", nil
}

// Connected returns the serial ids of the connected boards.
func (m *Manager) Connected() map[string]Hello {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.checkAliveLocked()
	out := map[string]Hello{}
	for name, b := range m.boards {
		if ps := m.ports[name]; ps != nil && ps.SameIDAs == "" {
			out[b.conn.Hello.Serial] = b.conn.Hello
		}
	}
	return out
}

// Push sends the outputs of a board: CONFIG first when cfg changed, then a
// FRAME when the states changed or KeepAlive passed. Nothing is sent while
// a Test runs on that board. Unknown serial: nothing (not connected).
func (m *Manager) Push(serial string, cfg Config, states []bool) error {
	m.mu.Lock()
	_, b := m.boardBySerial(serial)
	m.mu.Unlock()
	if b == nil {
		return nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	now := time.Now()
	if now.Before(b.testUntil) {
		return nil
	}
	if b.cfg == nil || !reflect.DeepEqual(*b.cfg, cfg) {
		if err := cfg.Check(b.conn.Hello); err != nil {
			m.setCfgErr(b, err.Error())
			return err
		}
		if err := b.conn.Configure(cfg); err != nil {
			m.setCfgErr(b, err.Error())
			return err
		}
		c := cfg
		b.cfg = &c
		b.sent = nil
		m.setCfgErr(b, "")
	}
	if len(states) > cfg.Outputs() {
		states = states[:cfg.Outputs()]
	}
	bm := Bitmap(states)
	if b.sent != nil && bytes.Equal(bm, b.sent) && now.Sub(b.sentAt) < KeepAlive {
		return nil
	}
	if err := b.conn.Frame(bm); err != nil {
		return err
	}
	b.sent, b.sentAt = bm, now
	return nil
}

func (m *Manager) setCfgErr(b *board, s string) {
	m.mu.Lock()
	b.cfgErr = s
	m.mu.Unlock()
}

// Test lights output i (TestAllOn / TestAllOff) of a board for d, frames
// paused meanwhile. cfg is sent first when the board does not have it.
func (m *Manager) Test(serial string, cfg Config, i int, d time.Duration) error {
	m.mu.Lock()
	_, b := m.boardBySerial(serial)
	m.mu.Unlock()
	if b == nil {
		return errors.New("this board is not connected")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.cfg == nil || !reflect.DeepEqual(*b.cfg, cfg) {
		if err := cfg.Check(b.conn.Hello); err != nil {
			return err
		}
		if err := b.conn.Configure(cfg); err != nil {
			return err
		}
		c := cfg
		b.cfg = &c
	}
	if err := b.conn.Test(i); err != nil {
		return err
	}
	b.testUntil = time.Now().Add(d)
	b.sent = nil // the next frame after the test is sent at once
	return nil
}

// Health is what a board says about its link and its power.
type Health struct {
	Frames    int    `json:"frames"`
	CRCErrors int    `json:"crcErrors"` // corrupted messages seen by the board
	Uptime    int    `json:"uptime"`    // seconds since the board started
	Open      int    `json:"open"`      // seconds since Glass Forge opened its port
	Errors    int    `json:"errors"`    // errors the board sent back
	LastError string `json:"lastError,omitempty"`
	// Restarted: the board started again after its port was opened (a
	// supply too weak, a loose cable): its uptime is shorter than the link.
	Restarted bool `json:"restarted"`
}

// Health asks a connected board for its counters.
func (m *Manager) Health(serial string) (Health, error) {
	m.mu.Lock()
	_, b := m.boardBySerial(serial)
	m.mu.Unlock()
	if b == nil {
		return Health{}, errors.New("this board is not connected")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	fr, crc, up, err := b.conn.Ping()
	if err != nil {
		return Health{}, err
	}
	h := Health{Frames: fr, CRCErrors: crc, Uptime: up, Open: int(time.Since(b.conn.opened) / time.Second)}
	h.Errors, h.LastError = b.conn.Errors()
	// uptime is 16 bits of seconds (18 h): compare only before it wraps
	h.Restarted = h.Open < 60000 && up+3 < h.Open
	return h, nil
}

// StopTest ends a test at once.
func (m *Manager) StopTest(serial string) {
	m.mu.Lock()
	_, b := m.boardBySerial(serial)
	m.mu.Unlock()
	if b != nil {
		b.mu.Lock()
		b.testUntil = time.Time{}
		b.mu.Unlock()
	}
}

// NewID gives the board on port a new serial id.
func (m *Manager) NewID(port string) error {
	m.mu.Lock()
	b := m.boards[port]
	m.mu.Unlock()
	if b == nil {
		return errors.New("no board on " + port)
	}
	if err := b.conn.NewID(); err != nil {
		return err
	}
	h := b.conn.Hello
	m.mu.Lock()
	if ps := m.ports[port]; ps != nil {
		ps.Hello = &h
	}
	m.mu.Unlock()
	m.markSameIDs()
	return nil
}

// Release closes a port for the flasher. Resume re-asks it afterwards.
func (m *Manager) Release(port string) {
	m.mu.Lock()
	if b := m.boards[port]; b != nil {
		b.conn.Close()
		delete(m.boards, port)
	}
	ps := m.ports[port]
	if ps == nil {
		ps = &PortState{Name: port, Seen: true}
		m.ports[port] = ps
	}
	ps.Status, ps.Error, ps.Hello = StatusFlashing, "", nil
	m.mu.Unlock()
}

// Resume ends a Release: the next Scan asks the port again (full scan of
// that port only).
func (m *Manager) Resume(port string, flashErr error) {
	m.mu.Lock()
	if ps := m.ports[port]; ps != nil {
		ps.Status, ps.Seen = StatusLost, true
		if flashErr != nil {
			ps.Error = flashErr.Error()
		}
	}
	m.mu.Unlock()
}

// Close closes every port. The boards turn their LEDs off 2 s later
// (watchdog); an "all off" frame is sent first.
func (m *Manager) Close() {
	m.mu.Lock()
	m.closed = true
	bs := m.boards
	m.boards = map[string]*board{}
	m.ports = map[string]*PortState{}
	m.mu.Unlock()
	for _, b := range bs {
		if b.cfg != nil {
			b.conn.Frame(Bitmap(make([]bool, b.cfg.Outputs())))
		}
		b.conn.Close()
	}
}
