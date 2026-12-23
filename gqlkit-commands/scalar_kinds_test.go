package commands

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// scalarTakes are the JSON values that a scalar of each kind takes, out of
// scalarValues; "" is a scalar Config.Scalars does not name, whose values the
// server checks.
var (
	scalarValues = []string{`"x"`, `"5"`, `"true"`, `"2026-12-01"`, `5`, `1.5`, `true`, `{"a":[1]}`, `[{"a":1}]`}
	scalarTakes  = map[string][]string{
		commandspec.ArgString: {`"x"`, `"5"`, `"true"`, `"2026-12-01"`},
		commandspec.ArgInt:    {`"5"`, `5`},
		commandspec.ArgFloat:  {`"5"`, `5`, `1.5`},
		commandspec.ArgBool:   {`"true"`, `true`},
		commandspec.ArgTime:   {`"2026-12-01"`},
		commandspec.ArgDate:   {`"2026-12-01"`},
		commandspec.ArgJSON:   scalarValues,
		"":                    scalarValues,
	}
)

// TestAScalarOfAKindTakesNoOther (class guard, blind test 8, J53): a scalar
// given the kind ArgString was read as one with no kind, so a number or an
// object in its place went out. Every kind of commandspec.ScalarKinds, and
// none × every JSON value × every way JSON comes in, at the top and deep in
// an input object; describe says which scalars take any JSON.
func TestAScalarOfAKindTakesNoOther(t *testing.T) {
	matrix(t)
	t.Parallel()
	for _, kind := range append(slices.Clone(commandspec.ScalarKinds), "") {
		t.Run("kind "+kind, func(t *testing.T) {
			t.Parallel()
			takes, listed := scalarTakes[kind]
			if !listed {
				t.Fatalf("scalarTakes misses the kind %q", kind)
			}
			cfg := commandgen.Config{}
			if kind != "" {
				cfg.Scalars = map[string]string{"Sc": kind}
			}
			list := genListWith(t, `scalar Sc input In { v: Sc vs: [Sc] deep: In all: [In] } type Query { a: Int } type Mutation { put(v: Sc, in: In): Boolean }`, cfg, hook(func(m *commandgen.Model) error {
				m.App.Name = "acme"
				m.Add(runCommand(nil))
				return nil
			}))
			for _, value := range scalarValues {
				var data any
				_ = json.Unmarshal([]byte(value), &data)
				at := map[string]string{"a field": `{"v":X}`, "an item": `{"vs":[X]}`, "a deep field": `{"deep":{"v":X}}`, "a field of an item": `{"all":[{"deep":{"vs":[X]}}]}`}
				type way struct {
					vars  map[string]any
					stdin string
					args  []string
				}
				ways := map[string]way{
					"c.Call":      {vars: map[string]any{"v": data}},
					"--var":       {args: []string{"api", "graphql", "--query", "mutation($v: [Sc]) { put(v: $v) }", "--var", "v=[" + value + "]"}},
					"--var-stdin": {stdin: "[" + value + "]", args: []string{"api", "graphql", "--query", "mutation($v: [Sc]) { put(v: $v) }", "--var-stdin", "v"}},
				}
				for place, shape := range at {
					obj := strings.ReplaceAll(shape, "X", value)
					var in any
					_ = json.Unmarshal([]byte(obj), &in)
					ways["--in-json, "+place] = way{args: []string{"put", "--in-json", obj}}
					ways["--in-json -, "+place] = way{stdin: obj, args: []string{"put", "--in-json", "-"}}
					ways["c.Call, "+place] = way{vars: map[string]any{"in": in}}
					ways["--var, "+place] = way{args: []string{"api", "graphql", "--query", "mutation($v: In) { put(in: $v) }", "--var", "v=" + obj}}
				}
				for name, w := range ways {
					e := newEnv(t, list)
					e.fake.on("put", "true")
					e.setup = func(a *App) {
						a.Handle("run", func(c *Ctx) error { _, err := c.Call("put", w.vars); return err })
					}
					if w.args == nil {
						w.args = []string{"run"}
					}
					r := e.run(w.stdin, w.args...)
					sent := len(e.fake.requests()) > 0
					if want := slices.Contains(takes, value); want != (r.code == 0 && sent) || !want && (r.code != commandspec.ExitUsage || sent) {
						t.Errorf("%s by %s: exit %d, sent %v, want it taken %v: %s", value, name, r.code, sent, want, r.stderr)
					}
				}
			}
			says := map[bool]string{true: "any JSON", false: kind}[kind == ""]
			if r := describeRun(t, list, "put"); !strings.Contains(r.stdout, `"v":"Sc (`+says+`)"`) {
				t.Errorf("describe says of the field: %s%s", r.stdout, r.stderr)
			}
		})
	}
}

// describeRun is what describe says of a command, in JSON, in an app whose
// "run" command has a handler.
func describeRun(t *testing.T, list []byte, name string) result {
	e := newEnv(t, list)
	e.setup = func(a *App) { a.Handle("run", func(*Ctx) error { return nil }) }
	return e.run("", "describe", name, "--json")
}
