//go:build windows

package update

import (
	"log"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

var (
	shell32        = syscall.NewLazyDLL("shell32.dll")
	pShellExecuteW = shell32.NewProc("ShellExecuteW")
)

const (
	createBreakawayFromJob = 0x01000000
	detachedProcess        = 0x00000008
	createNewProcessGroup  = 0x00000200
)

// LaunchSetup starts the installer so that it survives this process (it
// closes Glass Forge, replaces the exe and starts the new version):
//  1. CreateProcess, detached, out of a job that would kill it with us;
//  2. the same without leaving the job (not allowed by every job);
//  3. ShellExecute "open" (what a double click does).
func LaunchSetup(path string, args []string) error {
	var last error
	for i, flags := range []uint32{createBreakawayFromJob | detachedProcess | createNewProcessGroup, detachedProcess | createNewProcessGroup} {
		cmd := exec.Command(path, args...)
		cmd.Dir = filepath.Dir(path)
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: flags}
		if err := cmd.Start(); err != nil {
			log.Printf("update: start (method %d) : %v", i+1, err)
			last = err
			continue
		}
		log.Printf("update: installer started (method %d, pid %d)", i+1, cmd.Process.Pid)
		cmd.Process.Release()
		return nil
	}
	verb, _ := syscall.UTF16PtrFromString("open")
	file, _ := syscall.UTF16PtrFromString(path)
	params, _ := syscall.UTF16PtrFromString(strings.Join(args, " "))
	dir, _ := syscall.UTF16PtrFromString(filepath.Dir(path))
	r, _, err := pShellExecuteW.Call(0, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(file)),
		uintptr(unsafe.Pointer(params)), uintptr(unsafe.Pointer(dir)), 1 /* SW_SHOWNORMAL */)
	if r <= 32 {
		log.Printf("update: ShellExecute : code %d (%v)", r, err)
		if last != nil {
			return last
		}
		return err
	}
	log.Printf("update: installer started (ShellExecute)")
	return nil
}
