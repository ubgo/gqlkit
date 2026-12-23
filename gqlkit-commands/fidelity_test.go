package commands

import (
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

const fidelitySDL = `
scalar BigInt
scalar JSON
input Spec { n: BigInt f: Float }
type Item { id: ID! name: String! n: BigInt! f: Float! }
type PageInfo { hasNextPage: Boolean! endCursor: String }
type ItemEdge { node: Item! cursor: String! }
type ItemConnection { edges: [ItemEdge!]! pageInfo: PageInfo! }
type Query { items: [Item!]! itemPage(first: Int, after: String): ItemConnection! find(n: BigInt!): Boolean! match(spec: Spec!, data: JSON, f: Float): Boolean! }
`

// fidelityInts and fidelityFloats are numbers as a server writes them:
// past 2^53, int64 and uint64, negative, and decimals a float64 rounds,
// prints with an exponent or prints otherwise ("1.10", "1e21").
var (
	fidelityInts   = []string{"7", "9007199254740993", "9223372036854775807", "18446744073709551615", "98765432109876543210", "-98765432109876543210"}
	fidelityFloats = []string{"0.1", "1.5", "3.0", "1.10", "123456789.5", "1.2345678901234567890123", "1e21", "-2.5E-7", "98765432109876543210.25"}
	// fidelityName is text a format must print as it came: accents,
	// combining marks, CJK, emoji and the characters JSON escapes for HTML.
	fidelityName = "Sür e\u0301 東京 🚚 <a&b>"
)

// fidelityFormats are a format of each kind reading the number fields.
var fidelityFormats = map[string]*commandspec.Format{
	"ns":    {Kind: commandspec.FormatLines, Path: ".n"},
	"fs":    {Kind: commandspec.FormatLines, Path: ".f"},
	"card":  {Kind: commandspec.FormatTemplate, Text: "{{range .}}{{.n}} {{.f}} {{.name}}\n{{end}}"},
	"kvn":   {Kind: commandspec.FormatKeyValue, Key: "id", Value: ".n", Style: commandspec.KVPlain},
	"kvf":   {Kind: commandspec.FormatKeyValue, Key: "id", Value: "f", Style: commandspec.KVPlain},
	"gofmt": {Kind: commandspec.FormatGo},
}

// fidelityEnv is the app with the number formats, a custom command that
// prints c.Call's *Result, one that prints the decoded raw answer, and
// call-find WAY N, which calls find with N given as WAY (text, number:
// json.Number, big: *big.Int).
func fidelityEnv(t *testing.T, n, f string) *env {
	t.Helper()
	list := genListWith(t, fidelitySDL, commandgen.Config{Scalars: map[string]string{"BigInt": commandspec.ArgInt, "JSON": commandspec.ArgJSON}}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Output.Formats = fidelityFormats
		m.Output.YAML = commandspec.Ptr(true)
		if err := m.Page(m.Field("itemPage"), commandspec.PagingSpec{Style: commandspec.PagingRelay}); err != nil {
			return err
		}
		for _, name := range []string{"call-items", "raw-items"} {
			m.Add(&commandspec.Command{Name: name, Kind: commandspec.KindCustom, Summary: "Print items", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}})
		}
		m.Add(&commandspec.Command{Name: "call-find", Kind: commandspec.KindCustom, Summary: "Find by a number", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Positional: []string{"way", "n"}, Flags: map[string]*commandspec.CustomFlag{
			"count": {Type: commandspec.CustomFlagInt, Doc: "a Go int"},
		}}})
		return nil
	}))
	e := newEnv(t, list)
	name, _ := json.Marshal(fidelityName)
	item := `{"id":"i1","name":` + string(name) + `,"n":` + n + `,"f":` + f + `}`
	e.fake.on("items", "["+item+"]")
	e.fake.on("itemPage", `{"edges":[{"node":`+item+`,"cursor":"c1"}],"pageInfo":{"hasNextPage":false,"endCursor":"c1"}}`)
	e.setup = func(a *App) {
		a.Format("gofmt", func(w io.Writer, data any) error {
			enc := json.NewEncoder(w)
			enc.SetEscapeHTML(false)
			return enc.Encode(data)
		})
		a.Handle("call-items", func(c *Ctx) error {
			r, err := c.Call("items", nil)
			if err != nil {
				return err
			}
			return c.Print(r)
		})
		a.Handle("call-find", func(c *Ctx) error {
			var v any = c.Args[1]
			switch c.Args[0] {
			case "number":
				v = json.Number(c.Args[1])
			case "big":
				v, _ = new(big.Int).SetString(c.Args[1], 10)
			}
			r, err := c.Call("find", map[string]any{"n": v})
			if err != nil {
				return err
			}
			return c.Print(r)
		})
		a.Handle("raw-items", func(c *Ctx) error {
			r, err := c.Call("items", nil)
			if err != nil {
				return err
			}
			return c.Print(json.RawMessage(r.Raw))
		})
	}
	return e
}

