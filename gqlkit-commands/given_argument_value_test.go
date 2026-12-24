package commands

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// sameValueSDL takes what one value fills (ws), what a value whose fallback
// reads it fills (env) and what a lookup of both finds (projectId), as
// arguments and as fields of an input object.
const sameValueSDL = `
type P { id: ID! }
type K { ws: ID }
input In { ws: ID! env: ID! projectId: ID! note: String }
type Query {
  key: K
  envOf(ws: ID!): P
  proj(ws: ID!, slug: String!, env: ID!): P
  readFlat(ws: ID!, env: ID!, projectId: ID!): P
  readIn(in: In!): P
  readMove(fromWs: ID!, toWs: ID!, projectId: ID): P
}
type Mutation {
  makeFlat(ws: ID!, env: ID!, projectId: ID!): P
  makeIn(in: In!): P
  makeMove(fromWs: ID!, toWs: ID!, projectId: ID): P
}`

// givenEnv is an app over sameValueSDL whose server's answers name what they
// were asked with, and whose arguments keep a flag beside the value's; with
// the command run, or the one of a field in a custom mode.
func givenEnv(t *testing.T, custom, field string, edit func(m *commandgen.Model)) *env {
	t.Helper()
	list := genListWith(t, sameValueSDL, commandgen.Config{}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Values = map[string]*commandspec.Value{
			"ws":      {Flag: commandspec.Ptr("ws"), Fallback: &commandspec.Fallback{Query: "query { key { ws } }", Pick: ".key.ws"}},
			"env":     {Flag: commandspec.Ptr("env"), Fallback: &commandspec.Fallback{Query: "query($ws: ID!) { envOf(ws: $ws) { id } }", Pick: ".envOf.id"}},
			"project": {Flag: commandspec.Ptr("project"), Default: commandspec.Ptr("main")},
		}
		m.Arguments = map[string]*commandspec.ListBinding{"projectId": {Resolve: &commandspec.Resolve{
			Uses: []string{"ws", "project"}, Query: "query($ws: ID!, $project: String!, $env: ID!) { proj(ws: $ws, slug: $project, env: $env) { id } }", Pick: ".proj.id",
		}}}
		for _, c := range m.Commands {
			if !strings.HasPrefix(c.Field, "read") && !strings.HasPrefix(c.Field, "make") {
				continue
			}
			c.Values = []string{"ws", "env", "project"}
			for _, a := range c.Args {
				switch name := a.Name[strings.LastIndex(a.Name, ".")+1:]; name {
				case "ws", "fromWs", "toWs":
					a.Source, a.Flag = &commandspec.ArgSource{Value: "ws"}, commandspec.Kebab(name)+"-id"
				case "env":
					a.Source, a.Flag = &commandspec.ArgSource{Value: "env"}, "env-id"
				case "projectId":
					a.Source, a.Flag = &commandspec.ArgSource{Resolve: "projectId"}, "project-id"
				}
			}
			if custom != "" && c.Field == field {
				c.Custom = &commandspec.CustomSpec{Mode: custom}
			}
			if err := m.Rename(c.Field, c.Field); err != nil {
				return err
			}
		}
		if custom == "" && field == "run" {
			m.Add(runCommand(nil))
		}
		if edit != nil {
			edit(m)
		}
		return nil
	}))
	e := newEnv(t, list)
	text := func(r gqlReq, name string) string { return fmt.Sprint(r.Variables[name]) }
	answer := func(field string, value func(r gqlReq) string) {
		e.fake.handlers[field] = func(r gqlReq) (int, string, map[string]string) {
			return 200, `{"data":{"` + field + `":` + value(r) + `}}`, nil
		}
	}
	e.fake.on("key", `{"ws":"W1"}`)
	answer("envOf", func(r gqlReq) string { return `{"id":"E-` + text(r, "ws") + `"}` })
	answer("proj", func(r gqlReq) string {
		return `{"id":"P-` + text(r, "project") + "-" + text(r, "ws") + "-" + text(r, "env") + `"}`
	})
	for _, f := range []string{"readFlat", "readIn", "readMove", "makeFlat", "makeIn", "makeMove"} {
		e.fake.on(f, `{"id":"ok"}`)
	}
	return e
}

