package main

import (
	"bytes"
	"encoding/json"
	"glassforge/internal/dinput"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"glassforge/internal/devsort"
	"glassforge/internal/hwinput"
	"glassforge/internal/keyfile"
	"glassforge/internal/profile"
	"glassforge/internal/virt"
	"glassforge/internal/vout"
)

// A user's Joystick Gremlin profile is imported, its devices matched to the
// plugged boards, and turning a potentiometer sends the same vJoy buttons
// as Gremlin; the key file check finds the outputs BMS does not read.
func TestVirtualGremlinImport(t *testing.T) {
	const dir = "../../testdata/users/fuchs"
	xml, err := os.ReadFile(filepath.Join(dir, "Profil_Joystick_Gremlin.xml"))
	if err != nil {
		t.Skip("testdata missing")
	}
	virt.PulseLen = 5 * time.Millisecond
	st, _ := profile.Open(t.TempDir(), "test")
	in := newInputs(st, true)
	srt, _ := devsort.Read(filepath.Join(dir, "BMS", "DeviceSorting.txt"))
	kf, _ := keyfile.ReadFile(filepath.Join(dir, "BMS", "BMS - Auto.key"))
	in.virt.setConfig(srt, 128, kf)
	for i, name := range []string{"STM32Card_11", "STM32Card_10", "Arduino Leonardo", "Arduino Leonardo", "STM32Card_13", "Saitek Pro Gamer Command Unit", "Saitek Pro Flight X-55 Rhino Stick", "vJoy Device"} {
		vid, pid := uint16(0x0483), uint16(0x5700+i)
		if name == "vJoy Device" {
			vid, pid = vjoyVID, vjoyPID
		}
		in.sim.Plug(hwinput.Device{ID: "d" + string(rune('0'+i)), Path: `\\?\HID#VID_x&PID_y#7&p` + string(rune('0'+i)) + `#{x}`, VID: vid, PID: pid, Product: name, Buttons: 32, Axes: 8, Connected: true})
	}
	in.refreshDevices()
	in.start()
	time.Sleep(50 * time.Millisecond) // let the connect events pass (they refresh the demo DirectInput list)
	// DirectInput knows the 2nd Leonardo (d3) as THROTTLE's instance GUID
	in.mon.SetInstances([]dinput.Instance{{GUID: "AF2AEB60-6015-11EF-8001-444553540000", Product: "57030483-0000-0000-0000-504944564944", Path: dinput.Norm(`\\?\HID#VID_x&PID_y#7&p3#{x}`)}})

	rec := httptest.NewRecorder()
	in.apiVirtualImport(rec, httptest.NewRequest("POST", "/api/virtual/import?name=Profil.xml", bytes.NewReader(xml)))
	var pi pendingImport
	if err := json.Unmarshal(rec.Body.Bytes(), &pi); err != nil {
		t.Fatal(rec.Body.String())
	}
	// unique names are matched, and THROTTLE by its DirectInput instance GUID
	byLabel := map[string]string{}
	for _, d := range pi.Import.Devices {
		byLabel[d.Label] = pi.Assign[d.GUID]
	}
	if byLabel["SNSR"] == "" || byLabel["GEAR"] == "" || byLabel["THROTTLE"] == "" {
		t.Fatalf("assign %v", byLabel)
	}
	boards := in.boardsForVirtual()
	idOf := func(dev string) string {
		for _, b := range boards {
			if b.ID == dev {
				return b.Identity
			}
		}
		return ""
	}
	for _, d := range pi.Import.Devices {
		if pi.Assign[d.GUID] == "" {
			b := "-"
			if d.Label == "THROTTLE" {
				b = idOf("d3")
			}
			body, _ := json.Marshal(map[string]string{"guid": d.GUID, "board": b})
			in.apiVirtualAssign(httptest.NewRecorder(), httptest.NewRequest("POST", "/", bytes.NewReader(body)))
		}
	}
	rec = httptest.NewRecorder()
	in.apiVirtualApply(rec, httptest.NewRequest("POST", "/", nil))
	if rec.Code != 204 {
		t.Fatalf("apply %d %s", rec.Code, rec.Body.String())
	}
	in.apiVirtualSet(httptest.NewRecorder(), httptest.NewRequest("POST", "/", strings.NewReader(`{"enabled":true}`)))
	sim := in.virt.out.(*vout.Sim)
	if sim.Status().State != "own" {
		t.Fatalf("vJoy not opened: %+v", sim.Status())
	}
	sim.Snapshot()
	// SNSR axis 1 (Light Flood) from -0.5 up to +0.1: crosses -0.4, -0.2 and 0 going up ("above") -> vJoy 121 three times
	in.sim.SetAxis("d0", 0, 16383)
	time.Sleep(30 * time.Millisecond)
	sim.Snapshot()
	for _, x := range []float64{-0.4, -0.3, -0.2, -0.1, 0, 0.1} {
		in.sim.SetAxis("d0", 0, int((x+1)*32767.5))
		time.Sleep(15 * time.Millisecond)
	}
	time.Sleep(30 * time.Millisecond)
	var on []string
	for _, l := range sim.Snapshot() {
		if strings.HasSuffix(l, "true") {
			on = append(on, l)
		}
	}
	if !slices.Equal(on, []string{"btn 121 true", "btn 121 true", "btn 121 true"}) {
		t.Fatalf("light flood up: %v", on)
	}
	// IDLE_DETENT on the second Leonardo (THROTTLE, button 13): long press -> vJoy 126
	in.sim.Press("d3", 12)
	time.Sleep(10 * time.Millisecond)
	// (the sim stamps events with the wall clock: hold longer than 1.5 s is too slow for a test, so check a short press sends nothing)
	in.sim.Release("d3", 12)
	time.Sleep(30 * time.Millisecond)
	if l := sim.Snapshot(); len(l) != 0 {
		t.Fatalf("short press of IDLE_DETENT sent %v", l)
	}
	// the check finds the Gremlin outputs no key file line reads
	rec = httptest.NewRecorder()
	in.apiVirtual(rec, httptest.NewRequest("GET", "/", nil))
	var res struct {
		Unbound []vUnbound
		Rules   []vRule
	}
	json.Unmarshal(rec.Body.Bytes(), &res)
	var ub []int
	for _, u := range res.Unbound {
		ub = append(ub, u.Button)
	}
	// Light Instr 107/108, Gun_Brake 110, Flood INST 118/119, Light Consoles 122/123 (THROTTLE button 4 -> 105 is read: SimWheelBrakes)
	for _, b := range []int{107, 108, 110, 118, 119, 122, 123} {
		if !slices.Contains(ub, b) {
			t.Errorf("vJoy %d should be unbound: %v", b, ub)
		}
	}
	for _, b := range []int{120, 121, 105, 126, 115} {
		if slices.Contains(ub, b) {
			t.Errorf("vJoy %d is read by the key file: %v", b, ub)
		}
	}
	in.virt.shutdown()
	for b, on := range sim.Btn {
		if on {
			t.Errorf("button %d still held after quit", b)
		}
	}
}
