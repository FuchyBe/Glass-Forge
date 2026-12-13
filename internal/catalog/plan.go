package catalog

import "strings"

// How a control is learned (Plan.Kind).
const (
	Latching  = "latching"  // a switch or rotary: one position per detent
	Buttons   = "buttons"   // one button per position (rocker, encoder, keypad)
	MomentKey = "momentary" // one push button; Positions[1], if any, is sent on release
)

// Uses a layout can ask for (the "use" field of a switch).
const (
	UseToggle   = "toggle"   // a push button sends the family's toggle command
	UseSteps    = "steps"    // a rocker or an encoder sends Incr / Decr
	UseExplicit = "explicit" // a switch or rotary sends one command per position
)

// Plan is what is shown and learned for a family: the same positions for
// the cockpit page and for the learning session.
type Plan struct {
	Kind      string
	Positions []Position
	// Note explains why a layout's "use" or "positions" was not followed.
	Note string
}

// Plan decides the positions of f. use is a layout's "use" ("" = decide
// from the labels); order, when set, is the layout's explicit list of
// callbacks ("positions"), described by pos (a callback outside f may be
// listed). Rules without a layout hint:
//   - two explicit positions or more: a latching switch, except an ON/OFF
//     detent on a volume or brightness knob (COMM 1, HMCS), learned as its
//     Incr / Decr pair (Fabian, 06/12/2026: builders wire an encoder);
//   - else every command except toggles and cycles is a button of its own,
//     toggles and cycles kept only when nothing else exists; one command
//     left is a push button, with its "Release" command if the family has
//     one.
func (f *Family) Plan(use string, order []string, pos func(cb string) Position) Plan {
	if len(order) > 0 {
		return f.planOrder(use, order, pos, true)
	}
	switch use {
	case UseToggle:
		for _, p := range f.Positions {
			if p.Kind == Relative && IsToggle(p.Label) {
				return Plan{Kind: MomentKey, Positions: []Position{p}}
			}
		}
		return f.withNote(`use "toggle": the family has no Toggle or Cycle command`)
	case UseSteps:
		if up, dn := f.pair(false); up != nil && dn != nil {
			return Plan{Kind: Buttons, Positions: []Position{*up, *dn}}
		}
		return f.withNote(`use "steps": the family has no Incr / Decr pair`)
	case UseExplicit:
		if e := f.Explicit(); len(e) >= 2 {
			return Plan{Kind: Latching, Positions: e}
		}
		return f.withNote(`use "explicit": the family has fewer than two explicit positions`)
	case "":
	default:
		return f.withNote(`unknown use "` + use + `"`)
	}
	return f.defaultPlan()
}

func (f *Family) withNote(n string) Plan {
	p := f.defaultPlan()
	p.Note = n
	return p
}

// pair returns the Incr / Decr commands of f: the first relative command
// up and the first down. With strict, only when f has exactly one of each.
func (f *Family) pair(strict bool) (up, dn *Position) {
	nu, nd := 0, 0
	for i := range f.Positions {
		p := &f.Positions[i]
		if p.Kind != Relative || IsToggle(p.Label) {
			continue
		}
		switch Direction(p.Label) {
		case 1:
			if nu++; up == nil {
				up = p
			}
		case -1:
			if nd++; dn == nil {
				dn = p
			}
		}
	}
	if strict && (nu != 1 || nd != 1) {
		return nil, nil
	}
	return up, dn
}

func isOnOff(ps []Position) bool {
	for _, p := range ps {
		switch strings.ToLower(strings.TrimSpace(p.Label)) {
		case "on", "off", "power on", "power off":
		default:
			return false
		}
	}
	return len(ps) > 0
}

func continuous(p *Position) bool {
	return hasWord(words(p.Label), "volume", "brightness", "intensity", "gain", "brt")
}

func (f *Family) defaultPlan() Plan {
	e := f.Explicit()
	if up, dn := f.pair(true); up != nil && dn != nil && isOnOff(e) && (continuous(up) || continuous(dn)) {
		return Plan{Kind: Buttons, Positions: []Position{*up, *dn}}
	}
	if len(e) >= 2 {
		return Plan{Kind: Latching, Positions: e}
	}
	var press, toggles, rel []Position
	other := false
	for _, p := range f.Positions {
		switch {
		case p.Kind == Release:
			rel = append(rel, p)
		case p.Kind == Relative && IsToggle(p.Label):
			toggles = append(toggles, p)
		default:
			press = append(press, p)
			other = other || p.Kind != Explicit
		}
	}
	if len(press) == 0 || !other && len(press) == 1 && len(toggles) > 0 && len(rel) == 0 {
		// only toggles (and maybe one explicit position): keep them all
		press = append(press, toggles...)
	}
	switch {
	case len(press) > 1:
		return Plan{Kind: Buttons, Positions: press}
	case len(press) == 1:
		out := Plan{Kind: MomentKey, Positions: press}
		if len(rel) > 0 && rel[0].Callback != press[0].Callback {
			out.Positions = append(out.Positions, rel[0])
		}
		return out
	}
	if len(rel) > 0 {
		return Plan{Kind: MomentKey, Positions: rel[:1]}
	}
	return Plan{Kind: MomentKey}
}

// PlanCallbacks is the plan of a layout entry that lists callbacks instead
// of a family (commands of 3dButtons.dat): one callback is a push button,
// several are one button each (a keypad, a rocker), or a latching switch
// with use "explicit".
func PlanCallbacks(use string, cbs []string, pos func(cb string) Position) Plan {
	if len(cbs) == 0 {
		return Plan{Kind: MomentKey}
	}
	return (&Family{}).planOrder(use, cbs, pos, false)
}

// planOrder: the layout lists the callbacks. latchIfExplicit: with no
// "use", explicit positions make a latching switch.
func (f *Family) planOrder(use string, order []string, pos func(cb string) Position, latchIfExplicit bool) Plan {
	var ps []Position
	allExplicit := true
	for _, cb := range order {
		var p Position
		found := false
		for _, q := range f.Positions {
			if q.Callback == cb {
				p, found = q, true
				break
			}
		}
		if !found {
			if pos != nil {
				p = pos(cb)
			} else {
				p = Position{Label: cb, Callback: cb, Kind: Momentary}
			}
			p.Callback = cb
		}
		ps = append(ps, p)
		allExplicit = allExplicit && p.Kind == Explicit
	}
	switch {
	case len(ps) == 1:
		return Plan{Kind: MomentKey, Positions: ps}
	case len(ps) == 2 && ps[1].Kind == Release && use != UseExplicit:
		return Plan{Kind: MomentKey, Positions: ps}
	case use == UseExplicit || use == "" && allExplicit && latchIfExplicit:
		return Plan{Kind: Latching, Positions: ps}
	}
	return Plan{Kind: Buttons, Positions: ps}
}
