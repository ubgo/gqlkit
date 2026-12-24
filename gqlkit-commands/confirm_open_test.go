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

const noMatchValue = "typed back to confirm, and it has none"

// TestAMatchThatIsLeftOut (class guard; K69 of blind test 9): what a dry run
// says of a confirmation with Match is what the run does, where the argument
// to type back may be left out: every condition × what gives the argument
// (nothing, a default, a value, the app, a lookup) × an argument of its own or
// a field × given or not, by its flag, JSON or null × --confirm. And help,
// describe and llms.txt say that the confirmation needs the argument exactly
// where a run of the table is refused without it.
//
// TestADryRunSaysWhatOnlyARunKnows always had the value.
func TestAMatchThatIsLeftOut(t *testing.T) {
	t.Parallel()
	matrix(t)
	for _, when := range []string{"", ".n == 1", ".n == 2", `.id == null and .i.org == null`, `.id == "one" or .i.org == "one"`, "Go"} {
		for _, match := range []string{"id", "i.org"} {
			t.Run(fmt.Sprintf("%s, when %q", match, when), func(t *testing.T) {
				t.Parallel()
				for _, from := range []string{"", "required", "schema default", "default", "value", "value's default", "app", "fallback", "fallback of nothing", "lookup"} {
					checkOpenMatch(t, when, match, from)
				}
			})
		}
	}
}

func openMatchList(t *testing.T, when, match, from string) []byte {
	def := map[bool]string{true: ` = "one"`}[from == "schema default"]
	sdl := fmt.Sprintf(`
type P { id: ID }
input I { org: ID%s k: Int }
type Query { find: P }
type Mutation { rm(id: ID%s, i: I, n: Int): Boolean }`, def, def)
	return genListWith(t, sdl, commandgen.Config{InputObjects: commandgen.InputObjects{Flatten: commandspec.Ptr(2)}}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		c := m.Field("rm")
		c.Confirm = &commandspec.Confirm{Message: "Drop {" + match + "}?", Match: match}
		if when != "Go" {
			c.Confirm.When = when
		}
		a := c.Arg(match)
		v := &commandspec.Value{Flag: commandspec.Ptr("v-one")}
		pick := &commandspec.Fallback{Query: "{ find { id } }", Pick: ".find.id"}
		switch from {
		case "", "schema default":
			return m.Rename("rm", "rm")
		case "required":
			a.Required = true
			return m.Rename("rm", "rm")
		case "default":
			a.Default = "one"
			return m.Rename("rm", "rm")
		case "value's default":
			v.Default = commandspec.Ptr("one")
		case "fallback", "fallback of nothing":
			v.Fallback = pick
		case "lookup":
			m.Arguments = map[string]*commandspec.ListBinding{"find": {Resolve: &commandspec.Resolve{Query: pick.Query, Pick: pick.Pick}}}
			a.Source = &commandspec.ArgSource{Resolve: "find"}
			return m.Rename("rm", "rm")
		}
		m.Values = map[string]*commandspec.Value{"one": v}
		a.Source = &commandspec.ArgSource{Value: "one"}
		return m.Rename("rm", "rm")
	}))
}

func checkOpenMatch(t *testing.T, when, match, from string) {
	t.Helper()
	list := openMatchList(t, when, match, from)
	run := func(args ...string) result {
		e := newEnv(t, list)
		if when == "Go" {
			e.edit = func(l *commandspec.List) {
				l.Command("rm").Confirm.If = func(vars map[string]any) bool { return fmt.Sprint(vars["n"]) == "1" }
			}
		}
		e.fake.on("find", map[bool]string{true: "null", false: `{"id":"one"}`}[from == "fallback of nothing"])
		e.fake.on("rm", "true")
		if from == "app" {
			e.appValues["one"] = "one"
		}
		return e.run("", args...)
	}
	flag := "--" + match
	ways := [][]string{nil, {flag, "one"}, {flag, " "}, {"--k", "5"}, {"--i-json", `{"k":5}`}, {"--i-json", `{"org":"one"}`}, {"--i-json", `{"org":null}`}}
	if match == "i.org" {
		flag = "--org"
		ways[1], ways[2] = []string{flag, "one"}, []string{flag, " "}
	}
	refused := false
	for _, way := range ways {
		for _, confirm := range [][]string{nil, {"--confirm", "one"}, {"--confirm", "two"}} {
			args := slices.Concat([]string{"rm", "--n", "1"}, way, confirm)
			at := fmt.Sprintf("Match %s from %q, when %q, %v", match, from, when, args)
			dry, real := run(append(slices.Clone(args), "--dry-run")...), run(args...)
			refused = refused || !strings.Contains(at, "null}") && strings.Contains(real.stderr, noMatchValue)
			var said struct {
				Confirm       string
				ConfirmUnsure []string
			}
			if dry.code == 0 {
				if err := json.Unmarshal([]byte(dry.stdout), &said); err != nil {
					t.Fatal(err)
				}
			}
			asks := real.code == commandspec.ExitConfirmationRequired
			switch {
			case len(said.ConfirmUnsure) > 0 && strings.HasPrefix(from, "fallback"), len(said.ConfirmUnsure) > 0 && from == "lookup":
				// Only the run knows, and the dry run says so.
			case dry.code == commandspec.ExitUsage || real.code == commandspec.ExitUsage:
				if dry.code != real.code || dry.stderr != real.stderr {
					t.Errorf("%s: the dry run ends with exit %d %s%s, the run with %d %s", at, dry.code, dry.stdout, dry.stderr, real.code, real.stderr)
				}
			case confirm == nil && (said.Confirm != "") != asks, confirm != nil && dry.code != real.code:
				t.Errorf("%s: the dry run says %+v, exit %d, and the run ends with exit %d: %s", at, said, dry.code, real.code, real.stderr)
			}
		}
	}
	at := fmt.Sprintf("Match %s from %q, when %q", match, from, when)
	pages := map[string]bool{
		"describe": strings.Contains(run("describe", "rm", "--json").stdout, `"matchNeeded":true`),
		"llms.txt": strings.Contains(run("describe", "--llms").stdout, "a run that asks without it is exit 2"),
		"help":     strings.Contains(run("rm", "--help").stdout, "(needed "),
	}
	// The app's settings and a lookup that finds something give it: the pages
	// cannot know. Two of the conditions never ask without it.
	may := from != "app" && from != "fallback" && when != ".n == 2" && !strings.HasPrefix(when, `.id == "one"`)
	for page, says := range pages {
		if says && !refused && may || refused && !says {
			t.Errorf("%s: a run is refused for it: %v; %s says it is needed: %v", at, refused, page, says)
		}
	}
}
