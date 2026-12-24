package commands

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"go/parser"
	"go/token"
	"maps"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/goccy/go-yaml"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

// The combination matrix: every GraphQL shape (matrixOps) with every hook
// setting, every runner setting and a failure at every stage. The suite
// runs enough rows that each pair of values meets at least once;
// GQLKIT_MATRIX=N (task commands:matrix) adds N random rows. What a row
// must do is worked out from the row itself (matrixCase), never from the
// runner's code.

const matrixSDL = `
scalar DateTime
scalar Blob
enum Color { RED GREEN BLUE }
interface Named { id: ID! name: String }
type Thing implements Named {
  id: ID! name: String token: String color: Color! size: Int weight: Float ok: Boolean at: DateTime blob: Blob
  tags: [String!]! owner: Thing parts: [Place!]! old: String @deprecated(reason: "use name")
}
type Place implements Named { id: ID! name: String city: String }
union Found = Thing | Place
input Owner { "whose" name: String! "where" city: String }
input NewThing {
  "its name" name: String! "its color" color: Color = GREEN "its size" size: Int! "who has it" owner: Owner
  "what it is part of" parent: NewThing "its tags" tags: [String!] "the most" limit: Int
}
input Extra { "a second name" name: String! "a note" note: String }
type Query {
  ping: String!
  tags: [String!]!
  thing("which" id: ID!): Thing
  things("part of the name" text: String, "only done ones" done: Boolean, "how many" top: Int): [Thing!]!
  match("exact name" name: String!, "one color" color: Color!, "any of these" colors: [Color!], "sizes" sizes: [Int!]!, "weight" weight: Float, "rows of ids" grid: [[Int!]!]): [Thing]
  since("from when" at: DateTime!, "anything" data: Blob, "a name" name: String): Thing!
  defaults("a cap" cap: Int = 5, "a color" color: Color! = RED, "a name" name: String! = "x y", "a switch" flag: Boolean! = true): [Thing!]!
  named("a name" name: String): [Named!]!
  found("a name" name: String!): [Found!]!
  old("which" id: ID!): Thing @deprecated(reason: "use thing")
  user("one spelling" user_id: ID, "another" userId: ID): Thing
  reserved("a" output: String!, "b" json: Boolean, "c" jq: String, "d" select: String, "e" dry_run: Boolean, "f" yes: Boolean, "g" all: Boolean, "h" limit: Int, "i" help: String, "j" show_secrets: Boolean, "k" no_headers: Boolean, "l" confirm: Boolean): Thing!
  token("which" id: ID!): String!
  undocumented(x: Int): String
}
type Mutation {
  createThing("the new one" input: NewThing!): Thing!
  replaceThing("which" id: ID!, "the new one" input: NewThing, "more" other: Extra!): Thing
  removeThing("which" id: ID!): Boolean!
  reset: Thing!
}`

// matrixLeaf is one value a person gives: the argument it is for, the text
// typed and the value the server must get. raw is what it is when the
// custom scalars have no kind in Config.Scalars (nil: the same).
type matrixLeaf struct {
	path     string
	required bool
	text     []string
	want     any
	raw      any
}

type matrixOp struct {
	field string
	// target is the argument the "arg" dimension changes; "" for none.
	target string
	leaves []matrixLeaf
	// sel is what --select asks for; "" when the answer has no fields.
	sel string
	// get: one nullable object, so null means exit 5.
	get bool
	// asIs is an argument with no description, for RequireHelp.
	undocumented bool
}

func leaf(path, text string, want any) matrixLeaf {
	return matrixLeaf{path: path, text: []string{text}, want: want}
}

func need(l matrixLeaf) matrixLeaf { l.required = true; return l }

var newThing = []matrixLeaf{
	need(leaf("input.name", "Mug", "Mug")), leaf("input.color", "blue", "BLUE"), need(leaf("input.size", "3", 3.0)),
	leaf("input.owner.name", "Alice", "Alice"), leaf("input.owner.city", "Here", "Here"),
	leaf("input.parent.name", "Shelf", "Shelf"), leaf("input.parent.size", "9", 9.0),
	{path: "input.tags", text: []string{"a", "b,c"}, want: []any{"a", "b,c"}}, leaf("input.limit", "7", 7.0),
}

const thingSel = "id t: token owner { id token }"

