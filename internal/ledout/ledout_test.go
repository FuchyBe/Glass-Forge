package ledout

import (
	"bytes"
	"reflect"
	"testing"
	"time"

	"glassforge/internal/serialport"
)

var fast = Timing{Ask: 150 * time.Millisecond, Retry: 100 * time.Millisecond, Total: 500 * time.Millisecond}

func TestEncodeDecodeRoundTrip(t *testing.T) {
	var d Decoder
	var stream []byte
	stream = append(stream, 0x00, 0x7E, 0x55) // noise, a false start
	m1, _ := Encode(TFrame, []byte{0x7E, 0x01, 0xFF})
	m2, _ := Encode(TPing, nil)
	bad, _ := Encode(TTest, []byte{1, 0})
	bad[len(bad)-1] ^= 0xFF
	stream = append(stream, m1...)
	stream = append(stream, bad...)
	stream = append(stream, m2...)
	var got []Msg
	for i := range stream { // byte by byte, as a serial port gives them
		got = append(got, d.Feed(stream[i:i+1])...)
	}
	// the false start "7E 55" is dropped (unknown type), the frame is
	// read, the bad message dropped, the ping read.
	if len(got) != 2 || got[0].Type != TFrame || got[1].Type != TPing || d.BadCRC != 1 {
		t.Fatalf("messages %+v bad=%d", got, d.BadCRC)
	}
	// A false SOF with a long length inside noise does not hide the next
	// message: when its CRC fails the bytes after it are searched again.
	var d3 Decoder
	noisy := append([]byte{0x7E, TFrame, 200}, m2...)
	noisy = append(noisy, make([]byte, 200)...)
	noisy = append(noisy, m2...)
	if g := d3.Feed(noisy); len(g) < 1 || g[0].Type != TPing {
		t.Fatalf("resync %+v", g)
	}
	var d2 Decoder
	all := d2.Feed(append(append(append([]byte{}, m1...), bad...), m2...))
	if len(all) != 2 || all[0].Type != TFrame || !bytes.Equal(all[0].Payload, []byte{0x7E, 0x01, 0xFF}) || all[1].Type != TPing || d2.BadCRC != 1 {
		t.Fatalf("%+v bad=%d", all, d2.BadCRC)
	}
	if _, err := Encode(TFrame, make([]byte, 256)); err == nil {
		t.Error("256-byte payload accepted")
	}
	// CRC-8/0x07 check value of "123456789" is 0xF4
	if c := CRC8(0, []byte("123456789")...); c != 0xF4 {
		t.Errorf("crc %X", c)
	}
}

