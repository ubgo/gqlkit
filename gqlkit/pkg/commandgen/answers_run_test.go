package commandgen

import (
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// What a person types against what the app gives: null, an empty text, nothing.
// Each case is a finding of the blind test of v2 (REGRESSIONS.md).
const givenSDL = `
scalar JSON
enum Color { RED GREEN }
type Query { find(filter: Filter): Boolean! }
type Mutation {
  token(name: String!, scope: String = "read", tags: [String!], meta: JSON): Boolean!
  item(id: ID!, input: Item!, notify: Boolean = true): Boolean!
  archive(filter: Filter): Boolean!
  pinned(name: String!, scope: String = "read"): Boolean!
  take(v: String!, n: Int!, color: Color!, ids: [ID!]!, note: String): Boolean!
  fills(tags: [String!], meta: JSON, x: Lists): Boolean!
  must(tags: [String!]!): Boolean!
  opt(auth: Auth, n: Int): Boolean!
  deep(x: Outer): Boolean!
  viaDefault(x: In): Boolean!
  viaDefaultMust(x: In!): Boolean!
  viaSet(x: In): Boolean!
  viaSetFlag(x: In): Boolean!
  viaFill(x: In): Boolean!
  viaFillFlag(x: In): Boolean!
  viaWhenGiven(x: In): Boolean!
  viaWhenGivenFlag(x: In): Boolean!
}
input Item { name: String! color: Color = RED hidden: Boolean = false style: Style = {tone: "calm"} }
input Style { tone: String }
input Filter { workspaceId: ID color: Color archived: Boolean = false }
input Lists { tags: [String!] meta: JSON n: Int }
input Auth { user: String password: String! level: Int! = 1 kind: Color! }
input Outer { auth: Auth m: Int }
input In { v: String w: String d: Style }
`

func givenHook(m *Model) error {
	m.App.Name = "acme"
	ask := func(field, message string) { m.Field(field).Confirm = &commandspec.Confirm{Message: message} }
	ask("token", "Token {name} {scope} {tags} {meta}?")
	ask("item", "Update {id} to {input.name} {notify} {input.color} {input.hidden} {input.style.tone}?")
	ask("archive", "Archive {filter.workspaceId} {color} {archived}?")
	m.Field("pinned").Arg("scope").Default = "read"
	take := m.Field("take")
	take.Arg("v").Default, take.Arg("n").Default, take.Arg("color").Default, take.Arg("ids").Default = "sv", 3, "GREEN", []string{"a"}
	m.Field("opt").Arg("auth.password").Secret = true
	m.Field("viaDefault").Arg("x.v").Default, m.Field("viaDefaultMust").Arg("x.v").Default = "app", "app"
	if err := steps(
		m.Positional(take, "v", "n", "color", "ids"),
		m.Fill(m.Field("archive"), "filter.workspaceId", "Workspace"),
		m.Fill(m.Field("fills"), "tags", "Tags"), m.Fill(m.Field("fills"), "meta", "Meta"),
		m.Fill(m.Field("fills"), "x.tags", "Tags"), m.Fill(m.Field("fills"), "x.meta", "Meta"),
		m.Fill(m.Field("must"), "tags", "Tags"),
		m.Set(m.Field("viaSet"), "x.v", "app"), m.Set(m.Field("viaSetFlag"), "x.v", "app"),
		m.Fill(m.Field("viaFill"), "x.v", "Text"), m.Fill(m.Field("viaFillFlag"), "x.v", "Text"),
		m.FillWhenGiven(m.Field("viaWhenGiven"), "x.v", "Text"), m.FillWhenGiven(m.Field("viaWhenGivenFlag"), "x.v", "Text"),
	); err != nil {
		return err
	}
	m.Field("archive").Arg("filter.archived").Default = false // the fill sends the filter every time
	for _, field := range []string{"viaSetFlag", "viaFillFlag", "viaWhenGivenFlag"} {
		m.Field(field).Arg("x.v").Flag = "given"
	}
	return nil
}

const givenMain = `package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	"example.com/fixtures/list"
	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
)

func main() {
	root := &cobra.Command{Use: "acme", SilenceUsage: true}
	on := os.Getenv("TERMINAL") != ""
	app := list.MustMount(root, list.Code{
		Workspace: func(c *commands.Ctx) (commands.ID, error) {
			if c.DryRun() {
				return "", commands.ErrDryRun // as a lookup does
			}
			return "ws1", nil
		},
		Tags: func(*commands.Ctx) ([]string, error) { return nil, nil },
		Meta: func(*commands.Ctx) (json.RawMessage, error) { return nil, nil },
		Text: func(*commands.Ctx) (string, error) { return "app", nil },
	}, commands.Options{Terminal: &commands.Terminal{In: on, Out: on, Err: on}, Send: func(_ context.Context, _ *cobra.Command, r commands.Request) (*commands.Response, error) {
		fmt.Printf("%s\n", r.Variables)
		return &commands.Response{Data: []byte("{\"" + r.Operation + "\":true}")}, nil
	}})
	commands.End(app.Execute(os.Args[1:]))
}
`

func TestWhatIsTypedIsWhatIsSent(t *testing.T) {
	t.Parallel()
	bin := program(t, givenSDL, givenMain, Config{
		InputObjects: InputObjects{Flatten: commandspec.Ptr(2)}, Scalars: map[string]string{"JSON": commandspec.ArgJSON},
	}, givenHook)
	cases := []runCase{
		{"M2: nothing given", "token --name a", "", `"Token a read (none) (none)? `},
		{"M2: an empty text", "token --name a --scope ''", "", `"Token a \"\" (none) (none)? `},
		{"M2: an empty list and null", "token --name a --tags [] --meta null", "", `"Token a read [\"[]\"] null? `},
		{"M2: an empty required text", "token --name ''", "", `"Token \"\" read `},
		{"M2: null in the JSON", `item --id i1 --input-json {"name":"a","color":null,"hidden":null,"style":null}`, "", `"Update i1 to a true null null null? `},
		{"M2: left out there", `item --id i1 --input-json {"name":"a"}`, "", `"Update i1 to a true RED false calm? `},
		{"M2: an object without the field", `item --id i1 --input-json {"name":"a","style":{}}`, "", `"Update i1 to a true RED false (none)? `},
		{"M3: the run", "archive", "", `"Archive ws1 (none) false? `},
		{"M7: a default that is the schema's", "pinned --name a", `{"name":"a","scope":"read"}`, ""},
		{"M5: nothing", "take", `{"v":"sv","n":3,"color":"GREEN","ids":["a"]}`, ""},
		{"M5: a word", "take x", `{"v":"x","n":3,"color":"GREEN","ids":["a"]}`, ""},
		{"M5: every word", "take x 0 red b c", `{"v":"x","n":0,"color":"RED","ids":["b","c"]}`, ""},
		{"M5: an empty word and a flag", "take --v '' --n 0", `{"v":"","n":0,"color":"GREEN","ids":["a"]}`, ""},
		{"M13: a nil list, a nil JSON", "fills", `{}`, ""},
		{"M13: in an object that is given", "fills --n 1", `{"x":{"n":1}}`, ""},
		{"M13: a required list", "must", `{"tags":[]}`, ""},
		{"M18: no object, no question", "opt --n 1", `{"n":1}`, ""},
		{"M18: the secret by its flag", "opt --kind red --password-stdin", `{"auth":{"password":"in","kind":"RED"}}`, ""},
		{"M18: without a terminal the flag is named", "opt --kind red", "", "pass it with --password-stdin"},
		{"L3: another field too", "opt --password-stdin", "", "missing --kind (or kind"},
		{"L3: two objects deep", `deep --user u --password-stdin`, "", "missing --kind (or auth.kind"},
		{"L3: but not in a null", `deep --x-json {"auth":null}`, "", "give it as @file"},
		{"no object, nothing missing", "deep --m 1", `{"x":{"m":1}}`, ""},
	}
	// Null for the object, for the field and for another one, for each way the
	// app gives a value: refused or sent as null, never replaced.
	for field, sent := range map[string]struct{ bare, null string }{
		"via-default":         {`{"x":{"v":"app"}}`, `{"x":{"v":null}}`},
		"via-default-must":    {`{"x":{"v":"app"}}`, `{"x":{"v":null}}`},
		"via-set":             {`{"x":{"v":"app"}}`, ""},
		"via-set-flag":        {`{"x":{"v":"app"}}`, `{"x":{"v":null}}`},
		"via-fill":            {`{"x":{"v":"app"}}`, ""},
		"via-fill-flag":       {`{"x":{"v":"app"}}`, `{"x":{"v":null}}`},
		"via-when-given":      {`{}`, ""},
		"via-when-given-flag": {`{}`, `{"x":{"v":null}}`},
	} {
		cases = append(cases,
			runCase{field + " nothing", field, sent.bare, ""},
			runCase{field + " null object", field + " --x-json null", "", "--x-json must be a JSON object"},
			runCase{field + " null field", field + ` --x-json {"v":null}`, sent.null, ""},
			runCase{field + " null beside", field + ` --x-json {"d":null}`, `{"x":{"v":"app","d":null}}`, ""},
			runCase{field + " a sibling", field + ` --w s`, `{"x":{"v":"app","w":"s"}}`, ""},
		)
	}
	runCases(t, bin, cases)
	t.Run("the question of a dry run", func(t *testing.T) {
		t.Parallel()
		for args, want := range map[string]string{
			"archive":             `"confirm":"Archive $lookup:filter.workspaceId (none) false?"`, // M3
			"archive --color red": `"confirm":"Archive $lookup:filter.workspaceId RED false?"`,
			"token --name a":      `"confirm":"Token a read (none) (none)?"`,
		} {
			out, err := runOnce(t, bin, nil, args+" --dry-run")
			if err != nil || !strings.Contains(out, want) {
				t.Errorf("%s: %v, want %s in\n%s", args, err, want, out)
			}
		}
	})
	t.Run("M18: a terminal is asked", func(t *testing.T) {
		t.Parallel()
		for args, asks := range map[string]bool{"opt --kind red": true, "opt --n 1": false} {
			out, _ := runOnce(t, bin, []string{"TERMINAL=1"}, args)
			if strings.Contains(out, "password:") != asks {
				t.Errorf("%s: asks %v is wrong:\n%s", args, !asks, out)
			}
		}
	})
}
