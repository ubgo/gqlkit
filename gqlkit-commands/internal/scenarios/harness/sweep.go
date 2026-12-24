package harness

import (
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/vektah/gqlparser/v2/ast"
)

// Sweep types every flag of every command alone and beside each other flag, with
// a value nobody else has. The value must be in the request, the output must
// change as the flag says, or the run must be exit 2 with no change sent. It
// reads the program as a person's script would: from describe --json.
type Sweep struct {
	Schema *ast.Schema
	// Kinds are the generator's Scalars, for the made-up answers.
	Kinds map[string]string
	// RootFlags are the flags of the app's root that its Go reads.
	RootFlags []string
	// GoFormats are the names of formats written in Go.
	GoFormats []string
	// Run runs one command line against a server that answers with resolve.
	Run func(t *testing.T, resolve func(c *Call) any) func(args []string, stdin string) (Result, []Request)
	// Resolvers are tried in turn until a command runs.
	Resolvers []func(c *Call) any
	// Unswept are commands no made-up line runs, with the reason.
	Unswept map[string]string
	// Allowed are flags that may do nothing or be refused alone: "command
	// --flag" or "--flag", with the reason. The general ones are in allowed.
	Allowed map[string]string
	used    sync.Map
}

// allowed says when a flag may do nothing. Every entry is a rule of excuse.
var allowed = map[string]string{
	"yes":          "nothing is asked, and the app put --yes on every command (Everywhere) or the condition says no",
	"no-headers":   "the output is no table",
	"show-secrets": "nothing in the output is masked",
	"dry-run":      "the request is printed, not the answer, so what changes an answer has nothing to change; and the app's Go stops at the first lookup, before it may read a flag",
	"data":         "the made-up answer does not fit the format, which the run says (exit 12)",
	"jq":           "the expression of the sweep prints a text of its own, whatever the answer is",
	"go format":    "a format written in Go gets rows whose secrets are of a type that always prints the mask",
	"stdin":        "a required secret and an optional one both come from stdin; only a terminal can take both",
	"--all":        "--limit follows the pages itself, and a made-up position is past the last page",
	"silent":       "the app's Go printed nothing, so there is nothing to print otherwise",
	"table":        "a table shows the plain fields of a row, not the lists a handler echoes",
	"plain":        "a plain value reads alike in this format and in JSON",
	"page size":    "the paging cuts a page size to what --limit or Max leaves of it",
}

// sweepCommand is one command as describe tells it.
type sweepCommand struct {
	Name, Kind, Operation string
	Positional            []struct {
		Word, Flag, Arg, Type string
		Required, List        bool
	}
	Passthrough bool
	Flags       []sweepFlag
	Filled      []string
	RunnerFlags []string
	Confirm     *struct{ Asks string }
	Output      *struct {
		Formats                  []string
		Default, FormatFlag      string
		Terminal, FormatTerminal string
	}
	Paging *struct{ Style string }
}

type sweepFlag struct {
	Flag, Arg, Type, Kind          string
	Stdin                          string
	Required, Repeat, Secret, File bool
	RequiredWithoutTerminal        bool
	Choices                        []string
	Sends                          map[string]any
}

type sweepPage struct {
	RunnerFlags []struct{ Key, Flag string }
	Commands    []sweepCommand
	AppFlags    []struct{ Flag, Kind string }
}

// typed is one flag, or word, as the sweep types it.
type typed struct {
	// name is what a failure calls it, arg the argument it gives.
	name, arg string
	words     []string
	stdin     string
	// key is the runner's flag it is, "" for one of the command's or the app's.
	key  string
	sent any // what the argument must be in the request
	item bool
	// mark is a text that must be seen somewhere when there is no argument.
	mark string
	// flag is the flag that gives the same as this word.
	flag string
	// needs are what must stand beside it: a field its object requires.
	needs []typed
	// drops are flags of the base line that must go beside it, and lone says
	// that the JSON holds a field only so as not to be empty.
	drops []string
	lone  bool
}

// Test runs the sweep, one subtest per command.
func (s *Sweep) Test(t *testing.T) {
	t.Helper()
	if testing.Short() {
		t.Skip("the sweep types some hundred thousand lines")
	}
	r, _ := s.Run(t, s.Resolvers[0])([]string{"describe", "--json"}, "")
	var page sweepPage
	if err := json.Unmarshal([]byte(r.Stdout), &page); err != nil {
		t.Fatalf("describe --json: %v: %s", err, r.Stderr)
	}
	t.Cleanup(func() { // after the commands, which run beside each other
		for key := range s.Allowed {
			if _, used := s.used.Load(key); !used {
				t.Errorf("Allowed names %q, and nothing needs it", key)
			}
		}
	})
	files := t.TempDir()
	for i := range page.Commands {
		c := &page.Commands[i]
		t.Run(strings.ReplaceAll(c.Name, " ", "-"), func(t *testing.T) {
			t.Parallel()
			w := &sweeper{s: s, t: t, page: &page, c: c, files: filepath.Join(files, strings.ReplaceAll(c.Name, " ", "-")), seen: map[string]outcome{}}
			if err := os.MkdirAll(w.files, 0o700); err != nil {
				t.Fatal(err)
			}
			w.sweep()
		})
	}
	for name := range s.Unswept {
		if !slices.ContainsFunc(page.Commands, func(c sweepCommand) bool { return c.Name == name }) {
			t.Errorf("Unswept names %q, which is no command", name)
		}
	}
}

type outcome struct {
	r   Result
	log []Request
}

// sweeper sweeps one command.
type sweeper struct {
	s     *Sweep
	t     *testing.T
	page  *sweepPage
	c     *sweepCommand
	files string
	run   func(args []string, stdin string) (Result, []Request)
	marks int
	seen  map[string]outcome
	base  []typed
	asks  bool // a run without --yes asks
	bad   []string
}