var matrixOps = []matrixOp{
	{field: "ping"},
	{field: "tags"},
	{field: "thing", target: "id", leaves: []matrixLeaf{need(leaf("id", "7", "7"))}, sel: thingSel, get: true},
	{field: "things", target: "text", leaves: []matrixLeaf{leaf("text", "mu", "mu"), leaf("done", "true", true), leaf("top", "2", 2.0)}, sel: thingSel},
	{field: "match", target: "name", leaves: []matrixLeaf{
		need(leaf("name", "Mug", "Mug")), need(leaf("color", "RED", "RED")), {path: "colors", text: []string{"red,blue", "GREEN"}, want: []any{"RED", "BLUE", "GREEN"}},
		need(matrixLeaf{path: "sizes", text: []string{"1", "2"}, want: []any{1.0, 2.0}}), leaf("weight", "1.25", 1.25),
		{path: "grid", text: []string{"[1,2]", "[3]"}, want: []any{[]any{1.0, 2.0}, []any{3.0}}},
	}, sel: thingSel},
	{field: "since", target: "name", leaves: []matrixLeaf{
		need(leaf("at", "2026-01-02", "2026-01-02T00:00:00Z")), {path: "data", text: []string{`{"a":[1,null]}`}, want: map[string]any{"a": []any{1.0, nil}}, raw: `{"a":[1,null]}`}, leaf("name", "x", "x"),
	}, sel: thingSel},
	{field: "defaults", target: "name", leaves: []matrixLeaf{leaf("cap", "1", 1.0), leaf("color", "GREEN", "GREEN"), leaf("name", "n", "n"), leaf("flag", "false", false)}, sel: thingSel},
	{field: "named", target: "name", leaves: []matrixLeaf{leaf("name", "n", "n")}, sel: "id ... on Thing { t: token }"},
	{field: "found", target: "name", leaves: []matrixLeaf{need(leaf("name", "n", "n"))}, sel: "... on Thing { id token } ... on Place { city }"},
	{field: "old", target: "id", leaves: []matrixLeaf{need(leaf("id", "7", "7"))}, sel: thingSel, get: true},
	{field: "user", target: "userId", leaves: []matrixLeaf{leaf("user_id", "1", "1"), leaf("userId", "2", "2")}, sel: thingSel, get: true},
	{field: "reserved", target: "output", leaves: []matrixLeaf{
		need(leaf("output", "o", "o")), leaf("json", "true", true), leaf("jq", "q", "q"), leaf("select", "s", "s"), leaf("dry_run", "true", true), leaf("yes", "false", false),
		leaf("all", "true", true), leaf("limit", "1500", 1500.0), leaf("help", "h", "h"), leaf("show_secrets", "true", true), leaf("no_headers", "true", true), leaf("confirm", "true", true),
	}, sel: thingSel},
	{field: "token", target: "id", leaves: []matrixLeaf{need(leaf("id", "7", "7"))}},
	{field: "undocumented", leaves: []matrixLeaf{leaf("x", "4", 4.0)}, undocumented: true},
	{field: "createThing", target: "input.name", leaves: newThing, sel: thingSel},
	{field: "replaceThing", target: "id", leaves: append([]matrixLeaf{need(leaf("id", "7", "7")), need(leaf("other.name", "O", "O")), leaf("other.note", "why", "why")}, optional(newThing)...), sel: thingSel},
	{field: "removeThing", target: "id", leaves: []matrixLeaf{need(leaf("id", "7", "7"))}},
	{field: "reset", sel: thingSel},
}

func optional(in []matrixLeaf) []matrixLeaf {
	out := slices.Clone(in)
	for i := range out {
		out[i].required = false
	}
	return out
}

// matrixDims are the dimensions beside the operation and their values; the
// first value of each is the plain one.
var matrixDims = []struct {
	name   string
	values []string
}{
	// Generator settings and hooks.
	{"naming", []string{"kebab", "group-verb"}},
	{"name", []string{"generated", "renamed", "grouped", "alias"}},
	{"flatten", []string{"1", "0", "2"}},
	{"prefix", []string{"off", "on"}},
	{"scalars", []string{"typed", "none"}},
	{"arg", []string{"plain", "positional", "positional-flag", "secret", "filled", "resolved", "resolved-hidden", "default", "file", "short", "flag", "hidden"}},
	{"confirm", []string{"none", "always", "when-true", "when-false", "if-false", "match", "match-wrong", "match-none"}},
	{"hidden", []string{"no", "yes"}},
	{"output", []string{"none", "columns", "func", "format-flag", "default-yaml", "define"}},
	{"secrets", []string{"none", "mask", "show"}},
	{"help", []string{"any", "required"}},
	{"filter", []string{"none", "arg", "field"}},
	{"template", []string{"none", "header", "file"}},
	{"custom", []string{"none", "wrap", "replace"}},
	// Runner settings and the command line.
	{"format", []string{"default", "json", "--json", "yaml", "table", "lines", "template", "keyvalue"}},
	{"jq", []string{"no", "yes"}},
	{"select", []string{"no", "yes"}},
	{"dry-run", []string{"no", "yes"}},
	{"show-secrets", []string{"no", "yes"}},
	{"mask-mode", []string{"off", "on"}},
	{"flags", []string{"default", "renamed", "some-off", "yes-everywhere"}},
	{"clash", []string{"default", "custom"}},
	{"terminal", []string{"no", "yes"}},
	{"yes", []string{"no", "yes"}},
	{"given", []string{"all", "required", "whole"}},
	{"fail", []string{"nothing", "lookup", "send", "send-exit", "mapped", "unmapped", "http", "partial", "null", "before", "before-exit", "after"}},
}

// matrixCase is one row.
type matrixCase struct {
	op matrixOp
	at map[string]string
	// file holds the "file" argument's text.
	file string
}

func (c matrixCase) is(dim string, values ...string) bool { return slices.Contains(values, c.at[dim]) }

func (c matrixCase) String() string {
	parts := []string{c.op.field}
	for _, d := range matrixDims {
		if v := c.at[d.name]; v != d.values[0] {
			parts = append(parts, d.name+"="+v)
		}
	}
	return strings.Join(parts, " ")
}

// Values of the target argument that no run may print: one a person typed
// as a secret, and the ones the app, a lookup or a default fills.
const (
	argSecret = "arg-secret"
	fromApp   = "from-app"
	byDefault = "by-default"
	fromFile  = "line one\nline two"
)

// matrixFlags are the renamed translation flags.
var matrixFlags = map[string]map[string]FlagName{
	"default": nil,
	"renamed": {
		commandspec.FlagOutput: {Name: "fmt", Short: "F"}, commandspec.FlagJSON: {Name: "compact"}, commandspec.FlagJQ: {Name: "query"},
		commandspec.FlagSelect: {Name: "pick"}, commandspec.FlagDryRun: {Name: "preview"}, commandspec.FlagYes: {Name: "force", Short: "f"},
		commandspec.FlagShowSecrets: {Name: "reveal"}, commandspec.FlagNoHeaders: {Name: "bare"}, commandspec.FlagConfirm: {Name: "really"},
	},
	"some-off": {commandspec.FlagJSON: {Off: true}, commandspec.FlagJQ: {Off: true}, commandspec.FlagSelect: {Off: true}, commandspec.FlagConfirm: {Off: true}},
	// --yes on every command: a row that passes it where nothing asks
	// must run as without it.
	"yes-everywhere": {commandspec.FlagYes: {Everywhere: true}},
}

var matrixPrefix = map[string]string{"default": "", "custom": "my-"}

