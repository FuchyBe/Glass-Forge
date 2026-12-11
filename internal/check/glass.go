package check

import (
	"fmt"
	"path/filepath"
	"strings"

	"glassforge/internal/keyassign"
	"glassforge/internal/keyfile"
)

// GlassInput: the commands BMS Glass sends (read from BMS Glass, kept in the
// profile) and the F-15C twin of the checked key file (nil when it has none).
type GlassInput struct {
	F16, F15 []string
	Twin     *keyfile.File
}

// OwnKeyName is the key file Glass Forge builds.
const OwnKeyName = "Glass Forge.key"

const glassCap = 12

func listNames(l []string) string {
	if len(l) > glassCap {
		return strings.Join(l[:glassCap], ", ") + fmt.Sprintf(" and %d more", len(l)-glassCap)
	}
	return strings.Join(l, ", ")
}

// checkGlass: BMS Glass sends a key for each of its commands (it reads the
// active key file and never writes it): a command with no keyboard key in the
// key file (F-16) or in its twin (F-15C) does nothing in BMS.
func (r *Report) checkGlass(in Input) {
	g := in.Glass
	if g == nil || (len(g.F16) == 0 && len(g.F15) == 0) || keyassign.IsTwin(in.Key.Path) {
		return
	}
	m16 := keyassign.MissingIn(in.Key, g.F16)
	var m15 []string
	if g.Twin != nil {
		m15 = keyassign.MissingIn(g.Twin, g.F15)
	}
	if len(m16) == 0 && len(m15) == 0 {
		r.add(Finding{Severity: OK, Code: "glass-keys", Title: "BMS Glass commands",
			Detail: "Every command of BMS Glass has a keyboard key in " + r.KeyFile + "."})
		return
	}
	advice := " Use Glass Forge.key (Cockpit › Glass Forge.key) so Glass Forge gives them a key."
	if strings.EqualFold(filepath.Base(in.Key.Path), OwnKeyName) {
		advice = " Preview and Apply Glass Forge.key again (Cockpit › Glass Forge.key): Glass Forge gives them a key."
	}
	var parts []string
	if len(m16) > 0 {
		parts = append(parts, fmt.Sprintf("%d of %d CPD (F-16) commands have no keyboard key in %s: %s.", len(m16), len(uniqueNames(g.F16)), r.KeyFile, listNames(m16)))
	}
	if len(m15) > 0 {
		parts = append(parts, fmt.Sprintf("%d of %d Eagle PAD (F-15C) commands have no keyboard key in %s: %s.", len(m15), len(uniqueNames(g.F15)), filepath.Base(g.Twin.Path), listNames(m15)))
	}
	r.add(Finding{Severity: Warning, Code: "glass-keys", Title: "BMS Glass commands without a keyboard key",
		Detail: strings.Join(parts, " ") + " BMS Glass sends a key for each command, so these do nothing in BMS." + advice})
}

func uniqueNames(l []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, c := range l {
		if c = strings.TrimSpace(c); c != "" && !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	return out
}
