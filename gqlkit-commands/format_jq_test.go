package commands

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// jqPlacesSDL answers every shape, by a query and by a mutation.
const jqPlacesSDL = `
scalar JSON
enum Kind { BIG SMALL }
type Owner { name: String title: String }
type Item { id: ID! name: String count: Int owner: Owner tags: [String!]! }
type Page { items: [Item!]! total: Int! }
type Query { flag: Boolean word: String count: Int size: Float code: ID kind: Kind item: Item items: [Item!] words: [String!] grid: [[Item!]] page: Page json: JSON rows(limit: Int, offset: Int): Page }
type Mutation { doFlag: Boolean doWord: String doCount: Int doSize: Float doCode: ID doKind: Kind doItem: Item doItems: [Item!] doWords: [String!] doGrid: [[Item!]] doPage: Page doJson: JSON }`

// jqAnswers are the shapes with answers the API may give each: enough of
// them that jq which works for some answer works for one of these.
var jqAnswers = map[string][]string{
	"flag":  {`true`, `false`, `null`},
	"word":  {`"n1"`, `"3"`, `"{}"`, `null`},
	"count": {`3`, `0`, `null`},
	"size":  {`3`, `2.5`, `null`},
	"code":  {`"i1"`, `"3"`, `null`},
	"kind":  {`"BIG"`, `null`},
	"item":  {jqItem, `{"id":"3","name":"3","count":1,"owner":{"name":"3","title":null},"tags":["3"]}`, `{"id":"i2","name":null,"count":null,"owner":null,"tags":[]}`, `{"id":"i4","name":null,"count":3,"owner":null,"tags":[]}`, `null`},
	"items": {`[{"id":"i4","name":null,"count":3,"owner":null,"tags":[]}]`, `[` + jqItem + `]`, `[]`, `[{"id":"i2","name":null,"count":null,"owner":null,"tags":[]}]`, `[{"id":"3","name":"3","count":1,"owner":{"name":"3","title":null},"tags":["3"]}]`, `null`},
	"words": {`["n1","n2"]`, `["3"]`, `[]`, `null`},
	"grid":  {`[[` + jqItem + `]]`, `[[]]`, `[null]`, `[[null]]`, `null`},
	"page":  {`{"items":[` + jqItem + `],"total":1}`, `{"items":[],"total":0}`, `null`},
	"json":  {jqItem, `[` + jqItem + `]`, `"n1"`, `3`, `{"items":[` + jqItem + `]}`, `[3]`, `{"title":"t","label":"l"}`, `["n1"]`, `"3"`, `[[` + jqItem + `]]`},
	"rows":  {`{"items":[` + jqItem + `],"total":1}`, `{"items":[],"total":0}`, `{"items":[{"id":"i4","name":null,"count":3,"owner":null,"tags":[]}],"total":1}`, `{"items":[{"id":"3","name":"3","count":1,"owner":null,"tags":[]}],"total":1}`, `{"items":[{"id":"i2","name":null,"count":null,"owner":null,"tags":[]}],"total":1}`, `null`},
}

const jqItem = `{"id":"i1","name":"n1","count":3,"owner":{"name":"o1","title":"t1"},"tags":["t1","t2"]}`