// config and options are the generator's side of the row.
func (c matrixCase) config() commandgen.Config {
	cfg := commandgen.Config{InputObjects: commandgen.InputObjects{Prefix: c.is("prefix", "on")}}
	n, _ := strconv.Atoi(c.at["flatten"])
	cfg.InputObjects.Flatten = &n
	if c.is("scalars", "typed") {
		cfg.Scalars = map[string]string{"DateTime": commandspec.ArgTime, "Blob": commandspec.ArgJSON}
	}
	if c.is("naming", "group-verb") {
		cfg.Naming.Command = commandgen.GroupVerb()
	}
	return cfg
}

const matrixHeader = `{{define "header"}}// Code generated by gqlkit commandgen. DO NOT EDIT.

// Package {{.Package}} has its own comment.
package {{.Package}}

import "github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
{{end}}`

const matrixFile = `{{define "names_gen.go"}}// Code generated by gqlkit commandgen. DO NOT EDIT.

package {{.Package}}

// Names lists every command.
var Names = []string{ {{range .Commands}}{{printf "%q" .Name}}, {{end}} }
{{end}}`

// dropped is the argument the "arg" filter drops: an optional one that the
// row does not change.
func (c matrixCase) dropped() string {
	if !c.is("filter", "arg") {
		return ""
	}
	for _, l := range c.op.leaves {
		if !l.required && l.path != c.op.target && !strings.Contains(l.path, ".") {
			return l.path
		}
	}
	return ""
}

func (c matrixCase) options() []commandgen.Option {
	opts := []commandgen.Option{
		commandgen.Filter(func(op *commandgen.Operation) bool { return op.Name == c.op.field }),
		commandgen.Hook(c.hook),
	}
	if d := c.dropped(); d != "" {
		opts = append(opts, commandgen.FilterArgs(func(_ *commandgen.Operation, a *ast.ArgumentDefinition) bool { return a.Name != d }))
	}
	if c.is("filter", "field") {
		opts = append(opts, commandgen.FilterFields(func(_ *ast.Definition, f *ast.FieldDefinition) bool { return f.Name != "weight" }))
	}
	if c.is("help", "required") {
		opts = append(opts, commandgen.RequireHelp())
	}
	switch c.at["template"] {
	case "header":
		opts = append(opts, commandgen.Templates(matrixHeader))
	case "file":
		opts = append(opts, commandgen.Templates(matrixFile))
	}
	if c.is("help", "required") {
		// Last, after every rename: each group says what it holds.
		opts = append(opts, commandgen.Hook(func(m *commandgen.Model) error {
			m.GroupSummaries = map[string]string{}
			for _, g := range m.GroupPaths() {
				m.GroupSummaries[g] = "Commands on " + g
			}
			return nil
		}))
	}
	return opts
}

func (c matrixCase) hook(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "acme", Summary: "Things"}
	m.Errors.Exact = map[string]int{"thing.gone": commandspec.ExitNotFound}
	m.Hooks.Before = []commandspec.HookRef{{Hook: "look", Commands: []string{"*"}}}
	m.Hooks.After = []commandspec.HookRef{{Hook: "seen", Commands: []string{"*"}}}
	// The formats that hand rows over read things and plain values alike.
	const rows = `[.. | objects | select(has("id"))]`
	m.Output.Formats = map[string]*commandspec.Format{
		"rows":  {Kind: commandspec.FormatLines, Path: "tojson"},
		"text":  {Kind: commandspec.FormatTemplate, Text: "got {{.}}\n"},
		"pairs": {Kind: commandspec.FormatKeyValue, From: rows, Key: ".id", Value: `.token // ""`, Style: commandspec.KVPlain},
	}
	if !c.is("secrets", "none") {
		m.Secrets.Fields = []string{"Thing.token", "Query.token"}
	}
	return m.Edit(c.op.field, func(cmd *commandspec.Command) error {
		switch c.at["name"] {
		case "renamed":
			cmd.Name = "work"
		case "grouped":
			cmd.Name = "work now"
		case "alias":
			cmd.Aliases = []string{"al"}
		}
		cmd.Hidden = c.is("hidden", "yes")
		if c.is("secrets", "show") {
			cmd.Secrets, cmd.Sensitive = commandspec.SecretsShow, true
		}
		switch c.at["confirm"] {
		case "always", "if-false":
			// The target's own placeholder where it has an argument (a
			// flattened field), else its object's: one that names nothing
			// fails generation (D14).
			ph := c.op.target[strings.LastIndex(c.op.target, ".")+1:]
			if names, _ := commandspec.ConfirmNames(m.List, cmd); names[ph] == nil {
				ph, _, _ = strings.Cut(c.op.target, ".")
			}
			cmd.Confirm = &commandspec.Confirm{Message: "Sure about {" + ph + "}?"}
		case "when-true":
			cmd.Confirm = &commandspec.Confirm{When: "true"}
		case "when-false":
			cmd.Confirm = &commandspec.Confirm{When: "false"}
		case "match", "match-wrong", "match-none":
			// The argument the row changes, typed back (G53); a row with
			// none names one that is not there, which generation refuses.
			cmd.Confirm = &commandspec.Confirm{Message: "Sure?", Match: cmp.Or(c.op.target, "nothing")}
		}
		if c.is("custom", "wrap") {
			cmd.Custom = &commandspec.CustomSpec{Mode: commandspec.ModeWrap}
		}
		if c.is("custom", "replace") {
			cmd.Kind = commandspec.KindCustom
			cmd.Custom = &commandspec.CustomSpec{Mode: commandspec.ModeReplace}
		}
		if cmd.Output == nil {
			cmd.Output = &commandspec.CommandOutput{}
		}
		switch c.at["output"] {
		case "columns", "func":
			if c.op.sel != "" {
				// Not every selection asks for the owner: a jq that says what
				// then is no field path, so it is not judged before sending.
				cmd.Output.Columns = commandspec.Columns("id", "OWNER=.owner.id // null")
			}
		case "format-flag":
			cmd.Output.FormatFlag = "format"
		case "default-yaml":
			cmd.Output.Default = commandspec.FormatYAML
		case "define":
			cmd.Output.Define = map[string]*commandspec.Format{"text": {Kind: commandspec.FormatTemplate, Text: "mine {{.}}\n"}}
		}
		return c.editTarget(m, cmd)
	})
}

