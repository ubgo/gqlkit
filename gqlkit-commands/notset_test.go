package commands

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// notSetWay is one way to give a value on the command line: how the error
// names it, the words that use it, what they pipe.
type notSetWay struct {
	name, stdin string
	words       []string
}

// TestAnErrorNamesEachWayToGiveAValue (blind test 8, J63): "pin is not set;
// give it with the app's settings", where --pin-stdin works. Every kind of
// argument a value or a lookup fills × what the value has (a flag, a
// fallback that finds nothing) × whether the app answers for values × an
// argument the schema needs or not. The error names a way exactly when that
// way, tried, gets the run through.
func TestAnErrorNamesEachWayToGiveAValue(t *testing.T) {
	matrix(t)
	kinds := map[string]struct {
		field, args, arg string
		secret           bool
		edit             func(a *commandspec.Arg)
		ways             []notSetWay
		quiet            []string // ways that work and that the app hides
	}{
		"an argument":              {field: "do", args: "pin: String", arg: "pin", ways: []notSetWay{{"--pin", "", []string{"--pin", "x"}}}},
		"an argument with no flag": {field: "do", args: "pin: String", arg: "pin", edit: func(a *commandspec.Arg) { a.Flag = "" }, ways: []notSetWay{{"--pin", "", []string{"--pin", "x"}}}},
		"a hidden flag":            {field: "do", args: "pin: String", arg: "pin", edit: func(a *commandspec.Arg) { a.HiddenFlag = true }, ways: []notSetWay{{"--pin", "", []string{"--pin", "x"}}}, quiet: []string{"--pin"}},
		"a word":                   {field: "do", args: "pin: String", arg: "pin", edit: func(a *commandspec.Arg) { a.Positional, a.Flag = 1, "" }, ways: []notSetWay{{"PIN", "", []string{"x"}}, {"--pin", "", []string{"--pin", "x"}}}},
		"a word or a flag":         {field: "do", args: "pin: String", arg: "pin", edit: func(a *commandspec.Arg) { a.Positional = 1 }, ways: []notSetWay{{"PIN", "", []string{"x"}}, {"--pin", "", []string{"--pin", "x"}}}},
		"a secret":                 {field: "do", args: "pin: String", arg: "pin", secret: true, ways: []notSetWay{{"--pin-stdin", "x\n", []string{"--pin-stdin"}}, {"--pin", "", []string{"--pin", "x"}}}},
		"a field":                  {field: "put", args: "input: In!", arg: "input.pin", ways: []notSetWay{{"--pin", "", []string{"--pin", "x"}}, {"--input-json", "", []string{"--input-json", `{"pin":"x"}`}}}},
		"a field with no flag":     {field: "put", args: "input: In!", arg: "input.pin", edit: func(a *commandspec.Arg) { a.Flag = "" }, ways: []notSetWay{{"--pin", "", []string{"--pin", "x"}}, {"--input-json", "", []string{"--input-json", `{"pin":"x"}`}}}},
		"a secret field":           {field: "put", args: "input: In!", arg: "input.pin", secret: true, ways: []notSetWay{{"--pin-stdin", "x\n", []string{"--pin-stdin"}}, {"--input-json (a file or stdin)", `{"pin":"x"}`, []string{"--input-json", "-"}}, {"--input-json", "", []string{"--input-json", `{"pin":"x"}`}}}},
	}
	sources := map[string]commandspec.ArgSource{"value": {Value: "val"}, "lookup": {Resolve: "find"}}
	for kind, k := range kinds {
		for source, src := range sources {
			for i := range 16 {
				flag, fallback, app, need := i&1 != 0, i&2 != 0, i&4 != 0, i&8 != 0
				if k.secret && (flag || source == "lookup") {
					continue // no flag may give a secret; a lookup reads as a value does
				}
				name := kind + ", " + source
				for on, s := range map[string]bool{", flag": flag, ", fallback": fallback, ", app": app, ", needed": need} {
					if s {
						name += on
					}
				}
				t.Run(name, func(t *testing.T) {
					t.Parallel()
					sdl := `input In { pin: String, note: String } type Query { nothing: String found(val: String!): String } type Mutation { do(pin: String): Int put(input: In!): Int }`
					if need {
						sdl = strings.ReplaceAll(sdl, "pin: String", "pin: String!")
					}
					list := genListWith(t, sdl, commandgen.Config{}, hook(func(m *commandgen.Model) error {
						m.App.Name = "acme"
						v := &commandspec.Value{Flag: commandspec.Ptr("")}
						if flag {
							v.Flag = commandspec.Ptr("val")
						}
						if fallback {
							v.Fallback = &commandspec.Fallback{Query: "query { nothing }", Pick: ".nothing"}
						}
						m.Values = map[string]*commandspec.Value{"val": v}
						m.Arguments = map[string]*commandspec.ListBinding{"find": {Resolve: &commandspec.Resolve{Uses: []string{"val"}, Query: "query($val: String!) { found(val: $val) }", Pick: ".found"}}}
						a := m.Field(k.field).Arg(k.arg)
						a.Source, a.Secret = &src, k.secret
						if k.edit != nil {
							k.edit(a)
						}
						return nil
					}))
					env := func() *env {
						e := newEnv(t, list)
						e.fake.on("nothing", "null")
						e.fake.on("found", `"p"`)
						e.fake.on("do", "1")
						e.fake.on("put", "1")
						if !app {
							e.setup = func(a *App) { a.opts.Value = nil }
						}
						return e
					}
					field := []string{k.field}
					r := env().run("", field...)
					if r.code == 0 {
						if need {
							t.Fatalf("ran with no %s", k.arg)
						}
						return
					}
					said := r.stderr
					if k.field == "put" && !need && strings.Contains(said, "input is required") {
						return // nothing asks for the field
					}
					if r.code != commandspec.ExitUsage || !strings.Contains(said, "val is not set") {
						t.Fatalf("exit %d %s", r.code, said)
					}
					ways := append(slices.Clone(k.ways), notSetWay{"--val", "", []string{"--val", "x"}})
					named := namedWays(said)
					for _, w := range ways {
						got := env().run(w.stdin, append(slices.Clone(field), w.words...)...)
						want := got.code == 0 && !slices.Contains(k.quiet, w.name)
						if named[w.name] != want {
							t.Errorf("%s: %s gets exit %d %s; the error says %s", w.name, w.words, got.code, got.stderr, said)
						}
						delete(named, w.name)
					}
					if named["the app's settings"] != app {
						t.Errorf("app %v: %s", app, said)
					}
					delete(named, "the app's settings")
					if len(named) > 0 || strings.Contains(said, " can give it") == strings.Contains(said, "; give ") {
						t.Errorf("%v is no way: %s", slices.Collect(maps.Keys(named)), said)
					}
				})
			}
		}
	}
}

