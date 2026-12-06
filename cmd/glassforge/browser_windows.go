//go:build windows

package main

import (
	"os/exec"
	"syscall"
)

func openBrowser(url string) error {
	c := exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return c.Start()
}

func openFolder(dir string) error { return exec.Command("explorer", dir).Start() }

// allowForeground lets the copy already running bring its window to the
// front when this second launch asks it (Windows refuses it otherwise).
func allowForeground() {
	syscall.NewLazyDLL("user32.dll").NewProc("AllowSetForegroundWindow").Call(uintptr(0xFFFFFFFF)) // ASFW_ANY
}