// editTarget applies the "arg" dimension.
func (c matrixCase) editTarget(m *commandgen.Model, cmd *commandspec.Command) error {
	a := cmd.Arg(c.op.target)
	if a == nil {
		return nil // no such argument, or only in the whole-object flag
	}
	switch c.at["arg"] {
	case "positional", "positional-flag":
		// positional-flag gives it through the flag it keeps (G52).
		return m.Positional(cmd, a.Name)
	case "secret":
		a.Secret = true
	case "filled":
		return m.Fill(cmd, a.Name, "workspace")
	case "resolved", "resolved-hidden":
		m.Arguments = map[string]*commandspec.ListBinding{"first": {Resolve: &commandspec.Resolve{Query: "query { things { id } }", Pick: ".things[0].id"}}}
		a.Source = &commandspec.ArgSource{Resolve: "first"}
		a.HiddenFlag = c.is("arg", "resolved-hidden")
		if !a.HiddenFlag {
			a.Flag = ""
		}
	case "default":
		a.Default = byDefault
	case "file":
		a.File = true
	case "short":
		a.Short = "z"
	case "flag":
		a.Flag = "chosen"
	case "hidden":
		a.HiddenFlag = true
	}
	return nil
}

// changed reports whether the row's command has the argument it changes
// (at flatten 0 a field of an input object has none), so the "arg"
// dimension applies.
func (c matrixCase) changed() bool {
	return c.op.target != "" && (!strings.Contains(c.op.target, ".") || !c.is("flatten", "0"))
}

func (c matrixCase) arg(kinds ...string) bool { return c.changed() && c.is("arg", kinds...) }

// line is the command line, the stdin and the variables the server must
// get.
func (c matrixCase) line(l *commandspec.List) (args []string, stdin string, vars map[string]any) {
	cmd := l.Commands[0]
	name := cmd.Name
	if c.is("name", "alias") {
		name = strings.TrimSpace(name[:strings.LastIndex(" "+name, " ")] + " al")
	}
	args = strings.Fields(name)
	vars = map[string]any{}
	set := func(into map[string]any, path string, v any) {
		parts := strings.Split(path, ".")
		for _, p := range parts[:len(parts)-1] {
			next, ok := into[p].(map[string]any)
			if !ok {
				next = map[string]any{}
				into[p] = next
			}
			into = next
		}
		into[parts[len(parts)-1]] = v
	}
	var flags, positional []string
	whole := map[string]any{}
	for _, lf := range c.op.leaves {
		if lf.path == c.dropped() {
			continue
		}
		isTarget := lf.path == c.op.target && c.changed()
		want := lf.want
		if c.is("scalars", "none") {
			switch {
			case lf.path == "at":
				want = lf.text[0]
			case lf.raw != nil:
				want = lf.raw
			}
		}
		if isTarget {
			switch c.at["arg"] {
			case "positional":
				if !lf.required && c.is("given", "required") {
					continue
				}
				positional = append(positional, lf.text...)
				set(vars, lf.path, want)
				continue
			case "positional-flag":
				if !lf.required && c.is("given", "required") {
					continue
				}
				if cmd.Arg(lf.path).Flag == "" { // a flag of the runner's has the name
					positional = append(positional, lf.text...)
					set(vars, lf.path, want)
					continue
				}
				// Given below through its flag, as any other argument.
			case "filled":
				set(vars, lf.path, fromApp)
				continue
			case "resolved":
				set(vars, lf.path, "id-1")
				continue
			case "default":
				set(vars, lf.path, byDefault)
				continue
			case "secret":
				flags = append(flags, "--"+cmd.Arg(lf.path).Flag+"-stdin")
				stdin = argSecret + "\n"
				set(vars, lf.path, argSecret)
				continue
			case "short":
				flags = append(flags, "-z", lf.text[0])
				set(vars, lf.path, want)
				continue
			case "file":
				flags = append(flags, "--"+cmd.Arg(lf.path).Flag, "@"+c.file)
				set(vars, lf.path, fromFile)
				continue
			}
		} else if c.is("given", "required") && !lf.required {
			continue
		}
		set(vars, lf.path, want)
		a := cmd.Arg(lf.path)
		if a == nil || c.is("given", "whole") && strings.Contains(lf.path, ".") && !isTarget {
			set(whole, lf.path, want)
			continue
		}
		for _, text := range lf.text {
			if a.Kind == commandspec.ArgBool {
				flags = append(flags, "--"+a.Flag+"="+text)
				continue
			}
			flags = append(flags, "--"+a.Flag, text)
		}
	}
	for _, root := range slices.Sorted(maps.Keys(whole)) {
		b, _ := json.Marshal(whole[root])
		for _, a := range cmd.Args {
			if a.Name == root {
				flags = append(flags, "--"+a.Flag, string(b))
			}
		}
	}
	return append(append(args, positional...), flags...), stdin, vars
}

// matrixRun is what the row asks of the runner beside the arguments.
type matrixRun struct {
	kind         string // the format's kind
	jq, sel, dry bool
	show, yes    bool
	compact      bool // --json was given
	// ask: the run may prompt (a terminal on stdin, no JSON format named,
	// the mask mode off); else a confirmation is exit 10 (blind test 4, E3).
	ask  bool
	args []string
	// A confirmation with Match: whether its argument has a value, what
	// the person types at the prompt ("" when nothing), and whether the
	// right value was given (typed, or with --confirm: named).
	matchHas bool
	named    bool
	typed    string
	matchOK  bool
}

