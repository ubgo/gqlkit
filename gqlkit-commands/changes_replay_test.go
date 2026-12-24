package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// The replays below ask the runner itself, not a list of changes someone
// thought of: an old app and a new one are given the same command lines, and
// where one that ran is refused, or sends or prints something else, Changes
// has a line of that command (or of the app) that breaks.

// changesOf generates two lists into one folder and gives both, with what
// the second generation says of the change.
func changesOf(t *testing.T, was, now string, before, after commandgen.Option) (oldList, curList *commandspec.List, changes []commandgen.SummaryChange) {
	t.Helper()
	dir := t.TempDir()
	cfg := commandgen.Config{Schema: []string{filepath.Join(dir, "schema.graphql")}, Output: filepath.Join(dir, "cmdlist"), Package: "cmdlist", Scalars: map[string]string{"When": commandspec.ArgTime}}
	build := func(sdl string, opt commandgen.Option) (*commandspec.List, []commandgen.SummaryChange) {
		if err := os.WriteFile(cfg.Schema[0], []byte(sdl), 0o600); err != nil {
			t.Fatal(err)
		}
		var l *commandspec.List
		opts := []commandgen.Option{hook(func(m *commandgen.Model) error { l = m.List; return nil })}
		if opt != nil {
			opts = append(opts, opt)
		}
		sum, err := commandgen.Generate(cfg, opts...)
		if err != nil {
			t.Fatal(err)
		}
		return l, sum.Changes
	}
	oldList, _ = build(was, before)
	curList, changes = build(now, after)
	return oldList, curList, changes
}

// told is whether a change that breaks is given for a command or the app.
func told(changes []commandgen.SummaryChange, command string) bool {
	return slices.ContainsFunc(changes, func(c commandgen.SummaryChange) bool {
		return c.Breaks && (c.Command == command || c.Command == "")
	})
}

// replayTypes are the types a value may have: every pair of them is a
// change of the schema.
var replayTypes = []string{
	"String", "String!", "ID", "ID!", "Int", "Float", "Boolean", "Mode", "Mode!", "When",
	"[String]", "[String!]", "[ID]", "[ID!]", "[ID!]!", "[Int]", "[Int!]", "[Mode!]", "[Mode]",
}

type replayPlace struct {
	name string
	sdl  func(field, typ string) string // the root field
	args func(value string) []string    // the words that give a JSON value there, nil where it cannot
}

// replayPlaces are where a command line gives a value of the type.
var replayPlaces = []replayPlace{
	{"flag", func(f, typ string) string { return " " + f + "(v: " + typ + "): Int" }, func(v string) []string { return textArgs("--v", v) }},
	{"field flag", func(f, typ string) string { return " " + f + "(i: I" + f + "): Int" }, func(v string) []string { return textArgs("--v", v) }},
	{"json", func(f, typ string) string { return " " + f + "(i: I" + f + "): Int" }, func(v string) []string { return []string{"--i-json", `{"v":` + v + `}`} }},
	{"json deep", func(f, typ string) string { return " " + f + "(i: O" + f + "): Int" }, func(v string) []string { return []string{"--i-json", `{"in":[{"v":` + v + `}]}`} }},
	{"objects", func(f, typ string) string { return " " + f + "(i: [I" + f + "!]): Int" }, func(v string) []string { return []string{"--i", `{"v":` + v + `}`} }},
	{"rows", func(f, typ string) string { return " " + f + "(v: [" + rowOf(typ) + "]): Int" }, func(v string) []string { return []string{"--v", `[` + v + `]`} }},
}

// rowOf is a type as a row of a list of lists.
func rowOf(typ string) string {
	if strings.HasPrefix(typ, "[") {
		return typ
	}
	return "[" + typ + "]"
}

// textArgs gives a JSON value to a flag as text: a list one flag an item.
func textArgs(flag, v string) []string {
	var x any
	if err := json.Unmarshal([]byte(v), &x); err != nil {
		panic(err)
	}
	switch x := x.(type) {
	case nil:
		return nil
	case string:
		return []string{flag + "=" + x}
	case []any:
		out := []string{}
		for _, item := range x {
			s, ok := item.(string)
			if !ok {
				return nil
			}
			out = append(out, flag+"="+s)
		}
		return out
	}
	return nil // the same text as a string's
}

