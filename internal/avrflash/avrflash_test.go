package avrflash

import (
	"bytes"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"glassforge/internal/ledout"
	"glassforge/internal/serialport"
)

var fastOpt = Options{BootWait: 2 * time.Second, ResetPause: 10 * time.Millisecond, Tries: 5}

// fakeChip is the flash of a board behind a fake bootloader.
type fakeChip struct {
	mu    sync.Mutex
	flash []byte
	sig   [3]byte
	left  bool // the bootloader was told to start the sketch
	flip  int  // >0: corrupt the byte at this address on write (verify must fail)
}

func newChip(sig [3]byte, size int) *fakeChip {
	f := make([]byte, size)
	for i := range f {
		f[i] = 0xFF
	}
	return &fakeChip{flash: f, sig: sig}
}

func (c *fakeChip) write(a int, d []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	copy(c.flash[a:], d)
	if c.flip > 0 && c.flip >= a && c.flip < a+len(d) {
		c.flash[c.flip] ^= 0xFF
	}
}

func readN(dev *serialport.End, n int) ([]byte, bool) {
	b := make([]byte, n)
	return b, serialport.ReadFull(dev, b, 2*time.Second) == nil
}

// optiboot speaks STK500v1 at the given baud only.
func optiboot(c *fakeChip, baud int) func(int) (serialport.Port, error) {
	return func(b int) (serialport.Port, error) {
		host, dev := serialport.Pipe("COM3")
		go func() {
			if b != baud {
				return // wrong speed: silence
			}
			var addr int
			for !dev.Closed() {
				h, ok := readN(dev, 1)
				if !ok {
					continue
				}
				ok1 := func(extra ...byte) { dev.Write(append(append([]byte{0x14}, extra...), 0x10)) }
				switch h[0] {
				case 0x30, 0x50, 0x51:
					readN(dev, 1)
					if h[0] == 0x51 {
						c.mu.Lock()
						c.left = true
						c.mu.Unlock()
					}
					ok1()
				case 0x75:
					readN(dev, 1)
					ok1(c.sig[:]...)
				case 0x55:
					a, _ := readN(dev, 3)
					addr = (int(a[0]) | int(a[1])<<8) * 2
					ok1()
				case 0x64:
					hd, _ := readN(dev, 3)
					n := int(hd[0])<<8 | int(hd[1])
					d, _ := readN(dev, n+1)
					c.write(addr, d[:n])
					ok1()
				case 0x74:
					hd, _ := readN(dev, 4)
					n := int(hd[0])<<8 | int(hd[1])
					c.mu.Lock()
					d := append([]byte(nil), c.flash[addr:addr+n]...)
					c.mu.Unlock()
					ok1(d...)
				}
			}
		}()
		return host, nil
	}
}

// stk500v2Boot is the Mega 2560 bootloader.
func stk500v2Boot(c *fakeChip) func(int) (serialport.Port, error) {
	return func(int) (serialport.Port, error) {
		host, dev := serialport.Pipe("COM4")
		go func() {
			var addr int
			for !dev.Closed() {
				h, ok := readN(dev, 5)
				if !ok {
					continue
				}
				n := int(h[2])<<8 | int(h[3])
				rest, _ := readN(dev, n+1)
				body := rest[:n]
				reply := func(r ...byte) { dev.Write(v2Frame(h[1], append([]byte{body[0], 0}, r...))) }
				switch body[0] {
				case v2SignOn:
					reply(8, 'A', 'V', 'R', 'I', 'S', 'P', '_', '2')
				case v2ReadSig:
					reply(c.sig[body[4]], 0)
				case v2Enter, v2Leave:
					reply()
				case v2LoadAdr:
					w := int(body[1]&0x7F)<<24 | int(body[2])<<16 | int(body[3])<<8 | int(body[4])
					if body[1]&0x80 == 0 {
						dev.Write(v2Frame(h[1], []byte{body[0], 0xC0})) // as the real one needs bit 31 for >64K
						continue
					}
					addr = w * 2
					reply()
				case v2ProgFlash:
					k := int(body[1])<<8 | int(body[2])
					c.write(addr, body[10:10+k])
					reply()
				case v2ReadFlash:
					k := int(body[1])<<8 | int(body[2])
					c.mu.Lock()
					d := append([]byte(nil), c.flash[addr:addr+k]...)
					c.mu.Unlock()
					reply(append(d, 0)...)
				}
			}
		}()
		return host, nil
	}
}