// runner adds the translation flags of the row that the command has.
func (c matrixCase) runner(l *commandspec.List, vars map[string]any, stdin string) matrixRun {
	cmd := l.Commands[0]
	mounted := commandspec.MountFlags(commandspec.MountInput{List: l, Command: cmd, Flags: matrixFlags[c.at["flags"]], ClashPrefix: matrixPrefix[c.at["clash"]]})
	var r matrixRun
	give := func(flag string, value ...string) bool {
		f, on := mounted.Get(flag)
		if !on {
			return false
		}
		r.args = append(append(r.args, "--"+f.Name), value...)
		return true
	}
	formats := map[string][2]string{ // the dimension's value: the name to ask for and its kind
		"json": {"json", commandspec.FormatJSON}, "yaml": {"yaml", commandspec.FormatYAML}, "table": {"table", commandspec.FormatTable},
		"lines": {"rows", commandspec.FormatLines}, "template": {"text", commandspec.FormatTemplate}, "keyvalue": {"pairs", commandspec.FormatKeyValue},
	}
	r.kind = commandspec.FormatJSON
	if c.is("terminal", "yes") && cmd.List {
		r.kind = commandspec.FormatTable
	}
	if c.is("output", "default-yaml") {
		r.kind = commandspec.FormatYAML
	}
	named := false // a format was named on the line
	if f, ok := formats[c.at["format"]]; ok {
		r.kind, named = f[1], true
		if c.is("output", "format-flag") {
			r.args = append(r.args, "--format", f[0])
		} else {
			give(commandspec.FlagOutput, f[0])
		}
	}
	if c.is("format", "--json") && give(commandspec.FlagJSON) {
		r.kind, r.compact, named = commandspec.FormatJSON, true, true
	}
	r.ask = c.is("terminal", "yes") && (!named || r.kind != commandspec.FormatJSON) && !c.is("mask-mode", "on")
	r.jq = c.is("jq", "yes") && give(commandspec.FlagJQ, ".")
	if r.jq && !named && r.kind == commandspec.FormatTable {
		// --jq results have their own shape: a default table prints JSON.
		r.kind = commandspec.FormatJSON
	}
	r.sel = c.is("select", "yes") && c.op.sel != "" && give(commandspec.FlagSelect, c.op.sel)
	r.dry = c.is("dry-run", "yes") && give(commandspec.FlagDryRun)
	r.show = c.is("show-secrets", "yes") && give(commandspec.FlagShowSecrets)
	// A secret is read from stdin, so the question needs --yes.
	r.yes = (c.is("yes", "yes") || c.arg("secret")) && give(commandspec.FlagYes)
	if a := cmd.MatchArg(); a != nil {
		v, ok := getVar(vars, a)
		r.matchHas = ok && v != nil
		answer := fmt.Sprint(v)
		if c.is("confirm", "match-wrong") {
			answer += "-not"
		}
		switch {
		case c.is("confirm", "match-none"):
			r.typed = "y"
		case r.ask && stdin == "":
			// Typed at the prompt; stdin read by an input leaves none.
			r.typed, r.matchOK = answer, c.is("confirm", "match")
		default:
			r.named = give(commandspec.FlagConfirm, answer)
			r.matchOK = r.named && c.is("confirm", "match")
		}
	}
	return r
}

// unmasked reports whether the answer's secrets may be printed.
func (c matrixCase) unmasked(r matrixRun) bool {
	handOver := slices.Contains([]string{commandspec.FormatLines, commandspec.FormatTemplate, commandspec.FormatKeyValue}, r.kind)
	switch {
	case c.is("secrets", "none"):
		return true
	case c.is("mask-mode", "on"):
		return false
	case r.show || handOver:
		return true
	}
	return c.is("secrets", "show") && r.kind != commandspec.FormatTable
}

// asks reports whether the command asks before it sends: a replaced
// command too, before its handler runs (D2, D15).
func (c matrixCase) asks() bool {
	return c.is("confirm", "always", "when-true") || c.matching()
}

// matching reports whether the row's confirmation asks for its argument
// typed back (Confirm.Match).
func (c matrixCase) matching() bool { return c.is("confirm", "match", "match-wrong", "match-none") }

// matchRefused reports whether generation must refuse the row's Match: the
// command has no such argument (none to change, or only in the whole-object
// flag), or it is secret or read from a file.
func (c matrixCase) matchRefused() bool {
	return c.matching() && (!c.changed() || c.arg("secret", "file"))
}

var errMatrix = errors.New("no route to the server")

// exit is the exit code the row must end with.
func (c matrixCase) exit(r matrixRun) int {
	if r.dry {
		// It asks nothing, but a value given with --confirm is compared, and
		// a question for a value that is not there ends it as the run,
		// unless a real run looks the argument up.
		switch {
		case c.arg("resolved"):
		case (r.named || c.matching()) && !r.matchHas:
			return commandspec.ExitUsage
		case r.named && !r.matchOK:
			return commandspec.ExitConfirmationRequired
		}
		return commandspec.ExitOK
	}
	lookup := c.arg("resolved")
	fail := c.at["fail"]
	exits := map[string]int{
		"send": commandspec.ExitUnavailable, "send-exit": commandspec.ExitUnauthenticated, "mapped": commandspec.ExitNotFound, "unmapped": commandspec.ExitAPIError,
		"http": commandspec.ExitUnavailable, "partial": commandspec.ExitPartial, "before": commandspec.ExitAPIError, "before-exit": commandspec.ExitForbidden, "after": commandspec.ExitAPIError,
	}
	if lookup {
		switch fail {
		case "lookup":
			return commandspec.ExitNotFound
		case "before", "before-exit", "after":
			return exits[fail] // hooks run around the lookup too
		}
	}
	if c.asks() && c.matching() {
		// --yes does not skip it (G53).
		switch {
		case !r.matchHas:
			return commandspec.ExitUsage
		case !r.matchOK:
			return commandspec.ExitConfirmationRequired
		}
	} else if c.asks() && !r.yes && !r.ask {
		return commandspec.ExitConfirmationRequired
	}
	if fail == "null" {
		// A replacing handler reads the answer through Ctx.Call, which
		// ends a null single object with not_found like the generated
		// command does.
		if c.op.get {
			return commandspec.ExitNotFound
		}
		if c.op.nonNull() {
			return commandspec.ExitAPIError // no GraphQL server answers so
		}
		return commandspec.ExitOK
	}
	return exits[fail]
}

