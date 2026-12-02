package helios

import (
	"os"
	"strings"
	"testing"
)

func TestFabianProfile(t *testing.T) {
	const f = "../../testdata/helios/Falcon_BMS_CPD_4.38U1.hpf"
	if _, err := os.Stat(f); err != nil {
		t.Skip("testdata missing")
	}
	p, err := Read(f)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Monitors) != 5 || p.Monitors[2].X != 1247 || p.Monitors[2].H != 2000 || !p.Monitors[0].OnTop {
		t.Errorf("monitors %+v", p.Monitors)
	}
	vp := map[string]Viewport{}
	for _, v := range p.Viewports {
		vp[v.Display] = v
	}
	// RTTClient.ini written from this profile: MFDRIGHT 539,2266 630x628 (by hand afterwards)
	if r := vp["MFDRIGHT"]; r.X != 535 || r.Y != 2264 || r.W != 630 || !r.OnTop || r.Monitor != 1 {
		t.Errorf("MFDRIGHT %+v", r)
	}
	if r := vp["RWR"]; r.X != 1247+27 || r.Y != 2186+1556 {
		t.Errorf("RWR %+v", r)
	}
	if len(p.Viewports) != 3 || len(p.Instruments) != 5 {
		t.Errorf("viewports %d instruments %d", len(p.Viewports), len(p.Instruments))
	}
	// nested: EHSI inside two panels of monitor 2
	for _, in := range p.Instruments {
		if in.Type == "EHSI" && (in.X != 1247+142 || in.Y != 2186+764) {
			t.Errorf("EHSI %+v", in)
		}
	}
	if p.Controls["PushButton"] != 56 || p.Bindings != 222 || len(p.Images) == 0 {
		t.Errorf("controls %v bindings %d images %d", p.Controls, p.Bindings, len(p.Images))
	}
}

func TestDisplayOf(t *testing.T) {
	for in, want := range map[string]string{"Falcon BMS RTT MFDLEFT ONTOP": "MFDLEFT", "HUD_ONTOP": "HUD", "Left MFD": "MFDLEFT", "Panel": ""} {
		if g := displayOf(in); g != want {
			t.Errorf("%q: %q", in, g)
		}
	}
	if _, err := Parse(strings.NewReader("<x/>")); err == nil {
		t.Error("garbage accepted")
	}
}
