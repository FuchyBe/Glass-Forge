package axes

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

const cfg = "../../testdata/bms/User/Config"

func TestReadMappingFabian(t *testing.T) {
	m, err := ReadMapping(filepath.Join(cfg, "axismapping.dat"))
	if m == nil {
		t.Skip("testdata not present", err)
	}
	// DeviceSorting: 0 ICP, 1 stick, 2 MFD1, 3 TPR, 4 throttle, 5 MFD2
	cases := []struct {
		sort, di int
		want     []string
	}{
		{1, 1, []string{"Pitch"}}, {1, 0, []string{"Roll"}}, {3, 2, []string{"Yaw"}},
		{4, 3, []string{"Throttle"}}, {4, 2, []string{"Antenna Elevation"}}, {4, 5, []string{"Range Knob"}},
		{4, 6, []string{"FOV"}}, {4, 7, []string{"Camera Distance"}},
		{0, 0, []string{"Reticle Depression"}}, {0, 1, []string{"HUD Brightness"}}, {0, 3, []string{"FLIR Brightness"}}, {0, 4, []string{"HMS Brightness"}},
		{3, 1, []string{"Toe Brake"}}, {3, 0, []string{"Toe Brake Right"}}, {2, 0, nil},
	}
	for _, c := range cases {
		var got []string
		for _, i := range m.Uses(c.sort, c.di) {
			got = append(got, Names[i])
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("dev %d axis %d: %v want %v", c.sort, c.di, got, c.want)
		}
	}
}

func TestFindLauncher(t *testing.T) {
	if _, err := os.Stat(cfg); err != nil {
		t.Skip("testdata not present")
	}
	l := FindLauncher(cfg, "WINCTRL Orion Joystick Base Metal 2  JGRIP-F16", "")
	if l == nil || filepath.Base(l.File) != "Setup.v100.WINCTRL_Orion_Joystick_Base_Metal_2__JGRIP-F16__93A714C0-BC79-11EF-8001-444553540000_.xml" {
		t.Fatalf("got %+v", l)
	}
	if FindLauncher(cfg, "WINCTRL Orion Joystick Base Metal 2", "") != nil {
		t.Fatal("base name must not match a grip file")
	}
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "Setup.v100.Stick_X_1234ABCD-0000-0000-0000-000000000000_.xml"),
		[]byte(`<JoyAssgn><axis><AxAssgn><AxisName>Roll</AxisName><Invert>false</Invert></AxAssgn><AxAssgn><AxisName>Pitch</AxisName><Invert>true</Invert></AxAssgn></axis></JoyAssgn>`), 0o644)
	l = FindLauncher(d, "Stick X", "")
	if l == nil || l.Invert[0] || !l.Invert[1] {
		t.Fatalf("invert %+v", l)
	}
}

func has(s []string, x string) bool { return slices.Contains(s, x) }

func TestWatch(t *testing.T) {
	w := NewWatch()
	t0 := time.Unix(1000, 0)
	at := func(ms int) time.Time { return t0.Add(time.Duration(ms) * time.Millisecond) }
	// A clean throttle pushed from 10 % to 90 %, slowly: no issue but the ends.
	for i := 0; i <= 80; i++ {
		w.Feed("thr", 3, Full*(10+i)/100, at(i*20))
	}
	s := w.Get()[0]
	if !has(s.Issues, NoZero) || !has(s.Issues, NoFull) || has(s.Issues, Jump) || has(s.Issues, Noisy) {
		t.Fatalf("range: %+v", s.Issues)
	}
	// Reaching both ends clears them.
	w.Feed("thr", 3, 0, at(3000))
	w.Feed("thr", 3, Full, at(5000))
	if s = w.Get()[0]; len(s.Issues) != 0 {
		t.Fatalf("ends reached: %v", s.Issues)
	}
	// Jump: 0 → 60 % in 4 ms.
	w.Feed("thr", 3, Full*40/100, at(6000))
	w.Feed("thr", 3, Full*99/100, at(6004))
	if s = w.Get()[0]; !has(s.Issues, Jump) {
		t.Fatalf("jump: %v", s.Issues)
	}
	// Noise: ±1 % back and forth at 20 Hz, twice for more than a second.
	w2 := NewWatch()
	v := Full / 2
	for i := 0; i < 60; i++ {
		d := Full / 100
		if i%2 == 1 {
			d = -d
		}
		w2.Feed("icp", 0, v+d, at(10000+i*50))
	}
	if s = w2.Get()[0]; !has(s.Issues, Noisy) || s.Noise < Full/100 {
		t.Fatalf("noise: %+v", s)
	}
	// A real movement in small steps is not noise.
	w3 := NewWatch()
	for i := 0; i < 60; i++ {
		w3.Feed("x", 0, i*Full/100, at(i*30))
	}
	if s = w3.Get()[0]; has(s.Issues, Noisy) {
		t.Fatalf("movement taken for noise")
	}
	w.Reset()
	if s = w.Get()[0]; len(s.Issues) != 0 || s.Min != s.Value {
		t.Fatalf("reset %+v", s)
	}
}
