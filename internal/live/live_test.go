package live

import (
	"glassforge/internal/dinput"
	"strings"
	"testing"
	"time"

	"glassforge/internal/devsort"
	"glassforge/internal/hwinput"
	"glassforge/internal/keyfile"
)

func cfg(t *testing.T) Config {
	kf, err := keyfile.Parse(strings.NewReader(`SimMainPowerBatt 130 -1 -2 0 0x0 0
SimMainPowerOff 130 -1 -2 0x42 0x0 0
SimPinkyShift 898 -1 -2 0 0x0 0
`))
	if err != nil {
		t.Fatal(err)
	}
	return Config{
		Sorting: []devsort.Device{
			{GUID: "{BEA8231D-0000-0000-0000-504944564944}", Name: "ICP"},
			{GUID: "{BEA9231D-0000-0000-0000-504944564944}", Name: "Stick"},
		},
		ButtonsPerDev: 128, ShiftMagnitude: 768, Key: kf,
	}
}

var stick = hwinput.Device{ID: "s", VID: 0x231D, PID: 0xBEA9, Product: "Orion Stick", Connected: true}

func TestExplain(t *testing.T) {
	m := New(cfg(t))
	m.SetDevices([]hwinput.Device{stick})
	now := time.Now()
	h := m.Explain(hwinput.Event{Time: now, DeviceID: "s", Kind: hwinput.Button, Index: 2, Value: 1})
	if h.BMS != 130 || h.Slot != 1 || len(h.Commands) != 2 || h.Commands[0].Callback != "SimMainPowerBatt" || !h.Commands[1].Shifted {
		t.Fatalf("press: %+v", h)
	}
	h = m.Explain(hwinput.Event{Time: now.Add(time.Second), DeviceID: "s", Kind: hwinput.Button, Index: 2, Value: 0})
	if len(h.Commands) != 1 || h.Commands[0].Callback != "SimMainPowerOff" {
		t.Fatalf("release: %+v", h)
	}
	if len(m.Issues()) != 0 {
		t.Errorf("issues: %+v", m.Issues())
	}
}

func TestGlitches(t *testing.T) {
	m := New(cfg(t))
	unk := hwinput.Device{ID: "u", VID: 1, PID: 2, Product: "Mystery"}
	m.SetDevices([]hwinput.Device{stick, unk})
	t0 := time.Now()
	for i := 0; i < 6; i++ { // 3 presses of 5 ms: bounce + chatter
		m.Explain(hwinput.Event{Time: t0.Add(time.Duration(i*10) * time.Millisecond), DeviceID: "s", Kind: hwinput.Button, Index: 5, Value: 1 - i%2})
	}
	m.Explain(hwinput.Event{Time: t0, DeviceID: "s", Kind: hwinput.Button, Index: 200, Value: 1})
	m.Explain(hwinput.Event{Time: t0, DeviceID: "u", Kind: hwinput.Button, Index: 0, Value: 1})
	m.Explain(hwinput.Event{Time: t0, DeviceID: "s", Kind: hwinput.Disconnect})
	codes := map[string]int{}
	for _, is := range m.Issues() {
		codes[is.Code] = is.Count
	}
	if codes["bounce"] != 3 || codes["chatter"] != 1 || codes["beyond-range"] != 1 || codes["unknown-device"] != 1 || codes["dropout"] != 1 {
		t.Errorf("issues %v", codes)
	}
}

func TestIdentity(t *testing.T) {
	a := hwinput.Device{VID: 0x231D, PID: 0x0200, Serial: "ABC123"}
	b := hwinput.Device{VID: 0x231D, PID: 0x0200, Path: `\\?\HID#VID_231D&PID_0200&MI_00#7&1a2b3c&0&0000#{4d1e55b2-f16f-11cf-88cb-001111000030}`}
	if Identity(a) != "231D:0200/sn/ABC123" || Identity(b) != "231D:0200/port/7&1A2B3C&0&0000" {
		t.Errorf("%s %s", Identity(a), Identity(b))
	}
}

func TestAmbiguous(t *testing.T) {
	c := cfg(t)
	c.Sorting = append(c.Sorting, c.Sorting[1])
	m := New(c)
	if s := m.SlotOf(stick); !s.Ambiguous || s.Index != 1 {
		t.Errorf("%+v", s)
	}
}

// Two Arduino Leonardo: DeviceSorting lists the model twice (BMS devices 4
// and 9). DirectInput's order tells which board is which.
func TestSlotByInstanceOrder(t *testing.T) {
	leo := "{80362341-0000-0000-0000-504944564944}"
	m := New(Config{Sorting: []devsort.Device{
		{GUID: "{B351044F-0000-0000-0000-504944564944}", Name: "F16 MFD 1"},
		{GUID: "{576D0483-0000-0000-0000-504944564944}", Name: "STM32Card_11"},
		{GUID: "{BEAD1234-0000-0000-0000-504944564944}", Name: "vJoy Device"},
		{GUID: leo, Name: "Arduino Leonardo"},
		{GUID: "{B351044F-0000-0000-0000-504944564944}", Name: "F16 MFD 1"},
		{GUID: "{57690483-0000-0000-0000-504944564944}", Name: "STM32Card_09"},
		{GUID: "{57630483-0000-0000-0000-504944564944}", Name: "STM32Card_13"},
		{GUID: "{57620483-0000-0000-0000-504944564944}", Name: "STM32Card_12"},
		{GUID: leo, Name: "Arduino Leonardo"},
	}, ButtonsPerDev: 128})
	a := hwinput.Device{ID: "a", VID: 0x2341, PID: 0x8036, Path: `\\?\HID#VID_2341&PID_8036&MI_02#7&AAA&0&0000#{x}`, Connected: true}
	b := hwinput.Device{ID: "b", VID: 0x2341, PID: 0x8036, Path: `\\?\HID#VID_2341&PID_8036&MI_02#7&BBB&0&0000#{x}`, Connected: true}
	m.SetDevices([]hwinput.Device{a, b})
	if s := m.SlotOf(a); !s.Ambiguous {
		t.Fatalf("without DirectInput the two must be ambiguous: %+v", s)
	}
	// DirectInput lists b first: b is BMS device 4 (index 3), a is device 9 (index 8)
	m.SetInstances([]dinput.Instance{
		{GUID: "B-GUID", Product: "80362341-0000-0000-0000-504944564944", Path: dinput.Norm(b.Path)},
		{GUID: "X", Product: "576D0483-0000-0000-0000-504944564944", Path: `\\?\hid#other`},
		{GUID: "A-GUID", Product: "80362341-0000-0000-0000-504944564944", Path: dinput.Norm(a.Path)},
	})
	sa, sb := m.SlotOf(a), m.SlotOf(b)
	if sb.Index != 3 || sa.Index != 8 || sa.Ambiguous || !sa.ByOrder || sa.Instance != "A-GUID" {
		t.Fatalf("a %+v, b %+v", sa, sb)
	}
	// and the BMS numbers follow: button 1 of a = 8*128
	if h := m.Explain(hwinput.Event{DeviceID: "a", Kind: hwinput.Button, Index: 0, Value: 1}); h.BMS != 8*128 {
		t.Fatalf("BMS %d", h.BMS)
	}
}