// nonNull reports whether the operation's type in matrixSDL is non-null.
func (o matrixOp) nonNull() bool {
	_, roots, _ := strings.Cut(matrixSDL, "type Query {")
	for _, line := range strings.Split(roots, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, o.field+":") || strings.HasPrefix(line, o.field+"(") {
			return strings.HasSuffix(line, "!")
		}
	}
	return false
}

// server is the model server with the row's failure. Lookups fail only in
// the "lookup" row.
func (c matrixCase) server(schema *ast.Schema) *modelServer {
	s := &modelServer{schema: schema}
	gql := func(code string) *Response {
		return &Response{Errors: []GraphQLError{{Message: "refused", Extensions: map[string]any{"code": code}}}}
	}
	s.fail = func(_ int, req Request, ok *Response) (*Response, error) {
		if strings.HasPrefix(req.Command, "resolve ") {
			if c.is("fail", "lookup") {
				return gql("thing.gone"), nil
			}
			return ok, nil
		}
		switch c.at["fail"] {
		case "send":
			return nil, errMatrix
		case "send-exit":
			return nil, fmt.Errorf("sign in: %w", Exit(commandspec.ExitUnauthenticated, "expired", "run acme login"))
		case "mapped":
			return gql("thing.gone"), nil
		case "unmapped":
			return gql("odd"), nil
		case "http":
			return &Response{Status: 503}, nil
		case "partial":
			ok.Errors = []GraphQLError{{Message: "one field is missing"}}
		case "null":
			s.last = nil
			return &Response{Data: json.RawMessage(`{"` + c.op.field + `":null}`)}, nil
		}
		return ok, nil
	}
	return s
}

// maskAnswer is the answer as it must be printed: every secret of the
// model server (they are easy to tell) replaced.
func maskAnswer(v any) any {
	switch x := v.(type) {
	case string:
		if strings.HasPrefix(x, answerSecret) {
			return commandspec.DefaultMask
		}
	case []any:
		out := make([]any, len(x))
		for i := range x {
			out[i] = maskAnswer(x[i])
		}
		return out
	case map[string]any:
		out := map[string]any{}
		for k := range x {
			out[k] = maskAnswer(x[k])
		}
		return out
	}
	return v
}

// asJSON is a value as encoding/json reads it back.
func asJSON(t *testing.T, v any) any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var out any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

var requiredNote = regexp.MustCompile(`(?m)^.*--([A-Za-z0-9_-]+)[ \n].*\(required[:;)]`)

// checkHelp compares the command's help with the row: every flag a person
// may give is listed, and "(required)" is on those they must give.
func (c matrixCase) checkHelp(l *commandspec.List, help string) error {
	cmd := l.Commands[0]
	required := map[string]bool{}
	for _, lf := range c.op.leaves {
		a := cmd.Arg(lf.path)
		if a == nil || a.Flag == "" || lf.path == c.dropped() {
			continue
		}
		flag := a.Flag
		if a.Secret {
			flag += "-stdin"
		}
		hidden := lf.path == c.op.target && c.arg("hidden", "resolved-hidden")
		if shown := strings.Contains(help, "--"+flag+" ") || strings.Contains(help, "--"+flag+"\n"); shown == hidden {
			return fmt.Errorf("--%s shown: %v, hidden by the hook: %v", flag, shown, hidden)
		}
		if lf.required && !hidden && (lf.path != c.op.target || !c.arg("default", "secret")) {
			required[flag] = true
		}
	}
	if c.is("flatten", "0") {
		// The whole object is one argument, required when the schema says so.
		for name, a := range map[string]*commandspec.Arg{"createThing": cmd.Whole("input"), "replaceThing": cmd.Whole("other")} {
			if c.op.field == name {
				required[a.Flag] = true
			}
		}
	}
	got := map[string]bool{}
	for _, m := range requiredNote.FindAllStringSubmatch(help, -1) {
		got[m[1]] = true
	}
	if !maps.Equal(got, required) {
		return fmt.Errorf("(required) on %v, want %v", slices.Sorted(maps.Keys(got)), slices.Sorted(maps.Keys(required)))
	}
	return nil
}

