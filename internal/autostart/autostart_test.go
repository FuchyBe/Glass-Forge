package autostart

import "testing"

func TestCommand(t *testing.T) {
	for _, c := range []struct {
		exe  string
		args []string
		want string
	}{
		{`C:\Program Files\Glass Forge\Glass-Forge.exe`, nil, `"C:\Program Files\Glass Forge\Glass-Forge.exe"`},
		{`C:\GF\Glass-Forge.exe`, []string{"--tray"}, `"C:\GF\Glass-Forge.exe" --tray`},
		{`"C:\GF\Glass-Forge.exe"`, []string{"--tray", "--minimized"}, `"C:\GF\Glass-Forge.exe" --tray --minimized`},
		{`C:\GF\gf.exe`, []string{`--profile=C:\My Cockpit\p.json`}, `"C:\GF\gf.exe" "--profile=C:\My Cockpit\p.json"`},
		{`C:\GF\gf.exe`, []string{""}, `"C:\GF\gf.exe" ""`},
		{`C:\GF\gf.exe`, []string{`C:\My Dir\`}, `"C:\GF\gf.exe" "C:\My Dir\\"`},
		{`C:\GF\gf.exe`, []string{`say "hi"`}, `"C:\GF\gf.exe" "say \"hi\""`},
		{`C:\GF\gf.exe`, []string{`a\"b`}, `"C:\GF\gf.exe" "a\\\"b"`},
		{`C:\GF\gf.exe`, []string{`C:\NoSpace\`}, `"C:\GF\gf.exe" C:\NoSpace\`},
	} {
		if got := command(c.exe, c.args); got != c.want {
			t.Errorf("command(%q, %q) = %s, want %s", c.exe, c.args, got, c.want)
		}
	}
}
