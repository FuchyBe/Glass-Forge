// Package check runs the troubleshoot checks on a key file, against the
// devices (DeviceSorting.txt), the BMS settings and the catalog.
package check

import (
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"glassforge/internal/catalog"
	"glassforge/internal/devsort"
	"glassforge/internal/keyfile"
)

// Severity of a finding.
type Severity string

const (
	Error   Severity = "error"   // will not work as intended
	Warning Severity = "warning" // works, but likely not what a pit needs
	Info    Severity = "info"
	OK      Severity = "ok" // a check that passed
)

// Finding is one result.
type Finding struct {
	Severity Severity `json:"severity"`
	Code     string   `json:"code"`
	Title    string   `json:"title"`
	Detail   string   `json:"detail"`
	Lines    []int    `json:"lines,omitempty"` // key file line numbers
	// Ignored: marked as intended by the user (profile); set by the server.
	Ignored bool `json:"ignored,omitempty"`
	// Family: the switch family the finding is about ("" if none): the page
	// offers to learn it.
	Family string `json:"family,omitempty"`
}

// Device is one DX device with the BMS button range it gets.
type Device struct {
	Index   int    `json:"index"`
	Name    string `json:"name"`
	GUID    string `json:"guid"`
	First   int    `json:"first"` // first BMS DX number (unshifted)
	Last    int    `json:"last"`
	Mapped  int    `json:"mapped"` // DX lines bound to this device
	Shifted int    `json:"shifted"`
}

// Input of a check run.
type Input struct {
	Key            *keyfile.File
	Devices        []devsort.Device
	ButtonsPerDev  int // g_nButtonsPerDevice (32 if unset)
	ShiftMagnitude int // g_nHotasPinkyShiftMagnitude (256 if unset)
	Catalog        *catalog.Catalog
	// Glass: the commands of BMS Glass (nil = not read yet: no check).
	Glass *GlassInput
}

// Report is the result.
type Report struct {
	KeyFile        string    `json:"keyFile"`
	ButtonsPerDev  int       `json:"buttonsPerDevice"`
	ShiftMagnitude int       `json:"shiftMagnitude"`
	Devices        []Device  `json:"devices"`
	DXLines        int       `json:"dxLines"`
	Findings       []Finding `json:"findings"`
}

// Run performs every check.
func Run(in Input) *Report {
	bpd := in.ButtonsPerDev
	if bpd <= 0 {
		bpd = 32
	}
	shift := in.ShiftMagnitude
	if shift <= 0 {
		shift = 256
	}
	r := &Report{KeyFile: filepath.Base(in.Key.Path), ButtonsPerDev: bpd, ShiftMagnitude: shift}
	dx := in.Key.DXLines()
	r.DXLines = len(dx)
	for i, d := range in.Devices {
		r.Devices = append(r.Devices, Device{Index: i, Name: d.Name, GUID: d.GUID, First: i * bpd, Last: i*bpd + bpd - 1})
	}

	r.checkLayout(in, dx, bpd, shift)
	r.checkDuplicates(dx)
	r.checkUnknown(in, dx)
	r.checkSwitches(in, dx, shift)
	r.checkSameModel(in.Devices)
	r.checkGlass(in)

	order := map[Severity]int{Error: 0, Warning: 1, Info: 2, OK: 3}
	sort.SliceStable(r.Findings, func(i, j int) bool { return order[r.Findings[i].Severity] < order[r.Findings[j].Severity] })
	return r
}

func (r *Report) add(f Finding) { r.Findings = append(r.Findings, f) }

