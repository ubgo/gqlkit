package commandgen

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// hintLineSDL has every shape a hint is given for, each at every place it
// can be: secrets as an argument, in an object, a list of objects, a list
// in an object, a list of lists; pages of every style, a query and a
// mutation of one name; connections; rows with no plain field.
const hintLineSDL = `
scalar Money
scalar Stamp
input Creds { user: String! token: String! }
input Login { name: String! password: String! creds: Creds more: [Creds!] }
input Search { text: String apiKey: String = "k" }
type T { id: ID! owner: O tags: [String!] }
type O { id: ID! name: String }
type Bare { owner: O tags: [String!] }
type Tags { tags: [String!] }
type Deep { a: Mid }
type Mid { b: O }
type PageInfo { hasNextPage: Boolean! endCursor: String }
type Edge { node: T! cursor: String! }
type Conn { edges: [Edge!]! pageInfo: PageInfo! }
type Nodes { nodes: [T!]! totalCount: Int }
type Two { warnings: [String!] items: [T!]! }
type Cursor { items: [T!]! nextCursor: String }
type Query {
  one(token: String!, id: ID): T
  opt(token: String, price: Money, prices: [Money!], at: Stamp = "x"): T
  find(where: Search, list: [Search!]): [T!]!
  relay(first: Int, after: String): Conn!
  cur(limit: Int, cursor: String): Cursor!
  off(limit: Int, offset: Int): [T!]!
  offConn(limit: Int, offset: Int): Conn!
  two(limit: Int, offset: Int): Two!
  both(limit: Int, offset: Int): [T!]!
  conn: Conn!
  nodes: Nodes!
  bare: [Bare!]!
  tagged: [Tags!]!
  deep: [Deep!]!
  grid: [[T!]!]!
  grids: [[Bare!]!]!
  cube: [[[T!]!]!]!
  holes: [[[T]]]
}
type Mutation {
  login(input: Login!): T
  logins(objects: [Login!]!): T
  maybe(objects: [Login!]): T
  squares(objects: [[Creds!]!]): T
  deleteT(id: ID!, token: String): T
  both(limit: Int, offset: Int): [T!]!
  removeAll: Boolean!
}`

// hintLines are the forms of the lines the summary prints, each as what
// it does to the model. A hint of another form fails the test: add it.
var hintLines = []struct {
	form *regexp.Regexp
	run  func(m *Model, c *commandspec.Command, s []string) error
}{
	{regexp.MustCompile(`^m\.Page\(m\.(Field|Query|Mutation)\("(\w+)"\), commandspec\.PagingSpec\{(Style: .*)\}\)$`), func(m *Model, _ *commandspec.Command, s []string) error {
		of := map[string]func(string) *commandspec.Command{"Field": m.Field, "Query": m.Query, "Mutation": m.Mutation}
		return m.Page(of[s[1]](s[2]), pagingSpec(s[3]))
	}},
	{regexp.MustCompile(`^c\.Confirm = &commandspec\.Confirm\{\}$`), func(_ *Model, c *commandspec.Command, _ []string) error {
		c.Confirm = &commandspec.Confirm{}
		return nil
	}},
	{regexp.MustCompile(`^c\.Arg\("([\w.]+)"\)\.Secret = true$`), func(_ *Model, c *commandspec.Command, s []string) error { c.Arg(s[1]).Secret = true; return nil }},
	{regexp.MustCompile(`^c\.Whole\("(\w+)"\)\.Secret = true$`), func(_ *Model, c *commandspec.Command, s []string) error {
		c.Whole(s[1]).Secret = true
		return nil
	}},
	{regexp.MustCompile(`^c\.Output = &commandspec\.CommandOutput\{From: (".*")\}$`), func(_ *Model, c *commandspec.Command, s []string) error {
		c.Output = &commandspec.CommandOutput{From: unquote(s[1])}
		return nil
	}},
	{regexp.MustCompile(`^c\.Output\.From = (".*")$`), func(_ *Model, c *commandspec.Command, s []string) error {
		c.Output.From = unquote(s[1])
		return nil
	}},
	{regexp.MustCompile(`^c\.Output = &commandspec\.CommandOutput\{Columns: commandspec\.Columns\((".*")\)\}$`), func(_ *Model, c *commandspec.Command, s []string) error {
		c.Output = &commandspec.CommandOutput{Columns: commandspec.Columns(unquote(s[1]))}
		return nil
	}},
	{regexp.MustCompile(`^c\.Output = &commandspec\.CommandOutput\{From: (".*"), Columns: commandspec\.Columns\((".*")\)\}$`), func(_ *Model, c *commandspec.Command, s []string) error {
		c.Output = &commandspec.CommandOutput{From: unquote(s[1]), Columns: commandspec.Columns(unquote(s[2]))}
		return nil
	}},
	{regexp.MustCompile(`^c\.Output\.From, c\.Output\.Columns = (".*"), commandspec\.Columns\((".*")\)$`), func(_ *Model, c *commandspec.Command, s []string) error {
		c.Output.From, c.Output.Columns = unquote(s[1]), commandspec.Columns(unquote(s[2]))
		return nil
	}},
	{regexp.MustCompile(`^c\.Output\.Columns = commandspec\.Columns\((".*")\)$`), func(_ *Model, c *commandspec.Command, s []string) error {
		c.Output.Columns = commandspec.Columns(unquote(s[1]))
		return nil
	}},
}

