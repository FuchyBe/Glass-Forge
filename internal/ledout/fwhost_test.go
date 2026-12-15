package ledout

import (
	"bufio"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"glassforge/internal/serialport"
)

// The real firmware (firmware/glassforge-led), compiled for the PC with a
// stand-in for the Arduino core (testdata/fwhost), driven by the Go side of
// the protocol. Skipped when no C++ compiler is installed.

type procPort struct {
	cmd  *exec.Cmd
	in   io.WriteCloser
	mu   sync.Mutex
	buf  []byte
	sig  chan struct{}
	rt   time.Duration
	dead bool
}

func (p *procPort) Name() string { return "FWHOST" }
func (p *procPort) Read(b []byte) (int, error) {
	end := time.Now().Add(p.rt)
	for {
		p.mu.Lock()
		if len(p.buf) > 0 {
			n := copy(b, p.buf)
			p.buf = p.buf[n:]
			p.mu.Unlock()
			return n, nil
		}
		dead := p.dead
		p.mu.Unlock()
		if dead {
			return 0, io.EOF
		}
		if time.Now().After(end) {
			return 0, nil
		}
		select {
		case <-p.sig:
		case <-time.After(10 * time.Millisecond):
		}
	}
}
func (p *procPort) Write(b []byte) (int, error)          { return p.in.Write(b) }
func (p *procPort) SetReadTimeout(d time.Duration) error { p.rt = d; return nil }
func (p *procPort) SetBaud(int) error                    { return nil }
func (p *procPort) SetDTR(bool) error                    { return nil }
func (p *procPort) Flush() error                         { return nil }
func (p *procPort) Close() error {
	p.in.Close()
	p.mu.Lock()
	p.dead = true
	p.mu.Unlock()
	return nil
}

type pinLog struct {
	mu    sync.Mutex
	lines []string
}

func (l *pinLog) wait(t *testing.T, line string) {
	t.Helper()
	for i := 0; i < 300; i++ {
		l.mu.Lock()
		for _, s := range l.lines {
			if s == line {
				l.mu.Unlock()
				return
			}
		}
		l.mu.Unlock()
		time.Sleep(10 * time.Millisecond)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	t.Fatalf("firmware never did %q; it did:\n%s", line, strings.Join(l.lines, "\n"))
}

func (l *pinLog) clear() {
	l.mu.Lock()
	l.lines = nil
	l.mu.Unlock()
}

func buildFirmwareHost(t *testing.T) string {
	cxx, err := exec.LookPath("c++")
	if err != nil {
		t.Skip("no C++ compiler")
	}
	bin := filepath.Join(t.TempDir(), "fwhost")
	out, err := exec.Command(cxx, "-std=gnu++11", "-Wall", "-D__AVR_ATmega328P__", "-Itestdata/fwhost",
		"-x", "c++", "../../firmware/glassforge-led/glassforge-led.ino", "testdata/fwhost/host.cpp", "-o", bin).CombinedOutput()
	if err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	return bin
}

func startFirmware(t *testing.T, bin string) (*procPort, *pinLog) {
	cmd := exec.Command(bin)
	cmd.Env = append(os.Environ(), "MAX_DIN=10", "MAX_CLK=11", "MAX_CS=12", "EEPROM_SERIAL=1")
	in, _ := cmd.StdinPipe()
	out, _ := cmd.StdoutPipe()
	errp, _ := cmd.StderrPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	p := &procPort{cmd: cmd, in: in, sig: make(chan struct{}, 1), rt: 100 * time.Millisecond}
	go func() {
		b := make([]byte, 256)
		for {
			n, err := out.Read(b)
			p.mu.Lock()
			p.buf = append(p.buf, b[:n]...)
			if err != nil {
				p.dead = true
			}
			p.mu.Unlock()
			select {
			case p.sig <- struct{}{}:
			default:
			}
			if err != nil {
				return
			}
		}
	}()
	l := &pinLog{}
	go func() {
		s := bufio.NewScanner(errp)
		for s.Scan() {
			l.mu.Lock()
			l.lines = append(l.lines, s.Text())
			l.mu.Unlock()
		}
	}()
	t.Cleanup(func() { p.Close(); cmd.Process.Kill(); cmd.Wait() })
	return p, l
}

func TestRealFirmwareOnHost(t *testing.T) {
	bin := buildFirmwareHost(t)
	port, pins := startFirmware(t, bin)
	f := &serialport.Fake{}
	f.Add(serialport.Info{Name: "COM1"}, func(int) (serialport.Port, error) { return port, nil })
	c, err := Probe(f, "COM1", fast)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if c.Hello.Serial != "1011121314151617" || c.Hello.Board != "uno" || c.Hello.Firmware != FirmwareVersion || c.Hello.MaxDirect != 18 || c.Hello.DigitalPin != 20 {
		t.Fatalf("hello %+v", c.Hello)
	}
	cfg := Config{Direct: []Pin{{Pin: 2}, {Pin: 3, Low: true}}, MaxCount: 2, MaxDIN: 10, MaxCLK: 11, MaxCS: 12, Intensity: 5}
	if err := c.Configure(cfg); err != nil {
		t.Fatal(err)
	}
	if c.Hello.Outputs != 130 {
		t.Errorf("outputs %d", c.Hello.Outputs)
	}
	pins.wait(t, "PIN 3 1") // active low: off = high
	st := make([]bool, cfg.Outputs())
	st[0], st[1], st[2+64+8*3+2] = true, true, true // D2, D3, MAX2 DIG3 SEG B
	c.Frame(Bitmap(st))
	pins.wait(t, "PIN 2 1")
	pins.wait(t, "PIN 3 0")
	pins.wait(t, "MAX 1 3 32") // segment B = bit 5
	// A bad wiring is refused by the firmware too (sent raw, past Check).
	m, err := c.request(TConfig, Config{Direct: []Pin{{Pin: 1}}}.Encode(), TConfig|TReply, time.Second)
	if err != nil || m.Payload[0] != StReservedPin || m.Payload[1] != 1 {
		t.Fatalf("pin 1 accepted: %v %v", m, err)
	}
	if err := c.Configure(cfg); err != nil { // the refused config left the old one; set again
		t.Fatal(err)
	}
	// Noise and a broken message do not stop it.
	c.port.Write([]byte{0x00, 0x7E, 0x7E, 0x42, 0x7E, TFrame, 3, 1, 2})
	time.Sleep(150 * time.Millisecond) // byte gap: the half message is dropped
	pins.clear()
	if err := c.Test(1); err != nil { // D3 alone
		t.Fatal(err)
	}
	pins.wait(t, "PIN 3 0")
	if err := c.Test(9999); err == nil {
		t.Error("test of a missing output accepted")
	}
	frames, _, _, err := c.Ping()
	if err != nil || frames < 1 {
		t.Errorf("ping %d %v", frames, err)
	}
	// Watchdog: a frame, then silence: everything off after 2 s.
	pins.clear()
	c.Frame(Bitmap(st))
	pins.wait(t, "PIN 2 1")
	time.Sleep(2300 * time.Millisecond)
	pins.wait(t, "PIN 2 0")
	pins.wait(t, "PIN 3 1")
	pins.wait(t, "MAX 1 3 0")
}
