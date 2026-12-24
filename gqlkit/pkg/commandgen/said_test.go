package commandgen

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

const saidSDL = `
scalar Time
scalar Day
type Query {
  todos("Most of a page." limit: Int = 20, offset: Int, at: Time, day: Day): [Todo!]!
  older(size: Int, before: ID): Older!
  keys(tls: Tls, o: Opts): String
  under(_: Tls): String
  bare(_: Int): String
  drop(org: ID): String
}
type Mutation { sign(user: User!, pin: String!): Boolean note(text: String, pin: String): Boolean }
type Older { rows: [Todo!]! next: ID }
type Todo { id: ID! }
input Tls { cert: String! key: String }
input Opts { tls: Tls name: String }
input User { name: String pin: String }
`

func said(m *Model) error {
	m.App.Name = "acme"
	m.Field("sign").Arg("pin").Secret, m.Field("note").Arg("pin").Secret = true, true
	m.Field("sign").Arg("user.pin").Secret = true
	m.Field("drop").NoFlags = []string{commandspec.FlagOutput}
	m.Field("keys").Output = &commandspec.CommandOutput{Default: commandspec.FormatYAML}
	m.Field("todos").Name = "todo list"
	m.Add(&commandspec.Command{Name: "exec", Summary: "Run", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Positional: []string{"ID"}, Passthrough: true}})
	return steps(
		m.Page(m.Field("todos"), commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset"}),
		m.Page(m.Field("older"), commandspec.PagingSpec{Style: commandspec.PagingCursor, Limit: "size", Cursor: "before", Items: "rows", Next: "next"}),
	)
}

// What a page says of a command is what the command does (REGRESSIONS.md, by
// the names here).
func TestWhatIsSaidIsSo(t *testing.T) {
	t.Parallel()
	schema := saidSchema(t)
	cfg := Config{
		Schema: []string{schema}, Package: "list", InputObjects: InputObjects{Flatten: commandspec.Ptr(2)},
		Scalars: map[string]string{"Time": commandspec.ArgTime, "Day": commandspec.ArgDate},
		Naming:  Naming{Command: func(op *Operation) string { return op.Name }},
	}
	res, err := Build(cfg, Hook(said))
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, name := range sortedKeys(res.Files) {
		if strings.HasSuffix(name, ".go") {
			b.Write(res.Files[name])
		}
	}
	code := b.String()
	page, describe := string(res.Files["llms.txt"]), strings.Join(strings.Fields(string(res.Files["describe.json"])), " ")
	for name, x := range map[string]struct{ in, want string }{
		"B16 in help":                   {code, `"the whole User: @file or - for stdin, since it can hold a secret"`},
		"B16 of an object without":      {code, `"the whole Opts: JSON, @file or - for stdin"`},
		"B8":                            {describe, `"flag": "pin-stdin", "arg": "pin", "type": "String!", "kind": "bool", "doc": "(required)", "secret": true, "stdin": "string", "requiredWithoutTerminal": true }`},
		"B8 in llms.txt":                {page, "switch, reads a string from stdin, required but on a terminal, which asks for it: (required)"},
		"B8, a secret that may be left": {page, "- `--pin-stdin` switch, reads a string from stdin\n"},
		"I70":                           {page, "- `--json`: compact JSON on one line\n"},
		"G22":                           {page, "Piped, a command prints JSON, but the format its section names"},
		"K23":                           {code, `"tls-cert", "(required with another field of tls)"`},
		"K23, an object in another":     {code, `"o-tls-cert", "(required with another field of o.tls)"`},
		"K23 in describe":               {describe, `"requiredWhen": "o.tls"`},
		"B18 of a time":                 {code, "a day (its start in UTC), or an age in s, m, h, d or w"},
		"B18 of a day":                  {code, "a time (RFC 3339, its day is sent)"},
		"B10":                           {code, "one page without it (default 20). The API's own limit: Most of a page."},
		"B10 in llms.txt":               {page, "--limit: the first N items, following the pages; one page without it (default 20). The API's own limit: Most of a page."},
		"B10 in describe":               {describe, `"limit": "the first N items,`},
		"a page before":                 {code, "start before this cursor"},
		"a list alone":                  {code, "Alone it runs `acme todo list`."},
		"flags before --":               {code, `Use: "exec ID [flags] -- COMMAND..."`},
		"and in llms.txt":               {page, "`acme exec ID [flags] -- COMMAND...`"},
		"an object called _":            {code, `"arg-json"`},
		"a number called _":             {code, `commands.IntFlag(cmd, "arg"`},
	} {
		if !strings.Contains(x.in, x.want) {
			t.Errorf("%s: nothing says %q", name, x.want)
		}
	}
}

func saidSchema(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "schema.graphql")
	if err := os.WriteFile(path, []byte(saidSDL), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}
