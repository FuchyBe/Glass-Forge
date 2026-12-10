package kbd

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// SIOC keystroke codes (OpenCockpits IOCards, Lo_IOCP). Lo_IOCP sends a
// keystroke whenever variable 0999 changes. The value is a DirectInput scan
// code in the low byte plus flags.
const (
	siocSendVar = 999

	siocAlt        = 256
	siocCtrl       = 512
	siocCtrlRight  = 1024
	siocAltRight   = 2048
	siocShift      = 32768
	siocShiftRight = 65536
	siocPush       = 131072 // "push key" repeat flag, not part of the key

	siocKnownFlags = siocAlt | siocCtrl | siocCtrlRight | siocAltRight | siocShift | siocShiftRight | siocPush
)

// SIOCInput is one IOCARD_SW input of a SIOC script.
type SIOCInput struct {
	Device  int // device index when the script gives one, else 0
	Input   int // input number on the card (the "Input n" of the Var line)
	Var     int // variable number (0601 -> 601)
	Comment string
	Events  []SIOCEvent
}

// SIOCEvent is what the script does for one state of an input.
type SIOCEvent struct {
	State  int // value of the input variable the block reacts to (1 on, 0 off); -1 when the assignment is not conditional
	Code   int // value assigned
	Target int // variable assigned (999 is the one Lo_IOCP sends)
	Key    Key // decoded Code (filled whenever the scan code is known, even with a Problem)
	OK     bool
	// OK is true when Key is decoded and Lo_IOCP will really send it.
	Problem string // why the event does not work, "" when fine
}

// DecodeSIOC decodes a Lo_IOCP keystroke code. unknownFlags holds the flag bits
// that are not understood (0 when all are known). The boolean is false when
// the low byte is not a known scan code.
func DecodeSIOC(code int) (k Key, unknownFlags int, ok bool) {
	if code < 0 {
		return Key{}, 0, false
	}
	k.Scan = uint16(code & 0xFF)
	if code&(siocAlt|siocAltRight) != 0 {
		k.Mods |= ModAlt
	}
	if code&(siocCtrl|siocCtrlRight) != 0 {
		k.Mods |= ModCtrl
	}
	if code&(siocShift|siocShiftRight) != 0 {
		k.Mods |= ModShift
	}
	unknownFlags = code &^ 0xFF &^ siocKnownFlags
	ok = k.Scan != 0 && dikNames[k.Scan] != ""
	return k, unknownFlags, ok
}

var (
	siocVarRe    = regexp.MustCompile(`(?i)^\s*Var\s+(\d+)\s*,\s*Link\s+IOCARD_SW\b(.*)$`)
	siocAnyVarRe = regexp.MustCompile(`(?i)^\s*Var\s`)
	siocInputRe  = regexp.MustCompile(`(?i)\bInput\s+(\d+)`)
	siocDevRe    = regexp.MustCompile(`(?i)\bDevice\s+(\d+)`)
	siocTokRe    = regexp.MustCompile(`(?i)\{|\}|[A-Za-z_]\w*|-?\d+|<>|<=|>=|=|<|>|\S`)
)

// ParseSIOC reads the IOCARD_SW inputs of a SIOC script (the .txt that
// SIOC compiles to .ssi). Anything it does not know is skipped.
func ParseSIOC(text string) []SIOCInput {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	var out []SIOCInput
	for i := 0; i < len(lines); i++ {
		code, comment := splitComment(lines[i])
		m := siocVarRe.FindStringSubmatch(code)
		if m == nil {
			continue
		}
		in := SIOCInput{Comment: comment}
		in.Var, _ = strconv.Atoi(m[1])
		im := siocInputRe.FindStringSubmatch(m[2])
		if im == nil {
			continue
		}
		in.Input, _ = strconv.Atoi(im[1])
		if dm := siocDevRe.FindStringSubmatch(m[2]); dm != nil {
			in.Device, _ = strconv.Atoi(dm[1])
		}
		// Collect the block that follows (possibly starting on the Var line).
		var blk strings.Builder
		depth, opened := 0, false
		rest := m[2]
		j := i
		for {
			for _, r := range rest {
				switch r {
				case '{':
					depth++
					opened = true
				case '}':
					depth--
				}
			}
			blk.WriteString(rest)
			blk.WriteByte('\n')
			if opened && depth <= 0 {
				break
			}
			j++
			if j >= len(lines) {
				break
			}
			next, _ := splitComment(lines[j])
			if !opened && siocAnyVarRe.MatchString(next) {
				j-- // a block-less declaration: the next Var line is not ours
				break
			}
			rest = next
		}
		i = j
		in.Events = parseSIOCBlock(blk.String(), in.Var)
		out = append(out, in)
	}
	return out
}

func splitComment(line string) (code, comment string) {
	if i := strings.Index(line, "//"); i >= 0 {
		return line[:i], strings.TrimSpace(line[i+2:])
	}
	return line, ""
}

