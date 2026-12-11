package rtt

import (
	"fmt"
	"net"
	"path/filepath"
	"strconv"
	"strings"

	"glassforge/internal/bmsdir"
)

// Several PCs: BMS runs on the main PC with RTTServer; a display PC runs
// RTTClient (a copy of the Tools\RTTRemote folder, no BMS install needed)
// with NETWORKED = 1 and HOST = the main PC. With DATA_F4 / DATA_BMS /
// STRING_STR = 1, RTTClient also mirrors BMS shared memory on the display
// PC, so that the instruments of Glass Forge (and any shared memory tool)
// work there as on the main PC.

// MirrorKeys are the shared memory areas RTTClient re-creates on the
// display PC for the instruments: FlightData, FlightData2 and StringData.
var MirrorKeys = []string{"DATA_F4", "DATA_BMS", "STRING_STR"}

// DefaultPort is the port of RTTServer when the file gives none.
const DefaultPort = 44000

// Net is the network part of an RTTClient.ini.
type Net struct {
	Networked bool   `json:"networked"`
	Host      string `json:"host"`
	Port      int    `json:"port"`
	Mirror    bool   `json:"mirror"` // every MirrorKeys is 1
}

// Net reads NETWORKED, HOST, PORT and the shared memory mirror.
func (f *File) Net() Net {
	n := Net{Networked: f.Int("NETWORKED", 0) != 0, Port: f.Int("PORT", DefaultPort), Mirror: true}
	n.Host, _ = f.Value("HOST")
	for _, k := range MirrorKeys {
		if f.Int(k, 0) == 0 {
			n.Mirror = false
		}
	}
	return n
}

// ValidHost accepts an IPv4 or IPv6 address or a computer name.
func ValidHost(h string) error {
	h = strings.TrimSpace(h)
	if h == "" {
		return fmt.Errorf("give the address of the PC running BMS")
	}
	if net.ParseIP(h) != nil {
		return nil
	}
	if len(h) > 253 {
		return fmt.Errorf("address too long")
	}
	for _, c := range h {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '.') {
			return fmt.Errorf("%q is not an address or a computer name (no port here: it has its own field)", h)
		}
	}
	return nil
}

// ValidPort accepts 1024..65535.
func ValidPort(p int) error {
	if p < 1024 || p > 65535 {
		return fmt.Errorf("port %d: give a port between 1024 and 65535 (BMS uses %d)", p, DefaultPort)
	}
	return nil
}

// SetNet writes the network settings. Mirror false leaves the DATA_ /
// STRING_ lines as they are (another tool may use them); true sets them to
// 1. Missing keys are added under "# Glass Forge".
func (f *File) SetNet(n Net) error {
	if n.Networked {
		if err := ValidHost(n.Host); err != nil {
			return err
		}
	}
	if err := ValidPort(n.Port); err != nil {
		return err
	}
	f.setInt("NETWORKED", b2i(n.Networked), true)
	if h := strings.TrimSpace(n.Host); h != "" {
		f.setString("HOST", h, true)
	}
	f.setInt("PORT", n.Port, true)
	if n.Mirror {
		for _, k := range MirrorKeys {
			f.setInt(k, 1, true)
		}
	}
	return nil
}

// setString is setInt for a text value.
func (f *File) setString(key, v string, add bool) {
	found := false
	for i := range f.lines {
		l := &f.lines[i]
		if l.key != key {
			continue
		}
		found = true
		if l.text[l.v0:l.v1] == v {
			continue
		}
		l.text = l.text[:l.v0] + v + l.text[l.v1:]
		l.v1 = l.v0 + len(v)
	}
	if found || !add {
		return
	}
	if !f.hasSection() {
		if n := len(f.lines); n > 0 && f.lines[n-1].eol == "" {
			f.lines[n-1].eol = f.eol
		}
		f.lines = append(f.lines, line{text: Section, eol: f.eol})
	}
	if n := len(f.lines); n > 0 && f.lines[n-1].eol == "" {
		f.lines[n-1].eol = f.eol
	}
	f.lines = append(f.lines, parseLine(key+" = "+v, f.eol))
}

// ---- RTTServer.ini (main PC) ----

// FindServer returns Tools\RTTRemote\RTTServer.ini of the BMS folder.
func FindServer(base string) (string, bool) {
	if p := bmsdir.Find(base, "Tools", "RTTRemote", "RTTServer.ini"); p != "" {
		return p, true
	}
	dir := bmsdir.Find(base, "Tools", "RTTRemote")
	if dir == "" {
		dir = filepath.Join(base, "Tools", "RTTRemote")
	}
	return filepath.Join(dir, "RTTServer.ini"), false
}

// Server is what Glass Forge reads and sets in RTTServer.ini (same text
// format as RTTClient.ini: Parse reads it).
type Server struct {
	Host string `json:"host"` // address RTTServer listens on
	Port int    `json:"port"`
	// Local: HOST is a loopback address, so the display PCs cannot connect.
	Local bool `json:"local"`
}

// Server reads HOST and PORT of an RTTServer.ini.
func (f *File) Server() Server {
	s := Server{Port: f.Int("PORT", DefaultPort)}
	s.Host, _ = f.Value("HOST")
	if ip := net.ParseIP(strings.TrimSpace(s.Host)); ip != nil && ip.IsLoopback() {
		s.Local = true
	}
	if strings.EqualFold(strings.TrimSpace(s.Host), "localhost") {
		s.Local = true
	}
	return s
}

// OpenServer makes RTTServer listen on every address of the main PC
// (HOST = 0.0.0.0) when it listens on localhost only, and sets the port.
// Any other HOST (a chosen network card) is kept.
func (f *File) OpenServer(port int) error {
	if err := ValidPort(port); err != nil {
		return err
	}
	if f.Server().Local {
		f.setString("HOST", "0.0.0.0", true)
	} else if _, ok := f.Value("HOST"); !ok {
		f.setString("HOST", "0.0.0.0", true)
	}
	f.setInt("PORT", port, true)
	return nil
}

// PortText is the port for the page ("44000").
func PortText(p int) string { return strconv.Itoa(p) }