// lastSent are the variables of the run's request, and the fields the
// lookups before it asked for: of a dry run, what it says of both.
func lastSent(t *testing.T, e *env, r result, dry bool) (vars map[string]any, lookups []string) {
	t.Helper()
	if !dry {
		reqs := e.fake.requests()
		if len(reqs) == 0 {
			return nil, nil
		}
		for _, q := range reqs[:len(reqs)-1] {
			lookups = append(lookups, rootFieldRe.FindStringSubmatch(q.Query)[1])
		}
		return reqs[len(reqs)-1].Variables, lookups
	}
	var out struct {
		Lookups []struct {
			Document  string
			Variables map[string]any
		}
		Variables map[string]any
	}
	if err := json.Unmarshal([]byte(r.stdout), &out); err != nil {
		t.Fatalf("%v: %s", err, r.stdout)
	}
	for _, l := range out.Lookups {
		lookups = append(lookups, rootFieldRe.FindStringSubmatch(l.Document)[1]+sentJSON(l.Variables))
	}
	return out.Variables, lookups
}

// TestAGivenArgumentIsItsValue (blind test 8, J47): what a person or a
// handler gives for an argument that a value fills is that value for every
// lookup of the call, one inside another too: each way to give it × flat
// arguments or an object's fields × query or mutation × run or dry run. The
// value's own fallback is not sent.
func TestAGivenArgumentIsItsValue(t *testing.T) {
	t.Parallel()
	for _, shape := range []string{"Flat", "In"} {
		for _, kind := range []string{"read", "make"} {
			for _, way := range []string{"value flag", "app", "nothing", "own flag", "JSON", "call", "call of the replaced", "call within the run", "word"} {
				for _, dry := range []bool{false, true} {
					field := kind + shape
					at := fmt.Sprintf("%s, given by %s, dry run %v", field, way, dry)
					arg := map[bool]string{true: "in.ws", false: "ws"}[shape == "In"]
					if way == "JSON" && shape == "Flat" {
						continue
					}
					mode, on := "", ""
					switch {
					case strings.HasPrefix(way, "call of"):
						mode, on = commandspec.ModeReplace, field
					case strings.HasPrefix(way, "call"):
						on = "run"
					}
					e := givenEnv(t, mode, on, func(m *commandgen.Model) {
						if way == "word" {
							m.Field(field).Arg(arg).Positional = 1
						}
					})
					args, ws := []string{field}, "OTHER"
					give := map[string]any{arg: "OTHER"}
					switch way {
					case "value flag":
						args = append(args, "--ws", "OTHER")
					case "app":
						e.appValues["ws"] = "OTHER"
					case "nothing":
						ws = "W1"
					case "own flag":
						args = append(args, "--ws-id", "OTHER")
					case "word":
						args = append(args, "OTHER")
					case "JSON":
						args = append(args, "--in-json", `{"ws":"OTHER"}`)
					case "call", "call within the run":
						args = []string{"run"}
						e.setup = func(a *App) {
							a.Handle("run", func(c *Ctx) error {
								if way != "call" && !c.DryRun() {
									if v, _, err := c.Value("env"); err != nil || v != "E-W1" { // the run's own
										t.Errorf("%s: env %q, %v", at, v, err)
									}
								}
								_, err := c.Call(field, give)
								return err
							})
						}
					default:
						e.setup = func(a *App) {
							a.Handle(field, func(c *Ctx) error {
								_, err := c.Call(field, give)
								return err
							})
						}
					}
					if dry {
						args = append(args, "--dry-run")
					}
					r := e.run("", args...)
					if r.code != 0 {
						t.Errorf("%s: exit %d: %s", at, r.code, r.stderr)
						continue
					}
					want := map[string]any{"ws": ws, "env": "E-" + ws, "projectId": "P-main-" + ws + "-E-" + ws}
					lookups := []string{"envOf", "proj"}
					if dry {
						want["env"], want["projectId"] = "$fallback:env", "$resolved:projectId"
						lookups = []string{`envOf{"ws":"` + ws + `"}`, `proj{"env":"$fallback:env","project":"main","ws":"` + ws + `"}`}
					}
					if ws == "W1" {
						lookups = slices.Insert(lookups, 0, "key")
						if dry {
							want["ws"], lookups[0] = "$fallback:ws", "key{}"
							lookups[1] = strings.Replace(lookups[1], "W1", "$fallback:ws", 1)
							lookups[2] = strings.Replace(lookups[2], "W1", "$fallback:ws", 1)
						}
					}
					vars, asked := lastSent(t, e, r, dry)
					if shape == "In" {
						want = map[string]any{"in": want}
					}
					if a, b := sentJSON(vars), sentJSON(want); a != b {
						t.Errorf("%s: sent %s, want %s", at, a, b)
					}
					// The run of a replaced command looked its own up first.
					if n := len(asked) - len(lookups); n > 0 && strings.HasPrefix(way, "call ") {
						asked = asked[n:]
					}
					if !slices.Equal(asked, lookups) {
						t.Errorf("%s: looked up %v, want %v", at, asked, lookups)
					}
				}
			}
		}
	}
}

