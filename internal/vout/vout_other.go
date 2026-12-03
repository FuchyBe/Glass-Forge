//go:build !windows

package vout

// New returns a simulated output outside Windows (test builds).
func New() Out { return NewSim() }