// checkLayout: device ranges, shift layer, buttons out of range.
func (r *Report) checkLayout(in Input, dx []keyfile.Line, bpd, shift int) {
	n := len(in.Devices)
	if n == 0 {
		r.add(Finding{Severity: Warning, Code: "no-devicesorting", Title: "DeviceSorting.txt not found",
			Detail: "Device names and ranges cannot be checked. Start BMS once with every device plugged in: it creates the file."})
	}
	if n > 0 && shift < n*bpd {
		r.add(Finding{Severity: Error, Code: "shift-overlap",
			Title:  fmt.Sprintf("Shift layer overlaps device buttons (+%d for %d devices × %d buttons)", shift, n, bpd),
			Detail: fmt.Sprintf("Shifted buttons of the first devices land on the buttons of device #%d and beyond. Set g_nHotasPinkyShiftMagnitude to at least %d.", shift/bpd+1, n*bpd)})
	} else if n > 0 {
		r.add(Finding{Severity: OK, Code: "shift-ok", Title: fmt.Sprintf("Shift +%d = room for %d devices × %d buttons, no overlap", shift, shift/bpd, bpd)})
	}
	var bad []int
	for _, l := range dx {
		b := l.Button
		shifted := b >= shift
		if shifted {
			b -= shift
		}
		dev := b / bpd
		if n > 0 && dev >= n {
			bad = append(bad, l.No)
			continue
		}
		if dev < len(r.Devices) {
			if shifted {
				r.Devices[dev].Shifted++
			} else {
				r.Devices[dev].Mapped++
			}
		}
	}
	if len(bad) > 0 {
		r.add(Finding{Severity: Error, Code: "dx-no-device",
			Title:  fmt.Sprintf("%d DX lines point to a device that does not exist", len(bad)),
			Detail: fmt.Sprintf("Only %d devices are listed in DeviceSorting.txt. A device may be unplugged, or the device order or g_nButtonsPerDevice changed since the key file was made.", n),
			Lines:  bad})
	} else if n > 0 && len(dx) > 0 {
		r.add(Finding{Severity: OK, Code: "dx-devices-ok", Title: "Every DX line points to a listed device"})
	}
}

// checkDuplicates: the same button and event bound to different callbacks.
func (r *Report) checkDuplicates(dx []keyfile.Line) {
	type k struct {
		b   int
		rel bool
	}
	seen := map[k][]keyfile.Line{}
	for _, l := range dx {
		kk := k{l.Button, l.Release}
		seen[kk] = append(seen[kk], l)
	}
	var keys []k
	for kk, ls := range seen {
		cbs := map[string]bool{}
		for _, l := range ls {
			cbs[l.Callback] = true
		}
		if len(cbs) > 1 {
			keys = append(keys, kk)
		}
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i].b < keys[j].b })
	for _, kk := range keys {
		var names []string
		var lines []int
		for _, l := range seen[kk] {
			names = append(names, l.Callback)
			lines = append(lines, l.No)
		}
		ev := "press"
		if kk.rel {
			ev = "release"
		}
		r.add(Finding{Severity: Warning, Code: "dx-duplicate",
			Title:  fmt.Sprintf("DX %d (%s) runs %d commands at once", kk.b, ev, len(names)),
			Detail: strings.Join(names, ", ") + ". Intended for a macro, otherwise one of them is a leftover.",
			Lines:  lines})
	}
	if len(keys) == 0 && len(dx) > 0 {
		r.add(Finding{Severity: OK, Code: "dx-duplicate-ok", Title: "No button is mapped to two commands"})
	}
}

// checkUnknown: callbacks found in no BMS source.
func (r *Report) checkUnknown(in Input, dx []keyfile.Line) {
	if in.Catalog == nil {
		return
	}
	var lines []int
	var names []string
	seen := map[string]bool{}
	for _, l := range dx {
		if !in.Catalog.Known[l.Callback] {
			lines = append(lines, l.No)
			if !seen[l.Callback] {
				names = append(names, l.Callback)
				seen[l.Callback] = true
			}
		}
	}
	if len(names) > 0 {
		r.add(Finding{Severity: Error, Code: "unknown-callback",
			Title:  fmt.Sprintf("%d unknown command(s)", len(names)),
			Detail: strings.Join(names, ", ") + ": found in no BMS list, key file or cockpit. Typo, or a command removed by a BMS update.",
			Lines:  lines})
	} else if len(dx) > 0 {
		r.add(Finding{Severity: OK, Code: "unknown-ok", Title: "Every command is known to BMS"})
	}
}

