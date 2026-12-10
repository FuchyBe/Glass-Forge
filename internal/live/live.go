// Package live turns controller events into what a cockpit builder wants to
// see: which BMS button number a switch is, what the key file does with
// it, and whether the switch misbehaves (bounce, chatter, a board that
// drops out, buttons BMS cannot see).
package live

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"glassforge/internal/devsort"
	"glassforge/internal/dinput"
	"glassforge/internal/hwinput"
	"glassforge/internal/keyfile"
)

// Command is one key file line fired by an event.
type Command struct {
	Callback string `json:"callback"`
	Desc     string `json:"desc,omitempty"`
	Line     int    `json:"line"`
	Shifted  bool   `json:"shifted,omitempty"`
}

// Hit is an event explained.
type Hit struct {
	Time     time.Time `json:"time"`
	DeviceID string    `json:"device"`
	Device   string    `json:"deviceName"`
	Kind     string    `json:"kind"`
	Index    int       `json:"index"` // button or hat, 0-based
	Value    int       `json:"value"`
	BMS      int       `json:"bms"` // BMS DX number (-1: not visible to BMS)
	Slot     int       `json:"slot"`
	Commands []Command `json:"commands"`
	Note     string    `json:"note,omitempty"`
	Pin      string    `json:"pin,omitempty"` // where the button is wired (FreeJoy config), when known
	Key      string    `json:"key,omitempty"` // keystrokes: "Ctrl+Alt+A"
	Mods     int       `json:"mods,omitempty"`
}

// Slot links a controller to its line in DeviceSorting.txt.
type Slot struct {
	Index     int    `json:"index"` // -1: not in DeviceSorting.txt
	Ambiguous bool   `json:"ambiguous,omitempty"`
	Name      string `json:"name,omitempty"`
	// Instance is the DirectInput instance GUID of the board, when known.
	// ByOrder: several boards of this model, told apart by DirectInput's
	// order (the order BMS takes them in).
	Instance string `json:"instance,omitempty"`
	ByOrder  bool   `json:"byOrder,omitempty"`
}

// Issue is a hardware problem seen while the monitor runs.
type Issue struct {
	Code     string    `json:"code"` // chatter, bounce, dropout, beyond-range, unknown-device
	DeviceID string    `json:"device"`
	Device   string    `json:"deviceName"`
	Button   int       `json:"button"` // -1 for device-wide issues
	Count    int       `json:"count"`
	Last     time.Time `json:"last"`
	Title    string    `json:"title"`
	Detail   string    `json:"detail"`
}

// Config is what the mapper needs from BMS.
type Config struct {
	Sorting        []devsort.Device
	ButtonsPerDev  int
	ShiftMagnitude int
	Key            *keyfile.File
}

// Thresholds of the glitch detector.
var (
	BounceWindow  = 20 * time.Millisecond  // press shorter than this = bounce
	ChatterWindow = 400 * time.Millisecond // this many changes in the window = chatter
	ChatterCount  = 6
)

// Monitor explains events and collects issues. Safe for concurrent use.
type Monitor struct {
	mu      sync.Mutex
	cfg     Config
	press   map[int][]Command // BMS number -> commands on press
	release map[int][]Command // BMS number -> commands on release
	devs    map[string]hwinput.Device
	changes map[string][]time.Time // device/button -> recent change times
	down    map[string]time.Time   // device/button -> press time
	issues  map[string]*Issue
	inst    []dinput.Instance // DirectInput's game controllers, in its order
}

// New builds a monitor.
func New(cfg Config) *Monitor {
	m := &Monitor{devs: map[string]hwinput.Device{}, changes: map[string][]time.Time{}, down: map[string]time.Time{}, issues: map[string]*Issue{}}
	m.SetConfig(cfg)
	return m
}

// SetConfig replaces the BMS side (key file changed, other folder…).
func (m *Monitor) SetConfig(cfg Config) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if cfg.ButtonsPerDev <= 0 {
		cfg.ButtonsPerDev = 32
	}
	m.cfg = cfg
	m.press, m.release = map[int][]Command{}, map[int][]Command{}
	if cfg.Key == nil {
		return
	}
	for _, l := range cfg.Key.DXLines() {
		if l.Kind != keyfile.DX {
			continue
		}
		c := Command{Callback: l.Callback, Desc: l.Desc, Line: l.No}
		n := l.Button
		if cfg.ShiftMagnitude > 0 && n >= cfg.ShiftMagnitude {
			c.Shifted = true
		}
		if l.Release {
			m.release[n] = append(m.release[n], c)
		} else {
			m.press[n] = append(m.press[n], c)
		}
	}
}