// namedWays are the ways a "not set" error names.
func namedWays(said string) map[string]bool {
	said, _, _ = strings.Cut(said, `","exit"`)
	names := map[string]bool{}
	if _, with, ok := strings.Cut(said, "give it with "); ok {
		with, _, _ = strings.Cut(with, ", or give ")
		for part := range strings.SplitSeq(with, ", or ") {
			names[part] = true
		}
	}
	if itself, ok := strings.CutSuffix(said, " itself"); ok {
		for part := range strings.SplitSeq(itself[strings.LastIndex(itself, "give ")+len("give "):], " or ") {
			names[part] = true
		}
	}
	return names
}

// The rest of J63: a value between the argument and the one that is not set
// is a way only when nothing else needs that one; a flag that would leave a
// typed one with nothing to fill, or that Ctx.Call has not, is none.
func TestAnErrorNamesWhatMakesAValueNeedless(t *testing.T) {
	t.Parallel()
	const byTeam = "query($team: String!) { found(val: $team) }"
	list := func(uses []string, projectReadsTeam bool) []byte {
		return genListWith(t, `type Query { found(val: String!): String } type Mutation { do(pin: String!): Int }`, commandgen.Config{}, hook(func(m *commandgen.Model) error {
			m.App.Name = "acme"
			m.Values = map[string]*commandspec.Value{"team": {}, "ws": {Fallback: &commandspec.Fallback{Query: byTeam, Pick: ".found"}}, "project": {}}
			if projectReadsTeam {
				m.Values["project"].Fallback = m.Values["ws"].Fallback
			}
			pick := ".found"
			for _, u := range uses[1:] {
				pick += ` | select($` + u + ` != "")`
			}
			m.Arguments = map[string]*commandspec.ListBinding{"find": {Resolve: &commandspec.Resolve{Uses: uses, Query: "query($ws: String!) { found(val: $ws) }", Pick: pick}}}
			m.Field("do").Arg("pin").Source = &commandspec.ArgSource{Resolve: "find"}
			m.Add(&commandspec.Command{Name: "ask", Kind: commandspec.KindCustom, Summary: "Ask", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}})
			return nil
		}))
	}
	for name, c := range map[string]struct {
		list  []byte
		line  string
		named string
	}{
		"one between":             {list([]string{"ws"}, false), "do", "--team, the app's settings, --ws, --pin"},
		"two between":             {list([]string{"ws", "project"}, true), "do", "--team, the app's settings, --pin"},
		"needed itself too":       {list([]string{"ws", "team"}, false), "do", "--team, the app's settings, --pin"},
		"a typed flag to fill":    {list([]string{"ws", "project"}, false), "do --project p", "--team, the app's settings, --ws"},
		"a Ctx.Call has no flags": {list([]string{"ws"}, false), "ask", "the app's settings"},
	} {
		e := newEnv(t, c.list)
		e.fake.on("found", `"f"`)
		e.fake.on("do", "1")
		e.setup = func(a *App) {
			a.Handle("ask", func(c *Ctx) error { _, err := c.Call("do", nil); return err })
		}
		r := e.run("", strings.Fields(c.line)...)
		want := map[string]bool{}
		for part := range strings.SplitSeq(c.named, ", ") {
			want[part] = true
		}
		if got := namedWays(r.stderr); r.code != commandspec.ExitUsage || !maps.Equal(got, want) {
			t.Errorf("%s: exit %d names %v, want %v: %s", name, r.code, slices.Sorted(maps.Keys(got)), slices.Sorted(maps.Keys(want)), r.stderr)
		}
	}
}