// TestTwoArgumentsOfOneValue (blind test 8, J47): where one value fills two
// arguments and they are given two different things, a lookup that reads it
// cannot know which: the call is refused with both names, before anything is
// sent. The value's flag says which; without a lookup nothing is ambiguous.
func TestTwoArgumentsOfOneValue(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"read", "make"} {
		for _, tc := range []struct {
			line string
			app  string // the app's own ws
			want string // the variables sent, or what exit 2 says
		}{
			{"--from-ws-id A --to-ws-id A", "", `{"fromWs":"A","projectId":"P-main-A-E-A","toWs":"A"}`},
			{"--from-ws-id A --to-ws-id B", "", "--from-ws-id and --to-ws-id"},
			{"--from-ws-id A --to-ws-id B --ws A", "", `{"fromWs":"A","projectId":"P-main-A-E-A","toWs":"B"}`},
			{"--from-ws-id A --to-ws-id B --project-id p9", "", `{"fromWs":"A","projectId":"p9","toWs":"B"}`},
			{"--to-ws-id B", "", "--to-ws-id and fromWs"},
			{"--to-ws-id B", "A", "--to-ws-id and fromWs"},
			{"--to-ws-id B", "B", `{"fromWs":"B","projectId":"P-main-B-E-B","toWs":"B"}`},
			{"--to-ws-id B --ws A", "", `{"fromWs":"A","projectId":"P-main-A-E-A","toWs":"B"}`},
			{"--to-ws-id B --project-id p9", "", `{"fromWs":"W1","projectId":"p9","toWs":"B"}`},
		} {
			e := givenEnv(t, "", "", nil)
			if tc.app != "" {
				e.appValues["ws"] = tc.app
			}
			r := e.run("", append([]string{kind + "Move"}, strings.Fields(tc.line)...)...)
			if !strings.HasPrefix(tc.want, "{") {
				if r.code != commandspec.ExitUsage || !strings.Contains(r.stderr, tc.want) || len(e.fake.requests()) > 0 {
					t.Errorf("%s: exit %d after %d requests, want 2 saying %q: %s", tc.line, r.code, len(e.fake.requests()), tc.want, r.stderr)
				}
				continue
			}
			vars, _ := lastSent(t, e, r, false)
			if got := sentJSON(vars); r.code != 0 || got != tc.want {
				t.Errorf("%s: exit %d, sent %s, want %s: %s", tc.line, r.code, got, tc.want, r.stderr)
			}
		}
	}
}

// TestGivenValuesOfManyCalls (blind test 8, J47): a handler that goes over
// workspaces gets each one's own project, however often and in whatever
// order it asks, and each lookup is sent once for each.
func TestGivenValuesOfManyCalls(t *testing.T) {
	t.Parallel()
	e := givenEnv(t, "", "run", nil)
	e.setup = func(a *App) {
		a.Handle("run", func(c *Ctx) error {
			for _, vars := range []map[string]any{{"ws": "A"}, {}, {"ws": "B"}, {"ws": "A"}, {"ws": "W1"}, {"ws": "A", "env": "mine"}} {
				if _, err := c.Call("makeFlat", vars); err != nil {
					return err
				}
			}
			return nil
		})
	}
	if r := e.run("", "run"); r.code != 0 {
		t.Fatalf("exit %d: %s", r.code, r.stderr)
	}
	asked := map[string]int{}
	var sent []string
	for _, q := range e.fake.requests() {
		field := rootFieldRe.FindStringSubmatch(q.Query)[1]
		if asked[field]++; field == "makeFlat" {
			sent = append(sent, fmt.Sprint(q.Variables["ws"], " ", q.Variables["env"], " ", q.Variables["projectId"]))
		}
	}
	want := []string{"A E-A P-main-A-E-A", "W1 E-W1 P-main-W1-E-W1", "B E-B P-main-B-E-B", "A E-A P-main-A-E-A", "W1 E-W1 P-main-W1-E-W1", "A mine P-main-A-mine"}
	if !slices.Equal(sent, want) {
		t.Errorf("sent %q, want %q", sent, want)
	}
	if asked["key"] != 1 || asked["envOf"] != 3 || asked["proj"] != 4 {
		t.Errorf("looked up %v, want key once, envOf 3 times, proj 4 times", asked)
	}
}