var replayValues = []string{
	`""`, `"a"`, `"5"`, `5`, `1.5`, `"1.5"`, `true`, `"true"`, `"SAIL"`, `"sail"`, `"7d"`, `"SAIL,ROW"`, `"sail,row"`, `"5,6"`, `"@v.txt"`, `"+v.txt"`,
	`[]`, `["a"]`, `["a",""]`, `[""]`, `[null]`, `[5]`, `["SAIL"]`, `["sail"]`, `null`,
}

// replayed is what one command line did: "" where it was refused, else what
// it sent and printed.
func replayed(t *testing.T, l *commandspec.List, answer string, args ...string) string {
	t.Helper()
	var out, sent bytes.Buffer
	send := func(_ context.Context, _ *cobra.Command, req Request) (*Response, error) {
		err := json.NewEncoder(&sent).Encode(req.Variables)
		return &Response{Status: 200, Data: json.RawMessage(answer)}, err
	}
	a, err := Mount(&cobra.Command{Use: "acme"}, l, Options{Send: send, Stdin: strings.NewReader(""), Stdout: &out, Stderr: io.Discard, Terminal: &Terminal{}})
	if err != nil {
		t.Fatal(err)
	}
	a.now = func() time.Time { return time.Date(2026, 1, 9, 0, 0, 0, 0, time.UTC) }
	if a.Run(args) != 0 {
		return ""
	}
	return sent.String() + out.String()
}

// replaySDL is a schema with one query of each type at a place.
func replaySDL(place func(field, typ string) string, types map[string]string) string {
	var fields, inputs strings.Builder
	for _, f := range sortedKeys(types) {
		fields.WriteString(place(f, types[f]))
		fmt.Fprintf(&inputs, " input I%s { v: %s } input O%s { in: [I%s!] }", f, types[f], f, f)
	}
	return "scalar When enum Mode { SAIL ROW } type Query {" + fields.String() + " }" + inputs.String()
}

// Blind test 8 (J72): String! to ID! gave no line, and an empty value that
// ran is refused. Every type to every other, at every place a value can be:
// no command line that ran is refused without a line that breaks.
func TestEveryChangeOfATypeAScriptFeelsIsTold(t *testing.T) {
	matrix(t)
	t.Parallel()
	for _, p := range replayPlaces {
		t.Run(p.name, func(t *testing.T) {
			t.Parallel()
			one, was, now := map[string]string{}, map[string]string{}, map[string]string{}
			for i, a := range replayTypes {
				one[fmt.Sprintf("t%d", i)] = a
				for j, b := range replayTypes {
					f := fmt.Sprintf("p%dq%d", i, j)
					was[f], now[f] = a, b
				}
			}
			runs := genListWith(t, replaySDL(p.sdl, one), commandgen.Config{Scalars: map[string]string{"When": commandspec.ArgTime}})
			ran := make([]map[string]bool, len(replayTypes))
			for i := range replayTypes {
				ran[i] = map[string]bool{}
				for _, v := range replayValues {
					if args := p.args(v); args != nil {
						ran[i][v] = replayed(t, decodeList(t, runs), fmt.Sprintf(`{"t%d":1}`, i), append([]string{fmt.Sprintf("t%d", i)}, args...)...) != ""
					}
				}
				if !slices.Contains(slices.Collect(maps.Values(ran[i])), true) {
					t.Errorf("no value runs as %s: the test asks nothing", replayTypes[i])
				}
			}
			_, _, changes := changesOf(t, replaySDL(p.sdl, was), replaySDL(p.sdl, now), nil, nil)
			for i, a := range replayTypes {
				for j, b := range replayTypes {
					if told(changes, fmt.Sprintf("p%dq%d", i, j)) {
						continue
					}
					for _, v := range replayValues {
						if ran[i][v] && !ran[j][v] {
							t.Errorf("%s to %s: %s ran and is refused now, and Changes says nothing", a, b, v)
						}
					}
				}
			}
		})
	}
}