// An argument a value fills, given itself, is that value for the call's
// lookups: a way to give it where a lookup lacks it, unless another argument
// it fills may differ. Each way named is tried, and each not named refused;
// next is what the run asks for once --other is given.
func TestAnErrorNamesTheArgumentAValueFills(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ args, named, next string }{
		{"pin: String!, other: String", "--team, the app's settings, --other, --pin", ""},
		{"pin: String!, other: String!", "--team, the app's settings, --other", ""},
		{"pin: String!, other: String, more: String", "--team, the app's settings, --pin", ""},
		{"pin: String!, other: String!, more: String!", "--team, the app's settings, --other", "--more"},
	} {
		list := genListWith(t, `type Query { found(val: String!): String } type Mutation { do(`+tc.args+`): Int }`, commandgen.Config{}, hook(func(m *commandgen.Model) error {
			m.App.Name = "acme"
			m.Values = map[string]*commandspec.Value{"team": {}}
			m.Arguments = map[string]*commandspec.ListBinding{"find": {Resolve: &commandspec.Resolve{Query: "query($team: String!) { found(val: $team) }", Pick: ".found"}}}
			m.Field("do").Arg("pin").Source = &commandspec.ArgSource{Resolve: "find"}
			for _, name := range []string{"other", "more"} {
				if a := m.Field("do").Arg(name); a != nil {
					a.Source = &commandspec.ArgSource{Value: "team"}
				}
			}
			return nil
		}))
		run := func(args ...string) result {
			e := newEnv(t, list)
			e.fake.on("found", `"f"`)
			e.fake.on("do", "1")
			return e.run("", append([]string{"do"}, args...)...)
		}
		said := run().stderr
		named := namedWays(said)
		if got := slices.Sorted(maps.Keys(named)); !slices.Equal(got, slices.Sorted(strings.SplitSeq(tc.named, ", "))) {
			t.Errorf("%s: names %v, want %s: %s", tc.args, got, tc.named, said)
		}
		for _, flag := range []string{"--team", "--other", "--more"} {
			if !strings.Contains(tc.args+" team:", " "+flag[2:]+":") {
				continue
			}
			if r := run(flag, "x"); named[flag] != (r.code == 0 || tc.next != "" && flag == "--other" && strings.Contains(r.stderr, tc.next)) {
				t.Errorf("%s: %s x: exit %d %s; the error says %s", tc.args, flag, r.code, r.stderr, said)
			}
		}
	}
}