// caterina: the sketch port COM8 restarts into the bootloader on COM9
// after the 1200-baud touch.
func caterina(f *serialport.Fake, c *fakeChip) {
	f.Add(serialport.Info{Name: "COM8"}, func(baud int) (serialport.Port, error) {
		host, dev := serialport.Pipe("COM8")
		dev.OnLine = func(b int, dtr bool) {
			if b == 1200 && !dtr {
				go func() {
					time.Sleep(30 * time.Millisecond)
					f.Remove("COM8")
					f.Add(serialport.Info{Name: "COM9"}, caterinaBoot(c))
				}()
			}
		}
		host.SetBaud(baud)
		return host, nil
	})
}

func caterinaBoot(c *fakeChip) func(int) (serialport.Port, error) {
	return func(int) (serialport.Port, error) {
		host, dev := serialport.Pipe("COM9")
		go func() {
			var addr int
			for !dev.Closed() {
				h, ok := readN(dev, 1)
				if !ok {
					continue
				}
				switch h[0] {
				case 'S':
					dev.Write([]byte("CATERIN"))
				case 's':
					dev.Write([]byte{c.sig[2], c.sig[1], c.sig[0]})
				case 'P', 'e', 'L':
					dev.Write([]byte{'\r'})
				case 'E':
					c.mu.Lock()
					c.left = true
					c.mu.Unlock()
					dev.Write([]byte{'\r'})
				case 'A':
					a, _ := readN(dev, 2)
					addr = (int(a[0])<<8 | int(a[1])) * 2
					dev.Write([]byte{'\r'})
				case 'B':
					hd, _ := readN(dev, 3)
					n := int(hd[0])<<8 | int(hd[1])
					d, _ := readN(dev, n)
					c.write(addr, d)
					dev.Write([]byte{'\r'})
				case 'g':
					hd, _ := readN(dev, 3)
					n := int(hd[0])<<8 | int(hd[1])
					c.mu.Lock()
					d := append([]byte(nil), c.flash[addr:addr+n]...)
					c.mu.Unlock()
					dev.Write(d)
				}
			}
		}()
		return host, nil
	}
}

func image(t *testing.T, kind string) []byte {
	h, ok := ledout.Firmware(kind)
	if !ok {
		t.Fatal("no firmware " + kind)
	}
	img, err := ParseHex(h)
	if err != nil {
		t.Fatal(err)
	}
	return img
}

