//go:build !windows

package autostart

import "errors"

// Enabled is always false outside Windows.
func Enabled() (bool, error) { return false, nil }

// Set is refused outside Windows.
func Set(on bool, exe string, args ...string) error {
	return errors.New("start with Windows: only on Windows")
}
