package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// jsonFieldsSDL has an input object with a field of every scalar kind
// (String, ID, Int, Float, Boolean, an enum, scalars mapped to a time, a
// date, a whole number past Int (Big), JSON, and one left unmapped), at
// the top, in a nested object and in the items of a list of objects, and
// a list of Int. put takes it as an argument (the whole-object flag and
// field flags), putMany as a list (a JSON flag), putSecret as a secret
// whole object (stdin only).
const jsonFieldsSDL = `
scalar DateTime
scalar Date
scalar Big
scalar Blob
scalar JSON
enum Genre { FICTION HISTORY }
input Leaf { s: String id: ID i: Int f: Float b: Boolean e: Genre t: DateTime d: Date big: Big blob: Blob j: JSON is: [Int!] }
input Top { s: String id: ID i: Int f: Float b: Boolean e: Genre t: DateTime d: Date big: Big blob: Blob j: JSON is: [Int!] leaf: Leaf leaves: [Leaf!] }
type Out { id: ID! }
type Query { ping: String }
type Mutation { put(input: Top!): Out! putMany(items: [Top!]!): Out! putSecret(input: Top!): Out! }
`

// jsonFieldsList is the list of jsonFieldsSDL, with a custom command that
// sends what the test gives it through Ctx.Call.
func jsonFieldsList(t *testing.T) []byte {
	return genListWith(t, jsonFieldsSDL, commandgen.Config{Scalars: map[string]string{"DateTime": commandspec.ArgTime, "Date": commandspec.ArgDate, "Big": commandspec.ArgInt, "JSON": commandspec.ArgJSON}}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Field("putSecret").Whole("input").Secret = true
		m.Add(&commandspec.Command{Name: "probe call", Kind: commandspec.KindCustom, Summary: "Send through Ctx.Call", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}})
		return nil
	}))
}

// jsonRun is one run: its exit, stderr and the variables sent (nil: none
// was), numbers exact.
type jsonRun struct {
	code   int
	stderr string
	sent   map[string]any
}

func runJSONFields(t *testing.T, list []byte, stdin, command string, vars map[string]any, args ...string) jsonRun {
	t.Helper()
	return runJSONList(t, decodeList(t, list), stdin, command, vars, args...)
}

