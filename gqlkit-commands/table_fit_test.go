package commands

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// tableFitSDL has rows with no plain field (a line is two amounts), a
// scalar answer, a list of scalars and rows with columns.
const tableFitSDL = `type Money { amount: Float! currency: String! }
type Line { price: Money! tax: Money! }
type Widget { id: ID! name: String! }
type Query { lines: [Line!]! ping: String! tags: [String!]! widgets: [Widget!]! }`

// tableFitEnv is a terminal env that answers every query of tableFitSDL.
func tableFitEnv(t *testing.T) *env {
	t.Helper()
	e := newEnv(t, genList(t, tableFitSDL))
	e.tty = [3]bool{true, true, true}
	e.fake.on("lines", `[{"price":{"amount":10,"currency":"EUR"},"tax":{"amount":2,"currency":"EUR"}},{"price":{"amount":5,"currency":"EUR"},"tax":{"amount":1,"currency":"EUR"}}]`)
	e.fake.on("ping", `"pong"`)
	e.fake.on("tags", `["red","blue"]`)
	e.fake.on("widgets", `[{"id":"w1","name":"Sprocket"},{"id":"w2","name":"Gear"}]`)
	return e
}

// G5: a table whose rows have no plain field printed blank lines and
// exited 0. The terminal's default table falls back to JSON; a table asked
// for with -o table is a usage error that says why and what to use.
func TestTableOfRowsWithNoPlainFields(t *testing.T) {
	t.Parallel()
	e := tableFitEnv(t)
	r := e.run("", "line", "list")
	if r.code != 0 || !strings.Contains(r.stdout, `"amount": 10`) || strings.TrimSpace(r.stdout) == "" {
		t.Errorf("default on a terminal: exit %d, want 0 and the rows as JSON:\n%q\n%s", r.code, r.stdout, r.stderr)
	}
	for _, args := range [][]string{
		{"line", "list", "-o", "table"},
		{"line", "list", "-o", "table", "--select", "price { amount }"},
	} {
		r := e.run("", args...)
		if r.code != commandspec.ExitUsage {
			t.Errorf("%v: exit %d, want %d:\n%q", args, r.code, commandspec.ExitUsage, r.stdout)
			continue
		}
		if el := r.errLine(t); el.Code != commandspec.CodeUsage || !strings.Contains(el.Message, "no plain fields") || !strings.Contains(el.Message, "-o json") || !strings.Contains(el.Message, "--select") {
			t.Errorf("%v: error %+v", args, el)
		}
		if r.stdout != "" {
			t.Errorf("%v: printed %q before refusing", args, r.stdout)
		}
	}
	// In a pipe the default is JSON already; a table asked for is refused.
	e.tty = [3]bool{}
	if r := e.run("", "line", "list", "-o", "table"); r.code != commandspec.ExitUsage {
		t.Errorf("piped -o table: exit %d, want %d", r.code, commandspec.ExitUsage)
	}
	// Rows with plain fields still print their table.
	e.tty = [3]bool{true, true, true}
	if r := e.run("", "widget", "list"); r.code != 0 || r.stdout != "ID  NAME\nw1  Sprocket\nw2  Gear\n" {
		t.Errorf("widget list: exit %d:\n%q", r.code, r.stdout)
	}
}

// G10: a scalar answer's table had a VALUE header and no --no-headers to
// drop it (--no-headers is only where rows exist). A table of plain values
// has no header row.
func TestScalarTableHasNoHeader(t *testing.T) {
	t.Parallel()
	e := tableFitEnv(t)
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"ping", "get", "-o", "table"}, "pong\n"},
		{[]string{"tag", "list"}, "red\nblue\n"},
		{[]string{"tag", "list", "-o", "table"}, "red\nblue\n"},
	} {
		if r := e.run("", tc.args...); r.code != 0 || r.stdout != tc.want {
			t.Errorf("%v: exit %d, stdout %q, want %q (%s)", tc.args, r.code, r.stdout, tc.want, r.stderr)
		}
	}
	if r := e.run("", "ping", "get", "--no-headers"); r.code != commandspec.ExitUsage {
		t.Errorf("ping --no-headers: exit %d; a scalar command has no --no-headers", r.code)
	}
}

