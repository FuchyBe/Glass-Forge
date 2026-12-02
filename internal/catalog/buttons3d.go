package catalog

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// Control3D is one clickable control of a cockpit's 3dButtons.dat: the lines
// that share the same 3D position are the same physical control.
type Control3D struct {
	Panel     string   // last section comment above it, e.g. "Landing Gear"
	Callbacks []string // in file order, no duplicates
	X, Y, Z   float64
}

// Read3DButtons parses a 3dButtons.dat:
// <callback> <x> <y> <z> <size> <sound> <mouse button> [w|p]
func Read3DButtons(path string) ([]Control3D, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []Control3D
	idx := map[string]int{}
	panel := ""
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		s := strings.TrimSpace(sc.Text())
		if s == "" {
			continue
		}
		if strings.HasPrefix(s, "//") {
			t := strings.TrimSpace(strings.Trim(s, "/"))
			if t != "" && !strings.HasPrefix(strings.ToLower(t), "unused") && !strings.Contains(t, "<") && !strings.Contains(t, ":") {
				panel = t
			}
			continue
		}
		fl := strings.Fields(s)
		if len(fl) < 7 {
			continue
		}
		x, e1 := strconv.ParseFloat(fl[1], 64)
		y, e2 := strconv.ParseFloat(fl[2], 64)
		z, e3 := strconv.ParseFloat(fl[3], 64)
		if e1 != nil || e2 != nil || e3 != nil {
			continue
		}
		key := fmt.Sprintf("%.4f/%.4f/%.4f", x, y, z)
		i, ok := idx[key]
		if !ok {
			out = append(out, Control3D{Panel: panel, X: x, Y: y, Z: z})
			i = len(out) - 1
			idx[key] = i
		}
		c := &out[i]
		dup := false
		for _, cb := range c.Callbacks {
			if cb == fl[0] {
				dup = true
			}
		}
		if !dup {
			c.Callbacks = append(c.Callbacks, fl[0])
		}
	}
	return out, sc.Err()
}