// row is the outcome of one row; an error says what is wrong.
func (c matrixCase) run(t *testing.T, schema *ast.Schema, sdl string) (*commandgen.Result, error) {
	cfg := c.config()
	cfg.Schema, cfg.Output, cfg.Package = []string{sdl}, filepath.Join(filepath.Dir(sdl), "cmdlist"), "cmdlist"
	res, err := commandgen.Build(cfg, c.options()...)
	if c.matchRefused() {
		if err == nil || !strings.Contains(err.Error(), "Confirm.Match") {
			return nil, fmt.Errorf("a Match on no argument or a secret one was not refused: %w", err)
		}
		return nil, nil
	}
	if c.op.undocumented && c.is("help", "required") && !c.is("hidden", "yes") && c.dropped() == "" {
		if err == nil || !strings.Contains(err.Error(), "--x has no help") {
			return nil, fmt.Errorf("RequireHelp: %w", err)
		}
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("Build: %w", err)
	}
	for name, src := range res.Files {
		if strings.HasSuffix(name, ".go") {
			if _, err := parser.ParseFile(token.NewFileSet(), name, src, 0); err != nil {
				return nil, err
			}
		}
	}
	list := listJSON(t, res.Model.List)
	fresh := func() *commandspec.List {
		l := decodeList(t, list)
		if c.is("output", "func") && c.op.sel != "" {
			l.Commands[0].Output.Columns = append(l.Commands[0].Output.Columns, commandspec.ColumnFromFunc("KEYS", func(row map[string]any) string { return strconv.Itoa(len(row)) }))
		}
		if c.is("confirm", "if-false") {
			l.Commands[0].Confirm.If = func(map[string]any) bool { return false }
		}
		return l
	}
	l := fresh()
	args, stdin, vars := c.line(l)
	r := c.runner(l, vars, stdin)
	switch {
	case r.ask && stdin == "" && r.typed != "":
		stdin = r.typed + "\n"
	case r.ask && stdin == "":
		stdin = "y\n"
	}
	var hookSaw []string
	change := func(app *App) {
		app.Hook("look", func(h *HookCtx) error {
			b, err := json.Marshal(h.Variables)
			hookSaw = append(hookSaw, string(b))
			switch {
			case err != nil:
				return err
			case c.is("fail", "before"):
				return errMatrix
			case c.is("fail", "before-exit"):
				return fmt.Errorf("look: %w", Exit(commandspec.ExitForbidden, "no", "not now"))
			}
			return nil
		})
		app.Hook("seen", func(*HookCtx) error {
			if c.is("fail", "after") {
				return errMatrix
			}
			return nil
		})
		switch c.at["custom"] {
		case "wrap":
			app.Wrap(l.Commands[0].Name, func(_ *Ctx, next func() (*Result, error)) (*Result, error) { return next() })
		case "replace":
			app.Handle(l.Commands[0].Name, func(ctx *Ctx) error {
				res, err := ctx.Call(l.Commands[0].Name, c.given(l.Commands[0], vars))
				if err != nil || res == nil {
					return err
				}
				return ctx.Print(res)
			})
		}
	}
	opts := func(o *Options) {
		o.Stdin = strings.NewReader(stdin)
		o.Flags, o.ClashPrefix = matrixFlags[c.at["flags"]], matrixPrefix[c.at["clash"]]
		o.MaskSecrets = func() bool { return c.is("mask-mode", "on") }
		if c.is("terminal", "yes") {
			o.Terminal = &Terminal{true, true, true}
		}
		o.Value = valueOf(map[string]string{"workspace": fromApp})
	}
	help := runModelApp(t, fresh(), c.server(schema), change, opts, append(strings.Fields(l.Commands[0].Name), "--help")...)
	if help.code != 0 {
		return nil, fmt.Errorf("--help: exit %d %s", help.code, help.stderr)
	}
	if err := c.checkHelp(l, help.stdout); err != nil {
		return nil, fmt.Errorf("%w in\n%s", err, help.stdout)
	}
	s := c.server(schema)
	args = append(args, r.args...)
	got := runModelApp(t, fresh(), s, change, opts, args...)
	if err := c.check(t, s, r, got, vars, hookSaw); err != nil {
		return nil, fmt.Errorf("%w\nargs %q\nstdout %s\nstderr %s", err, args, got.stdout, got.stderr)
	}
	return res, nil
}

// given is what a handler passes to Ctx.Call: the values by argument name,
// without the ones the runner fills.
func (c matrixCase) given(cmd *commandspec.Command, vars map[string]any) map[string]any {
	out := map[string]any{}
	for _, a := range cmd.Args {
		v, ok := getVar(vars, a)
		filled := c.arg("filled", "resolved", "default")
		if !ok || filled && a.Name == c.op.target {
			continue
		}
		if field, under := strings.CutPrefix(c.op.target, a.Name+"."); under && filled {
			// The object given whole leaves the filled field out too: one
			// it holds is given, and wins (blind test 5, F1).
			v = output.Clone(v)
			obj, last := v, field
			for {
				head, rest, more := strings.Cut(last, ".")
				if !more {
					break
				}
				obj, last = obj.(map[string]any)[head], rest
			}
			delete(obj.(map[string]any), last)
		}
		out[a.Name] = v
	}
	return out
}

func (c matrixCase) check(t *testing.T, s *modelServer, r matrixRun, got result, vars map[string]any, hookSaw []string) error {
	if len(s.refused) > 0 {
		return fmt.Errorf("the schema refuses a request: %s", s.refused[0])
	}
	if want := c.exit(r); got.code != want {
		return fmt.Errorf("exit %d, want %d", got.code, want)
	}
	if got.code != 0 {
		var e Error
		lines := strings.Split(strings.TrimSpace(got.stderr), "\n")
		if err := json.Unmarshal([]byte(lines[len(lines)-1]), &e); err != nil || e.Exit != got.code || e.Code == "" {
			return fmt.Errorf("no JSON error line for exit %d", got.code)
		}
	}
	if c.arg("secret") && strings.Contains(got.stdout+got.stderr+strings.Join(hookSaw, " "), argSecret) {
		return fmt.Errorf("the secret argument was shown (hooks saw %v)", hookSaw)
	}
	if strings.Contains(got.stderr, answerSecret) || !c.unmasked(r) && strings.Contains(got.stdout, answerSecret) {
		return errors.New("a secret of the answer was shown")
	}
	if r.dry {
		if len(s.requests) != 0 {
			return errors.New("a dry run sent a request")
		}
		if c.exit(r) != commandspec.ExitOK {
			return nil
		}
		return c.checkDryRun(t, s, got.stdout, vars)
	}
	var sent *Request
	for i := range s.requests {
		if s.requests[i].Operation == c.op.field {
			sent = &s.requests[i]
		}
	}
	if got.code == commandspec.ExitConfirmationRequired || got.code == commandspec.ExitUsage && c.matching() || c.is("fail", "before", "before-exit") || c.is("fail", "lookup", "after") && c.arg("resolved") {
		if sent != nil || got.stdout != "" {
			return errors.New("sent or printed something after a refusal")
		}
		return nil
	}
	if sent == nil {
		return errors.New("nothing was sent")
	}
	if v := asJSON(t, sent.Variables); !reflect.DeepEqual(v, asJSON(t, vars)) {
		return fmt.Errorf("sent %v, want %v", v, vars)
	}
	if sent.Sensitive != c.is("secrets", "show") {
		return errors.New("Request.Sensitive is wrong")
	}
	if got.code != 0 && got.code != commandspec.ExitPartial {
		if got.stdout != "" {
			return errors.New("a failed run printed an answer")
		}
		return nil
	}
	return c.checkAnswer(t, s.last, r, got.stdout)
}