// Blind test 8 (J72): Enums.CaseInsensitive off gave no line where the only
// enums stand inside JSON. A setting is told wherever a value is read by it:
// each setting, both ways, with each type alone at each place.
func TestEverySettingThatReadsAValueIsTold(t *testing.T) {
	matrix(t)
	t.Parallel()
	file := filepath.Join(t.TempDir(), "v.txt")
	if err := os.WriteFile(file, []byte("SAIL"), 0o600); err != nil {
		t.Fatal(err)
	}
	no, none, plus := false, "", "+"
	settings := map[string]func(m *commandgen.Model){
		"enums exact":     func(m *commandgen.Model) { m.Flags.Enums.CaseInsensitive = &no },
		"no ages":         func(m *commandgen.Model) { m.Flags.Time.Relative = &no },
		"commas nowhere":  func(m *commandgen.Model) { m.Flags.Lists.Comma = commandspec.CommaNone },
		"commas anywhere": func(m *commandgen.Model) { m.Flags.Lists.Comma = commandspec.CommaAll },
		"no file sign":    func(m *commandgen.Model) { m.Flags.FileRef = &none },
		"file sign +":     func(m *commandgen.Model) { m.Flags.FileRef = &plus },
	}
	plain := func(*commandgen.Model) {}
	// No command takes the type: api graphql reads its variables by it.
	places := append(slices.Clip(replayPlaces), replayPlace{"api graphql", replayPlaces[0].sdl, func(v string) []string { return []string{"--var", "v=" + v} }})
	for _, p := range places {
		for _, typ := range []string{"String", "ID!", "Mode", "When", "[String]", "[Mode!]"} {
			api := p.name == "api graphql"
			if api && strings.HasSuffix(typ, "!") {
				continue // a flag must give it
			}
			t.Run(p.name+" "+typ, func(t *testing.T) {
				t.Parallel()
				sdl := replaySDL(p.sdl, map[string]string{"x": typ})
				ran := false
				for _, name := range sortedKeys(settings) {
					for _, way := range [][2]func(*commandgen.Model){{plain, settings[name]}, {settings[name], plain}} {
						use := func(f func(*commandgen.Model)) commandgen.Option {
							return hook(func(m *commandgen.Model) error {
								f(m)
								m.Agents.RawAPI = &api // else every type is read by it
								if api {
									m.Command("x").Arg("v").Flag = ""
								}
								return nil
							})
						}
						was, now, changes := changesOf(t, sdl, sdl, use(way[0]), use(way[1]))
						if told(changes, "x") {
							continue
						}
						for _, v := range replayValues {
							args := p.args(strings.ReplaceAll(v, "v.txt", file))
							if args == nil {
								continue
							}
							args = append([]string{"x"}, args...)
							if api {
								args = append([]string{"api", "graphql", "--query", "query($v: " + typ + ") { x(v: $v) }"}, args[1:]...)
							}
							a, b := replayed(t, was, `{"x":1}`, args...), replayed(t, now, `{"x":1}`, args...)
							ran = ran || a != ""
							if a != "" && a != b {
								t.Errorf("%s: %v gave %q and gives %q now, and Changes says nothing", name, args, a, b)
							}
						}
					}
				}
				if !ran {
					t.Error("no value runs: the test asks nothing")
				}
			})
		}
	}
}

