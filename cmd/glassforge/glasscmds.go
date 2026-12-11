package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"glassforge/internal/keyassign"
	"glassforge/internal/learn"
	"glassforge/internal/profile"
)

// The commands of BMS Glass (decision of Fabian, 11/12/2026): Glass Forge is
// the only writer of key assignments; BMS Glass displays the CPD / Eagle PAD
// and sends the keystrokes it reads from the active .key. So Glass Forge reads
// the list of the callbacks BMS Glass sends (GET api/callbacks?aircraft=f16|f15,
// no pairing needed on the same PC) and puts a keyboard line for each of them
// in Glass Forge.key and its F-15C twin.

const glassReadTimeout = 3 * time.Second

var glassCbRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// glassAPIURL: <glass address>api/callbacks?aircraft=<ac>.
func glassAPIURL(glass, ac string) (string, error) {
	u, err := url.Parse(glass)
	if err != nil || u.Host == "" {
		return "", errors.New("the BMS Glass address is not valid")
	}
	u.RawQuery, u.Fragment = "", ""
	if !strings.HasSuffix(u.Path, "/") {
		u.Path += "/"
	}
	u.Path += "api/callbacks"
	u.RawQuery = "aircraft=" + ac
	return u.String(), nil
}

// fetchGlassList reads the commands of one aircraft: the union of bound,
// unbound and absent (every command BMS Glass may send).
func fetchGlassList(glass, ac string) ([]string, error) {
	target, err := glassAPIURL(glass, ac)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), glassReadTimeout)
	defer cancel()
	rq, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	rq.Header.Set("Accept", "application/json")
	resp, err := (&http.Client{}).Do(rq)
	if err != nil {
		return nil, fmt.Errorf("BMS Glass does not answer at %s (is it running, and is this the right address?)", glass)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		return nil, fmt.Errorf("BMS Glass at %s answers 401: pair this PC first (on the PC that runs BMS Glass, use the address http://localhost:8740/; from another PC, allow this PC in the BMS Glass admin page)", glass)
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("BMS Glass at %s answered HTTP %d (an older BMS Glass without the command list?)", glass, resp.StatusCode)
	}
	var r struct {
		Bound, Unbound, Absent []string
		Error                  string
	}
	if err := json.Unmarshal(body, &r); err != nil {
		return nil, fmt.Errorf("%s is not BMS Glass (its answer is not the command list)", glass)
	}
	var out []string
	seen := map[string]bool{}
	for _, l := range [][]string{r.Bound, r.Unbound, r.Absent} {
		for _, c := range l {
			if c = strings.TrimSpace(c); c != "" && !seen[c] && glassCbRe.MatchString(c) {
				seen[c] = true
				out = append(out, c)
			}
		}
	}
	if len(out) == 0 {
		if r.Error != "" {
			return nil, fmt.Errorf("BMS Glass could not read its key file: %s", r.Error)
		}
		return nil, fmt.Errorf("BMS Glass answered an empty %s command list", strings.ToUpper(ac))
	}
	return out, nil
}

func (s *server) glassURL() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.set.Glass.norm().URL
}

func glassCmdsView(g *profile.GlassCmds, addr string) map[string]any {
	v := map[string]any{"url": addr, "cmds": g}
	if g != nil {
		in16 := map[string]bool{}
		for _, c := range g.F16 {
			in16[c] = true
		}
		common := 0
		for _, c := range g.F15 {
			if in16[c] {
				common++
			}
		}
		v["f16"], v["f15"], v["common"] = len(g.F16), len(g.F15), common
	}
	return v
}

// apiGlassCmds: GET what is stored (the list of commands BMS Glass sends).
func (s *server) apiGlassCmds(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, glassCmdsView(s.prof.Get().GlassCmds, s.glassURL()))
}

// apiGlassCmdsRead: POST reads both lists from BMS Glass and stores them.
func (s *server) apiGlassCmdsRead(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST", http.StatusMethodNotAllowed)
		return
	}
	addr := s.glassURL()
	f16, err := fetchGlassList(addr, "f16")
	if err != nil {
		httpErr(w, err)
		return
	}
	f15, err := fetchGlassList(addr, "f15")
	if err != nil {
		httpErr(w, err)
		return
	}
	g := &profile.GlassCmds{F16: f16, F15: f15, From: addr, At: time.Now().UTC()}
	if err := s.prof.Update(func(p *profile.Profile) bool { p.GlassCmds = g; return true }); err != nil {
		httpErr(w, err)
		return
	}
	log.Printf("glass commands: %d CPD (F-16), %d Eagle PAD (F-15C) read from %s", len(f16), len(f15), addr)
	writeJSON(w, glassCmdsView(g, addr))
}

// glassLine is one line added for a command of BMS Glass.
type glassLine struct {
	Callback string `json:"callback"`
	Key      string `json:"key"`    // "Ctrl+Alt+Shift+F3"
	Action   string `json:"action"` // "append" | "replace" (an existing line with no key)
	Copied   bool   `json:"copied,omitempty"`
}

func glassLines(items []keyassign.Item) []glassLine {
	out := []glassLine{}
	for _, it := range items {
		out = append(out, glassLine{it.Callback, it.Key, it.Action, it.Copied})
	}
	return out
}

// lineDiff: the lines Edit changed or added (an edit never moves a line: a
// changed line is "-" then "+", the lines past the old end are "+").
func lineDiff(old, new string) []learn.DiffLine {
	split := func(s string) []string {
		s = strings.ReplaceAll(s, "\r\n", "\n")
		s = strings.TrimSuffix(s, "\n")
		if s == "" {
			return nil
		}
		return strings.Split(s, "\n")
	}
	o, n := split(old), split(new)
	var d []learn.DiffLine
	for i, l := range n {
		switch {
		case i >= len(o):
			d = append(d, learn.DiffLine{Op: "+", No: i + 1, Text: l})
		case o[i] != l:
			d = append(d, learn.DiffLine{Op: "-", No: i + 1, Text: o[i]}, learn.DiffLine{Op: "+", No: i + 1, Text: l})
		}
	}
	return d
}

func detectEOL(b []byte) string {
	s := string(b)
	crlf := strings.Count(s, "\r\n")
	if lf := strings.Count(s, "\n") - crlf; lf > crlf {
		return "\n"
	}
	return "\r\n"
}
