package virt

import (
	"encoding/xml"
	"fmt"
	"strconv"
	"strings"
)

// GremlinDevice is one physical device of a Joystick Gremlin profile.
type GremlinDevice struct {
	GUID  string `json:"guid"` // DirectInput instance GUID
	Name  string `json:"name"` // product name
	Label string `json:"label"`
	Rules int    `json:"rules"`
}

// Import is what was read from a Joystick Gremlin profile. Rules have Board
// set to "gremlin:<GUID>" until the user says which board it is.
type Import struct {
	Devices []GremlinDevice `json:"devices"`
	Rules   []Rule          `json:"rules"`
	Skipped []string        `json:"skipped"` // what could not be carried over
	VJoy    []int           `json:"vjoy"`    // vJoy devices the profile writes to
}

// GremlinBoard is the placeholder board of a Gremlin device.
func GremlinBoard(guid string) string { return "gremlin:" + strings.ToUpper(guid) }

type gProfile struct {
	Devices []gDevice `xml:"devices>device"`
}

type gDevice struct {
	GUID  string  `xml:"device-guid,attr"`
	Name  string  `xml:"name,attr"`
	Label string  `xml:"label,attr"`
	Type  string  `xml:"type,attr"`
	Modes []gMode `xml:"mode"`
}

type gMode struct {
	Name   string   `xml:"name,attr"`
	Inputs []gInput `xml:",any"`
}

type gInput struct {
	XMLName    xml.Name
	ID         string       `xml:"id,attr"`
	Desc       string       `xml:"description,attr"`
	Containers []gContainer `xml:"container"`
}

type gContainer struct {
	Type       string       `xml:"type,attr"`
	Delay      string       `xml:"delay,attr"`
	ActivateOn string       `xml:"activate-on,attr"`
	Sets       []gActionSet `xml:"action-set"`
	VB         *struct {
		Dir string `xml:"direction,attr"`
		Lo  string `xml:"lower-limit,attr"`
		Hi  string `xml:"upper-limit,attr"`
	} `xml:"virtual-button"`
	Cond *struct{} `xml:"activation-condition"`
}

type gActionSet struct {
	Actions []gAction `xml:",any"`
}

type gAction struct {
	XMLName xml.Name
	Button  string `xml:"button,attr"`
	Axis    string `xml:"axis,attr"`
	VJoy    string `xml:"vjoy,attr"`
	Keys    []struct {
		Scan     string `xml:"scan-code,attr"`
		Extended string `xml:"extended,attr"`
	} `xml:"key"`
}