func TestHelloAndConfig(t *testing.T) {
	h := Hello{Proto: 1, Kind: KindMega, Caps: CapDirect | CapMAX7219, DigitalPin: 70, MaxDirect: 68, MaxChain: 4, Outputs: 130}
	p := EncodeHello(h, [8]byte{0xA1, 0xB2, 0xC3, 0xD4, 0xE5, 0xF6, 0x07, 0x18}, [3]byte{1, 2, 3})
	g, err := ParseHello(p)
	if err != nil || g.Serial != "A1B2C3D4E5F60718" || g.Board != "mega2560" || g.Firmware != "1.2.3" || g.Outputs != 130 || g.MaxDirect != 68 {
		t.Fatalf("%+v %v", g, err)
	}
	if _, err := ParseHello([]byte("HELLO WORLD, NOT A BOARD")); err == nil {
		t.Error("foreign hello accepted")
	}
	c := Config{Direct: []Pin{{Pin: 2}, {Pin: 13, Low: true}}, MaxCount: 2, MaxDIN: 10, MaxCLK: 11, MaxCS: 12, Intensity: 7}
	c2, err := DecodeConfig(c.Encode())
	if err != nil || !reflect.DeepEqual(c, c2) {
		t.Fatalf("%+v %v", c2, err)
	}
	if c.Outputs() != 130 || c.Output(1) != "D13" || c.Output(2) != "MAX1 DIG0 SEG DP" || c.Output(2+64+8*3+2) != "MAX2 DIG3 SEG B" {
		t.Errorf("names %d %s %s %s", c.Outputs(), c.Output(1), c.Output(2), c.Output(2+64+8*3+2))
	}
	uno := Hello{Kind: KindUno, DigitalPin: 20, MaxDirect: 18, MaxChain: 4}
	for _, bad := range []Config{
		{Direct: []Pin{{Pin: 0}}},           // serial pin
		{Direct: []Pin{{Pin: 20}}},          // no such pin
		{Direct: []Pin{{Pin: 5}, {Pin: 5}}}, // twice
		{Direct: []Pin{{Pin: 10}}, MaxCount: 1, MaxDIN: 10, MaxCLK: 11, MaxCS: 12}, // MAX pin also an output
		{MaxCount: 5}, // chain too long
	} {
		if err := bad.Check(uno); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
	if err := (Config{Direct: []Pin{{Pin: 0}}}).Check(Hello{Kind: KindProMicro, DigitalPin: 31}); err != nil {
		t.Errorf("Pro Micro pin 0: %v", err)
	}
}

func TestBitmap(t *testing.T) {
	s := make([]bool, 19)
	s[0], s[7], s[8], s[18] = true, true, true, true
	b := Bitmap(s)
	if !bytes.Equal(b, []byte{0x81, 0x01, 0x04}) {
		t.Fatalf("% X", b)
	}
	if !reflect.DeepEqual(Unpack(b, 19), s) {
		t.Error("unpack")
	}
	if u := Unpack([]byte{0xFF}, 10); !u[7] || u[8] || u[9] {
		t.Error("short bitmap must read as off")
	}
}

func fakePorts() (*serialport.Fake, *FakeBoard, *FakeBoard) {
	f := &serialport.Fake{}
	a := NewFakeBoard(KindUno, 0xA1)
	a.BootDelay = 50 * time.Millisecond
	a.Attach(f, "COM3")
	pm := NewFakeBoard(KindProMicro, 0xB2) // answers only when asked
	pm.NoBootHello = true
	pm.BootDelay = 0
	pm.Attach(f, "COM7")
	f.Add(serialport.Info{Name: "COM4", Device: `\Device\USBSER001`}, func(int) (serialport.Port, error) { return nil, serialport.ErrBusy })
	silent := NewFakeBoard(KindUno, 0xC3)
	silent.Silent = true
	silent.Attach(f, "COM5")
	f.Add(serialport.Info{Name: "COM9", Device: `\Device\BthModem0`}, func(int) (serialport.Port, error) { panic("bluetooth opened") })
	return f, a, silent
}

func TestDiscovery(t *testing.T) {
	f, a, silent := fakePorts()
	m := NewManager(f, fast)
	defer m.Close()
	m.Scan(true)
	st := map[string]PortState{}
	for _, p := range m.Ports() {
		st[p.Name] = p
	}
	if st["COM3"].Status != StatusBoard || st["COM3"].Hello.Serial != "00000000000000A1" {
		t.Errorf("COM3 %+v", st["COM3"])
	}
	if st["COM7"].Status != StatusBoard || st["COM7"].Hello.Board != "promicro" {
		t.Errorf("COM7 (asked) %+v", st["COM7"])
	}
	if st["COM4"].Status != StatusBusy || st["COM5"].Status != StatusNoAnswer || st["COM9"].Status != StatusBluetooth {
		t.Errorf("COM4 %+v COM5 %+v COM9 %+v", st["COM4"], st["COM5"], st["COM9"])
	}
	// The silent port got HELLO requests only.
	var d Decoder
	for _, msg := range d.Feed(silent.Received()) {
		if msg.Type != THello || len(msg.Payload) != 0 {
			t.Errorf("sent %X to a port that did not answer", msg.Type)
		}
	}
	// A partial scan does not reopen ports that did not answer (they may
	// belong to another program's Arduino), nor the boards connected.
	n3, n5 := f.Opens("COM3"), f.Opens("COM5")
	m.Scan(false)
	if f.Opens("COM3") != n3 || f.Opens("COM5") != n5 {
		t.Errorf("reopened: COM3 %d->%d COM5 %d->%d", n3, f.Opens("COM3"), n5, f.Opens("COM5"))
	}
	// A port plugged in later is NOT opened by the automatic scan (it may be
	// another tool's Arduino: opening resets it); Find boards (all) asks it,
	// and from then on it is a known port.
	late := NewFakeBoard(KindMega, 0xD4)
	late.BootDelay = 10 * time.Millisecond
	late.Attach(f, "COM12")
	m.Scan(false)
	if f.Opens("COM12") != 0 {
		t.Errorf("automatic scan opened a new port")
	}
	for _, p := range m.Ports() {
		if p.Name == "COM12" && p.Status != StatusIdle {
			t.Errorf("COM12 status %q, want %q", p.Status, StatusIdle)
		}
	}
	m.Scan(true)
	if _, ok := m.Connected()["00000000000000D4"]; !ok {
		t.Errorf("late board not found by Find boards: %+v", m.Ports())
	}
	if !m.known["COM12"] {
		t.Error("COM12 not remembered as a board port")
	}
	// Unplugged: lost, then gone from the list at the next scan.
	a.Unplug()
	time.Sleep(150 * time.Millisecond)
	if _, ok := m.Connected()["00000000000000A1"]; ok {
		t.Error("unplugged board still connected")
	}
	f.Remove("COM3")
	m.Scan(false)
	for _, p := range m.Ports() {
		if p.Name == "COM3" {
			t.Error("COM3 still listed")
		}
	}
}

func TestPushFramesAndTest(t *testing.T) {
	f := &serialport.Fake{}
	a := NewFakeBoard(KindUno, 0xA1)
	a.BootDelay = 10 * time.Millisecond
	a.Attach(f, "COM3")
	m := NewManager(f, fast)
	defer m.Close()
	m.Scan(true)
	cfg := Config{Direct: []Pin{{Pin: 2}, {Pin: 3}, {Pin: 4, Low: true}}, MaxCount: 1, MaxDIN: 10, MaxCLK: 11, MaxCS: 12, Intensity: 8}
	st := make([]bool, cfg.Outputs())
	st[1], st[3+9] = true, true
	if err := m.Push("00000000000000A1", cfg, st); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return reflect.DeepEqual(a.Outputs(), st) }, "frame not applied")
	if !reflect.DeepEqual(a.Config(), cfg) {
		t.Errorf("config %+v", a.Config())
	}
	// Same states: no new frame before KeepAlive.
	n := a.Frames()
	m.Push("00000000000000A1", cfg, st)
	time.Sleep(50 * time.Millisecond)
	if a.Frames() != n {
		t.Error("unchanged frame sent again at once")
	}
	time.Sleep(KeepAlive)
	m.Push("00000000000000A1", cfg, st)
	waitFor(t, func() bool { return a.Frames() == n+1 }, "keep-alive frame not sent")
	// Test: one output, frames paused meanwhile.
	if err := m.Test("00000000000000A1", cfg, 2, 300*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { o := a.Outputs(); return o[2] && !o[1] }, "test output not lit alone")
	m.Push("00000000000000A1", cfg, st)
	if o := a.Outputs(); !o[2] {
		t.Error("frame sent during the test")
	}
	time.Sleep(320 * time.Millisecond)
	m.Push("00000000000000A1", cfg, st)
	waitFor(t, func() bool { return reflect.DeepEqual(a.Outputs(), st) }, "frames did not resume after the test")
	if err := m.Test("00000000000000A1", cfg, 9999, time.Second); err == nil {
		t.Error("test of a missing output accepted")
	}
	if err := m.Test("00000000000000A1", cfg, TestAllOn, time.Second); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { o := a.Outputs(); return o[0] && o[1] && o[len(o)-1] }, "all on")
	m.StopTest("00000000000000A1")
	// A bad wiring is refused before it is sent.
	bad := Config{Direct: []Pin{{Pin: 1}}}
	if err := m.Push("00000000000000A1", bad, []bool{true}); err == nil || m.Ports()[0].ConfigError == "" {
		t.Error("bad config accepted")
	}
	// Unknown board: nothing, no error.
	if err := m.Push("FFFF", cfg, st); err != nil {
		t.Error(err)
	}
}

