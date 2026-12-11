package rtt

import (
	"os"
	"strings"
	"testing"
)

func TestNetClientRoundTrip(t *testing.T) {
	src := "### RTT Client\r\nRENDERER = 0\r\nNETWORKED = 0\r\nFPS = 30\r\nHOST = 127.0.0.1\r\nPORT = 44000\r\nDATA_F4 = 0\r\nDATA_BMS = 0\r\n"
	f := Parse(src)
	if n := f.Net(); n.Networked || n.Host != "127.0.0.1" || n.Port != 44000 || n.Mirror {
		t.Fatalf("read %+v", n)
	}
	if err := f.SetNet(Net{Networked: true, Host: "192.168.1.20", Port: 44000, Mirror: true}); err != nil {
		t.Fatal(err)
	}
	out := f.String()
	for _, want := range []string{"NETWORKED = 1\r\n", "HOST = 192.168.1.20\r\n", "DATA_F4 = 1\r\n", "DATA_BMS = 1\r\n", "# Glass Forge\r\nSTRING_STR = 1\r\n", "FPS = 30\r\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	if n := Parse(out).Net(); !n.Networked || !n.Mirror || n.Host != "192.168.1.20" {
		t.Errorf("re-read %+v", n)
	}
	// mirror false keeps the DATA_ lines
	g := Parse(out)
	g.SetNet(Net{Networked: false, Host: "192.168.1.20", Port: 44000})
	if !strings.Contains(g.String(), "DATA_F4 = 1") || !strings.Contains(g.String(), "NETWORKED = 0") {
		t.Errorf("mirror off changed the DATA lines:\n%s", g.String())
	}
	for _, bad := range []Net{{Networked: true, Host: "", Port: 44000}, {Networked: true, Host: "1.2.3.4:44000", Port: 44000}, {Networked: true, Host: "pc", Port: 80}} {
		if err := Parse(src).SetNet(bad); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
	if err := Parse(src).SetNet(Net{Networked: true, Host: "COCKPIT-PC", Port: 44001}); err != nil {
		t.Error(err)
	}
}

func TestServerIni(t *testing.T) {
	b, err := os.ReadFile("../../testdata/bms/Tools/RTTRemote/RTTServer.ini")
	if err != nil {
		t.Skip("no testdata")
	}
	f := Parse(string(b))
	if s := f.Server(); s.Host != "0.0.0.0" || s.Port != 44000 || s.Local {
		t.Fatalf("read %+v", s)
	}
	g := Parse("HOST = 127.0.0.1\nPORT = 44000\nMULTICAST_PORT = 44000\n")
	if !g.Server().Local {
		t.Fatal("127.0.0.1 not local")
	}
	if err := g.OpenServer(44002); err != nil {
		t.Fatal(err)
	}
	if out := g.String(); out != "HOST = 0.0.0.0\nPORT = 44002\nMULTICAST_PORT = 44000\n" {
		t.Errorf("got\n%s", out)
	}
	h := Parse("HOST = 192.168.1.5\nPORT = 44000\n")
	h.OpenServer(44000)
	if !strings.Contains(h.String(), "HOST = 192.168.1.5") {
		t.Error("chosen card not kept")
	}
}
