// Package freejoy reads the configuration files of FreeJoy boards (STM32
// game controllers), as saved by the FreeJoy Configurator (.cfg), and says
// for each joystick button and axis where it comes from on the board: a
// pin, a matrix crossing, a shift register input or a zone of an axis.
//
// Read only. The layout follows the FreeJoy 1.7 firmware: physical buttons
// are numbered matrix first (rows in pin order, then columns), then shift
// registers, then axes cut into buttons, then single pins.
package freejoy

import (
	"bufio"
	"bytes"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// Pin kinds (pin_t of the firmware).
var pinKinds = []string{
	"not used", "button to GND", "button to VCC", "matrix row", "matrix column",
	"analog axis", "fast encoder", "SPI SCK", "SPI MOSI", "SPI MISO",
	"TLE5011 GEN", "TLE5011 CS", "TLE5012 CS", "MCP3201 CS", "MCP3202 CS",
	"MCP3204 CS", "MCP3208 CS", "MLX90393 CS", "AS5048A CS", "shift register latch",
	"shift register data", "LED PWM", "LED", "LED row", "LED column",
	"I2C SCL", "I2C SDA", "MLX90363 CS", "shift register clock", "LED WS2812B",
	"LED PL9823", "UART TX",
}

// Button types (button_type_t of the firmware).
var buttonTypes = []string{
	"button", "button toggle", "toggle switch", "toggle switch ON", "toggle switch OFF",
	"POV1 up", "POV1 right", "POV1 down", "POV1 left", "POV1 center",
	"POV2 up", "POV2 right", "POV2 down", "POV2 left", "POV2 center",
	"POV3 up", "POV3 right", "POV3 down", "POV3 left",
	"POV4 up", "POV4 right", "POV4 down", "POV4 left",
	"encoder A", "encoder B",
	"radio button 1", "radio button 2", "radio button 3", "radio button 4",
	"sequential toggle", "sequential button",
}

var axisNames = []string{"X", "Y", "Z", "Rx", "Ry", "Rz", "Slider 1", "Slider 2"}

// Pin is one pin of the board.
type Pin struct {
	Name string `json:"name"` // A0, B12…
	Kind string `json:"kind"`
	code int
}

// Button is one joystick button.
type Button struct {
	Number   int    `json:"number"`   // joystick button, 1-based (Windows numbering)
	Physical int    `json:"physical"` // physical input, 0-based
	Source   string `json:"source"`   // "pin B12 (to GND)", "matrix A0 × B3"…
	Type     string `json:"type"`
	Inverted bool   `json:"inverted,omitempty"`
	Shift    int    `json:"shift,omitempty"` // shift modifier (0 = none)
	Disabled bool   `json:"disabled,omitempty"`
}

// Axis is one joystick axis.
type Axis struct {
	Output   string `json:"output"` // X, Y, Z, Rx…
	Slot     int    `json:"slot"`   // 0..7, the DirectInput slot
	Source   string `json:"source"`
	Inverted bool   `json:"inverted,omitempty"`
}

// Config is a FreeJoy board's configuration.
type Config struct {
	Name     string   `json:"name"`
	VID, PID uint16   `json:"-"`
	Firmware string   `json:"firmware"`
	Pins     []Pin    `json:"pins"`
	Buttons  []Button `json:"buttons"` // the buttons in use only
	Axes     []Axis   `json:"axes"`    // the axes in use only
	Warnings []string `json:"warnings,omitempty"`
}

type ini struct {
	order    []string
	sections map[string]map[string]string
	keys     map[string][]string
}

func parseINI(b []byte) *ini {
	in := &ini{sections: map[string]map[string]string{}, keys: map[string][]string{}}
	cur := ""
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		l := strings.TrimSpace(strings.TrimPrefix(sc.Text(), "\uFEFF"))
		if l == "" || l[0] == ';' || l[0] == '#' {
			continue
		}
		if l[0] == '[' && strings.HasSuffix(l, "]") {
			cur = l[1 : len(l)-1]
			if in.sections[cur] == nil {
				in.sections[cur] = map[string]string{}
				in.order = append(in.order, cur)
			}
			continue
		}
		if k, v, ok := strings.Cut(l, "="); ok && cur != "" {
			k = strings.TrimSpace(k)
			if _, seen := in.sections[cur][k]; !seen {
				in.keys[cur] = append(in.keys[cur], k)
			}
			in.sections[cur][k] = strings.TrimSpace(v)
		}
	}
	return in
}