// jqForms is every way of writing jq that reads a field, one that is not
// there, or nothing: what a Path, a Key, a Value, a column or --jq may be.
var jqForms = []string{
	`.name`, `."name"`, `.["name"]`, `(.name)`, `. | .name`, `.name?`, `.owner.name`, `.tags[0]`, `.count`,
	`.name // .id`, `.id // .name`, `.name // "none"`, `.zork // .id`, `.zork // .label`, `.zork // "none"`, `(.zork // .label) // .id`, `.owner.name // .id`, `(.name | .zork)? // "none"`,
	`if .name then .name else .id end`, `if .zork then .name else .label end`, `if .name then .name end`, `if .count > 1 then "many" else "few" end`, `if type == "object" then .id else . end`,
	`try .name catch "none"`, `try .name`, `try error("x") catch .`, `error`, `error("x")`,
	`"P_" + .name`, `"\(.name)"`, `"P_\(.name // .id)"`, `[.name, .id] | join("-")`, `.name + 1`, `.count + 1`, `-.name`, `.name * 2`, `.name == "n1"`,
	`.name | ascii_upcase`, `.name | length`, `.name | tonumber`, `.count | tostring`, `.name | keys`, `.name | test("n")`, `.owner | keys | join(",")`, `.tags | join(",")`, `.tags | first`, `.tags | length`,
	`.`, `length`, `type`, `tostring`, `tojson`, `not`, `keys | length`, `has("name")`, `ascii_downcase`, `tonumber`, `fromjson`, `@base64`, `@text "P_\(.name)"`,
	`.[0]`, `.[0].id`, `.[0].zork`, `map(.id) | join(",")`, `.[0:1]`, `[.[] | .id?] | length`, `first(.[]?)`, `[.[].id] | join(",")`,
	`.name as $n | $n`, `. as {name: $n} | $n`, `def f: .name; f`, `def f(g): g | g; f(.owner) | .name`, `reduce .name as $n (""; . + ($n // ""))`, `limit(1; .name)`, `first(.name, .id)`,
	`select(.name) | .name`, `select(.zork) | .name`, `del(.name) | .id`, `(.name |= "x") | .name`, `{id} | .id`, `{id} | .name`, `{n: .name} | .n`, `to_entries | length`, `with_entries(.) | .id`, `.zork`, `.zork.a`, `.zork | length`, `.owner.zork`,
	`.name | @tsv`, `. | @csv`, `.tags | @csv`, `[.id, .count] | @csv`, `.name - "a"`, `1/0`, `.count / 0`, `.name | todate`, `.count | todate`, `.name | contains(1)`, `.name | contains("n")`, `.count | length`, `.name | nth(0)`, `.tags | getpath([0])`,
	`.count | @json`, `.name | sub("a"; "b")`, `.name | sub("a"; 1)`, `.name | ltrimstr(1)`, `.name | split(1)`, `.count | implode`, `.owner | from_entries`, `.name | .[0:2]`, `.name | fromdate`, `.name | flatten`, `.owner | flatten`, `.tags | add`, `.count | add`, `.name + .count`, `.tags - ["t1"]`, `.tags - "t1"`,
	`.items | length`, `.items[0].id`, `.items | map(.id) | join(",")`, `.total`, `.title`, `.. | .id? // empty | strings`,
}

// jqFromForms is every way a From may find the rows.
var jqFromForms = []string{
	`.items`, `.`, `.zork`, `.items // []`, `.zork // .items`, `.zork // []`, `.items // .rows`, `if .items then .items else [] end`, `if .zork then .items else .rows end`, `[.items[]]`, `.items | map(.)`,
	`[.]`, `[.items[] | select(.name)]`, `try .items catch []`, `.items?`, `[.items[].owner]`, `.owner`, `.items[0].owner`, `map(.)`, `[.[]]`, `.total`, `.items | first`, `error`,
}

// quiet are the ways jq asks for nothing where it finds nothing: a run that
// prints nothing then did what it was told.
var quiet = []string{"?", "try", "select", "empty", "// []", "else []", "catch []"}

// jqUntold are the forms whose fate hangs on a value, not on what is there,
// so a run of them may be sent and end with exit 12: what a text holds, a
// text's first character, a type only a schema tells (an ID is text or a
// number), and what jq makes of an object it changed.
var jqUntold = []string{". | @csv", "tonumber", "fromdate", "from_entries", "fromjson", ".[0].", "type ==", "del(", "reduce", "with_entries", "|= ", "[.name, .id] | join", "| strings"}

// jqPlace is one place a list takes jq that an answer is read with.
type jqPlace struct {
	name  string
	forms []string
	put   func(l *commandspec.List, c *commandspec.Command, jq string)
	args  func(jq string) []string
}

func jqPlaces() []jqPlace {
	format := func(name string, forms []string, f func(jq string) *commandspec.Format) jqPlace {
		return jqPlace{name: name, forms: forms,
			put: func(l *commandspec.List, _ *commandspec.Command, jq string) {
				l.Output.Formats = map[string]*commandspec.Format{"x": f(jq)}
			},
			args: func(string) []string { return []string{"-o", "x"} }}
	}
	return []jqPlace{
		format("Path", jqForms, func(jq string) *commandspec.Format {
			return &commandspec.Format{Kind: commandspec.FormatLines, Path: jq}
		}),
		format("Key", jqForms, func(jq string) *commandspec.Format {
			return &commandspec.Format{Kind: commandspec.FormatKeyValue, Key: jq, Value: `"v"`, Style: commandspec.KVJSON}
		}),
		format("Key of a variable", []string{".id", ".name // .id", ".count", ".tags", ".owner", ".total", ".items", `"P_\(.count)"`, ".tags | length", "{id}"}, func(jq string) *commandspec.Format {
			return &commandspec.Format{Kind: commandspec.FormatKeyValue, Key: jq, Value: `"v"`}
		}),
		format("Value", jqForms, func(jq string) *commandspec.Format {
			return &commandspec.Format{Kind: commandspec.FormatKeyValue, Key: `"k"`, Value: jq}
		}),
		format("From", jqFromForms, func(jq string) *commandspec.Format {
			return &commandspec.Format{Kind: commandspec.FormatKeyValue, From: jq, Key: `"k"`, Value: ".name"}
		}),
		format("table From", jqFromForms, func(jq string) *commandspec.Format {
			return &commandspec.Format{Kind: commandspec.FormatTable, From: jq, Columns: commandspec.Columns("name")}
		}),
		format("format column", jqForms, func(jq string) *commandspec.Format {
			return &commandspec.Format{Kind: commandspec.FormatTable, Columns: []commandspec.Column{{Title: "X", Path: jq}}}
		}),
		{name: "command column", forms: jqForms, put: func(_ *commandspec.List, c *commandspec.Command, jq string) {
			c.Output = &commandspec.CommandOutput{Columns: []commandspec.Column{{Title: "X", Path: jq}}}
		}, args: func(string) []string { return []string{"-o", "table"} }},
		{name: "--jq", forms: slices.Concat(jqForms, jqFromForms), put: func(*commandspec.List, *commandspec.Command, string) {},
			args: func(jq string) []string { return []string{"--jq", jq} }},
	}
}