// numberToken finds the numbers a run printed.
var numberToken = regexp.MustCompile(`-?[0-9][0-9.eE+-]*`)

// sameNumber reports whether a printed token is the number text as a
// value (1.10 is 1.1, 1e21 is 1000000000000000000000).
func sameNumber(a, b string) bool {
	x, ok1 := new(big.Rat).SetString(a)
	y, ok2 := new(big.Rat).SetString(b)
	return ok1 && ok2 && x.Cmp(y) == 0
}

// TestEveryFormatKeepsNumbersAndText (class guard, D11 of blind test 3):
// a number prints as the server wrote it, and text as it came, in every
// format kind, through --jq, from every kind of command that prints an
// answer: a generated list, a page run collected under --all on a
// terminal and streamed in a pipe, c.Print of c.Call's *Result and of
// the raw answer, and api graphql. -o yaml printed 98765432109876543210
// as 9.876543210987654e+19; a table, lines, key-value path or --jq of a
// decimal printed float64's rounding (1.2345678901234567, 1e+21). Every
// format prints the server's digits; a template gets numbers it can
// compare, so a decimal prints as the same value (1.10 as 1.1).
func TestEveryFormatKeepsNumbersAndText(t *testing.T) {
	matrix(t)
	t.Parallel()
	for _, kind := range commandspec.FormatKindValues {
		found := kind == commandspec.FormatJSON || kind == commandspec.FormatYAML || kind == commandspec.FormatTable
		for _, f := range fidelityFormats {
			found = found || f.Kind == kind
		}
		if !found {
			t.Fatalf("format kind %q has no case here: add one so its numbers are checked", kind)
		}
	}
	commands := map[string][]string{
		"generated":     {"items"},
		"all collected": {"item-page", "--all"},
		"all streamed":  {"item-page", "--all"},
		"call result":   {"call-items"},
		"raw":           {"raw-items"},
		"api graphql":   {"api", "graphql", "--query", "{ items { id name n f } }", "--jq", ".items"},
	}
	type shape struct {
		args []string
		// printsName: the run prints the name too; valueOnly: a decimal
		// may print as the same value in other digits (a template; YAML,
		// where 1e21 is text for a 1.1 parser and 1.0e+21 the number).
		printsName, valueOnly bool
	}
	shapes := []shape{
		{args: []string{"-o", "json"}, printsName: true},
		{args: []string{"-o", "yaml"}, printsName: true, valueOnly: true},
		{args: []string{"-o", "table"}, printsName: true},
		{args: []string{"-o", "ns"}},
		{args: []string{"-o", "fs"}},
		{args: []string{"-o", "card"}, printsName: true, valueOnly: true},
		{args: []string{"-o", "kvn"}},
		{args: []string{"-o", "kvf"}},
		{args: []string{"-o", "gofmt"}, printsName: true},
		{args: []string{"-o", "json", "--jq", "map({n, f, name})"}, printsName: true},
		{args: []string{"-o", "yaml", "--jq", "map({n, f, name})"}, printsName: true, valueOnly: true},
		{args: []string{"-o", "table", "--jq", "map({n, f, name})"}, printsName: true},
		{args: []string{"-o", "json", "--jq", ".[0].n, .[0].f"}},
		{args: []string{"-o", "yaml", "--jq", ".[0].n, .[0].f"}, valueOnly: true},
	}
	// Every int and every decimal once, side by side.
	pairs := [][2]string{}
	for i := range max(len(fidelityInts), len(fidelityFloats)) {
		pairs = append(pairs, [2]string{fidelityInts[i%len(fidelityInts)], fidelityFloats[i%len(fidelityFloats)]})
	}
	for _, p := range pairs {
		n, f := p[0], p[1]
		for name, base := range commands {
			for _, sh := range shapes {
				args := append(slices.Clone(base), sh.args...)
				if name == "api graphql" && slices.Contains(sh.args, "--jq") {
					continue // api graphql's --jq is its own
				}
				e := fidelityEnv(t, n, f)
				if name == "all streamed" {
					e.tty = [3]bool{false, false, false}
				} else {
					e.tty = [3]bool{false, true, false}
				}
				r := e.run("", args...)
				label := fmt.Sprintf("n=%s f=%s %s %q", n, f, name, args)
				if r.code != 0 {
					t.Errorf("%s: exit %d %s", label, r.code, r.stderr)
					continue
				}
				wantN := !slices.Contains(sh.args, "fs") && !slices.Contains(sh.args, "kvf")
				wantF := !slices.Contains(sh.args, "ns") && !slices.Contains(sh.args, "kvn")
				tokens := numberToken.FindAllString(strings.ReplaceAll(r.stdout, fidelityName, ""), -1)
				if wantN && !slices.Contains(tokens, n) {
					t.Errorf("%s: %s is not printed as sent: %q", label, n, r.stdout)
				}
				if wantF && !slices.ContainsFunc(tokens, func(tok string) bool { return tok == f || sh.valueOnly && sameNumber(tok, f) }) {
					t.Errorf("%s: %s is not printed as sent: %q", label, f, r.stdout)
				}
				if sh.printsName && !strings.Contains(r.stdout, fidelityName) {
					t.Errorf("%s: the name is not printed as it came: %q", label, r.stdout)
				}
			}
		}
	}
}