func TestParseHex(t *testing.T) {
	img, err := ParseHex([]byte(":0400000001020304F2\n:02000004000AF0\n:00000001FF\n"))
	if err != nil || !bytes.Equal(img, []byte{1, 2, 3, 4}) {
		t.Fatalf("% X %v", img, err)
	}
	for _, bad := range []string{":0400000001020304F3\n:00000001FF\n", ":0400000001020304F2\n", "garbage", ":00000001FF\n"} {
		if _, err := ParseHex([]byte(bad)); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	for _, k := range []string{"uno", "mega2560", "promicro"} {
		if img := image(t, k); len(img) < 1000 || len(img) > Targets[k].MaxSize {
			t.Errorf("%s: %d bytes", k, len(img))
		}
	}
}

func TestFlashOptiboot(t *testing.T) {
	f := &serialport.Fake{}
	c := newChip(Targets["uno"].Signature, 32768)
	f.Add(serialport.Info{Name: "COM3"}, optiboot(c, 115200))
	hexf, _ := ledout.Firmware("uno")
	var phases []string
	if _, err := Flash(f, "COM3", "uno", hexf, fastOpt, func(p string, d, n int) {
		if len(phases) == 0 || phases[len(phases)-1] != p {
			phases = append(phases, p)
		}
	}); err != nil {
		t.Fatal(err)
	}
	img := image(t, "uno")
	if !bytes.Equal(c.flash[:len(img)], img) || !c.left {
		t.Fatal("flash content")
	}
	if strings.Join(phases, ",") != "reset,write,verify,done" {
		t.Errorf("phases %v", phases)
	}
	// An old Nano (57600) does not answer at 115200.
	c2 := newChip(Targets["uno"].Signature, 32768)
	f.Add(serialport.Info{Name: "COM5"}, optiboot(c2, 57600))
	if _, err := Flash(f, "COM5", "uno", hexf, fastOpt, nil); err == nil || !strings.Contains(err.Error(), "old bootloader") {
		t.Fatalf("err %v", err)
	}
	if _, err := Flash(f, "COM5", "nano-old", hexf, fastOpt, nil); err != nil {
		t.Fatal(err)
	}
	// Wrong chip: refused before writing.
	c3 := newChip(Targets["mega2560"].Signature, 32768)
	f.Add(serialport.Info{Name: "COM6"}, optiboot(c3, 115200))
	if _, err := Flash(f, "COM6", "uno", hexf, fastOpt, nil); err == nil || c3.flash[0] != 0xFF {
		t.Fatalf("wrong chip written: %v", err)
	}
	// A bad write is caught by the verify.
	c4 := newChip(Targets["uno"].Signature, 32768)
	c4.flip = 300
	f.Add(serialport.Info{Name: "COM7"}, optiboot(c4, 115200))
	if _, err := Flash(f, "COM7", "uno", hexf, fastOpt, nil); err == nil || !strings.Contains(err.Error(), "verify failed at 0x12c") {
		t.Fatalf("verify: %v", err)
	}
	// Busy port.
	f.Add(serialport.Info{Name: "COM10"}, func(int) (serialport.Port, error) { return nil, serialport.ErrBusy })
	if _, err := Flash(f, "COM10", "uno", hexf, fastOpt, nil); err != serialport.ErrBusy {
		t.Fatalf("busy: %v", err)
	}
}

func TestFlashMega(t *testing.T) {
	f := &serialport.Fake{}
	c := newChip(Targets["mega2560"].Signature, 1<<18)
	f.Add(serialport.Info{Name: "COM4"}, stk500v2Boot(c))
	hexf, _ := ledout.Firmware("mega2560")
	if _, err := Flash(f, "COM4", "mega2560", hexf, fastOpt, nil); err != nil {
		t.Fatal(err)
	}
	img := image(t, "mega2560")
	if !bytes.Equal(c.flash[:len(img)], img) {
		t.Fatal("flash content")
	}
	// the old Mega bootloader enters its monitor on "!!!" in the data
	if bytes.Contains(img, []byte("!!!")) {
		t.Error(`the Mega firmware contains "!!!": old Mega bootloaders hang on it`)
	}
}

func TestFlashProMicro(t *testing.T) {
	f := &serialport.Fake{}
	c := newChip(Targets["promicro"].Signature, 32768)
	caterina(f, c)
	hexf, _ := ledout.Firmware("promicro")
	bp, err := Flash(f, "COM8", "promicro", hexf, fastOpt, nil)
	if err != nil {
		t.Fatal(err)
	}
	img := image(t, "promicro")
	if bp != "COM9" || !bytes.Equal(c.flash[:len(img)], img) || !c.left {
		t.Fatalf("bootloader port %q", bp)
	}
}

func TestTooBig(t *testing.T) {
	var b strings.Builder
	for a := 0; a < 33000; a += 16 {
		line := []byte{16, byte(a >> 8), byte(a), 0}
		line = append(line, make([]byte, 16)...)
		var s byte
		for _, x := range line {
			s += x
		}
		fmt.Fprintf(&b, ":%X%02X\n", line, -s)
	}
	b.WriteString(":00000001FF\n")
	if _, err := Flash(&serialport.Fake{}, "COM1", "uno", []byte(b.String()), fastOpt, nil); err == nil || !strings.Contains(err.Error(), "the board takes") {
		t.Fatal(err)
	}
}