// TestJQThatCannotPrintIsRefusedBeforeSending (class guard, I9 of blind
// test 7): every form of jq × every place a list takes one × every shape of
// an answer × a query and a mutation × answers the API may give. Where one
// of the answers prints, the run is never refused: it prints, or ends with
// exit 12 and nothing on stdout for an answer only the run could tell.
// Where none does, whatever form the jq has, nothing is sent (exit 2).
//
// TestEveryFormatFitsOrIsRefused missed this: its formats only had plain
// paths, and the runner read no other jq before sending.
func TestJQThatCannotPrintIsRefusedBeforeSending(t *testing.T) {
	matrix(t)
	t.Parallel()
	list := genListWith(t, jqPlacesSDL, commandgen.Config{Scalars: map[string]string{"JSON": commandspec.ArgJSON}}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		return m.Page(m.Field("rows"), commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset", Items: ".items"})
	}))
	base := decodeList(t, list)
	names := map[string]string{}
	for _, c := range base.Commands {
		if c.Field != "" {
			names[c.Field] = c.Name
		}
	}
	for _, place := range jqPlaces() {
		for _, jq := range place.forms {
			t.Run(place.name+" "+strings.ReplaceAll(jq, "/", "|"), func(t *testing.T) {
				t.Parallel()
				for _, shape := range sortedKeys(jqAnswers) {
					for _, field := range []string{shape, "do" + strings.ToUpper(shape[:1]) + shape[1:]} {
						if names[field] == "" {
							continue // a page's rows have no mutation
						}
						l := decodeList(t, list)
						c := l.Command(names[field])
						place.put(l, c, jq)
						var printed, refused, late []string
						for _, answer := range jqAnswers[shape] {
							s := &modelServer{schema: modelSchema(t, jqPlacesSDL)}
							s.fail = func(_ int, req Request, _ *Response) (*Response, error) {
								return &Response{Data: picked(req.Document, json.RawMessage(`{"`+field+`":`+answer+`}`))}, nil
							}
							r := runModelApp(t, l, s, nil, nil, append(strings.Fields(c.Name), place.args(jq)...)...)
							sent := len(s.requests)
							switch {
							case r.code == 0 && strings.TrimSpace(r.stdout) != "":
								printed = append(printed, answer)
							case r.code == 0 && (place.name == "--jq" || holdsAny(jq, quiet)):
								printed = append(printed, answer)
							case r.code == 0, r.code == commandspec.ExitNotFound && answer == "null":
							case r.code == commandspec.ExitUsage && sent == 0:
								refused = append(refused, answer+": "+r.stderr)
							case r.code == commandspec.ExitOutputFailed && r.stdout == "":
								late = append(late, answer+": "+r.stderr)
							default:
								t.Errorf("%s answered %s: exit %d, %d requests: %q %s", field, answer, r.code, sent, r.stdout, r.stderr)
							}
						}
						if len(printed) > 0 && len(refused) > 0 {
							t.Errorf("%s: refused before sending, and %s prints: %s", field, printed[0], refused[0])
						}
						// A custom scalar holds anything.
						if len(printed) == 0 && len(refused) == 0 && shape != "json" && !holdsAny(jq, jqUntold) {
							t.Errorf("%s: no answer prints, and it was sent: %v", field, late)
						}
					}
				}
			})
		}
	}
}

func holdsAny(text string, any []string) bool {
	return slices.ContainsFunc(any, func(part string) bool { return strings.Contains(text, part) })
}
