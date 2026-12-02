//go:build !windows

package update

import "os/exec"

// LaunchSetup starts the installer, detached from this process.
func LaunchSetup(path string, args []string) error {
	cmd := exec.Command(path, args...)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
