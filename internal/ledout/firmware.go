package ledout

import (
	"embed"
	"strings"
)

// The firmware built by tools/build-firmware.sh from firmware/glassforge-led
// (GPL-3.0), one .hex per board kind.
//
//go:embed firmware/*.hex
var hexFiles embed.FS

// FirmwareVersion is the version of the embedded firmware (FW_MAJOR.
// FW_MINOR.FW_PATCH of the sketch).
const FirmwareVersion = "1.0.0"

// Firmware returns the Intel HEX file for a board kind name ("uno",
// "nano-old" (same firmware as uno), "mega2560", "promicro").
func Firmware(kind string) ([]byte, bool) {
	if kind == "nano-old" {
		kind = "uno"
	}
	if strings.ContainsAny(kind, "/\\.") {
		return nil, false
	}
	b, err := hexFiles.ReadFile("firmware/" + kind + ".hex")
	return b, err == nil
}
