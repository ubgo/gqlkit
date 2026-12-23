package commands

import (
	"fmt"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// ownTableSDL answers the same rows as a list, a page, below a field and
// from a mutation, and rows of any JSON.
const ownTableSDL = `scalar Blob
type Item { id: ID! name: String! size: Int! }
type Box { items: [Item!]! }
type Page { rows: [Item!]! totalPages: Int! }
type Query { items: [Item!]! box: Box! rows(page: Int, limit: Int): Page! blobs: [Blob] }
type Mutation { makeItems: [Item!]! runJobs: [Blob] }`

// TestAJQResultOfItsOwnShapeIsATable (class guard, blind test 8, J10): a
// --jq result with other fields than the command's columns read (counts, a
// renamed field, a row per key) was exit 12 once the request had run, or
// lost the fields beside the one they knew. Every shape of a result × a
// list, a page, rows below a field, a mutation × columns the app chose or
// not: rows with every field of the columns go through them, any other
// shows its own; a named format's own columns stay.
func TestAJQResultOfItsOwnShapeIsATable(t *testing.T) {
	t.Parallel()
	const rows = `[{"id":"1","name":"north","size":3},{"id":"2","name":"south","size":4}]`
	for _, columns := range []bool{false, true} {
		list := genListWith(t, ownTableSDL, commandgen.Config{}, hook(func(m *commandgen.Model) error {
			m.App.Name = "acme"
			if err := m.Page(m.Field("rows"), commandspec.PagingSpec{Style: "page", Page: "page", Limit: "limit", Items: ".rows", TotalPages: ".totalPages"}); err != nil {
				return err
			}
			m.Field("box").Output = &commandspec.CommandOutput{From: ".items", Columns: []commandspec.Column{{Title: "ID", Path: ".id"}, {Title: "LABEL", Path: `.name // "-"`}, {Title: "N", Path: ".size"}}}
			m.Output.Formats = map[string]*commandspec.Format{"names": {Kind: commandspec.FormatTable, Columns: []commandspec.Column{{Title: "NAME", Path: ".name"}}}}
			if columns {
				for _, f := range []string{"items", "rows", "makeItems"} {
					m.Field(f).Output = &commandspec.CommandOutput{Columns: []commandspec.Column{{Title: "ID", Path: ".id"}, {Title: "LABEL", Path: `.name // "-"`}, {Title: "N", Path: ".size"}}}
				}
			}
			return nil
		}))
		label := "NAME   SIZE"
		if columns {
			label = "LABEL  N"
		}
		for _, cmd := range []string{"items", "rows --all", "make-items", "box"} {
			e := newEnv(t, list)
			e.fake.on("items", rows)
			e.fake.on("makeItems", rows)
			e.fake.on("box", `{"items":`+rows+`}`)
			e.fake.on("rows", `{"rows":`+rows+`,"totalPages":1}`)
			head, in := label, "."
			if cmd == "box" {
				head, in = "LABEL  N", ".items"
			}
			for jq, want := range map[string]string{
				`.`:                         "ID  " + head + "\n1   north  3\n2   south  4\n",
				`map(select(.size>3))`:      "ID  " + head + "\n2   south  4\n",
				`.[0]`:                      "ID  " + head + "\n1   north  3\n",
				`map({(.name): .size})|add`: "NORTH  SOUTH\n3      4\n",
				`group_by(.name)|map({(.[0].name): {n: length}})|add`:        "KEY    N\nnorth  1\nsouth  1\n",
				`group_by(.size > 3)|map({big: (.[0].size > 3), n: length})`: "BIG    N\nfalse  1\ntrue   1\n",
				`map({name, twice: (.size * 2)})`:                            "NAME   TWICE\nnorth  6\nsouth  8\n",
				`map({id})`:                                                  "ID\n1\n2\n",
				`map({n: .id})`:                                              "N\n1\n2\n",
				`map(.name)`:                                                 "north\nsouth\n",
				`length`:                                                     "2\n",
				`map(select(.size > 9))`:                                     "",
				`map({tags: [.id]})`:                                         "!the rows have no plain fields to show in a table; use -o json",
				`[.[0], 1]`:                                                  "!some rows of the --jq result are objects and some are not",
			} {
				r := e.run("", append(strings.Fields(cmd), "-o", "table", "--jq", in+"|"+jq)...)
				if cmd == "box" && jq == ".[0]" {
					want = "ID  NAME   SIZE\n1   north  3\n" // the columns are for the rows of .items
				}
				why, refused := strings.CutPrefix(want, "!")
				if refused && (r.code != commandspec.ExitOutputFailed || !strings.Contains(r.stderr, why) || strings.Contains(r.stderr, "--select")) || !refused && (r.code != 0 || r.stdout != want) {
					t.Errorf("%s --jq %q, own columns %v: exit %d\n%s\nwant\n%s\n%s", cmd, jq, columns, r.code, r.stdout, want, r.stderr)
				}
			}
			if r := e.run("", append(strings.Fields(cmd), "-o", "names", "--jq", in+"|map({n: .id})")...); r.code != commandspec.ExitOutputFailed || r.stdout != "" {
				t.Errorf("%s: a named table without its fields: exit %d %q", cmd, r.code, r.stdout)
			}
		}
	}
}

// TestADefaultTableGivesWayForMixedRows (class guard, blind test 8, J54):
// rows of objects and plain values together were exit 12 though nobody
// asked for a table, after a mutation too. Every pair of kinds of rows × a
// query and a mutation: with no -o the answer always prints; under -o table
// it prints with no blank row, or is exit 12 with the way out, not jq's
// words.
func TestADefaultTableGivesWayForMixedRows(t *testing.T) {
	t.Parallel()
	list := genListWith(t, ownTableSDL, commandgen.Config{Scalars: map[string]string{"Blob": commandspec.ArgJSON}}, hook(func(m *commandgen.Model) error { m.App.Name = "acme"; return nil }))
	kinds := map[string]string{"object": `{"a":1}`, "text": `"queued"`, "number": `5`, "list": `[2]`, "no plain field": `{"in":{"b":1}}`, "null": `null`, "boolean": `true`, "empty object": `{}`}
	object := map[string]bool{"object": true, "no plain field": true, "empty object": true}
	for one, x := range kinds {
		for other, y := range kinds {
			for field, cmd := range map[string]string{"blobs": "blobs", "runJobs": "run-jobs"} {
				e := newEnv(t, list)
				e.tty = [3]bool{true, true, true}
				e.fake.on(field, "["+x+","+y+"]")
				label := fmt.Sprintf("%s: %s beside %s", cmd, one, other)
				mixed := one != "null" && other != "null" && object[one] != object[other]
				r := e.run("", cmd)
				if r.code != 0 || r.stdout == "" || mixed && !strings.HasPrefix(r.stdout, "[") {
					t.Errorf("%s: exit %d %q %s", label, r.code, r.stdout, r.stderr)
				}
				r = e.run("", cmd, "-o", "table")
				if mixed && r.code == 0 || r.code != 0 && (r.code != commandspec.ExitOutputFailed || r.stdout != "" || strings.Contains(r.stderr, "jq") || !strings.Contains(r.stderr, "use -o json")) {
					t.Errorf("%s, -o table: exit %d %q %s", label, r.code, r.stdout, r.stderr)
				}
			}
		}
	}
}
