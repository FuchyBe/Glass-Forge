// Package dinput lists the game controllers as DirectInput sees them, in
// DirectInput's order, with their instance GUID and device path.
//
// BMS's DeviceSorting.txt names a model (product GUID), not a board: two
// identical boards (two Arduino Leonardo, two MFDs) share one line model.
// BMS then takes them in DirectInput's order. Matching that order to the
// boards Glass Forge reads (by device path) tells which board is which BMS
// device, and gives its instance GUID (the one the Alternative Launcher
// puts in its file names).
package dinput

import "strings"

// Instance is one game controller.
type Instance struct {
	GUID    string `json:"guid"`    // instance GUID, upper case, no braces
	Product string `json:"product"` // product GUID
	Name    string `json:"name"`
	Path    string `json:"path"` // HID device path, normalised (see Norm)
}

// Norm normalises a device path for comparison: lower case, and the
// "\\?\" prefix kept as is.
func Norm(p string) string { return strings.ToLower(strings.TrimSpace(p)) }
