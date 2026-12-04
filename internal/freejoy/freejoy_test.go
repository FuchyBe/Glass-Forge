package freejoy

import (
	"os"
	"strings"
	"testing"
)

func TestParseUserBoards(t *testing.T) {
	b, err := os.ReadFile("../../testdata/users/fuchs/configs_Freejoy/STM32Card_10.cfg")
	if err != nil {
		t.Skip("testdata missing")
	}
	c, err := Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	if c.Name != "STM32Card_10" || c.VID != 0x0483 || c.PID == 0 || len(c.Pins) != 30 {
		t.Fatalf("%s %04X:%04X pins %d", c.Name, c.VID, c.PID, len(c.Pins))
	}
	// 48 shift-register inputs come before the single pins
	var shift, pins int
	for _, bt := range c.Buttons {
		switch {
		case strings.HasPrefix(bt.Source, "shift register"):
			shift++
		case strings.HasPrefix(bt.Source, "pin "):
			pins++
		}
	}
	if shift == 0 || pins == 0 {
		t.Fatalf("shift %d pins %d: %+v", shift, pins, c.Buttons[:3])
	}
	if len(c.Axes) == 0 || !strings.HasPrefix(c.Axes[0].Source, "pin A") {
		t.Fatalf("axes %+v", c.Axes)
	}
	t.Logf("%s fw %s: %d buttons (%d on shift registers, %d on pins), axes %+v", c.Name, c.Firmware, len(c.Buttons), shift, pins, c.Axes)
	b1, _ := c.Button(1)
	t.Logf("button 1: %+v", b1)
	if _, err := Parse([]byte("[Foo]\na=1")); err == nil {
		t.Fatal("not a FreeJoy file must be refused")
	}
}
