package commandgen

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Blind test 8 (J20): what a script gets changed with one setting, and the
// summary said nothing: secrets that print or are masked, a format that
// prints other data, a scalar read another way, the command a group alone
// runs, the code of an error, JSON on many lines, @file. Each is told both
// ways, once however many commands it reaches.
func TestChangesOfOneSetting(t *testing.T) {
	t.Parallel()
	const sdl = `
scalar When
type Item { id: ID! name: String key: String hidden: Boolean at: When }
type Query { item(id: ID, at: When): Item items(at: When): [Item!]! a(x: String, y: String): Int b(x: String, y: String): Int }`
	type hook = func(m *Model) error
	set := func(f func(m *Model)) hook { return func(m *Model) error { f(m); return nil } }
	names := set(func(m *Model) {
		m.Field("item").Name, m.Field("items").Name = "item get", "item list"
		m.Field("a").Name, m.Field("b").Name = "a", "b"
	})
	secret := hooks(names, set(func(m *Model) { m.Secrets.Fields = []string{"Item.key"} }))
	formats := func(f commandspec.Format) hook {
		return hooks(names, set(func(m *Model) { m.Output.Formats = map[string]*commandspec.Format{"x": &f} }))
	}
	own := func(f commandspec.Format) hook {
		return hooks(names, set(func(m *Model) {
			m.Field("item").Output = &commandspec.CommandOutput{Define: map[string]*commandspec.Format{"x": &f}}
		}))
	}
	kind := func(k string, args ...string) hook {
		return hooks(names, set(func(m *Model) {
			for _, c := range m.Commands {
				for _, a := range c.Args {
					if a.Type == "When" && (len(args) == 0 || slices.Contains(args, c.Field)) {
						a.Kind = k
					}
				}
			}
		}))
	}
	const noSecrets = "the runner's --show-secrets is gone: no field is secret"
	for _, tc := range []struct {
		name      string
		was, now  hook
		there     []string
		backAgain []string
	}{
		{"secrets shown", secret, hooks(secret, set(func(m *Model) { m.Field("item").Secrets = commandspec.SecretsShow })),
			[]string{"item get: its secrets print as they are now: key"}, []string{"item get: its secrets print as a mask now, was as they are: key"}},
		{"a condition", secret, hooks(secret, set(func(m *Model) { m.Secrets.When = map[string]string{"Item.key": "hidden"} })),
			[]string{"Item.key in the answers is printed as a mask where `hidden` is not false, was always (item get, item list)"}, []string{"Item.key in the answers is printed as a mask always, was where `hidden` is not false (item get, item list)"}},
		{"a secret field", names, secret,
			[]string{"Item.key in the answers is secret now and printed as a mask (item get, item list)"}, []string{noSecrets, "Item.key in the answers is no longer secret and prints as it is (item get, item list)"}},
		{"a secret field no answer holds", hooks(names, set(func(m *Model) { selectIDs(m) })), hooks(names, set(func(m *Model) { selectIDs(m); m.Secrets.Fields = []string{"Item.key"} })),
			[]string{"Item.key is secret now and printed as a mask, asked for with --select or api graphql"}, []string{noSecrets, "Item.key is no longer secret and prints as it is, asked for with --select or api graphql"}},
		{"the mask", secret, hooks(secret, set(func(m *Model) { m.Secrets.Mask = "***" })), []string{"a secret prints as ***, was ••••••"}, []string{"a secret prints as ••••••, was ***"}},
		{"a format's path", formats(commandspec.Format{Kind: commandspec.FormatLines, Path: ".id"}), formats(commandspec.Format{Kind: commandspec.FormatLines, Path: ".name"}),
			[]string{"the format x prints something else: path is `.name`, was `.id`"}, []string{"the format x prints something else: path is `.id`, was `.name`"}},
		{"a format's key and style", formats(commandspec.Format{Kind: commandspec.FormatKeyValue, Key: ".id", Value: ".name", Style: commandspec.KVPlain}), formats(commandspec.Format{Kind: commandspec.FormatKeyValue, Key: ".name", Value: ".name", Style: commandspec.KVDotenv}),
			[]string{"the format x prints something else: key is `.name`, was `.id`; style is `dotenv`, was `plain`"}, []string{"the format x prints something else: key is `.id`, was `.name`; style is `plain`, was `dotenv`"}},
		{"a format's text", formats(commandspec.Format{Kind: commandspec.FormatTemplate, Text: "{{.id}}"}), formats(commandspec.Format{Kind: commandspec.FormatTemplate, Text: "{{.name}}"}),
			[]string{"the format x prints something else: its template is another"}, []string{"the format x prints something else: its template is another"}},
		{"what a Go format reads", formats(commandspec.Format{Kind: commandspec.FormatGo}), formats(commandspec.Format{Kind: commandspec.FormatGo, Columns: commandspec.Columns("name")}),
			[]string{"the format x prints something else: it refuses an answer without `.name`"}, nil},
		{"a command's own format", own(commandspec.Format{Kind: commandspec.FormatLines, Path: ".id"}), own(commandspec.Format{Kind: commandspec.FormatLines, Path: ".name"}),
			[]string{"item get: its format x prints something else: path is `.name`, was `.id`"}, []string{"item get: its format x prints something else: path is `.id`, was `.name`"}},
		{"a scalar", kind(commandspec.ArgTime), kind(commandspec.ArgDate), []string{"a When is read as a date, was a time"}, []string{"a When is read as a time, was a date"}},
		{"a scalar no more", kind(commandspec.ArgTime), names, []string{"a When is read as text, was a time"}, []string{"a When is read as a time, was text"}},
		{"one flag of a scalar", kind(commandspec.ArgTime), kind(commandspec.ArgTime, "items"), []string{"item get: --at is read as text, was a time"}, []string{"item get: --at is read as a time, was text"}},
		{"a group alone", names, hooks(names, set(func(m *Model) { m.ListVerb = "get" })), []string{"a group alone runs its get, was its list: item"}, []string{"a group alone runs its list, was its get: item"}},
		{"an error's code", names, hooks(names, set(func(m *Model) { m.Errors.CodePath = ".extensions.kind" })),
			[]string{"an error's code is read at `.extensions.kind`, was `.extensions.code`"}, []string{"an error's code is read at `.extensions.code`, was `.extensions.kind`"}},
		{"JSON on many lines", names, hooks(names, set(func(m *Model) { m.Output.Pretty = commandspec.PrettyAlways })), []string{"JSON in a pipe is on many lines now"}, []string{"JSON in a pipe is on one line now"}},
		{"JSON on a terminal", names, hooks(names, set(func(m *Model) { m.Output.Pretty = commandspec.PrettyNever })), nil, nil},
		{"@file", names, hooks(names, set(func(m *Model) { m.Flags.FileRef = commandspec.Ptr("") })), []string{"a value that starts with @ is no longer read from that file"}, []string{"a value that starts with @ is read from that file now"}},
		{"flags that change places", names, hooks(names, set(func(m *Model) { c := m.Field("a"); c.Arg("x").Flag, c.Arg("y").Flag = "y", "x" })),
			[]string{"a: --x gives y, was x", "a: --y gives x, was y"}, []string{"a: --x gives x, was y", "a: --y gives y, was x"}},
		{"a command that calls another field", names, hooks(names, set(func(m *Model) { a, b := m.Field("a"), m.Field("b"); a.Name, b.Name = b.Name, a.Name })),
			[]string{"a: calls b, was a", "b: calls a, was b"}, []string{"a: calls a, was b", "b: calls b, was a"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			for _, way := range []struct {
				was, now hook
				want     []string
			}{{tc.was, tc.now, tc.there}, {tc.now, tc.was, tc.backAgain}, {tc.now, tc.now, nil}} {
				if got := lines(t, sdl, sdl, way.was, way.now); !slices.Equal(got, way.want) {
					t.Errorf("\n  %s\nwant\n  %s", strings.Join(got, "\n  "), strings.Join(way.want, "\n  "))
				}
			}
		})
	}
}

