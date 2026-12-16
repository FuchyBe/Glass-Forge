package main

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"glassforge/internal/ledout"
	"glassforge/internal/profile"
)

// The board check (Outputs > Check this board): what Glass Forge can see by
// itself. A dead or reversed LED sends nothing back: the page asks the user
// what the LEDs show and gives the guided diagnosis.

type ledFinding struct {
	Level string `json:"level"` // ok, warn, err
	Title string `json:"title"`
	Text  string `json:"text,omitempty"`
}

// ledFindings: b is the draft wiring, port the port of the board (nil: not
// connected), h its counters (herr: Ping failed).
func ledFindings(b profile.LedBoard, port *ledout.PortState, h ledout.Health, herr error) []ledFinding {
	var f []ledFinding
	add := func(level, title, text string) { f = append(f, ledFinding{level, title, text}) }
	if port == nil || port.Hello == nil {
		add("err", "The board is not connected", "Plug it in with its USB cable (a data cable, not a charge-only one), then Find boards.")
		return f
	}
	hl := port.Hello
	if hl.Firmware != ledout.FirmwareVersion {
		add("warn", "Old firmware "+hl.Firmware, "Firmware "+ledout.FirmwareVersion+" is available: Update firmware in the list on the left.")
	}
	if b.Kind != "" && kindNum(b.Kind) != hl.Kind {
		add("err", "This is not the board type saved", fmt.Sprintf("Saved as %s, the board says %s. Another board with the same id (a copied EEPROM)? Give it a new id.", ledout.KindLabel(b.Kind), hl.Board))
	}
	if port.SameIDAs != "" {
		add("err", "Two boards have the same id", "The board on "+port.SameIDAs+" has the same id. Give one of them a new id.")
	}
	cfg := ledConfig(b)
	if err := cfg.Check(*hl); err != nil {
		add("err", "The wiring does not fit this board", err.Error())
	} else if port.ConfigError != "" {
		add("err", "The board refused the wiring", port.ConfigError)
	}
	if cfg.Outputs() == 0 {
		add("err", "No output", "Enter the pins wired to LEDs, or the number of MAX7219 chips.")
	}
	if herr != nil {
		add("err", "The board does not answer", "It stopped answering ("+herr.Error()+"). A loose USB cable, or the board restarts: unplug it and plug it in again.")
	} else {
		if h.Restarted {
			add("err", "The board restarted by itself", fmt.Sprintf("It has been running %d s but its link has been open %d s. The usual cause is the power supply: too many LEDs lit at once for USB, a weak hub. Use a powered USB hub or an external 5 V supply for the LEDs (common ground with the Arduino).", h.Uptime, h.Open))
		}
		if h.CRCErrors > 0 {
			add("warn", fmt.Sprintf("%d damaged message(s)", h.CRCErrors), "The USB link lost data. Try another cable or another USB port, away from relays and lamp wires; avoid long unpowered hubs.")
		}
		if h.Errors > 0 {
			add("warn", fmt.Sprintf("%d error(s) sent back by the board", h.Errors), "Last: "+h.LastError+". Update the firmware if it is old.")
		}
	}
	// power: a direct pin gives ~20 mA, the chip about 200 mA in all; a
	// MAX7219 with 64 LEDs draws up to ~330 mA at full brightness.
	if n := len(b.Direct); n > 10 {
		add("warn", fmt.Sprintf("%d LEDs on direct pins", n), fmt.Sprintf("Lit together they can draw %d mA at 15 mA each; the Arduino gives about 200 mA in all. Use larger resistors (1 kΩ is enough for an indicator), a ULN2803, or a MAX7219.", 15*n))
	}
	if b.MaxCount > 0 {
		ma := b.MaxCount * 330 * (b.Intensity + 1) / 16
		if ma > 350 {
			add("warn", fmt.Sprintf("MAX7219: up to %d mA", ma), "USB gives 500 mA for the whole board. Power the MAX7219 modules from an external 5 V supply (common ground), or lower the brightness.")
		}
	}
	if len(f) == 0 {
		add("ok", "Nothing wrong seen", "Glass Forge cannot see a dead or reversed LED: look at the board during the next steps.")
	}
	return f
}

// apiOutputsCheck: POST {"board": {...draft...}} returns what Glass Forge
// sees of that board, without saving anything.
func (s *server) apiOutputsCheck(w http.ResponseWriter, r *http.Request) {
	var q struct {
		Board profile.LedBoard `json:"board"`
	}
	if err := readJSON(w, r, &q); err != nil {
		httpErr(w, err)
		return
	}
	m := s.outMgr(w)
	if m == nil {
		return
	}
	b := q.Board
	b.Serial = strings.ToUpper(strings.TrimSpace(b.Serial))
	if len(b.Serial) != 16 {
		httpErr(w, errors.New("bad board id"))
		return
	}
	var port *ledout.PortState
	for _, p := range m.Ports() {
		if p.Hello != nil && p.Hello.Serial == b.Serial && p.Status == ledout.StatusBoard {
			pp := p
			port = &pp
			if p.SameIDAs == "" {
				break
			}
		}
	}
	var h ledout.Health
	var herr error
	if port != nil {
		h, herr = m.Health(b.Serial)
	}
	writeJSON(w, map[string]any{"findings": ledFindings(b, port, h, herr), "health": h})
}
