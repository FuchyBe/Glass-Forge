//go:build !windows

package serialport

import "errors"

func list() ([]Info, error) { return nil, nil }

func open(name string, baud int) (Port, error) {
	return nil, errors.New("serial ports are only opened on Windows")
}
