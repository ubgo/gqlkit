package harness

import (
	"maps"
	"slices"
)

// Step is one command line. Ln makes one; its methods add to it.
type Step struct {
	// note names the finding, or what a "checked and right" line checks.
	note string
	// line is the command line after the app's name, split as a shell does.
	// «name» stands for the sentinel of that name, «tmp» for the run's
	// folder.
	line, stdin string
	// args is the line in words already (the sweep).
	args []string
	// tty is which streams are terminals: any of "in", "out", "err".
	tty  string
	envs map[string]string
	// mode is how the fake server misbehaves; host replaces its address.
	mode, host string
	// answers are whole answers the server gives whatever is asked, one per
	// request, the last one again after that.
	answers []string
	files   map[string]string
	// revealed lets the server's secrets print on stdout, echoed the given
	// ones, and inDocument lets a given one travel in the document.
	revealed, echoed, inDocument bool
	// closedAfter closes stdout after so many bytes, fullAfter fails it as a
	// full disk does.
	closedAfter, fullAfter int
	// onTerminal runs the line on a real terminal and types keys.
	onTerminal bool
	keys       string
	// likeDry compares the request with the line's dry run.
	likeDry bool
	// over runs the line once per variant, shaped once per shape too.
	over   []Step
	shaped bool
	// mount, when set, is another generated list than the scenario's.
	mount   Mount
	expects []Expect
}

// Ln is a step: a finding's name or what the line checks, and the line.
func Ln(note, line string) Step { return Step{note: note, line: line} }

// V is a variant of a step: words put after its line.
func V(words string) Step { return Step{line: words} }

// Each runs the line once per variant.
func (s Step) Each(variants ...Step) Step { s.over = variants; return s }

// Also adds variants to those of Each.
func (s Step) Also(variants ...Step) Step {
	s.over = append(slices.Clip(s.over), variants...)
	return s
}

// EachShape runs the line once per shape of the secrets too.
func (s Step) EachShape() Step { s.shaped = true; return s }

// Input sets stdin.
func (s Step) Input(stdin string) Step { s.stdin = stdin; return s }

// Term sets which streams are terminals, as "in,out,err".
func (s Step) Term(tty string) Step { s.tty = tty; return s }

// Types runs the line on a real terminal and types keys once it asks.
func (s Step) Types(keys string) Step { s.onTerminal, s.keys = true, keys; return s }

// Env sets an environment variable of the app.
func (s Step) Env(k, v string) Step {
	s.envs = with(s.envs, k, v)
	return s
}

// With switches an environment variable of the app on (=1).
func (s Step) With(k string) Step { return s.Env(k, "1") }

// Mode sets how the fake server misbehaves.
func (s Step) Mode(m string) Step { s.mode = m; return s }

// Host sets the server's address. ADDR in it is an address nothing listens
// on, USERINFO(name,word) the URL's user part, written so that no step holds
// a URL with a password.
func (s Step) Host(u string) Step { s.host = u; return s }

// Answer sets the server's whole answers, one per request.
func (s Step) Answer(bodies ...string) Step { s.answers = bodies; return s }

// File writes a file into «tmp» before the run.
func (s Step) File(name, content string) Step {
	s.files = with(s.files, name, content)
	return s
}

// Reveal lets the server's secrets print, as --show-secrets does.
func (s Step) Reveal() Step { s.revealed = true; return s }

// Echoes lets given secrets print on stdout, as the answer's data.
func (s Step) Echoes() Step { s.echoed = true; return s }

// Literal lets a given secret travel in the document: the person wrote it
// there.
func (s Step) Literal() Step { s.inDocument = true; return s }

// CloseAfter closes stdout after n bytes, as head -1 does.
func (s Step) CloseAfter(n int) Step { s.closedAfter = n; return s }

// Full fails stdout after n bytes, as a full disk does.
func (s Step) Full(n int) Step { s.fullAfter = n; return s }

// AsDryRun compares the request with the line's dry run.
func (s Step) AsDryRun() Step { s.likeDry = true; return s }

// On runs the line against another generated list of the app.
func (s Step) On(m Mount) Step { s.mount = m; return s }

// variant is the step that runs one of its variants.
func (s Step) variant(v Step) Step {
	one := s
	one.over = nil
	if v.line != "" {
		one.line += " " + v.line
	}
	if v.stdin != "" {
		one.stdin = v.stdin
	}
	if v.mode != "" {
		one.mode = v.mode
	}
	if v.answers != nil {
		one.answers = v.answers
	}
	one.echoed = s.echoed || v.echoed
	one.likeDry = s.likeDry || v.likeDry
	one.expects = append(append([]Expect{}, s.expects...), v.expects...)
	return one
}

// with is a copy of m with one more entry: steps share their maps.
func with(m map[string]string, k, v string) map[string]string {
	out := maps.Clone(m)
	if out == nil {
		out = map[string]string{}
	}
	out[k] = v
	return out
}