// G15: a --jq result that does not fit the table's columns ended as exit 1
// api_error, though the API answered. It is found only once the answer has
// come, so it is exit 12 output_failed (B1): the request ran. A plain
// result (.[].id) prints alone since D13 (TestTableJQResultsOneRule); a
// list that mixes rows and a plain value still does not fit.
func TestJQResultNotFittingTheTable(t *testing.T) {
	t.Parallel()
	e := tableFitEnv(t)
	r := e.run("", "widget", "list", "-o", "table", "--jq", "[.[0], 1]")
	if r.code != commandspec.ExitOutputFailed {
		t.Fatalf("exit %d, want %d: %s", r.code, commandspec.ExitOutputFailed, r.stderr)
	}
	if el := r.errLine(t); el.Code != commandspec.CodeOutputFailed || !strings.Contains(el.Message, "--jq") || !strings.Contains(el.Message, "some rows of the --jq result are objects and some are not") {
		t.Errorf("error %+v", el)
	}
	// Results that are rows still print as a table.
	if r := e.run("", "widget", "list", "-o", "table", "--jq", "[.[] | select(.id == \"w2\")]"); r.code != 0 || r.stdout != "ID  NAME\nw2  Gear\n" {
		t.Errorf("rows through --jq: exit %d %q %s", r.code, r.stdout, r.stderr)
	}
}

// TestListOfListsHintPrints (blind test 7, I21 follow-up): the line the
// summary gives for a list of lists prints a row per item, at any depth,
// past a list that is null.
func TestListOfListsHintPrints(t *testing.T) {
	t.Parallel()
	const sdl = `type W { id: ID! } type Query { grid: [[W!]!]! cube: [[[W!]!]!]! holes: [[W]] deep: [[[W]!]] }`
	config := commandgen.Config{Naming: commandgen.Naming{Command: commandgen.GroupVerb()}}
	name := func(m *commandgen.Model) error { m.App.Name = "acme"; return nil }
	res, err := buildWith(t, sdl, config, hook(name))
	if err != nil {
		t.Fatal(err)
	}
	line := regexp.MustCompile(`make every item a row, with columns, a jq path each, in a hook: c\.Output = &commandspec\.CommandOutput\{From: "([^"]+)", Columns: commandspec\.Columns\("([^"]+)"\)\}$`)
	from := map[string][]string{}
	for _, h := range res.Summary.Hints {
		if s := line.FindStringSubmatch(h.Text); s != nil {
			from[h.Command] = s[1:]
		}
	}
	list := genListWith(t, sdl, config, hook(name), hook(func(m *commandgen.Model) error {
		for command, s := range from {
			m.Command(command).Output = &commandspec.CommandOutput{From: s[0], Columns: commandspec.Columns(s[1])}
		}
		return nil
	}))
	for field, data := range map[string]string{
		"grid": `[[{"id":"w1"}],[{"id":"w2"},{"id":"w3"}]]`, "cube": `[[[{"id":"w1"}]],[[{"id":"w2"}],[{"id":"w3"}]]]`,
		"holes": `[[{"id":"w1"}],null,[{"id":"w2"},{"id":"w3"}]]`, "deep": `[null,[[{"id":"w1"}],[{"id":"w2"},{"id":"w3"}]]]`,
	} {
		command := ""
		for _, c := range res.Model.Commands {
			if c.Field == field {
				command = c.Name
			}
		}
		if from[command] == nil {
			t.Errorf("%s: no line to paste in %v", field, res.Summary.Hints)
			continue
		}
		for _, answer := range []string{data, "[]", "[[]]"} {
			e := newEnv(t, list)
			e.fake.on(field, answer)
			r := e.run("", append(strings.Fields(command), "-o", "table")...)
			want := []string{}
			if answer == data {
				want = []string{"w1", "w2", "w3"}
			}
			if got := strings.Fields(r.stdout); r.code != 0 || !slices.Equal(got[min(1, len(got)):], want) {
				t.Errorf("%s of %s: exit %d %s\n%s", field, answer, r.code, r.stderr, r.stdout)
			}
		}
	}
}
