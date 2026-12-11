//go:build !windows

package tray

// Start does nothing outside Windows.
func Start(tip string, onOpen, onQuit func()) (stop func(), err error) {
	return func() {}, nil
}

// Notify does nothing outside Windows.
func Notify(title, text string) {}
