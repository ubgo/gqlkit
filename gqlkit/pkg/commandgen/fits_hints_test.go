package commandgen

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

const hintSDL = `
interface Node { id: ID! made: String owner: Owner }
interface Named implements Node { id: ID! made: String owner: Owner name: String }
type Owner { email: String phone: String }
type Post implements Node { id: ID! made: String owner: Owner title: String }
type Disk implements Node & Named { id: ID! made: String owner: Owner name: String size: Int }
type Rack { slots: Int }
union Hit = Post | Disk | Rack
type Query { post: Post posts: [Post!]! node: Node nodes: [Node!]! named: Named nameds: [Named!]! hit: Hit hits: [Hit!]! }`

// hintClaims finds what a message says a type has ("Post has it", "Disk,
// Post have it") and where it tells to select a field ("... on Post").
var (
	hintHas  = regexp.MustCompile(`((?:[A-Z][A-Za-z]+, )*[A-Z][A-Za-z]+) ha(?:s|ve) it`)
	hintNone = regexp.MustCompile(`([A-Z][A-Za-z]+) has none`)
	hintOn   = regexp.MustCompile(`\.\.\. on ([A-Z][A-Za-z]+)`)
)

// TestAHintIsTrue (class guard, I5 of blind test 7): a setting that reads a
// field the document leaves out names who has it. Every place a field is
// read × an object, an interface, one that extends another and a union, one
// and a list × every field the type has, only a type it may be has, and none
// has: each type the message says has the field does, one it says has none
// does not, every type that has it is told, and following the advice passes
// generation.
func TestAHintIsTrue(t *testing.T) {
	t.Parallel()
	owns := map[string][]string{
		"Node": {"id", "made", "owner"}, "Named": {"id", "made", "owner", "name"}, "Owner": {"email", "phone"},
		"Post": {"id", "made", "owner", "title"}, "Disk": {"id", "made", "owner", "name", "size"}, "Rack": {"slots"}, "Hit": nil,
	}
	possible := map[string][]string{"Node": {"Disk", "Post"}, "Named": {"Disk"}, "Hit": {"Disk", "Post", "Rack"}}
	places := map[string]func(o *commandspec.CommandOutput, f string){
		"column": func(o *commandspec.CommandOutput, f string) { o.Columns = commandspec.Columns(f) },
		"Path": defined(func(f string) *commandspec.Format {
			return &commandspec.Format{Kind: commandspec.FormatLines, Path: "." + f}
		}),
		"Key": defined(func(f string) *commandspec.Format {
			return &commandspec.Format{Kind: commandspec.FormatKeyValue, Key: f, Value: "__typename", Style: commandspec.KVPlain}
		}),
		"template": defined(func(f string) *commandspec.Format {
			return &commandspec.Format{Kind: commandspec.FormatTemplate, Text: "{{range .}}{{." + f + "}}{{end}}"}
		}),
	}
	told := 0
	for _, returns := range []string{"Post", "Node", "Named", "Hit"} {
		for _, field := range []string{"id", "made", "name", "title", "size", "slots", "zork"} {
			for place, put := range places {
				for _, many := range []bool{false, true} {
					query := strings.ToLower(returns)
					if many {
						query += "s"
					} else if place == "template" {
						continue // it ranges over a list
					}
					run := func(sel string) error {
						_, err := gen(t, hintSDL, Hook(func(m *Model) error {
							c := m.Field(query)
							if err := m.Select(c, sel); err != nil {
								return err
							}
							c.Output = &commandspec.CommandOutput{}
							put(c.Output, field)
							return nil
						}))
						return err
					}
					name := returns + "." + field + " in " + query + " " + place
					err := run("__typename")
					if err == nil {
						t.Errorf("%s: passes generation", name)
						continue
					}
					msg := err.Error()
					var said []string
					for _, m := range hintHas.FindAllStringSubmatch(msg, -1) {
						said = append(said, strings.Split(m[1], ", ")...)
					}
					for _, typ := range said {
						if !slices.Contains(owns[typ], field) {
							t.Errorf("%s: %s has no %s: %s", name, typ, field, msg)
						}
					}
					for _, m := range hintNone.FindAllStringSubmatch(msg, -1) {
						if slices.Contains(owns[m[1]], field) {
							t.Errorf("%s: %s has %s: %s", name, m[1], field, msg)
						}
					}
					want := []string{returns}
					if !slices.Contains(owns[returns], field) {
						want = nil
						for _, p := range possible[returns] {
							if slices.Contains(owns[p], field) {
								want = append(want, p)
							}
						}
					}
					slices.Sort(said)
					if !slices.Equal(slices.Compact(said), want) {
						t.Errorf("%s: says %v have it, want %v: %s", name, said, want, msg)
					}
					if len(want) == 0 {
						continue
					}
					told++
					advice := field
					if m := hintOn.FindStringSubmatch(msg); m != nil {
						advice = "... on " + m[1] + " { " + field + " }"
					}
					if err := run("__typename " + advice); err != nil {
						t.Errorf("%s: selecting %q as told: %v", name, advice, err)
					}
				}
			}
		}
	}
	if told < 50 {
		t.Errorf("only %d hints told who has the field", told)
	}
}

// defined puts a format of the command's own, made from a field's name.
func defined(f func(string) *commandspec.Format) func(*commandspec.CommandOutput, string) {
	return func(o *commandspec.CommandOutput, field string) {
		o.Define = map[string]*commandspec.Format{"x": f(field)}
	}
}