// pagingSpec is a paging spec's Go fields (Style: "offset", Limit: "limit").
func pagingSpec(fields string) commandspec.PagingSpec {
	var spec commandspec.PagingSpec
	parts := map[string]*string{"Style": &spec.Style, "Limit": &spec.Limit, "Cursor": &spec.Cursor, "Offset": &spec.Offset, "Next": &spec.Next, "HasNext": &spec.HasNext, "Items": &spec.Items}
	for _, p := range regexp.MustCompile(`(\w+): ("[^"]*")`).FindAllStringSubmatch(fields, -1) {
		*parts[p[1]] = unquote(p[2])
	}
	return spec
}

func unquote(s string) string {
	out, err := strconv.Unquote(s)
	if err != nil {
		panic(err)
	}
	return out
}

// hintLine is the line of Go in a hint, "" for one that gives none.
func hintLine(h SummaryHint) string {
	_, line, _ := strings.Cut(h.Text, " in a hook: ")
	return line
}

// Blind test 7 (I8): the hint at a list of input objects that carries a
// secret gave a line that failed generation. Every line of every hint, in
// a hook after the app's own, generates and ends its hint: at every place,
// with each setting of the app that could stand in its way.
func TestEveryHintIsALineThatGenerates(t *testing.T) {
	t.Parallel()
	settings := map[string]func(m *Model) error{
		"none": nil,
		"a secret by position": func(m *Model) error {
			if m.Field("login").Arg("input.password") != nil { // no argument with Flatten 0
				if err := m.Positional(m.Field("login"), "input.password"); err != nil {
					return err
				}
			}
			return steps(m.Positional(m.Field("one"), "token"), m.Positional(m.Field("logins"), "objects"))
		},
		"a secret typed back": func(m *Model) error {
			m.Field("deleteT").Confirm = &commandspec.Confirm{Match: "token"}
			return nil
		},
		"a field filled by a flag": func(m *Model) error {
			m.Values = map[string]*commandspec.Value{"user": {Flag: commandspec.Ptr("user")}}
			if m.Field("login").Arg("input.name") == nil {
				return nil
			}
			return m.Fill(m.Field("login"), "input.name", "user")
		},
		"an output": func(m *Model) error {
			for _, c := range m.Commands {
				if c.Output == nil {
					c.Output = &commandspec.CommandOutput{}
				}
				c.Output.Default = commandspec.FormatJSON
			}
			return nil
		},
		"a page argument filled": func(m *Model) error {
			m.Values = map[string]*commandspec.Value{"skip": {Default: commandspec.Ptr("0")}}
			return m.Fill(m.Field("off"), "offset", "skip")
		},
	}
	kinds, given := map[string]bool{}, 0
	for name, app := range settings {
		for levels := range 3 {
			cfg := Config{InputObjects: InputObjects{Flatten: &levels}}
			res, err := genWith(t, hintLineSDL, cfg, Hook(named), Hook(hooks(app)))
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			for _, h := range res.Summary.Hints {
				kinds[h.Kind] = true
				where := fmt.Sprintf("%s, flatten %d: %s", name, levels, h.Text)
				if h.Kind == HintScalar {
					scalarHint(t, cfg, h, where)
					continue
				}
				line := hintLine(h)
				if line == "" {
					if regexp.MustCompile(`\b[cm]\.[A-Z]`).MatchString(h.Text) {
						t.Errorf("%s: a line the test does not find", where)
					}
					if h.Kind == HintTable {
						t.Errorf("%s: no line to paste", where)
					}
					continue
				}
				given++
				again, err := genWith(t, hintLineSDL, cfg, Hook(named), Hook(hooks(app)), Hook(func(m *Model) error {
					for _, l := range hintLines {
						if s := l.form.FindStringSubmatch(line); s != nil {
							return l.run(m, m.Command(h.Command), s)
						}
					}
					return fmt.Errorf("a line of no known form")
				}))
				if err != nil {
					t.Errorf("%s: %v", where, err)
					continue
				}
				if slices.ContainsFunc(again.Summary.Hints, func(x SummaryHint) bool { return x.Text == h.Text }) {
					t.Errorf("%s: still there once acted on", where)
				}
			}
		}
	}
	for _, k := range []string{HintPaging, HintConfirm, HintSecret, HintScalar, HintTable} {
		if !kinds[k] {
			t.Errorf("no %s hint tried", k)
		}
	}
	if given < 100 {
		t.Errorf("only %d lines tried", given)
	}
}