func (w *sweeper) sweep() {
	flags := w.flags()
	w.base = w.required("", nil)
	reached := false
	var last outcome
	for _, resolve := range w.s.Resolvers {
		w.run, w.seen = w.s.Run(w.t, resolve), map[string]outcome{}
		w.base = w.repaired(typed{name: "", needs: w.base}, func(x typed) outcome { w.base = x.needs; return w.do(nil) }).needs
		if last = w.do(nil); last.r.Code == 0 || last.r.Code == 11 {
			reached = true
			break
		}
	}
	why, excused := w.s.Unswept[w.c.Name]
	if reached == excused {
		w.t.Errorf("exit %d, and Unswept says %q: %q: %s", last.r.Code, why, w.line(nil), last.r.Stderr)
	}
	if !reached {
		return
	}
	for i := range flags {
		flags[i] = w.repaired(flags[i], func(x typed) outcome { return w.do([]typed{x}) })
	}
	for i, a := range flags {
		if fault := w.judge(a, nil); fault != "" {
			w.fault(a, typed{}, fault)
		}
		for _, b := range flags[:i] {
			if a.name == b.name {
				continue
			}
			for _, x := range [][2]typed{{a, b}, {b, a}} {
				if fault := w.judge(x[0], []typed{x[1]}); fault != "" {
					w.fault(x[0], x[1], fault)
				}
			}
		}
	}
	for i, f := range w.bad {
		if i == 12 {
			w.t.Errorf("and %d more", len(w.bad)-i)
			break
		}
		w.t.Error(f)
	}
}

func (w *sweeper) fault(a, b typed, what string) {
	for _, key := range []string{w.c.Name + " " + a.name, a.name} {
		if _, ok := w.s.Allowed[key]; ok {
			w.s.used.Store(key, true)
			return
		}
	}
	beside := ""
	if b.name != "" {
		beside = " beside " + b.name
	}
	with := []typed{a}
	if b.name != "" {
		with = append(with, b)
	}
	w.bad = append(w.bad, fmt.Sprintf("%s%s: %s\n\t%q", a.name, beside, what, w.line(with)))
}

// line is the command line with some flags beside what the command needs.
func (w *sweeper) line(flags []typed) []string {
	flags = w.together(flags)
	line := strings.Fields(w.c.Name)
	var words, asked []string
	add := func(x typed) {
		if len(x.words) > 0 && !strings.HasPrefix(x.words[0], "-") {
			words = append(words, x.words...)
			return
		}
		line = append(line, x.words...)
	}
	// The words left would move up where a flag gives one of them.
	moved := slices.ContainsFunc(w.base, func(x typed) bool {
		return x.flag != "" && slices.ContainsFunc(flags, func(f typed) bool { return gives(f, x) })
	})
	for _, x := range w.base {
		if w.left(x, flags) {
			continue
		}
		if moved && x.flag != "" {
			x.words = append([]string{"--" + x.flag}, x.words...)
		}
		add(x)
	}
	for _, f := range flags {
		add(f)
	}
	for _, key := range []string{"yes", "force"} { // a risky command needs both
		typed := slices.ContainsFunc(flags, func(f typed) bool { return f.key == key })
		if name := w.runner(key); name != "" && !typed && (w.c.Confirm != nil || w.asks) {
			asked = append(asked, "--"+name)
		}
	}
	line = append(append(line, asked...), words...)
	if w.c.Passthrough {
		line = append(line, "--", "ls")
	}
	return line
}

// left is whether a part of the base line is left out beside some flags.
func (w *sweeper) left(x typed, flags []typed) bool {
	return slices.ContainsFunc(flags, func(f typed) bool { return gives(f, x) || slices.Contains(f.drops, x.name) })
}

// together is flags with what they need and no other gives.
func (w *sweeper) together(flags []typed) []typed {
	out := slices.Clone(flags)
	base := slices.DeleteFunc(slices.Clone(w.base), func(x typed) bool { return w.left(x, flags) })
	for _, f := range flags {
		for _, n := range f.needs {
			if !slices.ContainsFunc(slices.Concat(out, base), func(x typed) bool { return x.name == n.name || gives(x, n) }) {
				out = append(out, n)
			}
		}
	}
	return out
}

// gives is whether a flag gives what a part of the base line gives.
func gives(f, base typed) bool {
	return f.name != "" && f.name == base.name || f.arg != "" && (f.arg == base.arg || strings.HasPrefix(base.arg, f.arg+".") || base.lone && strings.HasPrefix(f.arg, base.arg+"."))
}

// runner is the name of one of the runner's flags on this command, or "".
func (w *sweeper) runner(key string) string {
	for _, f := range w.page.RunnerFlags {
		if f.Key != key {
			continue
		}
		for _, name := range []string{f.Flag, "cli-" + f.Flag} {
			if slices.Contains(w.c.RunnerFlags, name) {
				return name
			}
		}
	}
	return ""
}

func (w *sweeper) do(flags []typed) outcome {
	line, stdin := w.line(flags), ""
	flags = w.together(flags)
	for _, x := range w.base {
		if x.stdin != "" && !w.left(x, flags) {
			stdin = x.stdin
		}
	}
	for _, x := range flags {
		stdin = cmp.Or(x.stdin, stdin)
	}
	if stdin == "" {
		stdin = "swept-stdin\n" // for a handler that reads it
	}
	key := strings.Join(line, "\x00") + "\x00" + stdin
	if o, ok := w.seen[key]; ok {
		return o
	}
	r, log := w.run(line, stdin)
	w.seen[key] = outcome{r, log}
	return w.seen[key]
}
