package rtt

import (
	"strings"
)

// ExportKey is the BMS setting that makes BMS export the RTT textures: the
// RTT client shows nothing without it.
const ExportKey = "g_bExportRTTTextures"

// Marker starts the lines the BMS launcher rewrites in Falcon BMS
// User.cfg. Glass Forge never writes below it.
const Marker = "LAUNCHER OVERRIDES BEGIN HERE"

func splitLines(s string) []string {
	var out []string
	for len(s) > 0 {
		i := strings.IndexByte(s, '\n')
		if i < 0 {
			out = append(out, s)
			break
		}
		out = append(out, s[:i+1])
		s = s[i+1:]
	}
	return out
}

func dominantEOL(s string) string {
	crlf := strings.Count(s, "\r\n")
	if lf := strings.Count(s, "\n") - crlf; lf > crlf {
		return "\n"
	}
	return "\r\n"
}

// setValue returns the value of a "set <name> <value>" line, or false.
func setValue(ln, name string) (string, bool) {
	s := strings.TrimSpace(strings.TrimPrefix(ln, "\uFEFF"))
	if i := strings.Index(s, "//"); i >= 0 {
		s = s[:i]
	}
	f := strings.Fields(s)
	if len(f) < 3 || !strings.EqualFold(f[0], "set") || !strings.EqualFold(f[1], name) {
		return "", false
	}
	return strings.Trim(strings.Join(f[2:], " "), `"`), true
}

// CfgState tells where g_bExportRTTTextures is set in a User.cfg text.
type CfgState struct {
	Above      string `json:"above"`      // last value above the marker, "" if none
	Below      string `json:"below"`      // last value below the marker (launcher), "" if none
	Marker     bool   `json:"marker"`     // the file has the LAUNCHER OVERRIDES line
	Effective  string `json:"effective"`  // what BMS uses from this file ("" = not set)
	MarkerLine int    `json:"markerLine"` // 1-based, 0 if none
}

// ReadCfg finds g_bExportRTTTextures in the text of Falcon BMS User.cfg.
func ReadCfg(text string) CfgState {
	var st CfgState
	for i, ln := range splitLines(text) {
		if !st.Marker && strings.Contains(strings.ToUpper(ln), Marker) {
			st.Marker, st.MarkerLine = true, i+1
			continue
		}
		if v, ok := setValue(ln, ExportKey); ok {
			if st.Marker {
				st.Below = v
			} else {
				st.Above = v
			}
			st.Effective = v
		}
	}
	return st
}

// EnableExport returns the User.cfg text with "set g_bExportRTTTextures 1"
// above the LAUNCHER OVERRIDES line: the last such line above the marker
// gets the value 1, or a line is inserted just above the marker (at the
// end when the file has no marker). Nothing below the marker changes, even
// when the only line is there. changed is false when the line above
// already says 1.
func EnableExport(text string) (string, bool) {
	lines := splitLines(text)
	eol := dominantEOL(text)
	marker, last := len(lines), -1
	for i, ln := range lines {
		if strings.Contains(strings.ToUpper(ln), Marker) {
			marker = i
			break
		}
		if _, ok := setValue(ln, ExportKey); ok {
			last = i
		}
	}
	if last >= 0 {
		ln := lines[last]
		if v, _ := setValue(ln, ExportKey); v == "1" {
			return text, false
		}
		body := strings.TrimRight(ln, "\r\n")
		end := ln[len(body):]
		comment := ""
		if i := strings.Index(body, "//"); i >= 0 {
			comment = " " + body[i:]
		}
		indent := body[:len(body)-len(strings.TrimLeft(body, " \t\uFEFF"))]
		lines[last] = indent + "set " + ExportKey + " 1" + comment + end
		return strings.Join(lines, ""), true
	}
	add := "set " + ExportKey + " 1 // Glass Forge: RTT displays" + eol
	if marker == len(lines) && marker > 0 && !strings.HasSuffix(lines[marker-1], "\n") {
		lines[marker-1] += eol
	}
	out := make([]string, 0, len(lines)+1)
	out = append(out, lines[:marker]...)
	out = append(out, add)
	out = append(out, lines[marker:]...)
	return strings.Join(out, ""), true
}

// DiffLine is one changed line: Op "-" (Line in the old text) or "+" (Line
// in the new text).
type DiffLine struct {
	Op   string `json:"op"`
	Line int    `json:"line"`
	Text string `json:"text"`
}

// Diff lists the lines removed and added between two texts (line endings
// count: a line whose ending changed is listed).
func Diff(old, new string) []DiffLine {
	a, b := splitLines(old), splitLines(new)
	p := 0
	for p < len(a) && p < len(b) && a[p] == b[p] {
		p++
	}
	ea, eb := len(a), len(b)
	for ea > p && eb > p && a[ea-1] == b[eb-1] {
		ea--
		eb--
	}
	x, y := a[p:ea], b[p:eb]
	out := []DiffLine{}
	trim := func(s string) string { return strings.TrimRight(s, "\r\n") }
	if len(x)*len(y) > 4_000_000 { // too big for the table: all out, all in
		for i, s := range x {
			out = append(out, DiffLine{"-", p + i + 1, trim(s)})
		}
		for i, s := range y {
			out = append(out, DiffLine{"+", p + i + 1, trim(s)})
		}
		return out
	}
	// LCS table from the end
	n, m := len(x), len(y)
	t := make([][]int, n+1)
	for i := range t {
		t[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if x[i] == y[j] {
				t[i][j] = t[i+1][j+1] + 1
			} else if t[i+1][j] >= t[i][j+1] {
				t[i][j] = t[i+1][j]
			} else {
				t[i][j] = t[i][j+1]
			}
		}
	}
	i, j := 0, 0
	for i < n || j < m {
		switch {
		case i < n && j < m && x[i] == y[j]:
			i++
			j++
		case j < m && (i == n || t[i][j+1] > t[i+1][j]):
			out = append(out, DiffLine{"+", p + j + 1, trim(y[j])})
			j++
		default:
			out = append(out, DiffLine{"-", p + i + 1, trim(x[i])})
			i++
		}
	}
	return out
}
