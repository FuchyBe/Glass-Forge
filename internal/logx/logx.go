// Package logx writes the debug log of Glass Forge: one file per session in
// <data>\logs (the last 10 kept), the standard log package redirected to it,
// an optional verbose level, and the crash report of a panic.
package logx

import (
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Keep is the number of session logs kept.
const Keep = 10

var (
	mu      sync.Mutex
	dir     string
	current string
	verbose atomic.Bool
)

// Start opens a new session log in logDir and redirects the log package to
// it (and to stderr). It returns the log file path.
func Start(logDir, version string) (string, error) {
	mu.Lock()
	defer mu.Unlock()
	if err := os.MkdirAll(logDir, 0o755); err != nil {
		return "", err
	}
	dir = logDir
	name := "glassforge-" + time.Now().Format("20060102-150405") + ".log"
	current = filepath.Join(logDir, name)
	f, err := os.OpenFile(current, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return "", err
	}
	log.SetOutput(io.MultiWriter(f, os.Stderr))
	log.SetFlags(log.Ldate | log.Ltime | log.Lmicroseconds)
	prune()
	host, _ := os.Hostname()
	log.Printf("Glass Forge %s, %s/%s, %s, host %s", version, runtime.GOOS, runtime.GOARCH, runtime.Version(), host)
	return current, nil
}

// prune removes the oldest session logs beyond Keep.
func prune() {
	files := List()
	for i := Keep; i < len(files); i++ {
		os.Remove(files[i])
	}
}

// List returns the session logs, newest first.
func List() []string {
	if dir == "" {
		return nil
	}
	m, _ := filepath.Glob(filepath.Join(dir, "glassforge-*.log"))
	sort.Sort(sort.Reverse(sort.StringSlice(m))) // names sort by date
	return m
}

// Current is the log file of this session.
func Current() string {
	mu.Lock()
	defer mu.Unlock()
	return current
}

// Dir is the log folder.
func Dir() string { return dir }

// SetVerbose turns the debug level on or off.
func SetVerbose(on bool) {
	if verbose.Swap(on) != on {
		log.Printf("debug log %s", map[bool]string{true: "on", false: "off"}[on])
	}
}

// Verbose reports whether the debug level is on.
func Verbose() bool { return verbose.Load() }

// Debugf logs only when the debug level is on.
func Debugf(format string, a ...any) {
	if verbose.Load() {
		log.Output(2, "DEBUG "+fmt.Sprintf(format, a...))
	}
}

// Crash logs a recovered panic with its stack and writes it to
// crash-<time>.txt next to the logs. Call it as: defer logx.Crash("main", true).
// With exit, the process stops with code 2 after logging.
func Crash(where string, exit bool) {
	r := recover()
	if r == nil {
		return
	}
	msg := fmt.Sprintf("PANIC in %s: %v\n%s", where, r, debug.Stack())
	log.Print(msg)
	if dir != "" {
		os.WriteFile(filepath.Join(dir, "crash-"+time.Now().Format("20060102-150405")+".txt"), []byte(msg), 0o644)
	}
	if exit {
		os.Exit(2)
	}
}

// Tail returns the last n lines of the current log.
func Tail(n int) string {
	b, err := os.ReadFile(Current())
	if err != nil {
		return ""
	}
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}
