//go:build !windows

package appwin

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
	return nil, errors.New("appwin: app window only on Windows")
}

func (w *Window) Show()                 {}
func (w *Window) Navigate(url string)   {}
func (w *Window) Close()                {}
func (w *Window) Closed() bool          { return true }
func (w *Window) Rect() image.Rectangle { return image.Rectangle{} }