var physical = regexp.MustCompile(`(?i)\b(switch|knob|handle|lever|selector|rotary)\b`)

// checkSwitches: switches with some positions mapped and others not, and
// toggle/cycle commands on DX buttons where explicit positions exist.
func (r *Report) checkSwitches(in Input, dx []keyfile.Line, shift int) {
	if in.Catalog == nil {
		return
	}
	bound := map[string][]keyfile.Line{}
	for _, l := range dx {
		if l.Button >= shift {
			continue // shifted layer: a second function, not the switch itself
		}
		bound[l.Callback] = append(bound[l.Callback], l)
	}
	for _, fam := range in.Catalog.Families {
		if !physical.MatchString(fam.Name) || !fam.IsSwitch() {
			continue
		}
		var have, miss []string
		var lines []int
		for _, p := range fam.Explicit() {
			if ls := bound[p.Callback]; len(ls) > 0 {
				have = append(have, p.Label)
				for _, l := range ls {
					lines = append(lines, l.No)
				}
			} else {
				miss = append(miss, p.Label)
			}
		}
		var toggles []string
		var tlines []int
		for _, p := range fam.Positions {
			if p.Kind == catalog.Relative && catalog.IsToggle(p.Label) {
				if ls := bound[p.Callback]; len(ls) > 0 {
					toggles = append(toggles, p.Callback)
					for _, l := range ls {
						tlines = append(tlines, l.No)
					}
				}
			}
		}
		name := shortName(fam.Name)
		if len(have) > 0 && len(miss) > 0 {
			r.add(Finding{Severity: Warning, Code: "switch-incomplete",
				Title:  fmt.Sprintf("%s — %s %s no command", name, joinOr(miss), map[bool]string{true: "has", false: "have"}[len(miss) == 1]),
				Detail: fmt.Sprintf("Mapped: %s. If that position gives no button, map it to the release of a neighbouring button (0x42).", strings.Join(have, ", ")),
				Lines:  lines, Family: fam.Name})
		}
		if len(toggles) > 0 {
			var pos []string
			for _, p := range fam.Explicit() {
				pos = append(pos, p.Label)
			}
			r.add(Finding{Severity: Warning, Code: "switch-toggle",
				Title:  fmt.Sprintf("%s — toggle command on a button", name),
				Detail: fmt.Sprintf("%s flips the switch in BMS. On a latching switch the cockpit and BMS can drift apart. Use the explicit positions instead: %s.", strings.Join(toggles, ", "), strings.Join(pos, " / ")),
				Lines:  tlines, Family: fam.Name})
		}
	}
}

// checkSameModel: two devices with the same product GUID cannot be told
// apart by BMS in DeviceSorting.txt.
func (r *Report) checkSameModel(devs []devsort.Device) {
	seen := map[string][]string{}
	for _, d := range devs {
		g := strings.ToUpper(d.GUID)
		seen[g] = append(seen[g], d.Name)
	}
	for g, names := range seen {
		if len(names) > 1 {
			r.add(Finding{Severity: Warning, Code: "same-guid",
				Title:  fmt.Sprintf("%d devices share the GUID %s", len(names), g),
				Detail: strings.Join(names, ", ") + ": BMS cannot tell them apart in DeviceSorting.txt, so their order may swap. Give each board its own USB id."})
		}
	}
}

func shortName(n string) string {
	if i := strings.Index(n, ":"); i >= 0 {
		n = strings.TrimSpace(n[i+1:])
	}
	return n
}

func joinOr(s []string) string {
	if len(s) <= 1 {
		return strings.Join(s, "")
	}
	return strings.Join(s[:len(s)-1], ", ") + " and " + s[len(s)-1]
}
