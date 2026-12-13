package learn

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	"glassforge/internal/keyfile"
)

// DiffLine is one line of the preview shown before Apply.
type DiffLine struct {
	Op   string // "+" added, "-" removed
	No   int    // "-": line number in the base file; "+": line number in the new text
	Text string
}

// Learned is the result for one family: the callbacks whose old DX/POV lines
// are dropped (all positions of the family, on any button) and the new lines.
type Learned struct {
	Family   string
	Purge    []string
	Bindings []Binding
	// Keep: callbacks that other controls share (a switch whose positions
	// borrow the callback of another family): the lines of the base for them
	// are never purged, the new lines are added next to them.
	Keep []string
}

var now = time.Now

var headerRE = regexp.MustCompile(`^#\s*---\s*Glass Forge:\s*(.*?)\s*\(learned [0-9-]+\)\s*---\s*$`)

// Merge applies bindings (grouped by Binding.Family, in order of first
// appearance) to the base key file: see MergeAll. The callbacks purged are
// those of the bindings.
func Merge(base *keyfile.File, bindings []Binding, sound int) (string, []DiffLine) {
	var groups []Learned
	idx := map[string]int{}
	for _, b := range bindings {
		i, ok := idx[b.Family]
		if !ok {
			i = len(groups)
			idx[b.Family] = i
			groups = append(groups, Learned{Family: b.Family})
		}
		g := &groups[i]
		g.Bindings = append(g.Bindings, b)
		if !contains2(g.Purge, b.Callback) {
			g.Purge = append(g.Purge, b.Callback)
		}
	}
	return MergeAll(base, groups, sound)
}

// MergeAll returns the text of the new key file and the diff. All lines of the
// base are kept (comments, keyboard lines, order, BOM) except the DX/POV lines
// of the purged callbacks and the old "Glass Forge: <family>" header of the
// same families. The new lines come in one block per family after the last
// DX line (or at the end). Line endings follow the base file.
func MergeAll(base *keyfile.File, groups []Learned, sound int) (string, []DiffLine) {
	eol := DetectEOL(base)
	purge := map[string]bool{}
	keep0 := map[string]bool{}
	fams := map[string]bool{}
	for _, g := range groups {
		for _, cb := range g.Purge {
			purge[cb] = true
		}
		for _, b := range g.Bindings {
			purge[b.Callback] = true
		}
		for _, cb := range g.Keep {
			keep0[cb] = true
		}
		fams[g.Family] = true
	}
	for cb := range keep0 {
		delete(purge, cb)
	}

	type kept struct {
		text string
		dx   bool
	}
	var keep []kept
	var diff []DiffLine
	if base != nil {
		for _, l := range base.Lines {
			if (l.Kind == keyfile.DX || l.Kind == keyfile.POV) && purge[l.Callback] {
				diff = append(diff, DiffLine{Op: "-", No: l.No, Text: l.Raw})
				continue
			}
			if m := headerRE.FindStringSubmatch(l.Raw); m != nil && fams[m[1]] {
				diff = append(diff, DiffLine{Op: "-", No: l.No, Text: l.Raw})
				continue
			}
			keep = append(keep, kept{l.Raw, l.Kind == keyfile.DX})
		}
	}
	at := len(keep)
	for i := len(keep) - 1; i >= 0; i-- {
		if keep[i].dx {
			at = i + 1
			break
		}
	}

	date := now().Format("2006-01-02")
	var added []string
	for _, g := range groups {
		if len(g.Bindings) == 0 {
			continue
		}
		added = append(added, fmt.Sprintf("# --- Glass Forge: %s (learned %s) ---", g.Family, date))
		for _, b := range g.Bindings {
			added = append(added, FormatLine(b, sound))
		}
	}

	var sb strings.Builder
	n := 0
	emit := func(s string) { sb.WriteString(s); sb.WriteString(eol); n++ }
	for i, k := range keep {
		if i == at {
			for _, a := range added {
				emit(a)
				diff = append(diff, DiffLine{Op: "+", No: n, Text: a})
			}
		}
		emit(k.text)
	}
	if at >= len(keep) {
		for _, a := range added {
			emit(a)
			diff = append(diff, DiffLine{Op: "+", No: n, Text: a})
		}
	}
	return sb.String(), diff
}

// FormatLine formats one DX line exactly like BMS writes it.
func FormatLine(b Binding, sound int) string {
	ev := "0"
	if b.Release {
		ev = "0x42"
	}
	return fmt.Sprintf("%s %d -1 -2 %s 0x0 %d", b.Callback, b.BMS, ev, sound)
}

// DetectEOL returns "\r\n" or "\n", whichever the base file mostly uses
// (read from base.Path when set; BMS files are CRLF, the default when the
// file cannot be read).
func DetectEOL(base *keyfile.File) string {
	if base != nil && base.Path != "" {
		if data, err := os.ReadFile(base.Path); err == nil {
			crlf := strings.Count(string(data), "\r\n")
			lf := strings.Count(string(data), "\n") - crlf
			if lf > crlf {
				return "\n"
			}
			if crlf > 0 {
				return "\r\n"
			}
			return "\n"
		}
	}
	return "\r\n"
}

func contains2(l []string, v string) bool {
	for _, x := range l {
		if x == v {
			return true
		}
	}
	return false
}
