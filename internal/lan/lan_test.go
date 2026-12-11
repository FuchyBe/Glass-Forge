package lan

import (
	"net"
	"testing"
	"time"
)

// Two copies on this machine (two ports, unicast targets) hear each other,
// not themselves; a stopped copy expires.
func TestTwoCopiesFindEachOther(t *testing.T) {
	a := &Lan{Port: 44145, Targets: []string{"127.0.0.1:44146"}}
	b := &Lan{Port: 44146, Targets: []string{"127.0.0.1:44145"}}
	if err := a.Start(func() Beacon { return Beacon{ID: "A", Name: "COCKPIT", Role: "main", RTTPort: 44000} }); err != nil {
		t.Skip("UDP not available:", err)
	}
	defer a.Stop()
	if err := b.Start(func() Beacon { return Beacon{ID: "B", Name: "DISPLAYS", Role: "screen", Inst: []string{"adi"}} }); err != nil {
		t.Fatal(err)
	}
	defer b.Stop()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && (len(a.Peers()) == 0 || len(b.Peers()) == 0) {
		time.Sleep(50 * time.Millisecond)
	}
	pa, pb := a.Peers(), b.Peers()
	if len(pa) != 1 || pa[0].ID != "B" || pa[0].Role != "display" || pa[0].Addr != "127.0.0.1" || pa[0].Inst[0] != "adi" {
		t.Fatalf("a heard %+v", pa)
	}
	if len(pb) != 1 || pb[0].ID != "A" || pb[0].Role != "main" || pb[0].RTTPort != 44000 {
		t.Fatalf("b heard %+v", pb)
	}
	b.Stop()
	if b.On() || len(b.Peers()) != 0 {
		t.Error("b still on")
	}
}

// Garbage and foreign packets are ignored.
func TestIgnoresForeignPackets(t *testing.T) {
	a := &Lan{Port: 44147}
	if err := a.Start(func() Beacon { return Beacon{ID: "A"} }); err != nil {
		t.Skip(err)
	}
	defer a.Stop()
	c, err := net.Dial("udp4", "127.0.0.1:44147")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []string{"hello", `{"app":"other","v":1,"id":"X"}`, `{"app":"glassforge","v":2,"id":"Y"}`, `{"app":"glassforge","v":1,"id":""}`, `{"app":"glassforge","v":1,"id":"A"}`} {
		c.Write([]byte(m))
	}
	c.Close()
	time.Sleep(200 * time.Millisecond)
	if p := a.Peers(); len(p) != 0 {
		t.Errorf("accepted %+v", p)
	}
}
