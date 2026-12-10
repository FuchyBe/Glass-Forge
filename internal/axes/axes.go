// Package axes reads how BMS uses the analog axes (User\Config\axismapping.dat,
// and the Invert boxes of the Alternative Launcher) and watches the axes live
// for hardware problems: noise, incomplete travel, sudden jumps.
//
// Read only: nothing here writes a file. The Alternative Launcher regenerates
// axismapping.dat from its own files; Glass Forge never writes either.
package axes

import (
	"encoding/binary"
	"encoding/xml"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode"
)

// Names of the 30 BMS axes, in axismapping.dat order (the order of the
// Alternative Launcher's axis list).
var Names = [30]string{
	"Pitch", "Roll", "Yaw", "Throttle", "Throttle Right",
	"Toe Brake", "Toe Brake Right", "FOV", "Trim Pitch", "Trim Yaw",
	"Trim Roll", "Antenna Elevation", "Range Knob", "Cursor X", "Cursor Y",
	"COMM Channel 1", "COMM Channel 2", "Missile Volume", "Threat Volume", "Intercom",
	"AI vs IVC", "HUD Brightness", "FLIR Brightness", "HMS Brightness", "Reticle Depression",
	"Camera Distance", "HSI Course Knob", "HSI Heading Knob", "Altimeter Knob", "ILS Volume",
}

// Assign is one record of axismapping.dat.
type Assign struct {
	Device     int // DeviceSorting index + 2; -1 when the BMS axis is unused
	Axis       int // DirectInput slot (0 X … 7 Slider 1)
	Deadzone   int
	Saturation int
}

// Mapping is axismapping.dat.
type Mapping struct {
	FlightDevice int
	Slots        [30]Assign
}

// DeviceOffset: axismapping.dat device number = DeviceSorting index + 2.
const DeviceOffset = 2

// ReadMapping parses axismapping.dat. A missing file returns (nil, nil).
func ReadMapping(path string) (*Mapping, error) {
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if len(b) < 24+16*30 {
		return nil, errors.New("axismapping.dat: file too short")
	}
	i32 := func(o int) int { return int(int32(binary.LittleEndian.Uint32(b[o:]))) }
	m := &Mapping{FlightDevice: i32(0)}
	for i := range m.Slots {
		o := 24 + 16*i
		m.Slots[i] = Assign{Device: i32(o), Axis: i32(o + 4), Deadzone: i32(o + 8), Saturation: i32(o + 12)}
	}
	return m, nil
}

// Uses returns the BMS axes (indexes in Names) read from axis slot di of the
// device at DeviceSorting index sortIndex.
func (m *Mapping) Uses(sortIndex, di int) []int {
	if m == nil || sortIndex < 0 || di < 0 {
		return nil
	}
	var out []int
	for i, a := range m.Slots {
		if a.Device == sortIndex+DeviceOffset && a.Axis == di {
			out = append(out, i)
		}
	}
	return out
}

// Launcher holds the Invert boxes the Alternative Launcher keeps for one
// device (Setup.v100.<device>__<instance GUID>_.xml), by DirectInput slot.
type Launcher struct {
	File   string
	Invert [8]bool
}

type joyAssgn struct {
	Axis []struct {
		Name   string `xml:"AxisName"`
		Invert bool   `xml:"Invert"`
	} `xml:"axis>AxAssgn"`
}

// norm keeps letters and digits, lower case: "WINCTRL Orion … 2  JGRIP-F16"
// and "WINCTRL_Orion_…_2__JGRIP-F16" give the same string.
func norm(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// guidTail is "__<instance GUID>_.xml" (one or two underscores before).
var guidTail = regexp.MustCompile(`(?i)_*\{?[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\}?_*\.xml$|\.xml$`)

// FindLauncher looks in dir for the launcher file of the device named name
// (as in DeviceSorting.txt). Several files (old instances): the newest wins.
// Nil when there is none.
// With the board's DirectInput instance GUID, the file of that very board
// wins (two identical boards each have their own file).
func FindLauncher(dir, name, instance string) *Launcher {
	files, _ := filepath.Glob(filepath.Join(dir, "Setup.v100.*.xml"))
	want := norm(name)
	if want == "" {
		return nil
	}
	type cand struct {
		path string
		t    int64
	}
	var cs []cand
	for _, f := range files {
		base := guidTail.ReplaceAllString(strings.TrimPrefix(filepath.Base(f), "Setup.v100."), "")
		if norm(base) == want {
			if st, err := os.Stat(f); err == nil {
				cs = append(cs, cand{f, st.ModTime().UnixNano()})
			}
		}
	}
	inst := strings.ToUpper(strings.Trim(instance, "{}"))
	sort.Slice(cs, func(i, j int) bool {
		ai := inst != "" && strings.Contains(strings.ToUpper(cs[i].path), inst)
		aj := inst != "" && strings.Contains(strings.ToUpper(cs[j].path), inst)
		if ai != aj {
			return ai
		}
		return cs[i].t > cs[j].t
	})
	for _, c := range cs {
		b, err := os.ReadFile(c.path)
		if err != nil {
			continue
		}
		var j joyAssgn
		if xml.Unmarshal(b, &j) != nil {
			continue
		}
		l := &Launcher{File: c.path}
		for i, a := range j.Axis {
			if i < 8 {
				l.Invert[i] = a.Invert
			}
		}
		return l
	}
	return nil
}
