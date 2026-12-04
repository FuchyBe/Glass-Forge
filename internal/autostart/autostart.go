// Package autostart turns "Start with Windows" on and off: a value
// "Glass Forge" under HKCU\Software\Microsoft\Windows\CurrentVersion\Run.
// Outside Windows, Enabled reports false and Set refuses.
package autostart

import "strings"

const (
	runKey    = `Software\Microsoft\Windows\CurrentVersion\Run`
	valueName = "Glass Forge"
)

// command builds the Run value: the exe path always quoted, then each
// argument quoted when needed, following the CommandLineToArgvW rules.
func command(exe string, args []string) string {
	var b strings.Builder
	b.WriteString(`"` + strings.Trim(exe, `"`) + `"`)
	for _, a := range args {
		b.WriteByte(' ')
		b.WriteString(quote(a))
	}
	return b.String()
}

func quote(a string) string {
	if a != "" && !strings.ContainsAny(a, " \t\"") {
		return a
	}
	var b strings.Builder
	b.WriteByte('"')
	slashes := 0
	for i := 0; i < len(a); i++ {
		switch c := a[i]; c {
		case '\\':
			slashes++
		case '"':
			// Backslashes before a quote are doubled, then the quote escaped.
			b.WriteString(strings.Repeat(`\`, slashes+1))
			slashes = 0
		default:
			slashes = 0
		}
		b.WriteByte(a[i])
	}
	// Backslashes before the closing quote are doubled too.
	b.WriteString(strings.Repeat(`\`, slashes))
	b.WriteByte('"')
	return b.String()
}
