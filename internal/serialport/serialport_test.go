package serialport

import (
	"errors"
	"testing"
	"time"
)

func TestPipeAndFake(t *testing.T) {
	h, d := Pipe("COM3")
	var gotBaud int
	var gotDTR bool
	d.OnLine = func(b int, dtr bool) { gotBaud, gotDTR = b, dtr }
	h.SetBaud(1200)
	h.SetDTR(true)
	if gotBaud != 1200 || !gotDTR {
		t.Errorf("line %d %v", gotBaud, gotDTR)
	}
	h.Write([]byte("abc"))
	b := make([]byte, 3)
	if err := ReadFull(d, b, time.Second); err != nil || string(b) != "abc" {
		t.Fatalf("%q %v", b, err)
	}
	h.SetReadTimeout(30 * time.Millisecond)
	start := time.Now()
	if n, err := h.Read(b); n != 0 || err != nil || time.Since(start) < 25*time.Millisecond {
		t.Errorf("empty read %d %v %v", n, err, time.Since(start))
	}
	h.Close()
	if _, err := d.Read(b); err == nil || !d.Closed() {
		t.Error("closed pipe still reads")
	}

	var f Fake
	f.Add(Info{Name: "COM10"}, func(int) (Port, error) { return nil, ErrBusy })
	f.Add(Info{Name: "COM2", Device: `\Device\BthModem0`}, func(int) (Port, error) { h, _ := Pipe("COM2"); return h, nil })
	l, _ := f.List()
	if len(l) != 2 || l[0].Name != "COM2" || !l[0].Bluetooth() || l[1].Bluetooth() {
		t.Fatalf("%+v", l)
	}
	if _, err := f.Open("COM10", 115200); !errors.Is(err, ErrBusy) || f.Opens("COM10") != 1 {
		t.Error("busy")
	}
	if _, err := f.Open("COM99", 115200); !errors.Is(err, ErrNotFound) {
		t.Error("missing")
	}
}
