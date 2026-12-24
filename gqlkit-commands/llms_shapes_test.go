package commands

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// shapeSDL has arguments named like runner flags on each command, so every
// command, and the bare group that runs one, takes some flag otherwise.
const shapeSDL = `type Query {
  items(json: Int, jq: String, output: String): [Item!]!
  item(id: ID!, output: String): Item
}
type Mutation { removeItem(id: ID!, yes: Boolean, json: Boolean): Boolean }
type Item { id: ID! name: String }`

// llmsShape is a list as the mount can meet it: a group at some depth, its
// commands hidden or not, and what the command its bare group runs is.
type llmsShape struct {
	group  string
	verb   string // the list command's verb, List.ListVerb when not "list"
	kind   string // the list command: "", a custom mode, or "none" (another verb)
	hidden int    // bits: the list command, item get, item remove
	extras bool   // aliases, and NoFlags on the list command and on get
}

func (s llmsShape) String() string {
	return fmt.Sprintf("%s %s %s hidden=%03b extras=%v", s.group, s.verb, s.kind, s.hidden, s.extras)
}

// hook shapes the commands of shapeSDL.
func (s llmsShape) hook(m *commandgen.Model) error {
	m.App.Name = "acme"
	items, item, remove := m.Field("items"), m.Field("item"), m.Field("removeItem")
	items.Name, item.Name, remove.Name = s.group+" "+s.verb, s.group+" get", s.group+" remove"
	items.Hidden, item.Hidden, remove.Hidden = s.hidden&1 != 0, s.hidden&2 != 0, s.hidden&4 != 0
	remove.Confirm = &commandspec.Confirm{Message: "Remove {id}?"}
	if s.verb != commandspec.DefaultQueryList {
		m.ListVerb = s.verb
	}
	switch s.kind {
	case "":
	case "none":
		items.Name, m.ListVerb = s.group+" browse", ""
	case commandspec.ModeAdd:
		items.Name = s.group + " browse"
		m.Add(&commandspec.Command{Name: s.group + " " + s.verb, Kind: commandspec.KindCustom, Summary: "Count items", Hidden: items.Hidden,
			Custom: &commandspec.CustomSpec{Mode: s.kind, Flags: map[string]*commandspec.CustomFlag{"output": {Type: commandspec.CustomFlagString, Doc: "its own"}}}})
	default:
		items.Custom = &commandspec.CustomSpec{Mode: s.kind}
	}
	if s.extras {
		m.Groups = map[string][]string{s.group: {"its"}}
		items.Aliases, item.Aliases = []string{"ls"}, []string{"show"}
		m.List.Command(s.group + " get").NoFlags = []string{commandspec.FlagJQ}
		items.NoFlags = []string{commandspec.FlagOutput, commandspec.FlagDryRun}
	}
	return nil
}

// appCommandLine is a flag's line on one command.
var appCommandLine = regexp.MustCompile("^  - (?:not on )?`([^`]+)`")

// The generated llms.txt is what describe --llms prints for every shape of
// group the mount treats specially: its list command hidden, others hidden,
// all of them (a hidden group), a list command that is custom, replaced,
// wrapped or missing, another ListVerb, a group in a group, aliases and
// NoFlags; under every flag setting, with arguments named like runner
// flags. Blind test 8 (J68): with `item list` hidden, `acme item` still ran
// it and took --cli-json, which only describe --llms said.
func TestGeneratedLlmsEqualsDescribeForEveryShape(t *testing.T) {
	matrix(t)
	t.Parallel()
	for _, group := range []string{"item", "shop item"} {
		for _, kind := range []string{"", "none", commandspec.ModeAdd, commandspec.ModeReplace, commandspec.ModeWrap} {
			for _, verb := range []string{commandspec.DefaultQueryList, "all"} {
				t.Run(group+" "+kind+" "+verb, func(t *testing.T) {
					t.Parallel()
					for hidden := range 8 {
						for _, extras := range []bool{false, true} {
							s := llmsShape{group: group, verb: verb, kind: kind, hidden: hidden, extras: extras}
							for _, set := range mountedSettings {
								checkLlmsShape(t, s, set.name, set.flags, set.prefix)
							}
						}
					}
				})
			}
		}
	}
}

func checkLlmsShape(t *testing.T, s llmsShape, name string, flags map[string]FlagName, prefix string) {
	t.Helper()
	dir := t.TempDir()
	schema := filepath.Join(dir, "schema.graphql")
	if err := os.WriteFile(schema, []byte(shapeSDL), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := commandgen.Build(commandgen.Config{Schema: []string{schema}, Output: filepath.Join(dir, "cmdlist"), Package: "cmdlist", Flags: flags, ClashPrefix: prefix}, commandgen.Hook(s.hook))
	if err != nil {
		t.Fatalf("%v: %v", s, err)
	}
	var out bytes.Buffer
	a := mountQuiet(t, appRoot(), listJSON(t, res.Model.List), flags, prefix, &out)
	known := map[string]bool{"acme " + commandspec.BuiltinAPIGraphQL: true, "acme " + commandspec.BuiltinDescribe: true}
	for _, c := range a.list.Commands {
		known["acme "+c.Name] = true
		if c.Custom == nil {
			continue
		}
		if c.Custom.Mode == commandspec.ModeWrap {
			a.Wrap(c.Name, func(_ *Ctx, next func() (*Result, error)) (*Result, error) { return next() })
		} else {
			a.Handle(c.Name, func(*Ctx) error { return nil })
		}
	}
	if s.kind != "none" {
		known["acme "+s.group] = true
	}
	if code := a.Run([]string{"describe", "--llms"}); code != 0 {
		t.Fatalf("%v: describe --llms: exit %d: %s", s, code, out.String())
	}
	page := dropLines(out.String(), func(l string) bool {
		m := appCommandLine.FindStringSubmatch(l)
		return m != nil && !known[m[1]]
	})
	built := dropLines(string(res.Files[commandspec.LlmsFile]), func(l string) bool { return strings.HasPrefix(l, buildTimeNote) })
	if built != page {
		t.Errorf("%v, %s: generated llms.txt differs from describe --llms:\n%s", s, name, lineDiff(built, page))
	}
	// The bare group runs the list command with its flags, hidden or not,
	// and is itself hidden only with every command under it.
	runs, all := s.kind != "none", s.hidden == 7
	noted := strings.Contains(page, "  - `acme "+s.group+"` takes it as") || strings.Contains(page, "  - not on `acme "+s.group+"`")
	if noted != (runs && !all) {
		t.Errorf("%v, %s: the bare group is listed apart: %v, want %v\n%s", s, name, noted, runs && !all, page)
	}
}