// SetDevices updates the known controllers.
func (m *Monitor) SetDevices(ds []hwinput.Device) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, d := range ds {
		m.devs[d.ID] = d
	}
}

// SetInstances gives DirectInput's list of game controllers (Windows).
func (m *Monitor) SetInstances(in []dinput.Instance) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.inst = append([]dinput.Instance(nil), in...)
}

func hex4(v uint16) string { return fmt.Sprintf("%04X", v) }

// SlotOf finds the DeviceSorting line of a controller by VID/PID. Two
// identical boards share the same line model: BMS cannot tell them apart,
// so the slot is the first one and Ambiguous is set.
func (m *Monitor) SlotOf(d hwinput.Device) Slot {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.slotLocked(d)
}

func (m *Monitor) slotLocked(d hwinput.Device) Slot {
	s := Slot{Index: -1}
	n := 0
	for i, sd := range m.cfg.Sorting {
		vid, pid := sd.VIDPID()
		if vid == hex4(d.VID) && pid == hex4(d.PID) {
			if s.Index < 0 {
				s.Index, s.Name = i, sd.Name
			}
			n++
		}
	}
	same := 0
	for _, o := range m.devs {
		if o.VID == d.VID && o.PID == d.PID {
			same++
		}
	}
	s.Ambiguous = n > 1 || same > 1
	// DirectInput's order among the boards of this model: the k-th is the
	// k-th line of this model in DeviceSorting.txt.
	prod := hex4(d.PID) + hex4(d.VID)
	path := dinput.Norm(d.Path)
	k := 0
	for _, in := range m.inst {
		if !strings.HasPrefix(strings.ToUpper(in.Product), prod) {
			continue
		}
		if path != "" && in.Path == path {
			s.Instance = in.GUID
			if s.Ambiguous && k < n {
				idx := -1
				for i, sd := range m.cfg.Sorting {
					vid, pid := sd.VIDPID()
					if vid == hex4(d.VID) && pid == hex4(d.PID) {
						idx++
						if idx == k {
							s.Index, s.Name = i, sd.Name
							break
						}
					}
				}
				s.Ambiguous, s.ByOrder = false, true
			}
			break
		}
		k++
	}
	return s
}

// Explain turns an event into a hit and updates the glitch detector.
func (m *Monitor) Explain(e hwinput.Event) Hit {
	m.mu.Lock()
	defer m.mu.Unlock()
	d := m.devs[e.DeviceID]
	name := d.Product
	if name == "" {
		name = e.DeviceID
	}
	h := Hit{Time: e.Time, DeviceID: e.DeviceID, Device: name, Kind: e.Kind.String(), Index: e.Index, Value: e.Value, BMS: -1, Slot: -1, Commands: []Command{}}
	slot := m.slotLocked(d)
	h.Slot = slot.Index
	switch e.Kind {
	case hwinput.Connect, hwinput.Disconnect:
		if e.Kind == hwinput.Disconnect {
			m.issue("dropout", d, -1, e.Time, "disconnected", "The board left the USB bus while Glass Forge was watching. A loose cable, a hub without power or a board that resets will do this; BMS loses the inputs of that board until it comes back.")
		}
		return h
	case hwinput.Button:
	default:
		return h
	}
	if slot.Index < 0 {
		h.Note = "BMS does not list this device in DeviceSorting.txt yet: start BMS once with it plugged in."
		m.issue("unknown-device", d, -1, e.Time, "not known to BMS", h.Note)
		return h
	}
	if e.Index >= m.cfg.ButtonsPerDev {
		h.Note = fmt.Sprintf("BMS reads %d buttons per device (g_nButtonsPerDevice): button %d is invisible to BMS.", m.cfg.ButtonsPerDev, e.Index+1)
		m.issue("beyond-range", d, e.Index, e.Time, fmt.Sprintf("button %d beyond g_nButtonsPerDevice", e.Index+1), h.Note)
		return h
	}
	h.BMS = slot.Index*m.cfg.ButtonsPerDev + e.Index
	if slot.Ambiguous {
		h.Note = "Two identical boards: BMS may number them in either order."
	}
	if e.Value == 1 {
		h.Commands = append(append(h.Commands, m.press[h.BMS]...), m.press[h.BMS+m.cfg.ShiftMagnitude]...)
	} else {
		h.Commands = append(append(h.Commands, m.release[h.BMS]...), m.release[h.BMS+m.cfg.ShiftMagnitude]...)
	}
	m.glitchLocked(d, e)
	return h
}