func TestWatchdogAndClose(t *testing.T) {
	f := &serialport.Fake{}
	a := NewFakeBoard(KindUno, 0xA1)
	a.BootDelay = 10 * time.Millisecond
	a.Attach(f, "COM3")
	m := NewManager(f, fast)
	m.Scan(true)
	cfg := Config{Direct: []Pin{{Pin: 2}}}
	m.Push("00000000000000A1", cfg, []bool{true})
	waitFor(t, func() bool { o := a.Outputs(); return len(o) == 1 && o[0] }, "not lit")
	m.Close()
	waitFor(t, func() bool { o := a.Outputs(); return len(o) == 1 && !o[0] }, "still lit after Close")
}

func TestSameSerialAndNewID(t *testing.T) {
	f := &serialport.Fake{}
	for _, n := range []string{"COM3", "COM4"} {
		b := NewFakeBoard(KindUno, 0xAA) // EEPROM copied from one board to another
		b.BootDelay = 10 * time.Millisecond
		b.Attach(f, n)
	}
	m := NewManager(f, fast)
	defer m.Close()
	m.Scan(true)
	ps := m.Ports()
	if ps[1].SameIDAs != "COM3" || len(m.Connected()) != 1 {
		t.Fatalf("%+v", ps)
	}
	if err := m.NewID("COM4"); err != nil {
		t.Fatal(err)
	}
	if len(m.Connected()) != 2 || m.Ports()[1].SameIDAs != "" {
		t.Fatalf("%+v", m.Ports())
	}
}

