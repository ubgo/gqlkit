package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// mountedSDL has every shape describe and llms.txt speak of: a paged
// list, a positional id, positionals taken in another order than the
// schema's, a typed-back and a plain confirmation, a secret argument and
// answer field, date and time arguments, enums, an input object whose
// required objects have field flags (Flatten 2) beside required objects
// and lists only its JSON gives, a mutation answering a list, and API
// arguments named like the runner's flags (output, jq, limit, force).
const mountedSDL = `
scalar Date
scalar DateTime
enum Color { RED GREEN }
type Widget { id: ID! name: String! token: String color: Color }
type WidgetPage { nodes: [Widget!]! next: String }
input WidgetInput { name: String! color: Color adminToken: String }
input Addr { name: String! city: String }
input Geo { lat: Float! lng: Float! }
input Spot { label: String geo: Geo! }
input Parcel { label: String! }
input ShipInput { from: Addr! to: Addr! spot: Spot! parcels: [Parcel!]! ref: String }
type Query {
  widgets(first: Int, after: String, color: Color, since: DateTime): WidgetPage!
  widget(id: ID!): Widget
  gadgets(output: String, jq: String, limit: Int): [Widget!]!
  shelves: [Widget!]!
  stats: Int
}
type Mutation {
  createWidget(input: WidgetInput!, pin: String): Widget
  deleteWidget(id: ID!, force: Boolean): Widget
  renewWidget(id: ID!, until: Date!): Widget
  touchWidget(id: ID!): Widget
  archiveWidget(id: ID!): Widget
  attachWidget(id: ID!, path: String!): Widget
  relabelWidgets(ids: [ID!]!, color: Color!, force: Boolean): [Widget!]!
  shipWidget(input: ShipInput!): Widget
}
`

// mountedHook uses every hook that changes what a command takes: group
// aliases, a command alias, positionals, NoFlags on several flags, a
// hidden command, confirmations, secrets, and custom commands of each
// mode (add, replace, wrap).
func mountedHook(m *commandgen.Model) error {
	m.App.Name = "acme"
	m.Groups = map[string][]string{"widget": {"widgets", "w"}, "gadget": {"g"}}
	m.Secrets.Fields = []string{"Widget.token"}
	m.Errors.Exits = map[string]string{"70": "wrong_endpoint", "100": "over_quota", "64": "bad_region"}
	for field, name := range map[string]string{
		"widgets": "widget list", "widget": "widget get", "gadgets": "gadget list", "shelves": "shelf list", "stats": "stats",
		"createWidget": "widget create", "deleteWidget": "widget delete", "renewWidget": "widget renew",
		"touchWidget": "widget touch", "archiveWidget": "widget archive", "attachWidget": "widget attach",
		"relabelWidgets": "widget relabel", "shipWidget": "widget ship",
	} {
		if err := m.Rename(field, name); err != nil {
			return err
		}
	}
	if err := m.Page(m.Field("widgets"), commandspec.PagingSpec{Style: commandspec.PagingCursor, Limit: "first", Cursor: "after", Next: ".next", Items: ".nodes"}); err != nil {
		return err
	}
	for _, f := range []string{"widget", "deleteWidget", "renewWidget"} {
		if err := pos(m, f, "id"); err != nil {
			return err
		}
	}
	if err := pos(m, "relabelWidgets", "color", "ids..."); err != nil {
		return err
	}
	m.Field("widgets").Aliases = []string{"ls"}
	m.Field("widgets").Output = &commandspec.CommandOutput{FormatFlag: "as", FormatShort: "a"}
	m.Field("deleteWidget").Confirm = &commandspec.Confirm{Message: "Delete {id}?", Match: "id"}
	m.Field("archiveWidget").Confirm = &commandspec.Confirm{Message: "Archive {id}?"}
	m.Field("archiveWidget").NoFlags = []string{commandspec.FlagYes}
	m.Field("renewWidget").NoFlags = []string{commandspec.FlagJQ}
	m.Field("renewWidget").Custom = &commandspec.CustomSpec{Mode: commandspec.ModeWrap}
	m.Field("touchWidget").NoFlags = []string{commandspec.FlagOutput, commandspec.FlagDryRun}
	m.Field("gadgets").NoFlags = []string{commandspec.FlagJSON}
	m.Field("gadgets").Custom = &commandspec.CustomSpec{Mode: commandspec.ModeReplace}
	m.Field("shelves").NoFlags = []string{commandspec.FlagNoHeaders, commandspec.FlagSelect}
	m.Field("stats").Hidden = true
	m.Field("createWidget").Arg("pin").Secret = true
	m.Field("attachWidget").Arg("path").File = true
	m.Add(&commandspec.Command{Name: "widget card", Kind: commandspec.KindCustom, Summary: "Print a widget's card", Custom: &commandspec.CustomSpec{
		Mode: commandspec.ModeAdd, Positional: []string{"id"},
		Flags: map[string]*commandspec.CustomFlag{
			"style":  {Type: commandspec.CustomFlagString, Doc: "card style", Choices: []string{"short", "long"}, Required: true},
			"within": {Type: commandspec.CustomFlagDuration, Doc: "only cards newer than this"},
		},
	}})
	m.Add(&commandspec.Command{Name: "widget export", Kind: commandspec.KindCustom, Summary: "Export widgets", NoFlags: []string{commandspec.FlagNoHeaders, commandspec.FlagYes, commandspec.FlagJQ},
		Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, MoreArgs: true}})
	return nil
}

