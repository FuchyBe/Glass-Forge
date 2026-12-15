package main

import (
	"net/http"

	"glassforge/internal/profile"
)

// Modules chosen on the home screen (kept in the profile). The page shows
// only those; turning off "virtual" stops the rules.
var knownModules = map[string]bool{"core": true, "axes": true, "freejoy": true, "virtual": true, "screens": true, "instruments": true, "outputs": true}

// suggestModules is what the home screen ticks for a profile that never
// chose: what this user already uses.
func suggestModules(p profile.Profile) []string {
	out := []string{"core", "axes", "screens"} // shown to everyone before alpha.9
	if len(p.FreeJoy) > 0 {
		out = append(out, "freejoy")
	}
	if p.Virtual != nil && len(p.Virtual.Rules) > 0 {
		out = append(out, "virtual")
	}
	return out
}

func (s *server) apiModules(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		var b struct {
			Modules []string `json:"modules"`
		}
		if err := readJSON(w, r, &b); err != nil {
			httpErr(w, err)
			return
		}
		list := []string{"core"} // never empty: an empty list would read as "not chosen yet"
		for _, m := range b.Modules {
			if knownModules[m] && !contains(list, m) {
				list = append(list, m)
			}
		}
		err := s.prof.Update(func(p *profile.Profile) bool {
			p.Modules = list
			if !contains(list, "virtual") && p.Virtual != nil {
				p.Virtual.Enabled = false
			}
			return true
		})
		if err != nil {
			httpErr(w, err)
			return
		}
		s.in.virt.apply(s.prof.Get())
		s.applyInstruments()
		s.applyOutputs()
		s.applyGlass()
	}
	p := s.prof.Get()
	writeJSON(w, map[string]any{"modules": p.Modules, "suggest": suggestModules(p)})
}