func key(dev string, b int) string { return dev + "#" + strconv.Itoa(b) }

func (m *Monitor) glitchLocked(d hwinput.Device, e hwinput.Event) {
	k := key(e.DeviceID, e.Index)
	if e.Value == 1 {
		m.down[k] = e.Time
	} else if t, ok := m.down[k]; ok {
		if e.Time.Sub(t) < BounceWindow {
			m.issue("bounce", d, e.Index, e.Time, fmt.Sprintf("button %d bounces", e.Index+1),
				fmt.Sprintf("Pressed for less than %d ms: contact bounce or a faulty switch. A latching switch that bounces can leave BMS in the wrong position.", BounceWindow.Milliseconds()))
		}
		delete(m.down, k)
	}
	ts := append(m.changes[k], e.Time)
	cut := 0
	for cut < len(ts) && e.Time.Sub(ts[cut]) > ChatterWindow {
		cut++
	}
	ts = ts[cut:]
	m.changes[k] = ts
	if len(ts) >= ChatterCount {
		m.issue("chatter", d, e.Index, e.Time, fmt.Sprintf("button %d chatters", e.Index+1),
			fmt.Sprintf("%d changes in %d ms without being touched? Check the wiring, the ground and the switch.", len(ts), ChatterWindow.Milliseconds()))
		m.changes[k] = nil
	}
}

func (m *Monitor) issue(code string, d hwinput.Device, btn int, t time.Time, title, detail string) {
	k := code + "|" + d.ID + "|" + strconv.Itoa(btn)
	is := m.issues[k]
	if is == nil {
		name := d.Product
		if name == "" {
			name = d.ID
		}
		is = &Issue{Code: code, DeviceID: d.ID, Device: name, Button: btn, Title: name + " — " + title, Detail: detail}
		m.issues[k] = is
	}
	is.Count++
	is.Last = t
}

// Issues returns the problems seen, most recent first.
func (m *Monitor) Issues() []Issue {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Issue, 0, len(m.issues))
	for _, is := range m.issues {
		out = append(out, *is)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Last.After(out[j].Last) })
	return out
}

// ClearIssues forgets the collected issues.
func (m *Monitor) ClearIssues() {
	m.mu.Lock()
	m.issues = map[string]*Issue{}
	m.mu.Unlock()
}

// Identity is how Glass Forge recognises a board again: its USB serial
// number when it has one, else VID:PID plus the USB port part of its path
// (the same board in the same port).
func Identity(d hwinput.Device) string {
	if s := strings.TrimSpace(d.Serial); s != "" {
		return fmt.Sprintf("%04X:%04X/sn/%s", d.VID, d.PID, s)
	}
	p := strings.ToUpper(d.Path)
	// \\?\HID#VID_xxxx&PID_yyyy&MI_00#7&1a2b3c&0&0000#{guid}: the third
	// part is the instance (port-dependent) id.
	parts := strings.Split(p, "#")
	inst := ""
	if len(parts) >= 3 {
		inst = parts[2]
	}
	return fmt.Sprintf("%04X:%04X/port/%s", d.VID, d.PID, inst)
}

// Locate says which DeviceSorting slot and DirectX button (0-based) a BMS
// number is, the slot's VID/PID and, when a connected board holds that slot
// without ambiguity, its identity.
func (m *Monitor) Locate(bms int) (slot int, vid, pid, identity string, dx int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	bpd := m.cfg.ButtonsPerDev
	if bms < 0 || bpd <= 0 {
		return -1, "", "", "", -1
	}
	if sm := m.cfg.ShiftMagnitude; sm > 0 && bms >= sm {
		bms -= sm
	}
	slot, dx = bms/bpd, bms%bpd
	if slot >= len(m.cfg.Sorting) {
		return -1, "", "", "", -1
	}
	vid, pid = m.cfg.Sorting[slot].VIDPID()
	for _, d := range m.devs {
		if s := m.slotLocked(d); s.Index == slot && !s.Ambiguous && d.Connected {
			identity = Identity(d)
		}
	}
	return slot, vid, pid, identity, dx
}

// KeyFile returns the key file the monitor explains with.
func (m *Monitor) KeyFile() *keyfile.File {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cfg.Key
}
