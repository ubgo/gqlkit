package commands

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestAShortFlagReadsAsItsLongForm (class guard, blind test 8, J65): -u=
// sent the text "=", for pflag reads the sign as the value where nothing
// follows it. A flag of every kind × every spelling of the short form (a
// value after =, after a space, joined, empty, two signs, behind a switch in
// one word, before the command's name) × a generated, a wrapped and a custom
// command, a bare group and the runner's own flags: it does what the long
// form does, word for word.
func TestAShortFlagReadsAsItsLongForm(t *testing.T) {
	matrix(t)
	t.Parallel()
	kinds := map[string]string{"t": "String", "i": "Int", "d": "ID", "e": "Color", "l": "[String!]", "c": "[Color!]", "j": "JSON", "w": "Time", "b": "Boolean", "m": "String"}
	args := ""
	for name, typ := range kinds {
		args += name + "v: " + typ + " "
	}
	flags := map[string]*commandspec.CustomFlag{}
	for short, kind := range map[string]string{"t": "string", "i": "int", "l": "strings", "b": "bool"} {
		flags[short+"v"] = &commandspec.CustomFlag{Type: kind, Short: short}
	}
	list := genListWith(t, `enum Color { RED BLUE } scalar JSON scalar Time type Query { plain(`+args+`x: Boolean): Int wrapped(`+args+`x: Boolean): Int }`,
		commandgen.Config{Scalars: map[string]string{"Time": commandspec.ArgTime, "JSON": commandspec.ArgJSON}},
		hook(func(m *commandgen.Model) error {
			m.App.Name, m.ListVerb = "acme", "plain"
			m.Field("plain").Name, m.Field("wrapped").Name = "it plain", "it wrapped"
			m.Add(runCommand(flags))
			for _, c := range []*commandspec.Command{m.Field("plain"), m.Field("wrapped")} {
				for name := range kinds {
					c.Arg(name + "v").Short = name
				}
				c.Arg("mv").Bool = &commandspec.BoolMap{Flag: "mv", True: "yes", False: "no"}
				c.Arg("x").Short = "x"
			}
			m.Field("wrapped").Custom = &commandspec.CustomSpec{Mode: commandspec.ModeWrap}
			return nil
		}))
	run := func(args []string) string {
		e := newEnv(t, list)
		e.fake.on("plain", "1")
		e.fake.on("wrapped", "1")
		e.setup = func(a *App) {
			a.Handle("run", func(c *Ctx) error {
				out := map[string]any{}
				for name, f := range flags {
					out[name] = []any{c.Flags.String(name), c.Flags.Strings(name), f.Type}
				}
				return c.Print(out)
			})
			a.Wrap("it wrapped", func(_ *Ctx, next func() (*Result, error)) (*Result, error) { return next() })
		}
		r := e.run("", args...)
		sent := []string{}
		for _, q := range e.fake.requests() {
			b, _ := json.Marshal(q.Variables)
			sent = append(sent, string(b))
		}
		return fmt.Sprintf("exit %d %s%s%v", r.code, r.stdout, ages.ReplaceAllString(r.stderr, ""), sent)
	}
	for _, cmd := range [][]string{{"it", "plain"}, {"it", "wrapped"}, {"it"}, {"run"}} {
		for name := range kinds {
			if cmd[0] == "run" && flags[name+"v"] == nil {
				continue
			}
			long, is := "--"+name+"v", name == "b" || name == "m"
			with := func(words ...string) []string { return append(append([]string{}, cmd...), words...) }
			for _, value := range []string{"", "5", "red", "=", "=x", "a=", " ", "true"} {
				want := run(with(long + "=" + value))
				same := [][]string{with("-" + name + "=" + value), append([]string{"-" + name + "=" + value}, cmd...)}
				if !is && value != "" {
					same = append(same, with("-"+name, value))
					if value[0] != '=' {
						same = append(same, with("-"+name+value))
					}
				}
				for _, args := range same {
					if got := run(args); got != want {
						t.Errorf("%q: %s\nthe long form: %s", args, got, want)
					}
				}
				if cmd[0] != "run" {
					if got, want := run(with("-x"+name+"="+value)), run(with("-x", long+"="+value)); got != want {
						t.Errorf("%q behind a switch, %q: %s\nthe long form: %s", name, value, got, want)
					}
				}
			}
		}
		for _, value := range []string{"", "json", "nope"} {
			if got, want := run(append(append([]string{}, cmd...), "-o="+value)), run(append(append([]string{}, cmd...), "--output="+value)); got != want {
				t.Errorf("%q -o=%s: %s\nthe long form: %s", cmd, value, got, want)
			}
		}
	}
	// After "--", and as another flag's value, it is a word.
	if got := run([]string{"it", "plain", "-t", "-t="}); !strings.Contains(got, `"tv":"-t="`) {
		t.Errorf("-t -t=: %s", got)
	}
}

// ages are the times of an error's words that a clock moves.
var ages = regexp.MustCompile(`\d{4}-\d\d-\d\dT[^"]*`)
