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
