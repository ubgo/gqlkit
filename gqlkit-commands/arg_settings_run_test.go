package commands

import (
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// runSettings are the settings that say how an argument is given or what
// it sends, each with a value that makes sense alone.
var runSettings = []struct {
	name string
	set  func(a *commandspec.Arg)
}{
	{"Secret", func(a *commandspec.Arg) { a.Secret = true }},
	{"File", func(a *commandspec.Arg) { a.File = true }},
	{"Bool", func(a *commandspec.Arg) { a.Bool = &commandspec.BoolMap{True: "A", False: "B"} }},
	{"Invert", func(a *commandspec.Arg) { a.Invert = &commandspec.Invert{} }},
	{"Choices", func(a *commandspec.Arg) { a.Choices = []string{"A", "B"} }},
	{"Variadic", func(a *commandspec.Arg) { a.Positional, a.Variadic = 1, true }},
	{"Positional", func(a *commandspec.Arg) { a.Positional = 1 }},
	{"Default", func(a *commandspec.Arg) {
		a.Default = "A"
		if a.List {
			a.Default = []any{"A"}
		}
	}},
}

// TestEverySettingTakenWorks (blind test 8, J34): what generation takes, a
// run can use: every setting of an argument alone and with every other ×
// every type, single, listed and in a list of lists, either fails
// generation or its flag answers each way of giving it with a request or
// a usage error, never with "the app's code panicked". Bool and Invert on
// a list were taken, and every use of the switch panicked. The generator's
// table of pairs looked at what is refused, never at a run, and had no
// list of a custom scalar.
func TestEverySettingTakenWorks(t *testing.T) {
	t.Parallel()
	matrix(t)
	const types = "enum E { A B } scalar X scalar J scalar T scalar N input O { a: Int }\n"
	for _, typ := range []string{"String", "ID", "Int", "Float", "Boolean", "E", "X", "J", "T", "N", "O"} {
		for _, shape := range []string{"%", "[%!]", "[[%!]!]"} {
			full := strings.Replace(shape, "%", typ, 1)
			t.Run(full, func(t *testing.T) {
				t.Parallel()
				taken := 0
				for i := range runSettings {
					for j := i; j < len(runSettings); j++ {
						label := runSettings[i].name + " " + runSettings[j].name
						list, err := settingsList(t, types+"type Query { q(v: "+full+"): String }", func(a *commandspec.Arg) {
							runSettings[i].set(a)
							if j != i {
								runSettings[j].set(a)
							}
						})
						if err != nil {
							continue
						}
						taken++
						e := newEnv(t, list)
						for _, args := range [][]string{{"--v"}, {"--v=true"}, {"--v=false"}, {"--v", "A"}, {"--v", "5"}, {"--v", `["A"]`}, {"--v-json", `{"a":1}`}, {"--v-stdin"}, {"--v-json-stdin"}, {"A"}, {"true"}, {}, {"--help"}} {
							r := e.run("A", append(append([]string{"q"}, args...), "--dry-run")...)
							if strings.Contains(r.stderr, "panicked") || r.code == commandspec.ExitAPIError {
								t.Errorf("%s: generation takes it, and %v is exit %d: %s", label, args, r.code, r.stderr)
							}
						}
					}
				}
				if taken == 0 {
					t.Error("generation takes no setting on this type")
				}
			})
		}
	}
}

// settingsList generates a list whose argument v a hook changed.
func settingsList(t *testing.T, sdl string, set func(a *commandspec.Arg)) ([]byte, error) {
	t.Helper()
	res, err := buildWith(t, sdl, commandgen.Config{
		Scalars: map[string]string{"J": commandspec.ArgJSON, "T": commandspec.ArgTime, "N": commandspec.ArgInt},
	}, commandgen.Hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		c := m.Field("q")
		a := c.Arg("v")
		if a == nil {
			a = c.Whole("v")
		}
		set(a)
		return nil
	}))
	if err != nil {
		return nil, err
	}
	return listJSON(t, res.Model.List), nil
}