// TestBigIntegersGoInExact (D25 of blind test 3): a BigInt scalar mapped
// to ArgInt took only int64 and refused 99999999999999999999 with "takes
// a whole number", which it is. A whole number of any size goes in by
// every way (a flag, a c.Call variable as text, json.Number or
// *big.Int) and is sent exactly; what is not a whole number is still
// refused, and a custom command's int flag (a Go int) keeps int64.
func TestBigIntegersGoInExact(t *testing.T) {
	t.Parallel()
	const big1 = "99999999999999999999"
	for _, n := range []string{"7", "9223372036854775807", big1, "-" + big1, "123456789012345678901234567890"} {
		for way, args := range map[string][]string{
			"flag":             {"find", "--n", n},
			"flag=":            {"find", "--n=" + n},
			"call text":        {"call-find", "--", "text", n},
			"call json.Number": {"call-find", "--", "number", n},
			"call big.Int":     {"call-find", "--", "big", n},
		} {
			e := fidelityEnv(t, "1", "1")
			e.fake.on("find", "true")
			r := e.run("", args...)
			reqs := e.fake.requests()
			if r.code != 0 || len(reqs) != 1 || !strings.Contains(reqs[0].Raw, `"n":`+n+`}`) {
				t.Errorf("%s %s: exit %d %s, sent %v", way, n, r.code, r.stderr, reqs)
			}
		}
	}
	if r := fidelityEnv(t, "1", "1").run("", "call-find", "--count", big1, "--", "text", "1"); r.code != 2 || !strings.Contains(r.stderr, "takes a whole number") {
		t.Errorf("a custom int flag took %s: exit %d %s", big1, r.code, r.stderr)
	}
	for _, bad := range []string{"1.5", "1e20", "abc", "", "99999999999999999999x"} {
		e := fidelityEnv(t, "1", "1")
		if r := e.run("", "find", "--n="+bad); r.code != 2 || !strings.Contains(r.stderr, "takes a whole number") || e.sent != 0 {
			t.Errorf("--n=%q: exit %d %s", bad, r.code, r.stderr)
		}
	}
}