// Blind test 8 (J72): columns named for a command that answers one object
// gave no line. Every setting of a table to every other, for each shape of
// an answer: what prints as it did or is told.
func TestEveryChangeOfATableIsTold(t *testing.T) {
	matrix(t)
	t.Parallel()
	item := `{"id":"1","name":"a","at":"2026-01-02T00:00:00Z","in":{"id":"9","name":"z"}}`
	sel := "id name at in { id name }"
	shapes := []struct{ name, typ, sel, answer, from string }{
		{"one object", "T", sel, item, ".in"},
		{"a list", "[T!]!", sel, "[" + item + "," + item + "]", ""},
		{"a page", "P!", "items { " + sel + " } total", `{"items":[` + item + `],"total":2}`, ".items"},
		{"a text", "String", "", `"a"`, ""},
		{"texts", "[String!]!", "", `["a","b"]`, ""},
		{"objects by name", "O", "a { id name } b { id name }", `{"a":{"id":"1","name":"a"},"b":{"id":"2","name":"b"}}`, ".a"},
	}
	type setting struct {
		name string
		make func(m *commandgen.Model, from string)
	}
	table := func(set func(o *commandspec.CommandOutput)) func(m *commandgen.Model, from string) {
		return func(m *commandgen.Model, _ string) {
			c := m.Command("x")
			if c.Output == nil {
				c.Output = &commandspec.CommandOutput{}
			}
			set(c.Output)
		}
	}
	columns := func(paths ...string) func(o *commandspec.CommandOutput) {
		return func(o *commandspec.CommandOutput) { o.Columns, o.From = commandspec.Columns(paths...), "" }
	}
	format := func(f commandspec.Format) func(m *commandgen.Model, from string) {
		return func(m *commandgen.Model, _ string) {
			f := f // each parallel shape changes its own
			f.Kind = commandspec.FormatTable
			m.Output.Formats = map[string]*commandspec.Format{"own": &f}
		}
	}
	settings := []setting{
		{"as generated", func(*commandgen.Model, string) {}},
		{"no columns", table(columns())},
		{"id", table(columns("id"))},
		{"a title of its own", table(func(o *commandspec.CommandOutput) {
			o.Columns, o.From = []commandspec.Column{{Title: "LABEL", Path: ".name"}}, ""
		})},
		{"name, id", table(columns("name", "id"))},
		{"rows from", func(m *commandgen.Model, from string) {
			table(func(o *commandspec.CommandOutput) { o.Columns, o.From = nil, from })(m, from)
		}},
		{"one column at most", func(m *commandgen.Model, _ string) { m.Output.Table.MaxColumns = 1 }},
		{"times as sent", func(m *commandgen.Model, _ string) { m.Output.Table.Time = commandspec.TimeRFC3339 }},
		{"local times", func(m *commandgen.Model, _ string) { m.Output.Table.Time = commandspec.TimeLocal }},
		{"own format", format(commandspec.Format{})},
		{"own format, id", format(commandspec.Format{Columns: commandspec.Columns("id")})},
		{"own format, name", format(commandspec.Format{Columns: commandspec.Columns("name")})},
	}
	for _, sh := range shapes {
		t.Run(sh.name, func(t *testing.T) {
			t.Parallel()
			sdl := "type Query { x: " + sh.typ + " } type T { id: ID! name: String at: When in: T } type P { items: [T!]! total: Int } type O { a: T b: T } scalar When"
			use := func(s setting) commandgen.Option {
				return hook(func(m *commandgen.Model) error {
					if sh.sel != "" {
						if err := m.Select(m.Command("x"), sh.sel); err != nil {
							return err
						}
					}
					s.make(m, sh.from)
					return nil
				})
			}
			// Columns the answer cannot have are no setting of it.
			fits := slices.DeleteFunc(slices.Clone(settings), func(s setting) bool {
				_, err := buildWith(t, sdl, commandgen.Config{Scalars: map[string]string{"When": commandspec.ArgTime}}, use(s))
				return err != nil
			})
			compared := 0
			for _, a := range fits {
				for _, b := range fits {
					was, now, changes := changesOf(t, sdl, sdl, use(a), use(b))
					if told(changes, "x") {
						continue
					}
					for _, args := range [][]string{{"x", "-o", "table"}, {"x", "-o", "own"}} {
						before, after := replayed(t, was, `{"x":`+sh.answer+`}`, args...), replayed(t, now, `{"x":`+sh.answer+`}`, args...)
						if before != "" {
							compared++
						}
						if lost := lostColumn(before, after); lost != "" {
							t.Errorf("%s to %s: %v printed %q and prints %q now (%s), and Changes says nothing", a.name, b.name, args, before, after, lost)
						}
					}
				}
			}
			if compared == 0 {
				t.Error("every pair is told, or nothing printed: the test asks nothing")
			}
		})
	}
}

// lostColumn is what a script that reads a table by its titles finds no
// more, or finds other cells in; "" for nothing.
func lostColumn(before, after string) string {
	cells := func(out string) map[string][]string {
		at := map[string][]string{}
		_, table, _ := strings.Cut(out, "\n") // the line of what was sent
		var titles []string
		for i, line := range strings.Split(strings.TrimSuffix(table, "\n"), "\n") {
			row := strings.Split(line, "  ")
			row = slices.DeleteFunc(row, func(s string) bool { return s == "" })
			for j := range row {
				row[j] = strings.TrimSpace(row[j])
				if i == 0 {
					titles = append(titles, row[j])
					at[row[j]] = nil
				} else if j < len(titles) {
					at[titles[j]] = append(at[titles[j]], row[j])
				}
			}
		}
		return at
	}
	if before == "" {
		return ""
	}
	was, now := cells(before), cells(after)
	for _, title := range sortedKeys(was) {
		if got, ok := now[title]; !ok || !slices.Equal(got, was[title]) {
			return title
		}
	}
	return ""
}