func TestFirmwareEmbedded(t *testing.T) {
	for _, k := range []string{"uno", "nano-old", "mega2560", "promicro"} {
		b, ok := Firmware(k)
		if !ok || !bytes.HasPrefix(b, []byte(":")) {
			t.Errorf("%s: no firmware", k)
		}
	}
	if _, ok := Firmware("../x"); ok {
		t.Error("path accepted")
	}
}

func waitFor(t *testing.T, ok func() bool, msg string) {
	t.Helper()
	for i := 0; i < 100; i++ {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal(msg)
}

func TestHealth(t *testing.T) {
	f, a, _ := fakePorts()
	m := NewManager(f, fast)
	defer m.Close()
	m.Scan(true)
	serial := "00000000000000A1"
	// as if the link had been open 10 s
	_, b := m.boardBySerial(serial)
	b.conn.opened = time.Now().Add(-10 * time.Second)
	a.mu.Lock()
	a.boot = time.Now().Add(-10 * time.Second)
	a.CRCErrors = 3
	a.BrownOut = true
	a.mu.Unlock()
	h, err := m.Health(serial)
	if err != nil || h.Restarted || h.CRCErrors != 3 || h.Uptime < 9 || h.Open < 9 {
		t.Fatalf("health %+v %v", h, err)
	}
	cfg := Config{Direct: []Pin{{Pin: 2}, {Pin: 3}}}
	if err := m.Test(serial, cfg, TestAllOn, time.Second); err != nil {
		t.Fatal(err)
	}
	h, err = m.Health(serial)
	if err != nil || !h.Restarted {
		t.Fatalf("a restart under load must be seen: %+v %v", h, err)
	}
	if _, err := m.Health("00000000000000FF"); err == nil {
		t.Error("unknown board")
	}
}