// D11/D25 (blind test 3, found after the fix): api graphql --var decoded
// its JSON value into float64, so a long decimal or a big integer went
// out rounded. Every number of a --var value, alone, in an object, in a
// list or read by --var-stdin, goes out with the digits given.
func TestAPIVarNumbersGoOutExact(t *testing.T) {
	t.Parallel()
	for _, n := range []string{"1.2345678901234567890123", "98765432109876543210", "-0.000000000000000000001", "1e400", "7"} {
		for way, tc := range map[string]struct {
			stdin, want string
			args        []string
		}{
			"alone":  {"", `"v":` + n, []string{"--var", "v=" + n}},
			"object": {"", `"v":{"a":` + n + `}`, []string{"--var", `v={"a":` + n + `}`}},
			"list":   {"", `"v":[` + n + `,1]`, []string{"--var", "v=[" + n + ",1]"}},
			"stdin":  {n + "\n", `"v":` + n, []string{"--var-stdin", "v"}},
		} {
			e := fidelityEnv(t, "1", "1")
			e.fake.on("find", "true")
			r := e.run(tc.stdin, append([]string{"api", "graphql", "--query", "query($v: JSON) { find(n: 1) }"}, tc.args...)...)
			reqs := e.fake.requests()
			if r.code != 0 || len(reqs) != 1 || !strings.Contains(reqs[0].Raw, tc.want) {
				t.Errorf("%s %s: exit %d %s, sent %v", way, n, r.code, r.stderr, reqs)
			}
		}
	}
}

// Every way a number comes in through JSON or a Float flag keeps its
// digits: --input-json inline, @file and stdin, a JSON argument, a Float
// argument and a flattened Float field.
func TestInputNumbersGoOutExact(t *testing.T) {
	t.Parallel()
	const dec, big = "1.2345678901234567890123", "98765432109876543210"
	dir := t.TempDir()
	file := filepath.Join(dir, "spec.json")
	if err := os.WriteFile(file, []byte(`{"n":`+big+`,"f":`+dec+`}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for way, tc := range map[string]struct {
		stdin string
		args  []string
		want  []string
	}{
		"inline": {"", []string{"--spec-json", `{"n":` + big + `,"f":` + dec + `}`}, []string{`"n":` + big, `"f":` + dec}},
		"@file":  {"", []string{"--spec-json", "@" + file}, []string{`"n":` + big, `"f":` + dec}},
		"stdin":  {`{"n":` + big + `,"f":` + dec + `}`, []string{"--spec-json", "-"}, []string{`"n":` + big, `"f":` + dec}},
		"fields": {"", []string{"--n", big, "--spec-f", dec}, []string{`"n":` + big, `"f":` + dec}},
		"json":   {"", []string{"--n", "1", "--data", `{"x":[` + dec + `,` + big + `]}`}, []string{`"x":[` + dec + `,` + big + `]`}},
		"float":  {"", []string{"--n", "1", "--f", dec}, []string{`"f":` + dec + `,`}},
	} {
		e := fidelityEnv(t, "1", "1")
		e.fake.on("match", "true")
		r := e.run(tc.stdin, append([]string{"match"}, tc.args...)...)
		reqs := e.fake.requests()
		if r.code != 0 || len(reqs) != 1 {
			t.Errorf("%s: exit %d %s", way, r.code, r.stderr)
			continue
		}
		for _, w := range tc.want {
			if !strings.Contains(reqs[0].Raw, w) {
				t.Errorf("%s: sent %s, want %s in it", way, reqs[0].Raw, w)
			}
		}
	}
}
