package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

const tableFieldsSDL = `
scalar Map
enum Color { RED BLUE }
interface Thing { id: ID! map: Map tags: [String] }
type Boat implements Thing { id: ID! map: Map maps: [Map] tags: [String] color: Color n: Float owner: Owner sails: Int }
type Car implements Thing { id: ID! map: Map tags: [String] doors: Int }
type Owner { name: String }
type Boats { items: [Boat] next: String }
type Query {
  boat: Boat
  boats: [Boat]
  page(first: Int, after: String): Boats!
  thing: Thing
  things: [Thing]
  names: [String]
  cars: [Car]
}
type Mutation { make: Boat }`

// tableFieldValues are values of a Map, which may be anything, and what
// a cell shows of each.
var tableFieldValues = map[string]string{`{"a":1}`: `{"a":1}`, `[1,2]`: "[1,2]", `"text"`: "text", "7": "7", "null": "", "true": "true"}

// Blind test 9 (K30, K58, class guard): the columns a table makes itself are
// the scalar fields that were asked for, whatever the answer holds: a
// custom scalar that is an object or a list has its column (as JSON), a
// list or an object that is null has none, and no rows print the header
// still. One object, a list, a page, all pages and a mutation × the
// command's own fields and --select × what the custom scalar holds × rows
// and none.
func TestATableHasTheFieldsAskedFor(t *testing.T) {
	matrix(t)
	t.Parallel()
	list := genListWith(t, tableFieldsSDL, commandgen.Config{}, hook(func(m *commandgen.Model) error {
		return m.Page(m.Field("page"), commandspec.PagingSpec{Style: commandspec.PagingCursor, Limit: "first", Cursor: "after", Next: ".next", Items: ".items"})
	}))
	selects := map[string]string{
		"": "ID MAP COLOR N SAILS", "id map": "ID MAP", "map id": "MAP ID", "id tags map": "ID MAP", "id maps owner { name }": "ID", "m: map k: color __typename": "M K TYPENAME",
		"id ... on Boat { map }": "ID MAP", "tags": "", "owner { name }": "",
	}
	many := map[string]string{"boat": "", "make": "", "boats": "[%s]", "page": `{"items":[%s],"next":null}`, "page --all": `{"items":[%s],"next":null}`}
	for line, around := range many {
		for sel, header := range selects {
			for value, shown := range tableFieldValues {
				for _, rows := range []int{0, 1, 2} {
					one := around == ""
					if one && rows != 1 {
						continue
					}
					args := append(strings.Fields(line), "-o", "table")
					if sel != "" {
						args = append(args, "--select", sel)
					}
					code, stdout, sent := tableFieldsRun(t, list, args, func(field string) string {
						row := `{"id":"1","map":` + value + `,"m":` + value + `,"k":"RED","maps":[` + value + `],"tags":null,"color":"RED","n":1.5,"owner":null,"sails":2,"__typename":"Boat"}`
						row = strings.Repeat(","+row, rows)
						if !one {
							row = fmt.Sprintf(around, strings.TrimPrefix(row, ","))
						}
						return strings.TrimPrefix(row, ",")
					})
					label := fmt.Sprintf("%q, a map %s, %d rows", args, value, rows)
					if header == "" {
						if code != commandspec.ExitUsage || sent {
							t.Errorf("%s: exit %d, sent %v: %s", label, code, sent, stdout)
						}
						continue
					}
					lines := strings.Split(strings.TrimSuffix(stdout, "\n"), "\n")
					if code != 0 || strings.Join(strings.Fields(lines[0]), " ") != header || len(lines) != rows+1 {
						t.Errorf("%s: exit %d, not %q:\n%s", label, code, header, stdout)
						continue
					}
					if rows > 0 && strings.Contains(header, "M") && !strings.Contains(lines[1], shown) {
						t.Errorf("%s: no %q in %q", label, shown, lines[1])
					}
				}
			}
		}
	}
}

// Where the rows are of several types, a field of one of them is a column
// where a row has it. A --jq result and a list of plain values have no
// known columns, so no rows print nothing; nor do they with --no-headers.
func TestATableOfNoRows(t *testing.T) {
	t.Parallel()
	list := genListWith(t, tableFieldsSDL, commandgen.Config{}, hook(func(m *commandgen.Model) error {
		return m.Select(m.Field("cars"), "doors")
	}))
	for _, tc := range []struct{ line, answer, want string }{
		{"boats", "[]", "ID  MAP  COLOR  N  SAILS\n"},
		{"boats --select id", "[]", "ID\n"},
		{"boats --select id", "null", "ID\n"},
		{"boats --select id,map@skip(if:true)", "[]", "ID\n"},
		{"boats --select id,map@skip(if:true)", `[{"id":"1"}]`, "ID\n1\n"},
		{"cars --select map,tags", `[{"map":{"a":1},"tags":["x"]}]`, "MAP\n{\"a\":1}\n"}, // fields the list has no type of
		{"cars --select map,id", "[]", "MAP  ID\n"},
		{"boats --select id --no-headers", "[]", ""},
		{"boats --no-headers", "[]", ""},
		{"boats --jq .", "[]", ""},
		{"boats --select id --jq .", "[]", ""},
		{"names", "[]", ""},
		{"things --select id...on(Car){doors}", "[]", "ID\n"},
		{"things --select id...on(Car){doors}", `[{"id":"1"}]`, "ID\n1\n"},
		{"things --select id...on(Car){doors}", `[{"id":"1"},{"id":"2","doors":3}]`, "ID  DOORS\n1\n2   3\n"},
	} {
		args := append(strings.Fields(tc.line), "-o", "table")
		for i := range args {
			args[i] = strings.NewReplacer("...on(Car)", " ... on Car ").Replace(args[i])
		}
		if code, got, _ := tableFieldsRun(t, list, args, func(string) string { return tc.answer }); code != 0 || got != tc.want {
			t.Errorf("%s of %s: exit %d %q, not %q", tc.line, tc.answer, code, got, tc.want)
		}
	}
}

// tableFieldsRun runs a command line over an app that gives answer.
func tableFieldsRun(t *testing.T, list []byte, args []string, answer func(field string) string) (code int, stdout string, sent bool) {
	t.Helper()
	var out strings.Builder
	a, err := Mount(&cobra.Command{Use: "acme"}, decodeList(t, list), Options{
		Send: func(_ context.Context, _ *cobra.Command, req Request) (*Response, error) {
			sent = true
			return &Response{Data: json.RawMessage(`{"` + req.Operation + `":` + answer(req.Operation) + `}`)}, nil
		},
		Stdin: strings.NewReader(""), Stdout: &out, Stderr: &out, Terminal: &Terminal{},
	})
	if err != nil {
		t.Fatal(err)
	}
	code = a.Run(args)
	return code, out.String(), sent
}
