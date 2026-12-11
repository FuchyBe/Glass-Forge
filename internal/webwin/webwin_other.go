//go:build !windows

package webwin

import (
	"errors"
	"image"
)

// Window is unavailable outside Windows.
type Window struct{}

// Available is false outside Windows.
func Available() bool { return false }

// Open fails outside Windows.
func Open(o Options) (*Window, error) {
	if _, err := normalize(o); err != nil {
		return nil, err
	}
	return nil, errors.New("webwin: page windows only on Windows")
}

func (w *Window) Move(r image.Rectangle) {}
func (w *Window) Navigate(url string)    {}
func (w *Window) SetZoom(z float64)      {}
func (w *Window) Close()                 {}
func (w *Window) Closed() bool           { return true }
func (w *Window) Err() string            { return "" }