// selectIDs asks for the id alone where an answer has fields.
func selectIDs(m *Model) {
	for _, f := range []string{"item", "items"} {
		if err := m.Select(m.Field(f), "id"); err != nil {
			panic(err)
		}
	}
}

// The kind of a scalar (Config.Scalars) is one line for the flags and the
// JSON of every command.
func TestChangesOfAScalar(t *testing.T) {
	t.Parallel()
	const sdl = "scalar When input Slot { at: When all: [When!] } type Query { a(at: When): Int b(at: [When!], slot: Slot): Int }"
	schema, out := filepath.Join(t.TempDir(), "s.graphql"), filepath.Join(t.TempDir(), "cmdlist")
	if err := os.WriteFile(schema, []byte(sdl), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct{ kind, want string }{
		{commandspec.ArgTime, ""},
		{commandspec.ArgDate, "a When is read as a date, was a time"},
		{"", "a When is read as text, was a date"},
		{commandspec.ArgInt, "a When is read as a whole number, was text"},
		{commandspec.ArgInt, ""},
		{commandspec.ArgTime, "a When is read as a time, was a whole number"},
	} {
		cfg := Config{Schema: []string{schema}, Output: out, Package: "cmdlist"}
		if step.kind != "" {
			cfg.Scalars = map[string]string{"When": step.kind}
		}
		sum, err := Generate(cfg, Hook(named))
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, c := range sum.Changes {
			got = append(got, c.Text)
		}
		if strings.Join(got, "\n") != step.want {
			t.Errorf("read as %q: %q, want %q", step.kind, got, step.want)
		}
	}
}
