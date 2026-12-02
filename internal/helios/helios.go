// Package helios reads a Helios profile (.hpf, XML) to bring a Helios
// user's setup into Glass Forge: the monitors, the BMS RTT viewports
// (Helios.Base.LockedViewportExtent named after the RTT display) and the
// place of the Falcon instruments. Helios' own logic (bindings between its
// controls) is not imported: it is counted so the user knows what was left.
package helios

import (
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Rect is in Windows virtual-desktop pixels.
type Rect struct {
	X int `json:"x"`
	Y int `json:"y"`
	W int `json:"w"`
	H int `json:"h"`
}

// Monitor is one screen of the profile.
type Monitor struct {
	Rect
	OnTop bool `json:"onTop"`
}

// Viewport is an RTT display placed by the profile.
type Viewport struct {
	Display string `json:"display"` // HUD, PFL, DED, RWR, MFDLEFT, MFDRIGHT, HMS
	Name    string `json:"name"`
	Monitor int    `json:"monitor"`
	OnTop   bool   `json:"onTop"`
	Rect
}

// Instrument is a Helios Falcon instrument (RWR, RPM, EHSI…).
type Instrument struct {
	Type    string `json:"type"` // the Helios type, e.g. "RPM"
	Name    string `json:"name"`
	Monitor int    `json:"monitor"`
	Rect
}

// Profile is what Glass Forge can use from a .hpf.
type Profile struct {
	Monitors    []Monitor      `json:"monitors"`
	Viewports   []Viewport     `json:"viewports"`
	Instruments []Instrument   `json:"instruments"`
	Controls    map[string]int `json:"controls"` // other controls by type, not imported
	Bindings    int            `json:"bindings"`
	Images      []string       `json:"images"` // image files the profile uses (Helios Images folder)
}

type xControl struct {
	Type     string     `xml:"TypeIdentifier,attr"`
	Name     string     `xml:"Name,attr"`
	Location string     `xml:"Location"`
	Size     string     `xml:"Size"`
	Text     string     `xml:"Text"`
	Children []xControl `xml:"Children>Control"`
	Inner    []byte     `xml:",innerxml"`
}

type xMonitor struct {
	Location string     `xml:"Location"`
	Size     string     `xml:"Size"`
	OnTop    string     `xml:"AlwaysOnTop"`
	Children []xControl `xml:"Children>Control"`
}

type xProfile struct {
	Monitors []xMonitor `xml:"Monitors>Monitor"`
	Bindings []struct{} `xml:"Bindings>Binding"`
}

func pair(s string) (int, int) {
	a, b, _ := strings.Cut(strings.TrimSpace(s), ",")
	x, _ := strconv.ParseFloat(strings.TrimSpace(a), 64)
	y, _ := strconv.ParseFloat(strings.TrimSpace(b), 64)
	return int(x + 0.5), int(y + 0.5)
}

// RTT displays known to RTTClient.ini.
var displays = []string{"MFDLEFT", "MFDRIGHT", "HUD", "PFL", "DED", "RWR", "HMS"}

var imageRe = regexp.MustCompile(`<[A-Za-z]*Image>([^<]+)</`)

// displayOf finds the RTT display in a viewport name or text
// ("Falcon BMS RTT MFDRIGHT ONTOP", "MFDRIGHT_ONTOP").
func displayOf(s string) string {
	u := strings.ToUpper(strings.NewReplacer("_", " ", "-", " ").Replace(s))
	for _, w := range strings.Fields(u) {
		for _, d := range displays {
			if w == d {
				return d
			}
		}
	}
	// "LEFT MFD", "MFD LEFT"
	if strings.Contains(u, "MFD") {
		if strings.Contains(u, "LEFT") {
			return "MFDLEFT"
		}
		if strings.Contains(u, "RIGHT") {
			return "MFDRIGHT"
		}
	}
	return ""
}

// Read parses a .hpf file.
func Read(path string) (*Profile, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return Parse(f)
}

// Parse reads a profile.
func Parse(r io.Reader) (*Profile, error) {
	var x xProfile
	if err := xml.NewDecoder(io.LimitReader(r, 64<<20)).Decode(&x); err != nil {
		return nil, fmt.Errorf("not a Helios profile: %w", err)
	}
	if len(x.Monitors) == 0 {
		return nil, fmt.Errorf("not a Helios profile: no monitors")
	}
	p := &Profile{Controls: map[string]int{}, Bindings: len(x.Bindings), Monitors: []Monitor{}, Viewports: []Viewport{}, Instruments: []Instrument{}, Images: []string{}}
	imgs := map[string]bool{}
	var walk func(cs []xControl, mon, ox, oy int)
	walk = func(cs []xControl, mon, ox, oy int) {
		for _, c := range cs {
			lx, ly := pair(c.Location)
			w, h := pair(c.Size)
			rc := Rect{X: ox + lx, Y: oy + ly, W: w, H: h}
			short := c.Type[strings.LastIndex(c.Type, ".")+1:]
			switch {
			case strings.HasSuffix(c.Type, "LockedViewportExtent") || strings.HasSuffix(c.Type, "ViewportExtent"):
				d := displayOf(c.Name)
				if d == "" {
					d = displayOf(c.Text)
				}
				on := strings.Contains(strings.ToUpper(c.Name+" "+c.Text), "ONTOP")
				p.Viewports = append(p.Viewports, Viewport{Display: d, Name: c.Name, Monitor: mon, OnTop: on, Rect: rc})
			case strings.HasPrefix(c.Type, "Helios.Falcon.") && short != "Interface":
				p.Instruments = append(p.Instruments, Instrument{Type: short, Name: c.Name, Monitor: mon, Rect: rc})
			default:
				p.Controls[short]++
			}
			for _, m := range imageRe.FindAllSubmatch(c.Inner, -1) {
				imgs[string(m[1])] = true
			}
			walk(c.Children, mon, rc.X, rc.Y)
		}
	}
	for i, m := range x.Monitors {
		mx, my := pair(m.Location)
		w, h := pair(m.Size)
		p.Monitors = append(p.Monitors, Monitor{Rect: Rect{X: mx, Y: my, W: w, H: h}, OnTop: strings.EqualFold(m.OnTop, "true")})
		walk(m.Children, i, mx, my)
	}
	for k := range imgs {
		p.Images = append(p.Images, k)
	}
	sort.Strings(p.Images)
	return p, nil
}