// parseSIOCBlock walks the statements of an input's block: IF Vn = k { ... }
// and Vn = value, nested.
func parseSIOCBlock(blk string, inVar int) []SIOCEvent {
	toks := siocTokRe.FindAllString(blk, -1)
	// Skip everything up to the first "{" (the Var line tail).
	p := 0
	for p < len(toks) && toks[p] != "{" {
		p++
	}
	var evs []SIOCEvent
	if p < len(toks) {
		w := &siocWalker{toks: toks, inVar: inVar}
		w.pos = p + 1
		w.stmts(-1, &evs)
	}
	return evs
}

type siocWalker struct {
	toks  []string
	pos   int
	inVar int
}

// stmts reads statements until the matching "}". state is the value of the
// input variable of the closest enclosing IF on that variable (-1 none).
func (w *siocWalker) stmts(state int, evs *[]SIOCEvent) {
	for w.pos < len(w.toks) {
		t := w.toks[w.pos]
		switch {
		case t == "}":
			w.pos++
			return
		case t == "{":
			w.pos++
			w.stmts(state, evs) // stray block
		case strings.EqualFold(t, "IF"):
			w.pos++
			v, op, val, ok := w.cond()
			if !ok {
				w.skipBlock()
				continue
			}
			if w.pos >= len(w.toks) || w.toks[w.pos] != "{" {
				continue
			}
			w.pos++
			st := state
			if v == w.inVar {
				st = val
				if op != "=" {
					*evs = append(*evs, SIOCEvent{State: val, Problem: fmt.Sprintf("condition V%04d %s %d is not an equality: state not decoded", v, op, val)})
					w.skipBlock0()
					continue
				}
			}
			before := len(*evs)
			w.stmts(st, evs)
			if len(*evs) == before && v == siocSendVar && op == "=" {
				*evs = append(*evs, siocEvent(state, val, siocSendVar, "compares V0999 = "+strconv.Itoa(val)+" instead of assigning it: sends nothing"))
			}
		case isVar(t):
			// assignment: Vn = number
			if w.pos+2 < len(w.toks) && w.toks[w.pos+1] == "=" {
				tgt := varNum(t)
				valTok := w.toks[w.pos+2]
				w.pos += 3
				if n, err := strconv.Atoi(valTok); err == nil {
					*evs = append(*evs, siocEvent(state, n, tgt, ""))
				} else {
					*evs = append(*evs, SIOCEvent{State: state, Target: tgt, Problem: "value " + valTok + " is not a plain number: not decoded"})
				}
				continue
			}
			w.pos++
		default:
			w.pos++
		}
	}
}

func (w *siocWalker) cond() (v int, op string, val int, ok bool) {
	if w.pos+2 >= len(w.toks) || !isVar(w.toks[w.pos]) {
		return
	}
	v = varNum(w.toks[w.pos])
	op = w.toks[w.pos+1]
	n, err := strconv.Atoi(w.toks[w.pos+2])
	if err != nil {
		return
	}
	w.pos += 3
	return v, op, n, true
}

// skipBlock skips to the end of the next {...} block (or one token).
func (w *siocWalker) skipBlock() {
	for w.pos < len(w.toks) && w.toks[w.pos] != "{" && w.toks[w.pos] != "}" {
		w.pos++
	}
	if w.pos < len(w.toks) && w.toks[w.pos] == "{" {
		w.pos++
		w.skipBlock0()
	}
}

// skipBlock0 skips up to and including the "}" matching an already opened "{".
func (w *siocWalker) skipBlock0() {
	d := 1
	for w.pos < len(w.toks) && d > 0 {
		switch w.toks[w.pos] {
		case "{":
			d++
		case "}":
			d--
		}
		w.pos++
	}
}

func isVar(t string) bool {
	return len(t) > 1 && (t[0] == 'V' || t[0] == 'v') && strings.Trim(t[1:], "0123456789") == ""
}

func varNum(t string) int { n, _ := strconv.Atoi(t[1:]); return n }

// siocEvent builds an event for an assignment and decodes it.
func siocEvent(state, code, target int, problem string) SIOCEvent {
	e := SIOCEvent{State: state, Code: code, Target: target, Problem: problem}
	k, unk, ok := DecodeSIOC(code)
	if ok {
		e.Key = k
	}
	if e.Problem == "" {
		switch {
		case target != siocSendVar:
			e.Problem = fmt.Sprintf("sets V%04d, not V0999: Lo_IOCP never sends it", target)
		case code <= 0:
			e.Problem = fmt.Sprintf("code %d sends no key", code)
		case code&0xFF == 0:
			e.Problem = fmt.Sprintf("code %d has no key (scan code 0)", code)
		case !ok:
			e.Problem = fmt.Sprintf("code %d: scan code 0x%02X is not a DirectInput key", code, code&0xFF)
		case unk != 0:
			e.Problem = fmt.Sprintf("code %d: unknown flag bits %d", code, unk)
		}
	}
	e.OK = e.Problem == "" && ok
	return e
}