// scalarHint sets each kind a scalar's hint offers.
func scalarHint(t *testing.T, cfg Config, h SummaryHint, where string) {
	t.Helper()
	s := regexp.MustCompile(`set Config\.Scalars\["(\w+)"\] \(one of ([\w, ]+)\)`).FindStringSubmatch(h.Text)
	if s == nil {
		t.Errorf("%s: names no setting", where)
		return
	}
	for _, kind := range strings.Split(s[2], ", ") {
		cfg.Scalars = map[string]string{s[1]: kind}
		if _, err := genWith(t, hintLineSDL, cfg, Hook(named)); err != nil {
			t.Errorf("%s: as %s: %v", where, kind, err)
		}
	}
}

// The lines are Go: every one the summary gives, pasted into the hook of
// a real program, compiles and generates.
func TestHintLinesCompile(t *testing.T) {
	t.Parallel()
	res, err := genWith(t, hintLineSDL, Config{}, Hook(named))
	if err != nil {
		t.Fatal(err)
	}
	var body strings.Builder
	for _, h := range res.Summary.Hints {
		switch line := hintLine(h); {
		case strings.HasPrefix(line, "m."):
			fmt.Fprintf(&body, "\tif err := %s; err != nil {\n\t\treturn err\n\t}\n", line)
		case line != "":
			fmt.Fprintf(&body, "\tif err := m.Edit(%q, func(c *commandspec.Command) error { %s; return nil }); err != nil {\n\t\treturn err\n\t}\n", h.Field, line)
		}
	}
	dir := t.TempDir()
	program := fmt.Sprintf(`package main

import (
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

func hook(m *commandgen.Model) error {
	m.App.Name = "acme"
%s	return nil
}

func main() {
	if _, err := commandgen.Generate(commandgen.Config{Schema: []string{%q}, Output: %q}, commandgen.Hook(hook)); err != nil {
		panic(err)
	}
}
`, body.String(), filepath.Join(dir, "s.graphql"), filepath.Join(dir, "cmdlist"))
	for name, text := range map[string]string{"s.graphql": hintLineSDL, "main.go": program} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := exec.Command("go", "run", filepath.Join(dir, "main.go")).CombinedOutput(); err != nil {
		t.Errorf("%v\n%s\n%s", err, out, program)
	}
}
