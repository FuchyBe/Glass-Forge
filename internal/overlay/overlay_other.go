//go:build !windows

package overlay

import (
	"errors"
	"image"
)

// Window is unavailable outside Windows.
type Window struct{}

// New fails outside Windows.
func New(title string, r image.Rectangle) (*Window, error) {
	return nil, errors.New("overlay windows only on Windows")
}

func (w *Window) Show(img *image.RGBA)   {}
func (w *Window) Move(r image.Rectangle) {}
func (w *Window) SetVisible(on bool)     {}
func (w *Window) Close()                 {}

// Monitors returns nil outside Windows.
func Monitors() []Monitor { return nil }

// EnableDPI does nothing outside Windows.
func EnableDPI() {}