// ParseGremlin reads a Joystick Gremlin profile (.xml). Only the "Default"
// mode is imported; the other modes are listed as skipped.
func ParseGremlin(data []byte) (*Import, error) {
	var p gProfile
	if err := xml.Unmarshal(data, &p); err != nil {
		return nil, fmt.Errorf("not a Joystick Gremlin profile: %v", err)
	}
	im := &Import{Devices: []GremlinDevice{}, Rules: []Rule{}, Skipped: []string{}, VJoy: []int{}}
	vj := map[int]bool{}
	n := 0
	for _, d := range p.Devices {
		dev := GremlinDevice{GUID: strings.ToUpper(strings.Trim(d.GUID, "{}")), Name: strings.TrimSpace(d.Name), Label: d.Label}
		where := dev.Label
		if where == "" {
			where = dev.Name
		}
		for mi, m := range d.Modes {
			if mi > 0 || (m.Name != "" && m.Name != "Default") {
				for _, in := range m.Inputs {
					if len(in.Containers) > 0 {
						im.Skipped = append(im.Skipped, fmt.Sprintf("%s: mode %q not imported", where, m.Name))
						break
					}
				}
				continue
			}
			for _, in := range m.Inputs {
				if len(in.Containers) == 0 {
					continue
				}
				id, _ := strconv.Atoi(in.ID)
				what := fmt.Sprintf("%s %s %s", where, in.XMLName.Local, in.ID)
				if in.Desc != "" {
					what += " (" + in.Desc + ")"
				}
				if d.Type == "keyboard" || in.XMLName.Local == "key" {
					im.Skipped = append(im.Skipped, what+": keyboard input, not read by Glass Forge")
					continue
				}
				if in.XMLName.Local == "hat" {
					im.Skipped = append(im.Skipped, what+": hat rules not supported yet")
					continue
				}
				for _, c := range in.Containers {
					base := Rule{Board: GremlinBoard(dev.GUID), Input: in.XMLName.Local, Index: id - 1, Name: in.Desc}
					if c.Cond != nil {
						base.Note = "activation condition not carried over"
					}
					outs := func(s gActionSet) ([]Output, []string) {
						var o []Output
						var bad []string
						for _, a := range s.Actions {
							switch a.XMLName.Local {
							case "remap":
								if a.Button == "" {
									bad = append(bad, "axis remap")
									continue
								}
								b, _ := strconv.Atoi(a.Button)
								v, _ := strconv.Atoi(a.VJoy)
								vj[v] = true
								o = append(o, Output{Button: b})
							case "map-to-keyboard":
								for _, k := range a.Keys {
									sc, _ := strconv.Atoi(k.Scan)
									o = append(o, Output{Scan: sc, Extended: strings.EqualFold(k.Extended, "true")})
								}
							default:
								bad = append(bad, a.XMLName.Local)
							}
						}
						return o, bad
					}
					switch {
					case c.Type == "tempo" && in.XMLName.Local == "button":
						r := base
						r.Kind = Tempo
						sec, _ := strconv.ParseFloat(c.Delay, 64)
						r.DelayMs = int(sec*1000 + 0.5)
						r.OnPress = c.ActivateOn == "press"
						var bad []string
						if len(c.Sets) > 0 {
							o, b := outs(c.Sets[0])
							r.Short, bad = o, append(bad, b...)
						}
						if len(c.Sets) > 1 {
							o, b := outs(c.Sets[1])
							r.Long, bad = o, append(bad, b...)
						}
						if len(bad) > 0 {
							im.Skipped = append(im.Skipped, what+": "+strings.Join(bad, ", ")+" not supported")
						}
						n++
						r.ID = fmt.Sprintf("g%d", n)
						im.Rules = append(im.Rules, r)
					case c.Type == "basic":
						var o []Output
						var bad []string
						for _, s := range c.Sets {
							x, b := outs(s)
							o, bad = append(o, x...), append(bad, b...)
						}
						if len(bad) > 0 {
							im.Skipped = append(im.Skipped, what+": "+strings.Join(bad, ", ")+" not supported")
						}
						for _, out := range o {
							r := base
							r.Out = out
							switch {
							case in.XMLName.Local == "axis" && c.VB != nil:
								r.Kind = Range
								r.Lo, _ = strconv.ParseFloat(c.VB.Lo, 64)
								r.Hi, _ = strconv.ParseFloat(c.VB.Hi, 64)
								if d := c.VB.Dir; d == "above" || d == "below" {
									r.From = d
								}
								lo, hi := min(r.Lo, r.Hi), max(r.Lo, r.Hi)
								if (r.From == "below" && hi >= 1) || (r.From == "above" && lo <= -1) {
									r.Note = fmt.Sprintf("never triggers: the range %.2f…%.2f touches the end of the axis it must be entered from", lo, hi)
								} else if r.Lo > r.Hi {
									r.Note = "lower and upper limits swapped in Gremlin"
								}
							case in.XMLName.Local == "axis":
								im.Skipped = append(im.Skipped, what+": axis action without a range")
								continue
							case out.Scan != 0:
								r.Kind = Key
							default:
								r.Kind = Remap
							}
							n++
							r.ID = fmt.Sprintf("g%d", n)
							im.Rules = append(im.Rules, r)
						}
					default:
						im.Skipped = append(im.Skipped, fmt.Sprintf("%s: %q container not supported", what, c.Type))
					}
				}
			}
		}
		for _, r := range im.Rules {
			if r.Board == GremlinBoard(dev.GUID) {
				dev.Rules++
			}
		}
		if dev.Rules > 0 {
			im.Devices = append(im.Devices, dev)
		}
	}
	for v := range vj {
		im.VJoy = append(im.VJoy, v)
	}
	return im, nil
}
