// Package lan lets the copies of Glass Forge of one home cockpit find each
// other on the local network: each copy sends a small beacon (UDP broadcast,
// every few seconds) saying who it is (PC name, main PC running BMS or
// display PC, RTT port, what it shows), and lists the beacons it hears.
//
// It only announces and listens: no command, no file and no BMS data goes
// through it (the BMS data reach a display PC through RTTClient). Off by
// default: the builder turns it on (Screens › Several PCs). The packets stay
// in the local network (broadcast, not routed).
package lan

import (
	"encoding/json"
	"net"
	"sort"
	"strconv"
	"sync"
	"time"
)

// Port is the UDP port of the beacons.
const Port = 44045

// Every is the time between two beacons; a peer silent for Expire is gone.
const (
	Every  = 3 * time.Second
	Expire = 10 * time.Second
)

// Beacon is what one copy says about itself.
type Beacon struct {
	App     string   `json:"app"` // "glassforge"
	V       int      `json:"v"`   // 1
	ID      string   `json:"id"`  // random, per install
	Name    string   `json:"name"`
	Version string   `json:"version"`
	Role    string   `json:"role"` // "main" (BMS here) or "display"
	RTTPort int      `json:"rttPort,omitempty"`
	BMSData bool     `json:"bmsData"`        // BMS data seen (shared memory, or mirrored by RTTClient)
	RTT     []string `json:"rtt,omitempty"`  // RTT displays used on this PC
	Inst    []string `json:"inst,omitempty"` // instrument windows shown
	Glass   []string `json:"glass,omitempty"`
}

// Peer is a beacon heard, with where it came from.
type Peer struct {
	Beacon
	Addr string    `json:"addr"`
	Seen time.Time `json:"seen"`
	Age  float64   `json:"age"` // seconds since the last beacon
}

// Lan runs the beacon and the listener.
type Lan struct {
	// Port to listen on and to send to (Port when 0); Targets: extra
	// addresses ("host:port") to send to (tests).
	Port    int
	Targets []string

	mu     sync.Mutex
	me     func() Beacon
	myID   string
	conn   *net.UDPConn
	peers  map[string]Peer
	stop   chan struct{}
	err    string
	sent   int
	closed bool
}

// Start begins announcing me() and listening. Calling Start again restarts.
func (l *Lan) Start(me func() Beacon) error {
	l.Stop()
	port := l.Port
	if port == 0 {
		port = Port
	}
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{Port: port})
	l.mu.Lock()
	defer l.mu.Unlock()
	if err != nil {
		l.err = err.Error()
		return err
	}
	l.err, l.me, l.conn, l.stop, l.closed = "", me, conn, make(chan struct{}), false
	l.myID = me().ID
	if l.peers == nil {
		l.peers = map[string]Peer{}
	}
	go l.listen(conn)
	go l.announce(conn, port, l.stop)
	return nil
}

// Stop ends both and forgets the peers.
func (l *Lan) Stop() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.stop != nil {
		close(l.stop)
		l.stop = nil
	}
	if l.conn != nil {
		l.conn.Close()
		l.conn = nil
	}
	l.peers = map[string]Peer{}
	l.closed = true
}

// On reports whether it runs.
func (l *Lan) On() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.conn != nil
}

// Err is the last error (port taken…), "" if none.
func (l *Lan) Err() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.err
}

// Peers returns the other copies heard recently, main PCs first then by name.
func (l *Lan) Peers() []Peer {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	out := []Peer{}
	for id, p := range l.peers {
		if now.Sub(p.Seen) > Expire {
			delete(l.peers, id)
			continue
		}
		p.Age = now.Sub(p.Seen).Seconds()
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool {
		if (out[i].Role == "main") != (out[j].Role == "main") {
			return out[i].Role == "main"
		}
		return out[i].Name < out[j].Name
	})
	return out
}

func (l *Lan) announce(conn *net.UDPConn, port int, stop chan struct{}) {
	t := time.NewTicker(Every)
	defer t.Stop()
	for {
		l.mu.Lock()
		me := l.me
		targets := append([]string(nil), l.Targets...)
		l.mu.Unlock()
		b := me()
		b.App, b.V = "glassforge", 1
		if msg, err := json.Marshal(b); err == nil && len(msg) < 1400 {
			dsts := broadcastAddrs(port)
			for _, t := range targets {
				if a, err := net.ResolveUDPAddr("udp4", t); err == nil {
					dsts = append(dsts, a)
				}
			}
			for _, a := range dsts {
				if _, err := conn.WriteToUDP(msg, a); err == nil {
					l.mu.Lock()
					l.sent++
					l.mu.Unlock()
				}
			}
		}
		select {
		case <-stop:
			return
		case <-t.C:
		}
	}
}

func (l *Lan) listen(conn *net.UDPConn) {
	buf := make([]byte, 2048)
	for {
		n, from, err := conn.ReadFromUDP(buf)
		if err != nil {
			return // closed
		}
		var b Beacon
		if json.Unmarshal(buf[:n], &b) != nil || b.App != "glassforge" || b.V != 1 || b.ID == "" || len(b.ID) > 64 {
			continue
		}
		l.mu.Lock()
		if b.ID != l.myID && !l.closed {
			if len(b.Name) > 64 {
				b.Name = b.Name[:64]
			}
			if b.Role != "main" {
				b.Role = "display"
			}
			if len(l.peers) < 64 || l.peers[b.ID].ID != "" {
				l.peers[b.ID] = Peer{Beacon: b, Addr: from.IP.String(), Seen: time.Now()}
			}
		}
		l.mu.Unlock()
	}
}

// broadcastAddrs: 255.255.255.255 and the broadcast address of each IPv4
// network of this PC (some routers drop the first one).
func broadcastAddrs(port int) []*net.UDPAddr {
	out := []*net.UDPAddr{{IP: net.IPv4bcast, Port: port}}
	ifs, _ := net.Interfaces()
	for _, in := range ifs {
		if in.Flags&net.FlagUp == 0 || in.Flags&net.FlagBroadcast == 0 || in.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := in.Addrs()
		for _, a := range addrs {
			n, ok := a.(*net.IPNet)
			if !ok || n.IP.To4() == nil {
				continue
			}
			ip := n.IP.To4()
			m := net.IP(n.Mask).To4()
			if m == nil {
				continue
			}
			bc := make(net.IP, 4)
			for i := range bc {
				bc[i] = ip[i] | ^m[i]
			}
			out = append(out, &net.UDPAddr{IP: bc, Port: port})
		}
	}
	return out
}

// LocalAddrs lists the IPv4 addresses of this PC on its local networks
// (for the page: "this PC is 192.168.1.20").
func LocalAddrs() []string {
	out := []string{}
	ifs, _ := net.Interfaces()
	for _, in := range ifs {
		if in.Flags&net.FlagUp == 0 || in.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := in.Addrs()
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && !n.IP.IsLinkLocalUnicast() {
				out = append(out, n.IP.String())
			}
		}
	}
	return out
}

// Addr formats host:port.
func Addr(host string, port int) string { return net.JoinHostPort(host, strconv.Itoa(port)) }