// mountedHandlers are the handlers of mountedHook's custom commands.
func mountedHandlers(a *App) {
	for _, n := range []string{"widget card", "widget export", "gadget list"} {
		a.Handle(n, func(*Ctx) error { return nil })
	}
	a.Wrap("widget renew", func(_ *Ctx, next func() (*Result, error)) (*Result, error) { return next() })
}

// mountedSettings are the app settings the describe guards run under.
var mountedSettings = []struct {
	name   string
	flags  map[string]FlagName
	prefix string
}{
	{"defaults", nil, ""},
	{"renamed, everywhere, clash prefix", map[string]FlagName{
		commandspec.FlagYes: {Name: "force", Short: "f", Everywhere: true}, commandspec.FlagJSON: {Off: true},
		commandspec.FlagOutput: {Short: "O"}, commandspec.FlagDryRun: {Short: "n"}, commandspec.FlagJQ: {Name: "filter"},
	}, "x-"},
	{"jq named like api's --query", map[string]FlagName{commandspec.FlagJQ: {Name: "query"}, commandspec.FlagYes: {Short: "q"}}, ""},
}

// mountedBuild generates mountedSDL's list with the app's settings and
// returns the generated llms.txt and the list.
func mountedBuild(t *testing.T, flags map[string]FlagName, prefix string) (string, []byte) {
	t.Helper()
	dir := t.TempDir()
	schema := filepath.Join(dir, "schema.graphql")
	if err := os.WriteFile(schema, []byte(mountedSDL), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := commandgen.Build(commandgen.Config{
		Schema: []string{schema}, Output: filepath.Join(dir, "cmdlist"), Package: "cmdlist",
		Flags: flags, ClashPrefix: prefix, Naming: commandgen.Naming{Command: commandgen.GroupVerb()},
		InputObjects: commandgen.InputObjects{Flatten: commandspec.Ptr(2)},
		Scalars:      map[string]string{"DateTime": commandspec.ArgTime, "Date": commandspec.ArgDate},
	}, commandgen.Hook(mountedHook))
	if err != nil {
		t.Fatal(err)
	}
	return string(res.Files[commandspec.LlmsFile]), listJSON(t, res.Model.List)
}

// mountedApp mounts the list on treeRoot (the app's own commands) and runs
// args; it returns the app (its tree as Run left it) and what it printed.
func mountedApp(t *testing.T, list []byte, flags map[string]FlagName, prefix string, args ...string) (*App, string) {
	t.Helper()
	var out bytes.Buffer
	a := mountQuiet(t, treeRoot(), list, flags, prefix, &out)
	mountedHandlers(a)
	if code := a.Run(args); code != 0 {
		t.Fatalf("%v: exit %d: %s", args, code, out.String())
	}
	return a, out.String()
}

// mountQuiet mounts list on root with the flag settings and clash
// prefix, a Send that answers nothing, no terminal and out for both
// output streams.
func mountQuiet(t *testing.T, root *cobra.Command, list []byte, flags map[string]FlagName, prefix string, out *bytes.Buffer) *App {
	t.Helper()
	a, err := Mount(root, decodeList(t, list), Options{
		Send:  func(context.Context, *cobra.Command, Request) (*Response, error) { return &Response{}, nil },
		Flags: flags, ClashPrefix: prefix,
		Stdout: out, Stderr: out, Stdin: strings.NewReader(""), Terminal: &Terminal{},
	})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// aliasPaths are every path that reaches cc: each word its name or one of
// its aliases.
func aliasPaths(root, cc *cobra.Command) [][]string {
	if cc == root {
		return [][]string{{}}
	}
	var out [][]string
	for _, p := range aliasPaths(root, cc.Parent()) {
		for _, n := range append([]string{cc.Name()}, cc.Aliases...) {
			out = append(out, append(slices.Clone(p), n))
		}
	}
	return out
}

// describedFlag is a flag object of describe --json.
type describedFlag struct {
	Flag                    string `json:"flag"`
	Short                   string `json:"short"`
	Kind                    string `json:"kind"`
	Type                    string `json:"type"`
	Required                bool   `json:"required"`
	RequiredWithoutTerminal bool   `json:"requiredWithoutTerminal"`
	Hidden                  bool   `json:"hidden"`
	Key                     string `json:"key"`
	Runner                  string `json:"runner"`
}

// describedFull is the part of a command's description the guard reads.
type describedFull struct {
	Name        string          `json:"name"`
	Kind        string          `json:"kind"`
	Positional  []string        `json:"positional"`
	Flags       []describedFlag `json:"flags"`
	RunnerFlags []describedFlag `json:"runnerFlags"`
	Confirm     json.RawMessage `json:"confirm"`
}

// For every mounted command and every path that reaches it (group aliases,
// command aliases, both), describe --json PATH is describe --json of the
// command's own name, and a command of the list is described as in the
// whole describe --json. What it describes is what cobra mounted: every
// flag it names is accepted with that short form, every accepted flag
// that is not hidden is described, positionals match the usage line, a
// required flag's help says so, and a confirmation is the list's. v0.1.2
// described `widgets list` (a group alias) as the app's own command, with
// cobra's flag types and no positional or confirmation.
func TestDescribeEveryPathMatchesTheMountedCommand(t *testing.T) {
	t.Parallel()
	for _, tc := range mountedSettings {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, list := mountedBuild(t, tc.flags, tc.prefix)
			a, whole := mountedApp(t, list, tc.flags, tc.prefix, "describe", "--json")
			var all struct {
				Commands []json.RawMessage `json:"commands"`
			}
			if err := json.Unmarshal([]byte(whole), &all); err != nil {
				t.Fatal(err)
			}
			listed := map[string]json.RawMessage{}
			for _, raw := range all.Commands {
				var d describedFull
				if err := json.Unmarshal(raw, &d); err != nil {
					t.Fatal(err)
				}
				listed[d.Name] = raw
			}
			spec := map[string]*commandspec.Command{}
			for _, c := range a.list.Commands {
				spec[c.Name] = c
			}
			root := a.Root()
			paths := 0
			walkCommands(root, func(cc *cobra.Command) {
				if cc == root || hiddenPath(cc) && spec[strings.TrimPrefix(cc.CommandPath(), "acme ")] == nil {
					return
				}
				own := strings.Fields(strings.TrimPrefix(cc.CommandPath(), "acme"))
				_, canonical := mountedApp(t, list, tc.flags, tc.prefix, append([]string{"describe", "--json"}, own...)...)
				for _, p := range aliasPaths(root, cc) {
					paths++
					_, got := mountedApp(t, list, tc.flags, tc.prefix, append([]string{"describe", "--json"}, p...)...)
					if got != canonical {
						t.Errorf("describe --json %s differs from describe --json %s:\n%s", strings.Join(p, " "), strings.Join(own, " "), lineDiff(canonical, got))
					}
				}
				var d struct {
					Command json.RawMessage `json:"command"`
				}
				if err := json.Unmarshal([]byte(canonical), &d); err != nil {
					t.Fatal(err)
				}
				var desc describedFull
				if err := json.Unmarshal(d.Command, &desc); err != nil {
					t.Fatal(err)
				}
				path := strings.Join(own, " ")
				c := spec[path]
				if c != nil {
					if !jsonEqual(t, listed[path], d.Command) {
						t.Errorf("%s: describe --json COMMAND differs from its entry in describe --json", path)
					}
					if desc.Kind != c.Kind {
						t.Errorf("%s: kind %q, want %q", path, desc.Kind, c.Kind)
					}
					if (c.Confirm != nil) != (string(desc.Confirm) != "null" && len(desc.Confirm) > 0) {
						t.Errorf("%s: confirm %s, list has %v", path, desc.Confirm, c.Confirm)
					}
					checkPositional(t, path, cc, desc.Positional)
				}
				checkFlagsAccepted(t, path, cc, desc)
				checkFlagLists(t, path, desc)
			})
			if paths < 30 {
				t.Fatalf("only %d paths walked", paths)
			}
		})
	}
}

