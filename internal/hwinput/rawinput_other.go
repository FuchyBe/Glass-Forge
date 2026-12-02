//go:build !windows

package hwinput

import "errors"

// Open is only implemented on Windows (Raw Input); use NewSim elsewhere.
func Open() (Source, error) {
	return nil, errors.New("controller input is only available on Windows")
}
