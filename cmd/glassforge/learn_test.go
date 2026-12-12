package main

import (
	"testing"
	"time"

	"glassforge/internal/catalog"
	"glassforge/internal/learn"
)

func fam(name string, pos ...string) *catalog.Family { return catalog.NewFamily(name, pos...) }

// A rocker (FLIR Level Up / Level Down) is two buttons: both sides learned
// (Fabian's report: only Level Up was asked).
func TestRockerTwoButtons(t *testing.T) {
	cfg := sessionConfig(fam("ICP: FLIR Rocker", "Level Up", "SimFlirLevelUp", "Level Down", "SimFlirLevelDown"))
	if cfg.Mode != learn.Latching || len(cfg.Positions) != 2 {
		t.Fatalf("%+v", cfg)
	}
	s, err := learn.NewSession(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t0 := time.Now()
	s.Feed(28, true, t0)
	s.Feed(28, false, t0.Add(150*time.Millisecond))
	s.Feed(29, true, t0.Add(900*time.Millisecond))
	s.Feed(29, false, t0.Add(1000*time.Millisecond))
	r := s.Result()
	if s.Phase() != learn.Done || len(r) != 2 || r[0].BMS != 28 || r[1].BMS != 29 || r[0].Release || r[1].Release {
		t.Fatalf("phase %v err %v result %+v", s.Phase(), s.Err(), r)
	}
}

func TestPushButtonWithRelease(t *testing.T) {
	cfg := sessionConfig(fam("TEST: MAL & IND LTS Button", "Hold", "SimMalIndLights", "Release", "SimMalIndLightsOFF"))
	if cfg.Mode != learn.Momentary || len(cfg.Positions) != 2 || cfg.Positions[1].Label != "Release" {
		t.Fatalf("%+v", cfg)
	}
	cfg = sessionConfig(fam("ICP: FLIR", "WX Mode", "SimSetWX"))
	if cfg.Mode != learn.Momentary || len(cfg.Positions) != 1 {
		t.Fatalf("%+v", cfg)
	}
}

// COMM 1 / COMM 2 volume knobs are learned like MSL and THREAT: Volume
// Incr. and Volume Decr., not Power On / Power Off.
func TestVolumeKnobSteps(t *testing.T) {
	f := fam("AUDIO1: COMM 1 Knob", "Volume Incr.", "SimStepComm1VolumeUp", "Volume Decr.", "SimStepComm1VolumeDown", "Power On", "SimComm1PowerOn", "Power Off", "SimComm1PowerOff")
	cfg := sessionConfig(f)
	if len(cfg.Positions) != 2 || cfg.Positions[0].Callback != "SimStepComm1VolumeUp" || cfg.Positions[1].Callback != "SimStepComm1VolumeDown" {
		t.Fatalf("%+v", cfg.Positions)
	}
	if p := switchPositions(f); len(p) != 2 || p[1].Callback != "SimStepComm1VolumeDown" {
		t.Fatalf("cockpit: %+v", p)
	}
}

// The cockpit page and the learning session give the same positions in
// every case, including the families with a single explicit position
// (audit of 12/12/2026).
func TestDisplayEqualsLearning(t *testing.T) {
	for _, f := range []*catalog.Family{
		fam("MISC: PITCH Switch", "Cycle (also Combat AP)", "SimRightAPSwitch", "Step Up", "SimRightAPInc", "Step Down", "SimRightAPDec", "ALT HOLD", "SimRightAPUp", "A/P OFF", "SimRightAPMid", "ATT HOLD", "SimRightAPDown"),
		fam("TEST: MAL & IND LTS Button", "Hold", "SimMalIndLights", "Release", "SimMalIndLightsOFF"),
		fam("TQS: ANT ELEV Knob", "Tilt Up", "SimRadarElevationUp", "Center", "SimRadarElevationCenter", "Tilt Down", "SimRadarElevationDown"),
		fam("AUX: M-4 CODE Switch", "ZERO", "SimIFFCodeSwitchZero", "HOLD", "SimIFFCodeSwitchHold"),
		fam("SEAT: EJECT Handle", "Hold For Eject", "SimEject", "No Delay", "SimEjectNoDelay"),
		fam("ENG: L ENGINE MASTER Switch", "Step Up", "SimF15EngineMasterSwitchLeftIncrease", "Step Down", "SimF15EngineMasterSwitchLeftDecrease", "OFF", "SimF15EngineMasterSwitchLeftOff"),
		fam("LIGHT: CONSOLES Knob (Primary)", "Cycle", "SimPrimaryConsoleLight", "Step Up", "SimPrimaryConsoleLightCW", "Step Down", "SimPrimaryConsoleLightCCW"),
		fam("HMCS: HMSC Knob", "Brightness Incr", "SimHmsSymWheelUp", "Brightness Decr", "SimHmsSymWheelDn", "ON", "SimHmsOn", "OFF", "SimHmsOff"),
	} {
		shown := switchPositions(f)
		cfg := sessionConfig(f)
		if len(shown) != len(cfg.Positions) || len(shown) == 0 {
			t.Errorf("%s: shown %+v, learned %+v", f.Name, shown, cfg.Positions)
			continue
		}
		for i := range shown {
			if shown[i].Callback != cfg.Positions[i].Callback || shown[i].Label != cfg.Positions[i].Label {
				t.Errorf("%s: position %d shown %+v, learned %+v", f.Name, i, shown[i], cfg.Positions[i])
			}
		}
		if _, err := learn.NewSession(cfg); err != nil {
			t.Errorf("%s: %v", f.Name, err)
		}
	}
}