func (c matrixCase) checkDryRun(t *testing.T, s *modelServer, stdout string, vars map[string]any) error {
	var dry struct {
		Document  string         `json:"document"`
		Variables map[string]any `json:"variables"`
		Confirm   *string        `json:"confirm"`
		Lookups   []any          `json:"lookups"`
	}
	if err := json.Unmarshal([]byte(stdout), &dry); err != nil {
		return fmt.Errorf("the dry run printed no request: %w", err)
	}
	want := asJSON(t, vars).(map[string]any)
	if c.arg("secret", "resolved") {
		path := strings.Split(c.op.target, ".")
		obj := want
		for _, p := range path[:len(path)-1] {
			obj = obj[p].(map[string]any)
		}
		obj[path[len(path)-1]] = map[string]string{"secret": redacted, "resolved": "$resolved:first"}[c.at["arg"]]
	}
	if !reflect.DeepEqual(asJSON(t, dry.Variables), any(want)) {
		return fmt.Errorf("the dry run shows %v, want %v", dry.Variables, want)
	}
	if c.arg("resolved") != (len(dry.Lookups) == 1) {
		return fmt.Errorf("lookups %v", dry.Lookups)
	}
	if asks := c.asks(); asks != (dry.Confirm != nil) {
		return fmt.Errorf("asks %v, the dry run says %v", asks, dry.Confirm)
	}
	if resp := s.answer(Request{Document: dry.Document, Variables: dry.Variables}); len(resp.Errors) > 0 {
		return fmt.Errorf("the schema refuses the dry run's request: %s", resp.Errors[0].Message)
	}
	return nil
}

// checkAnswer compares what was printed with the answer sent.
func (c matrixCase) checkAnswer(t *testing.T, answer any, r matrixRun, stdout string) error {
	want := asJSON(t, answer)
	if !c.unmasked(r) {
		want = maskAnswer(want)
	}
	switch r.kind {
	case commandspec.FormatJSON:
		var got any
		if err := json.Unmarshal([]byte(stdout), &got); err != nil {
			return fmt.Errorf("not JSON: %w", err)
		}
		if !reflect.DeepEqual(got, want) {
			return fmt.Errorf("printed %v, want %v", got, want)
		}
		if compact := !strings.Contains(strings.TrimSpace(stdout), "\n"); !compact && (c.is("terminal", "no") || r.compact) {
			return errors.New("the JSON is not on one line")
		}
	case commandspec.FormatYAML:
		var got any
		if err := yaml.Unmarshal([]byte(stdout), &got); err != nil {
			return fmt.Errorf("not YAML: %w", err)
		}
		if !reflect.DeepEqual(asJSON(t, got), want) {
			return fmt.Errorf("printed %v, want %v", got, want)
		}
	case commandspec.FormatTable:
		rows := 1
		if list, ok := want.([]any); ok {
			rows = len(list)
		}
		if c.op.sel == "" || want == nil {
			return nil // a scalar has no columns to count
		}
		if n := strings.Count(stdout, "\n"); n != rows+1 {
			return fmt.Errorf("%d lines for %d rows and a header", n, rows)
		}
	case commandspec.FormatTemplate:
		if word := map[bool]string{true: "mine ", false: "got "}[c.is("output", "define")]; !strings.HasPrefix(stdout, word) {
			return fmt.Errorf("the template did not start with %q", word)
		}
	}
	return nil
}

// matrixRows are the rows of the suite: every pair of values, and extra
// random rows.
func matrixRows(extra int) [][]int {
	sizes := []int{len(matrixOps)}
	for _, d := range matrixDims {
		sizes = append(sizes, len(d.values))
	}
	rows := pairwise(sizes, 1)
	r := rand.New(rand.NewSource(2))
	for range extra {
		row := make([]int, len(sizes))
		for i, n := range sizes {
			// Half the time the plain value: with every dimension at its
			// oddest, one early refusal would hide all the rest.
			if row[i] = r.Intn(n); i > 0 && r.Intn(2) == 0 {
				row[i] = 0
			}
		}
		rows = append(rows, row)
	}
	return rows
}

func matrixCaseOf(row []int, file string) matrixCase {
	c := matrixCase{op: matrixOps[row[0]], at: map[string]string{}, file: file}
	for i, d := range matrixDims {
		c.at[d.name] = d.values[row[i+1]]
	}
	if c.op.target == "" {
		c.at["arg"] = "plain"
	}
	return c
}

func TestCombinationMatrix(t *testing.T) {
	matrix(t)
	t.Parallel()
	extra := 1500
	if n, err := strconv.Atoi(os.Getenv("GQLKIT_MATRIX")); err == nil {
		extra = n
	}
	dir := t.TempDir()
	sdl, file := filepath.Join(dir, "schema.graphql"), filepath.Join(dir, "text")
	for name, text := range map[string]string{sdl: matrixSDL, file: fromFile} {
		if err := os.WriteFile(name, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	rows := matrixRows(extra)
	t.Logf("%d rows over %d dimensions", len(rows), len(matrixDims)+1)
	var failed atomic.Int32
	const workers = 4
	for w := range workers {
		t.Run(strconv.Itoa(w), func(t *testing.T) {
			t.Parallel()
			schema := modelSchema(t, matrixSDL)
			for i := w; i < len(rows) && failed.Load() < 20; i += workers {
				c := matrixCaseOf(rows[i], file)
				if _, err := c.run(t, schema, sdl); err != nil {
					failed.Add(1)
					t.Errorf("row %d: %s\n%v", i, c, err)
				}
			}
		})
	}
}