// TestGivenValuesEverywhereTheyShow (blind test 8, J47): the ways to give a
// value that are not its plain text, and what else reads it.
func TestGivenValuesEverywhereTheyShow(t *testing.T) {
	t.Parallel()
	call := func(field string, vars map[string]any) func(a *App) {
		return func(a *App) {
			a.Handle("run", func(c *Ctx) error {
				_, err := c.Call(field, vars)
				return err
			})
		}
	}
	for _, tc := range []struct {
		name  string
		args  string
		setup func(a *App)
		edit  func(m *commandgen.Model)
		want  string // part of the variables sent, of the dry run, or of exit 2's line
	}{
		{name: "a whole object in a call", args: "run", setup: call("makeIn", map[string]any{"in": map[string]any{"ws": "OTHER", "note": "n"}}), want: `"projectId":"P-main-OTHER-E-OTHER"`},
		{name: "a struct in a call", args: "run", setup: call("makeIn", map[string]any{"in": struct {
			WS string `json:"ws"`
		}{"OTHER"}}), want: `"projectId":"P-main-OTHER-E-OTHER"`},
		{name: "null", args: `makeMove --from-ws-id A --to-ws-id A --project-id p1`, want: `"projectId":"p1"`},
		{name: "a number", args: "run", setup: call("makeFlat", map[string]any{"ws": 42}), want: `"projectId":"P-main-42-E-42"`},
		{name: "null of a needed argument", args: "run", setup: call("makeFlat", map[string]any{"ws": nil}), want: "ws is null, and it takes no null"},
		{name: "null of an optional one", args: "run", setup: call("makeFlat", map[string]any{"ws": nil}), edit: func(m *commandgen.Model) {
			a := m.Field("makeFlat").Arg("ws")
			a.Type, a.Required = "ID", false
		}, want: "ws is not set: ws, which it fills, is given as null"},
		{name: "a bool flag of two words", args: "makeFlat --ws-id", edit: func(m *commandgen.Model) {
			m.Field("makeFlat").Arg("ws").Bool = &commandspec.BoolMap{Flag: "ws-id", True: "yes", False: "no"}
		}, want: `"projectId":"P-main-true-E-true"`},
		{name: "the confirmation", args: "makeFlat --ws-id OTHER --dry-run", edit: func(m *commandgen.Model) {
			m.Field("makeFlat").Confirm = &commandspec.Confirm{Message: "Make it in {ws}?"}
		}, want: `Make it in OTHER?`},
		{name: "a secret in a listed lookup", args: "run --dry-run", setup: call("makeFlat", map[string]any{"ws": "hush-hush-1"}), edit: func(m *commandgen.Model) {
			m.Field("makeFlat").Arg("ws").Secret = true
			m.Values["ws"].Flag = commandspec.Ptr("")
		}, want: `"ws":"[redacted]"}}],`},
	} {
		on := ""
		if tc.setup != nil {
			on = "run"
		}
		e := givenEnv(t, "", on, tc.edit)
		e.setup = tc.setup
		r := e.run("", strings.Fields(tc.args)...)
		got := r.stderr + r.stdout
		if reqs := e.fake.requests(); r.code == 0 && len(reqs) > 0 {
			got = reqs[len(reqs)-1].Raw
		}
		if !strings.Contains(got, tc.want) || strings.Contains(got, "hush") {
			t.Errorf("%s: exit %d, got %s, want %s", tc.name, r.code, got, tc.want)
		}
	}
}
