package harness

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var (
	// loopback is the refused address in an error.
	loopback = regexp.MustCompile(`127\.0\.0\.1:\d+`)
	// brokenAt is where broken JSON broke, which Go versions say one byte
	// apart, or not at all.
	brokenAt = regexp.MustCompile(`is not JSON \((broken at byte \d+, )?text not shown\)`)
	// jsonFault is what encoding/json says of a text that is no JSON, which Go
	// versions word in their own way.
	jsonFault = regexp.MustCompile(`((?:is not|is no|are no) JSON: )(?:[^"\\\n]|\\.)+`)
	// controls keeps a transcript readable in a terminal.
	controls = strings.NewReplacer("\x1b", `\x1b`, "\r", `\r`)
)

// sameOnEveryGo puts one text in place of what the Go version's encoding/json
// says. The runner's own words after "is not JSON:" stay.
func sameOnEveryGo(s string) string {
	return jsonFault.ReplaceAllStringFunc(s, func(found string) string {
		if strings.HasSuffix(found, ": there is more after the JSON value") {
			return found
		}
		return jsonFault.ReplaceAllString(found, "${1}«why»")
	})
}

// transcript is what the steps did, as text.
type transcript struct {
	strings.Builder
	sc *Scenario
	// url is the server's address, which changes with every run.
	url string
}

func (t *transcript) f(format string, a ...any) { _, _ = fmt.Fprintf(t, format, a...) }

// clean replaces what differs between runs and what a transcript must not
// hold: addresses, folders and secrets, each by its name.
func (t *transcript) clean(s, work string) string {
	s = strings.ReplaceAll(s, t.url, "«server»")
	s = strings.ReplaceAll(s, work, "«tmp»")
	s = loopback.ReplaceAllString(s, "«closed»")
	s = brokenAt.ReplaceAllString(s, "is not JSON (broken at «byte», text not shown)")
	for _, m := range []map[string]string{t.sc.InSecrets, t.sc.OutSecrets} {
		for _, name := range slices.Sorted(maps.Keys(m)) {
			s = strings.ReplaceAll(s, m[name], "«"+name+"»")
		}
	}
	if t.sc.Token != "" {
		s = strings.ReplaceAll(s, t.sc.Token, "«token»")
	}
	return s
}

// head writes a step's note, line and surroundings.
func (t *transcript) head(st Step) {
	t.f("## %s\n$ %s %s\n", st.note, t.sc.App, shorten(controls.Replace(st.line)))
	for _, x := range [][2]string{{"tty", st.tty}, {"server mode", st.mode}, {"host", st.host}} {
		if x[1] != "" {
			t.f("%s: %s\n", x[0], x[1])
		}
	}
	if st.stdin != "" {
		t.f("stdin: %s\n", shorten(strconv.Quote(st.stdin)))
	}
	if st.onTerminal {
		t.f("on a real terminal, typed: %s\n", strconv.Quote(st.keys))
	}
	for _, k := range slices.Sorted(maps.Keys(st.envs)) {
		t.f("env: %s=%s\n", k, st.envs[k])
	}
	if st.closedAfter > 0 {
		t.f("stdout closes after %d bytes\n", st.closedAfter)
	}
	if st.fullAfter > 0 {
		t.f("stdout is full after %d bytes\n", st.fullAfter)
	}
	for _, a := range st.answers {
		t.f("server answers: %s\n", shorten(a))
	}
	if st.shaped {
		t.f("with %d other shapes of the secrets: the same exit, no secret\n", len(t.sc.Shapes))
	}
}

// step writes one step and what it did.
func (t *transcript) step(st Step, r Result, log []Request, work string) {
	t.head(st)
	switch r.Code {
	case NotMounted:
		t.f("exit: (mount refused)\n")
	case Panicked:
		t.f("exit: (panic)\n")
	default:
		t.f("exit: %d\n", r.Code)
	}
	if r.Stdout != "" {
		t.f("stdout:\n%s", indent(shorten(t.clean(r.Stdout, work))))
	}
	if r.Stderr != "" {
		t.f("stderr:\n%s", indent(t.clean(r.Stderr, work)))
	}
	for i, l := range log {
		t.f("request %d: %s\n  variables: %s\n", i+1, t.clean(strings.Join(strings.Fields(l.Document), " "), work), shorten(t.clean(l.Vars, work)))
		if l.Refused != "" {
			t.f("  the schema refuses it: %s\n", t.clean(l.Refused, work))
		}
		if t.sc.Token != "" && l.Auth != "Bearer "+t.sc.Token {
			t.f("  authorization: %s\n", t.clean(l.Auth, work))
		}
	}
	t.f("\n")
}

// variant writes one variant of a step, shorter than a step of its own.
func (t *transcript) variant(v Step, r Result, log []Request, work string) {
	name := strings.TrimSpace(v.line + " " + strings.TrimSpace(modeNote(v.mode)))
	if v.stdin != "" {
		name += " stdin " + strconv.Quote(v.stdin)
	}
	for _, a := range v.answers {
		name += "\n  server answers " + shorten(a)
	}
	t.f("+ %s\n  exit %d\n", name, r.Code)
	if r.Stdout != "" {
		t.f("%s", indent(shorten(t.clean(r.Stdout, work))))
	}
	if r.Stderr != "" {
		t.f("  stderr:\n%s", indent(shorten(t.clean(r.Stderr, work))))
	}
	for n, l := range log {
		t.f("  request %d variables: %s\n", n+1, shorten(t.clean(l.Vars, work)))
	}
}

// modeNote names a step's server mode in a failure.
func modeNote(mode string) string {
	if mode == "" {
		return ""
	}
	return " (server mode " + mode + ")"
}

// shorten cuts a text of megabytes.
func shorten(s string) string {
	const most = 60000
	if len(s) <= most {
		return s
	}
	return fmt.Sprintf("%s... (%d bytes)", s[:60], len(s))
}

// indent puts "  | " before every line, so blank lines and spaces at the end
// show, and marks a text without a last line break.
func indent(s string) string {
	if s == "" {
		return ""
	}
	end := " ⏎(no newline)\n"
	if strings.HasSuffix(s, "\n") {
		s, end = strings.TrimSuffix(s, "\n"), "\n"
	}
	return "  | " + strings.ReplaceAll(s, "\n", "\n  | ") + end
}
