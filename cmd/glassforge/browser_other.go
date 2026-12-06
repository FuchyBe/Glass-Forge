//go:build !windows

package main

import "os/exec"

func openBrowser(url string) error { return exec.Command("xdg-open", url).Start() }

func openFolder(dir string) error { return exec.Command("xdg-open", dir).Start() }

func allowForeground() {}
