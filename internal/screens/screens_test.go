package screens

import "testing"

func TestParseList(t *testing.T) {
	m, err := ParseList("0,0,3840,2160; 447,2160,800,800;1247,2186,1200,2000;2472,2160,800,800;3840,807,1920,1080")
	if err != nil || len(m) != 5 || !m[0].Primary || m[1].Primary || m[2].X != 1247 || m[4].H != 1080 || m[3].Name != "DISPLAY4" {
		t.Fatalf("%v %+v", err, m)
	}
	for _, bad := range []string{"1,2,3", "a,0,1,1", "0,0,0,10"} {
		if _, err := ParseList(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	t.Setenv(EnvVar, "-1920,0,1920,1080;0,0,2560,1440")
	m, src, err := List()
	if err != nil || src != "env" || len(m) != 2 || !m[1].Primary || m[0].X != -1920 {
		t.Errorf("%v %s %+v", err, src, m)
	}
}

func TestSort(t *testing.T) {
	m := []Monitor{{Name: "DISPLAY10"}, {Name: "DISPLAY2"}, {Name: "DISPLAY1"}}
	sortMonitors(m)
	if m[0].Name != "DISPLAY1" || m[2].Name != "DISPLAY10" {
		t.Errorf("%v", m)
	}
}
