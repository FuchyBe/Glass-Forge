//go:build !windows

package bmsdata

// Open returns a source that never finds BMS (its shared memory only exists
// on Windows): Running is always false.
func Open(pollHz int) Source { return nullSource{} }