// checkPositional checks that describe's positional words are the usage
// line's, in order (the usage line upper-cases them).
func checkPositional(t *testing.T, path string, cc *cobra.Command, positional []string) {
	t.Helper()
	usage := strings.Fields(cc.Use)[1:]
	var want []string
	for _, w := range usage {
		if !strings.HasPrefix(w, "[") {
			want = append(want, strings.TrimSuffix(w, "..."))
		}
	}
	var got []string
	for _, p := range positional {
		if p != "..." {
			got = append(got, commandspec.EnvName(p))
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("%s: describe's positional %v, usage line %q", path, positional, cc.Use)
	}
}

// checkFlagLists checks which flags are where: flags holds the command's
// own, each with its kind (a command outside the list has cobra's type),
// runnerFlags the runner's, each with its key. Only the page-size argument
// the runner's --limit fills is one flag of both. Blind test 8 (J25): a
// runner flag under its clash name (--cli-output) was in flags too, with no
// kind, so a client that builds a call from flags failed on it.
func checkFlagLists(t *testing.T, path string, desc describedFull) {
	t.Helper()
	runner := map[string]string{}
	for _, f := range desc.RunnerFlags {
		if f.Key == "" {
			t.Errorf("%s: runner flag --%s has no key", path, f.Flag)
		}
		runner[f.Flag] = f.Key
	}
	outside := desc.Kind == describeKindApp || desc.Kind == describeKindBuiltin
	for _, f := range desc.Flags {
		if f.Kind == "" && (!outside || f.Type == "") {
			t.Errorf("%s: --%s in flags has no kind", path, f.Flag)
		}
		if key := runner[f.Flag]; f.Runner != "" || key != "" && key != commandspec.FlagLimit {
			t.Errorf("%s: the runner's --%s is in flags, the command's own", path, f.Flag)
		}
	}
}

// checkFlagsAccepted checks describe's flags against cobra's: each named
// flag is accepted there with its short form and kind, each accepted flag
// that is not hidden is named, and a required flag's help says so.
func checkFlagsAccepted(t *testing.T, path string, cc *cobra.Command, desc describedFull) {
	t.Helper()
	named := map[string]bool{}
	for _, f := range append(slices.Clone(desc.Flags), desc.RunnerFlags...) {
		named[f.Flag] = true
		pf := cc.Flags().Lookup(f.Flag)
		if pf == nil {
			t.Errorf("%s: describe names --%s, which cobra does not accept", path, f.Flag)
			continue
		}
		if pf.Shorthand != f.Short {
			t.Errorf("%s: --%s short %q described, cobra has %q", path, f.Flag, f.Short, pf.Shorthand)
		}
		if f.Hidden != pf.Hidden {
			t.Errorf("%s: --%s hidden %v described, cobra has %v", path, f.Flag, f.Hidden, pf.Hidden)
		}
		if f.Kind == commandspec.ArgBool && pf.Value.Type() != "bool" {
			t.Errorf("%s: --%s described as a switch, cobra's is a %s", path, f.Flag, pf.Value.Type())
		}
		if f.Required != (strings.Contains(pf.Usage, "required") && !strings.Contains(pf.Usage, "required without a terminal")) {
			t.Errorf("%s: --%s required %v described, its help is %q", path, f.Flag, f.Required, pf.Usage)
		}
		if f.RequiredWithoutTerminal != strings.Contains(pf.Usage, "required without a terminal") {
			t.Errorf("%s: --%s requiredWithoutTerminal %v described, its help is %q", path, f.Flag, f.RequiredWithoutTerminal, pf.Usage)
		}
	}
	cc.LocalFlags().VisitAll(func(pf *pflag.Flag) {
		if pf.Hidden || pf.Name == commandspec.FlagHelp || named[pf.Name] {
			return
		}
		t.Errorf("%s: cobra accepts --%s, describe does not name it", path, pf.Name)
	})
}

// jsonEqual reports whether two JSON texts hold the same value.
func jsonEqual(t *testing.T, a, b json.RawMessage) bool {
	t.Helper()
	var x, y any
	if err := errors.Join(json.Unmarshal(a, &x), json.Unmarshal(b, &y)); err != nil {
		t.Fatal(err)
	}
	return reflect.DeepEqual(x, y)
}