// runJSONList is runJSONFields of a decoded list (Mount works on a copy).
func runJSONList(t *testing.T, list *commandspec.List, stdin, command string, vars map[string]any, args ...string) jsonRun {
	t.Helper()
	var out, errOut bytes.Buffer
	var sent map[string]any
	a, err := Mount(appRoot(), list, Options{
		Send: func(_ context.Context, _ *cobra.Command, req Request) (*Response, error) {
			b, _ := json.Marshal(req.Variables)
			d := json.NewDecoder(bytes.NewReader(b))
			d.UseNumber()
			_ = d.Decode(&sent)
			return &Response{Data: json.RawMessage(`{"put":{"id":"1"},"putMany":{"id":"1"},"putSecret":{"id":"1"}}`)}, nil
		},
		Stdin: strings.NewReader(stdin), Stdout: &out, Stderr: &errOut, Terminal: &Terminal{},
		Now: func() time.Time { return time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatal(err)
	}
	a.Handle("probe call", func(c *Ctx) error {
		_, err := c.Call(command, vars)
		return err
	})
	return jsonRun{code: a.Run(args), stderr: errOut.String(), sent: sent}
}

// jsonFieldCase is one value of one field: the value as JSON text, and
// the variable it sends as JSON ("" when it is refused).
type jsonFieldCase struct {
	field, value, want string
}

// jsonFieldCases are good and bad values of every field kind. A number
// given for an ID is sent as its text (GraphQL takes a whole number for
// an ID); a String takes only text; Int is GraphQL's 32-bit range, while
// a scalar mapped to a whole number (Big) takes any; an unmapped custom
// scalar takes any JSON, which the server reads.
var jsonFieldCases = []jsonFieldCase{
	{"s", `"abc"`, `"abc"`},
	{"s", `""`, `""`},
	{"s", `5`, ""},
	{"s", `true`, ""},
	{"s", `{"x":1}`, ""},
	{"s", `["a"]`, ""},
	{"id", `"7"`, `"7"`},
	{"id", `7`, `"7"`},
	{"id", `99999999999999999999`, `"99999999999999999999"`},
	{"id", `1.5`, ""},
	{"id", `true`, ""},
	{"id", `{"x":1}`, ""},
	{"id", `["7"]`, ""},
	{"i", `5`, `5`},
	{"i", `"5"`, `5`},
	{"i", `-2147483648`, `-2147483648`},
	{"i", `2147483648`, ""},
	{"i", `99999999999999999999`, ""},
	{"i", `1.5`, ""},
	{"i", `true`, ""},
	{"i", `"abc"`, ""},
	{"i", `{"x":1}`, ""},
	{"f", `1.5`, `1.5`},
	{"f", `"x"`, ""},
	{"f", `true`, ""},
	{"b", `true`, `true`},
	{"b", `"maybe"`, ""},
	{"b", `1`, ""},
	{"e", `"fiction"`, `"FICTION"`},
	{"e", `"nope"`, ""},
	{"e", `1`, ""},
	{"t", `"2026-12-01"`, `"2026-12-01T00:00:00Z"`},
	{"t", `"bad"`, ""},
	{"t", `5`, ""},
	{"d", `"2026-12-01"`, `"2026-12-01"`},
	{"d", `"bad"`, ""},
	{"big", `99999999999999999999`, `99999999999999999999`},
	{"big", `"x"`, ""},
	{"blob", `5`, `5`},
	{"blob", `{"x":[1]}`, `{"x":[1]}`},
	{"j", `{"a":1}`, `{"a":1}`},
	{"is", `[1,2]`, `[1,2]`},
	{"is", `["x"]`, ""},
	{"is", `[1,2147483648]`, ""},
	{"zz", `1`, ""},
}

// TestJSONInputChecksEveryField: an input object given as JSON is checked
// at every field, at every depth (a top field, a nested object's field, a
// field of a list item), whichever way it comes in (--input-json inline,
// @file and stdin, a secret object's --input-json-stdin, a list
// argument's JSON flag, Ctx.Call by object and by list, api graphql's
// --var and --var-stdin): a value of the
// wrong kind for a String, ID, Int, Float, Boolean, enum or mapped scalar,
// an Int past GraphQL's range and a field the type does not have are exit
// 2 before anything is sent, naming the field's path; a good value sends
// what a field flag would. Blind test 4, E2.
func TestJSONInputChecksEveryField(t *testing.T) {
	t.Parallel()
	list := jsonFieldsList(t)
	file := filepath.Join(t.TempDir(), "input.json")
	depths := []struct {
		name string
		wrap func(field, value string) string
		path string
		at   func(top map[string]any) any
	}{
		{"top", func(f, v string) string { return `{"` + f + `":` + v + `}` }, "", func(top map[string]any) any { return top }},
		{"nested", func(f, v string) string { return `{"leaf":{"` + f + `":` + v + `}}` }, ".leaf", func(top map[string]any) any { return top["leaf"] }},
		{"list item", func(f, v string) string { return `{"leaves":[{"s":"ok"},{"` + f + `":` + v + `}]}` }, ".leaves[1]", func(top map[string]any) any {
			l, _ := top["leaves"].([]any)
			if len(l) < 2 {
				return nil
			}
			return l[1]
		}},
	}
	for _, tc := range jsonFieldCases {
		for _, d := range depths {
			obj := d.wrap(tc.field, tc.value)
			var data map[string]any
			dec := json.NewDecoder(strings.NewReader(obj))
			dec.UseNumber()
			if err := dec.Decode(&data); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, []byte(obj), 0o600); err != nil {
				t.Fatal(err)
			}
			type way struct {
				name, stdin, command string
				vars                 map[string]any
				args                 []string
				list                 bool
				base                 string // the error's path to the object, when not input or items[0]
			}
			for _, w := range []way{
				{name: "inline", args: []string{"put", "--input-json", obj}},
				{name: "@file", args: []string{"put", "--input-json", "@" + file}},
				{name: "stdin", stdin: obj, args: []string{"put", "--input-json", "-"}},
				{name: "secret stdin", stdin: obj, args: []string{"put-secret", "--input-json-stdin"}},
				{name: "list flag", args: []string{"put-many", "--items", obj}, list: true},
				{name: "Call", command: "put", vars: map[string]any{"input": data}, args: []string{"probe", "call"}},
				{name: "Call list", command: "put-many", vars: map[string]any{"items": []any{data}}, args: []string{"probe", "call"}, list: true},
				{name: "api --var", args: []string{"api", "graphql", "--query", putDoc, "--var", "input=" + obj}, base: "--var input"},
				{name: "api --var-stdin", stdin: obj, args: []string{"api", "graphql", "--query", putDoc, "--var-stdin", "input"}, base: "--var-stdin input"},
				{name: "api --var list", args: []string{"api", "graphql", "--query", putManyDoc, "--var", "items=[" + obj + "]"}, list: true, base: "--var items[0]"},
			} {
				r := runJSONFields(t, list, w.stdin, w.command, w.vars, w.args...)
				base := "input"
				if w.list {
					base = "items[0]"
				}
				if w.base != "" {
					base = w.base
				}
				what := fmt.Sprintf("%s %s=%s at %s via %s", tc.field, tc.field, tc.value, d.name, w.name)
				if tc.want == "" {
					path := base + d.path + "." + tc.field
					if tc.field == "zz" {
						path = base + d.path + ` has no field \"zz\"` // as the JSON line quotes it
					}
					named := strings.Contains(r.stderr, path)
					if w.name == "secret stdin" {
						// A secret object's words are withheld from an
						// error line, its keys too: any name of the path
						// may show as (not shown).
						named = withheldPath(path).MatchString(r.stderr)
					}
					if r.code != commandspec.ExitUsage || r.sent != nil || !named {
						t.Errorf("%s: exit %d, sent %v; want exit 2 naming %s, nothing sent: %s", what, r.code, r.sent, path, r.stderr)
					}
					continue
				}
				if r.code != 0 || r.sent == nil {
					t.Errorf("%s: exit %d, want 0: %s", what, r.code, r.stderr)
					continue
				}
				var top map[string]any
				if w.list {
					items, _ := r.sent["items"].([]any)
					if len(items) == 1 {
						top, _ = items[0].(map[string]any)
					}
				} else {
					top, _ = r.sent["input"].(map[string]any)
				}
				parent, _ := d.at(top).(map[string]any)
				got, _ := json.Marshal(parent[tc.field])
				if string(got) != tc.want {
					t.Errorf("%s: sent %s, want %s", what, got, tc.want)
				}
			}
		}
	}
}

// putDoc and putManyDoc send put and putMany through api graphql, the
// object as a variable.
const (
	putDoc     = `mutation($input: Top!) { put(input: $input) { id } }`
	putManyDoc = `mutation($items: [Top!]!) { putMany(items: $items) { id } }`
)

// withheldPath matches an error's path in which any name or index may be
// withheld as (not shown).
func withheldPath(path string) *regexp.Regexp {
	return regexp.MustCompile(regexp.MustCompile(`[A-Za-z0-9_]+`).ReplaceAllString(regexp.QuoteMeta(path), `(?:$0|\(not shown\))`))
}
