//go:build !windows

package screens

import "errors"

func list() ([]Monitor, error) {
	return nil, errors.New("monitors are read on Windows only")
}
