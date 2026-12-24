package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Blind test 7, I6: `variables --env nope`, where env is filled by a value
// and the workspace by a lookup, sent the lookup and then said "value env
// must be one of ...", although the guide promises exit 2 before anything
// is sent, naming the flag. The arguments were read in their order, each
// lookup where its argument stood. Every way a run looks something up,
// before and after the mistake, in every mode, with every mistake a person
// or the app's settings can make: exit 2, the flag named, nothing sent.
func TestNothingIsLookedUpForARefusedCall(t *testing.T) {
	matrix(t)
	t.Parallel()
	mistakes := map[string]struct {
		args  []string
		app   map[string]string // what the app's settings give
		names string
		stdin string
	}{
		"a value's flag, not of the enum":     {args: []string{"--env=nope"}, names: "--env must be one of"},
		"a value's flag, not a number":        {args: []string{"--count=x"}, names: "--count takes"},
		"a value's flag past an Int":          {args: []string{"--count=99999999999"}, names: "--count takes"},
		"a value's flag, not JSON":            {args: []string{"--opts={"}, names: "--opts takes JSON"},
		"a value's flag, no object":           {args: []string{"--opts=5"}, names: "--opts takes a JSON object"},
		"a value's flag, an unknown field":    {args: []string{`--opts={"zz":1}`}, names: "zz"},
		"a value's flag, a field missing":     {args: []string{`--opts={"n":1}`}, names: "--opts"},
		"a value's flag, a file not there":    {args: []string{"--opts=@/nope/none.json"}, names: "--opts"},
		"an item of a value that is a list":   {args: []string{"--tag=fiction", "--tag=nope"}, names: "--tag must be one of"},
		"the app's value, not of the enum":    {app: map[string]string{"env": "nope"}, names: "value env must be one of"},
		"a value a lookup reads, no number":   {args: []string{"--shard=x"}, names: "--shard takes"},
		"an argument's flag, not a number":    {args: []string{"--size=x"}, names: "--size takes"},
		"an argument's flag, not of the enum": {args: []string{"--kind=nope"}, names: "--kind must be one of"},
		"a required argument left out":        {args: []string{"-id"}, names: "--id is required"},
		"an empty required ID":                {args: []string{"-id", "--id="}, names: "--id is empty"},
		"an input object, a field missing":    {args: []string{`--in-json={"n":1}`}, names: "--in-json"},
		"an input object, a field of a kind":  {args: []string{`--in-json={"must":"x","n":"y"}`}, names: "in.n"},
		"an input object's null":              {args: []string{`--in-json={"must":null}`}, names: "in.must"},
		"a field flag, its object's field":    {args: []string{"--in-n=1"}, names: "--in-must"},
		"stdin that is no JSON":               {args: []string{"--in-json=-"}, stdin: "x", names: "--in-json"},
		"--select that does not close":        {args: []string{"--select=id {"}, names: "--select"},
		"--jq that does not parse":            {args: []string{"--jq=.["}, names: "jq"},
		"--all on a command with no pages":    {args: []string{"--all"}, names: "--all"},
		"a format that is not there":          {args: []string{"--output=nope"}, names: "output format"},
		"a value nothing gives":               {args: []string{"-region"}, names: "region is not set"},
	}
	const sdl = `enum Env { DEV PROD } enum Genre { FICTION HISTORY }
input Opts { must: String! n: Int }
type Ws { id: ID! region: String }
type Out { id: ID! }
type Query { ws(shard: Int): Ws team(ws: ID!, region: String!): Ws me: Ws }
type Mutation { put(FIRST id: ID!, env: Env!, count: Int, opts: Opts, tags: [Genre!], size: Int, kind: Env, in: Opts LAST): Out }`
	lookups := map[string]string{"fallback": "ws: ID!", "resolver": "team: ID!", "optional fallback": "ws: ID", "optional resolver": "team: ID"}
	for _, lookup := range []string{"fallback", "resolver", "optional fallback", "optional resolver", "the app's Query"} {
		arg := lookups[lookup]
		if arg == "" {
			arg = "me: ID!"
		}
		for _, place := range []string{"FIRST", "LAST"} {
			for _, mode := range []string{"", commandspec.ModeReplace, commandspec.ModeWrap, "call"} {
				schema := strings.NewReplacer(place, map[string]string{"FIRST": arg + ",", "LAST": ", " + arg}[place], "FIRST", "", "LAST", "").Replace(sdl)
				list := genListWith(t, schema, commandgen.Config{InputObjects: commandgen.InputObjects{Prefix: true}}, hook(func(m *commandgen.Model) error {
					m.App.Name = "acme"
					m.Values = map[string]*commandspec.Value{
						"env": {Flag: commandspec.Ptr("env")}, "count": {Flag: commandspec.Ptr("count")}, "opts": {Flag: commandspec.Ptr("opts")},
						"tag": {Flag: commandspec.Ptr("tag")}, "region": {Flag: commandspec.Ptr("region")}, "shard": {Flag: commandspec.Ptr("shard")}, "me": {},
						"ws": {Flag: commandspec.Ptr("ws"), Fallback: &commandspec.Fallback{Query: "query($shard: Int) { ws(shard: $shard) { id } }", Pick: ".ws.id"}},
					}
					m.Arguments["team"] = &commandspec.ListBinding{Resolve: &commandspec.Resolve{Uses: []string{"ws", "region"}, Query: "query($ws: ID!, $region: String!) { team(ws: $ws, region: $region) { id } }", Pick: ".team.id"}}
					c := m.Field("put")
					c.Values = []string{"opts", "ws", "region", "shard"}
					for arg, value := range map[string]string{"env": "env", "count": "count", "tags": "tag"} {
						if err := m.Fill(c, arg, value); err != nil {
							return err
						}
					}
					c.Args = slices.DeleteFunc(c.Args, func(a *commandspec.Arg) bool { return strings.HasPrefix(a.Name, "opts.") })
					for _, a := range c.Args {
						switch a.Name {
						case "opts":
							a.Source, a.Flag = &commandspec.ArgSource{Value: "opts"}, ""
						case "ws":
							a.Source, a.Flag = &commandspec.ArgSource{Value: "ws"}, ""
						case "me":
							a.Source, a.Flag = &commandspec.ArgSource{Value: "me"}, ""
						case "team":
							a.Source, a.Flag = &commandspec.ArgSource{Resolve: "team"}, ""
						}
					}
					if mode == commandspec.ModeReplace || mode == commandspec.ModeWrap {
						c.Custom = &commandspec.CustomSpec{Mode: mode}
					}
					return nil
				}))
				run := func(app map[string]string, stdin string, args ...string) result {
					e := newEnv(t, list)
					e.edit = func(l *commandspec.List) {
						if mode == "call" {
							// A handler of another command calls it: --id and
							// the values' flags are that command's.
							l.Commands = append(l.Commands, &commandspec.Command{Name: "outer", Kind: commandspec.KindCustom, Summary: "Call put", Values: []string{"env", "count", "opts", "tag", "ws", "region", "shard"}, Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Flags: map[string]*commandspec.CustomFlag{"id": {Type: commandspec.CustomFlagString, Doc: "the id"}}}})
						}
					}
					e.setup = func(a *App) {
						switch mode {
						case commandspec.ModeReplace:
							a.Handle("put", func(c *Ctx) error { _, err := c.Call("put", nil); return err })
						case commandspec.ModeWrap:
							a.Wrap("put", func(_ *Ctx, next func() (*Result, error)) (*Result, error) { return next() })
						case "call":
							a.Handle("outer", func(c *Ctx) error { _, err := c.Call("put", map[string]any{"id": c.Flags.String("id")}); return err })
						}
					}
					e.value = func(ctx context.Context, _ *cobra.Command, name string) (string, bool, error) {
						if name == "me" {
							data, err := Query(ctx, "query { me { id } }", nil)
							if err != nil {
								return "", false, err
							}
							var got struct{ Me struct{ ID string } }
							err = json.Unmarshal(data, &got)
							return got.Me.ID, true, err
						}
						v, ok := app[name]
						return v, ok, nil
					}
					for f, v := range map[string]string{"ws": `{"id":"w1"}`, "team": `{"id":"t1"}`, "me": `{"id":"m1"}`, "put": `{"id":"1"}`} {
						e.fake.on(f, v)
					}
					r := e.run(stdin, args...)
					r.stdout = fmt.Sprint(len(e.fake.requests()))
					return r
				}
				command := map[string]string{"call": "outer"}[mode]
				if command == "" {
					command = "put"
				}
				at := fmt.Sprintf("%s, %s, mode %q", lookup, place, mode)
				good := []string{command, "--id=1", "--env=dev"}
				if takesRegion := mode != "" || strings.Contains(lookup, "resolver"); takesRegion { // else nothing reads it
					good = append(good, "--region=eu")
				}
				if mode != "" || lookup != "the app's Query" {
					good = append(good, "--ws=w1")
				}
				if r := run(nil, "", good...); r.code != 0 || r.stdout == "0" {
					t.Fatalf("%s: a good call: exit %d, %s sent: %s", at, r.code, r.stdout, r.stderr)
				}
				for what, m := range mistakes {
					given := map[string]string{"-id": "--id=1", "-env": "--env=dev", "-region": "--region=eu"}
					if !slices.Contains(good, "--region=eu") {
						delete(given, "-region")
					}
					var args []string
					for _, a := range m.args {
						if _, drop := given[a]; drop {
							delete(given, a)
							continue
						}
						if strings.HasPrefix(a, "--env") {
							delete(given, "-env")
						}
						args = append(args, a)
					}
					if m.app["env"] != "" {
						delete(given, "-env")
					}
					switch {
					case what == "a value nothing gives" && lookup != "resolver",
						what == "the app's value, not of the enum" && lookup == "the app's Query",
						what == "a value a lookup reads, no number" && lookup != "fallback" && lookup != "resolver":
						continue // not a mistake there, or one only the app's own order could tell
					case mode == "call" && !slices.ContainsFunc(m.args, func(a string) bool {
						return slices.ContainsFunc([]string{"--env", "--count", "--opts", "--tag", "--shard"}, func(f string) bool { return strings.HasPrefix(a, f) })
					}) && m.app == nil:
						continue // the outer command has no such flag
					case mode == "call" && what == "an item of a value that is a list":
						continue // its --tag fills no list there, so it is given once
					}
					for _, v := range given {
						args = append(args, v)
					}
					if lookup == "optional resolver" {
						args = append(args, "--ws=w1") // it looks up only with every value it uses at hand
					}
					r := run(m.app, m.stdin, append([]string{command}, args...)...)
					if r.code != commandspec.ExitUsage || r.stdout != "0" || !strings.Contains(r.stderr, m.names) {
						t.Errorf("%s, %s: exit %d, %s sent; want exit 2 naming %q before anything is sent: %s", at, what, r.code, r.stdout, m.names, r.stderr)
					}
				}
			}
		}
	}
}