func (in *ini) int(sec, key string, def int) int {
	if v, ok := in.sections[sec][key]; ok {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

func name(list []string, i int) string {
	if i >= 0 && i < len(list) {
		return list[i]
	}
	return fmt.Sprintf("type %d", i)
}

// Parse reads a FreeJoy Configurator .cfg file.
func Parse(b []byte) (*Config, error) {
	in := parseINI(b)
	dev, ok := in.sections["DeviceUsbConfig"]
	if !ok || in.sections["PinsConfig"] == nil {
		return nil, fmt.Errorf("not a FreeJoy configuration file")
	}
	c := &Config{Name: dev["DeviceName"], Pins: []Pin{}, Buttons: []Button{}, Axes: []Axis{}}
	vid, _ := strconv.ParseUint(dev["Vid"], 16, 16)
	pid, _ := strconv.ParseUint(dev["Pid"], 16, 16)
	c.VID, c.PID = uint16(vid), uint16(pid)
	if fw := dev["FirmwareVersion"]; len(fw) == 4 {
		c.Firmware = fmt.Sprintf("%c.%c.%c b%c", fw[0], fw[1], fw[2], fw[3])
	} else {
		c.Firmware = fw
	}
	for _, k := range in.keys["PinsConfig"] {
		code := in.int("PinsConfig", k, 0)
		c.Pins = append(c.Pins, Pin{Name: k, Kind: name(pinKinds, code), code: code})
	}
	if v := in.int("DeviceUsbConfig", "FirmwareVersion", 0); v != 0 && (v < 1700 || v >= 1800) {
		c.Warnings = append(c.Warnings, fmt.Sprintf("firmware %s: Glass Forge knows the 1.7 numbering; pin names may be off", c.Firmware))
	}

	// Physical inputs, in the firmware's order.
	var phys []string
	var rows, cols []string
	for _, p := range c.Pins {
		switch p.code {
		case 3:
			rows = append(rows, p.Name)
		case 4:
			cols = append(cols, p.Name)
		}
	}
	for _, r := range rows {
		for _, cl := range cols {
			phys = append(phys, "matrix "+r+" × "+cl)
		}
	}
	for i := 0; ; i++ {
		sec := fmt.Sprintf("ShiftRegsConfig_%d", i)
		if in.sections[sec] == nil {
			break
		}
		for j := 0; j < in.int(sec, "ButtonCnt", 0); j++ {
			phys = append(phys, fmt.Sprintf("shift register %d, input %d", i+1, j+1))
		}
	}
	for i := 0; ; i++ {
		sec := fmt.Sprintf("Axes2bConfig_%d", i)
		if in.sections[sec] == nil {
			break
		}
		src := axisSource(in, c.Pins, i)
		for j := 0; j < in.int(sec, "ButtonsCount", 0); j++ {
			phys = append(phys, fmt.Sprintf("%s, zone %d", src, j+1))
		}
	}
	for _, p := range c.Pins {
		switch p.code {
		case 1:
			phys = append(phys, "pin "+p.Name+" (to GND)")
		case 2:
			phys = append(phys, "pin "+p.Name+" (to VCC)")
		}
	}

	for i := 0; ; i++ {
		sec := fmt.Sprintf("ButtonsConfig_%d", i)
		if in.sections[sec] == nil {
			break
		}
		p := in.int(sec, "ButtonPhysicNumber", -1)
		if p < 0 {
			continue
		}
		bt := Button{Number: i + 1, Physical: p, Type: name(buttonTypes, in.int(sec, "ButtonType", 0)),
			Inverted: in.int(sec, "Inverted", 0) == 1, Disabled: in.int(sec, "Disabled", 0) == 1, Shift: in.int(sec, "ShiftMod", 0)}
		if p < len(phys) {
			bt.Source = phys[p]
		} else {
			bt.Source = fmt.Sprintf("physical input %d (not wired in this file)", p+1)
		}
		c.Buttons = append(c.Buttons, bt)
	}
	for i := 0; i < len(axisNames); i++ {
		sec := fmt.Sprintf("AxesConfig_%d", i)
		if in.sections[sec] == nil || in.int(sec, "OutEnabled", 0) != 1 || in.int(sec, "SourceMain", -1) == -1 {
			continue
		}
		c.Axes = append(c.Axes, Axis{Output: axisNames[i], Slot: i, Source: axisSource(in, c.Pins, i), Inverted: in.int(sec, "Inverted", 0) == 1})
	}
	sort.Slice(c.Buttons, func(i, j int) bool { return c.Buttons[i].Number < c.Buttons[j].Number })
	return c, nil
}

func axisSource(in *ini, pins []Pin, i int) string {
	src := in.int(fmt.Sprintf("AxesConfig_%d", i), "SourceMain", -1)
	switch {
	case src >= 0 && src < len(pins):
		return "pin " + pins[src].Name + " (" + pins[src].Kind + ")"
	case src == -2:
		return "I2C sensor"
	case src == -3:
		return "encoder"
	case src == -4:
		return "external source"
	}
	return "axis " + axisNames[i]
}

// Button returns the button with Windows number n (1-based), if in use.
func (c *Config) Button(n int) (Button, bool) {
	for _, b := range c.Buttons {
		if b.Number == n {
			return b, true
		}
	}
	return Button{}, false
}
