// Package screens lists the monitors of the Windows desktop, in virtual
// desktop pixels (the coordinates RTTClient.ini and Helios use).
//
// GLASSFORGE_MONITORS="x,y,w,h;x,y,w,h…" replaces the list (tests, Linux
// demo); the monitor at 0,0 is the primary one.
package screens

import (
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
)

// Monitor is one screen.
type Monitor struct {
	Name    string `json:"name"` // e.g. "DISPLAY1"
	X       int    `json:"x"`
	Y       int    `json:"y"`
	W       int    `json:"w"`
	H       int    `json:"h"`
	Primary bool   `json:"primary"`
	Scale   int    `json:"scale,omitempty"` // Windows scaling in %, 0 if unknown
	WorkX   int    `json:"workX"`           // work area (without the taskbar)
	WorkY   int    `json:"workY"`
	WorkW   int    `json:"workW"`
	WorkH   int    `json:"workH"`
}

// EnvVar replaces the list of monitors.
const EnvVar = "GLASSFORGE_MONITORS"

// List returns the monitors, sorted by Windows display number. Source is
// "windows" or "env".
func List() ([]Monitor, string, error) {
	if v := strings.TrimSpace(os.Getenv(EnvVar)); v != "" {
		m, err := ParseList(v)
		return m, "env", err
	}
	m, err := list()
	sortMonitors(m)
	return m, "windows", err
}

// ParseList reads "x,y,w,h;x,y,w,h…".
func ParseList(s string) ([]Monitor, error) {
	var out []Monitor
	for i, part := range strings.Split(s, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		f := strings.Split(part, ",")
		if len(f) != 4 {
			return nil, fmt.Errorf("%s: monitor %d: want x,y,w,h, got %q", EnvVar, i+1, part)
		}
		var n [4]int
		for k := range f {
			v, err := strconv.Atoi(strings.TrimSpace(f[k]))
			if err != nil {
				return nil, fmt.Errorf("%s: monitor %d: %v", EnvVar, i+1, err)
			}
			n[k] = v
		}
		if n[2] <= 0 || n[3] <= 0 {
			return nil, fmt.Errorf("%s: monitor %d: empty size", EnvVar, i+1)
		}
		out = append(out, Monitor{Name: "DISPLAY" + strconv.Itoa(len(out)+1), X: n[0], Y: n[1], W: n[2], H: n[3], Primary: n[0] == 0 && n[1] == 0,
			WorkX: n[0], WorkY: n[1], WorkW: n[2], WorkH: n[3]})
	}
	return out, nil
}

// displayNo is the number of "\\.\DISPLAY12" (0 if none).
func displayNo(name string) int {
	i := len(name)
	for i > 0 && name[i-1] >= '0' && name[i-1] <= '9' {
		i--
	}
	n, _ := strconv.Atoi(name[i:])
	return n
}

func sortMonitors(m []Monitor) {
	sort.SliceStable(m, func(i, j int) bool { return displayNo(m[i].Name) < displayNo(m[j].Name) })
}
