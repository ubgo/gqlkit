package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/ubgo/gqlkit/gqlkit/pkg/schemagql"
	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/validator"
	"github.com/vektah/gqlparser/v2/validator/rules"
)

// The robustness gate: whatever schema it is given, the generator with no
// hook never produces a broken command line, with the default names and
// with GroupVerb names. For every schema of testdata/corpus (and every
// random schema of FuzzSchemas) it checks:
//   - generation succeeds and never panics (notes are fine);
//   - no two commands (or aliases) share a path, no command has two flags
//     of one name, and the list mounts on a bare root;
//   - --help of every command exits 0;
//   - --dry-run of every command, with every required argument filled
//     with a sample value, exits 0 and prints a document the schema
//     accepts, with variables the operation accepts.

// namings are the Naming settings the gate runs with.
var namings = map[string]commandgen.Naming{"default": {}, "group-verb": {Command: commandgen.GroupVerb()}}

// TestCorpusNeverBreaks runs the gate on every corpus schema.
func TestCorpusNeverBreaks(t *testing.T) {
	t.Parallel()
	dirs, err := filepath.Glob(filepath.Join("testdata", "corpus", "*"))
	if err != nil || len(dirs) == 0 {
		t.Fatalf("no corpus: %v", err)
	}
	for _, dir := range dirs {
		t.Run(filepath.Base(dir), func(t *testing.T) {
			t.Parallel()
			files, err := filepath.Glob(filepath.Join(dir, "*.graphql"))
			if err != nil || len(files) == 0 {
				t.Fatalf("no schema in %s", dir)
			}
			checkNeverBreaks(t, files)
		})
	}
}

// TestCorpusNotes pins what the gate's hard cases become: subscriptions
// skipped with a note, names taken by cobra or the runner renamed, kebab
// collisions renamed, an API argument named like a runner flag kept.
func TestCorpusNotes(t *testing.T) {
	t.Parallel()
	for dir, want := range map[string][]string{
		"subscriptions": {"subscription messageAdded: skipped (subscriptions are not commands)"},
		"name-collisions": {
			`query listTodos would be "todo list", which is taken; named "list-todos"`,
			`query help would be "help get", which is taken; named "help-query"`,
			`query describe would be "describe get", which is taken; named "describe-query"`,
		},
		"kebab-collisions": {"--user-id (argument userId) clashes with another flag of the command; named --userId"},
		"flag-names": {
			"--help (argument help) clashes with cobra's --help; named --arg-help",
			"--limit is the API's argument limit, sent as given; the runner adds no --limit here",
		},
	} {
		files, _ := filepath.Glob(filepath.Join("testdata", "corpus", dir, "*.graphql"))
		out := generate(t, files, namings["group-verb"])
		all := strings.Join(out.Summary.Notes, "\n")
		for _, w := range want {
			if !strings.Contains(all, w) {
				t.Errorf("%s: no note %q in:\n%s", dir, w, all)
			}
		}
	}
}

// TestEmptyQueryFailsCleanly: a Query type with no fields is not a valid
// schema; loading it fails with the parser's message, never a panic.
func TestEmptyQueryFailsCleanly(t *testing.T) {
	t.Parallel()
	p := filepath.Join(t.TempDir(), "schema.graphql")
	if err := os.WriteFile(p, []byte("type Query\ntype Mutation { reset: Boolean }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := commandgen.Build(commandgen.Config{Schema: []string{p}, Output: t.TempDir(), Package: "cmdlist"}); err == nil || !strings.Contains(err.Error(), "must define one or more fields") {
		t.Fatalf("empty Query: %v", err)
	}
}

// generate runs the generator on schema files with no hook.
func generate(t testing.TB, files []string, naming commandgen.Naming) *commandgen.Result {
	t.Helper()
	var out *commandgen.Result
	var err error
	func() {
		defer func() {
			if r := recover(); r != nil {
				t.Fatalf("generator panicked: %v", r)
			}
		}()
		out, err = commandgen.Build(commandgen.Config{Schema: files, Output: filepath.Join(t.TempDir(), "cmdlist"), Naming: naming})
	}()
	if err != nil {
		t.Fatalf("generation failed with no hook: %v", err)
	}
	return out
}

// checkNeverBreaks is the gate for one schema, with each naming.
func checkNeverBreaks(t testing.TB, files []string) {
	t.Helper()
	for _, n := range []string{"default", "group-verb"} {
		checkNeverBreaksWith(t, files, namings[n])
	}
}

func checkNeverBreaksWith(t testing.TB, files []string, naming commandgen.Naming) {
	t.Helper()
	schema, err := schemagql.GetSchema(files)
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	out := generate(t, files, naming)
	l := out.Model.List
	list := listJSON(t, l)
	paths := map[string]bool{}
	for _, c := range l.Commands {
		group := ""
		if i := strings.LastIndex(c.Name, " "); i >= 0 {
			group = c.Name[:i] + " "
		}
		for _, p := range append([]string{c.Name}, prefixed(group, c.Aliases)...) {
			if paths[p] {
				t.Errorf("two commands named %q", p)
			}
			paths[p] = true
		}
		flags := map[string]bool{}
		for _, a := range c.Args {
			for _, f := range argFlags(a) {
				if flags[f] {
					t.Errorf("%s: two flags --%s", c.Name, f)
				}
				flags[f] = true
			}
		}
	}
	for _, c := range l.Commands {
		words := strings.Fields(c.Name)
		if r := mountRun(t, list, append(slices.Clone(words), "--help")); r.code != 0 {
			t.Errorf("%s --help: exit %d %s", c.Name, r.code, r.stderr)
		}
		args, err := sampleArgs(schema, c)
		if err != nil {
			t.Errorf("%s: %v", c.Name, err)
			continue
		}
		// An API argument named dry_run owns --dry-run: the runner's is
		// --cli-dry-run on that command.
		dryRun := "--" + commandspec.FlagDryRun
		if slices.ContainsFunc(c.Args, func(a *commandspec.Arg) bool { return a.Flag == commandspec.FlagDryRun }) {
			dryRun = "--" + commandspec.ClashPrefix + commandspec.FlagDryRun
		}
		r := mountRun(t, list, append(append(slices.Clone(words), args...), dryRun))
		if r.code != 0 {
			t.Errorf("%s %v --dry-run: exit %d %s", c.Name, args, r.code, r.stderr)
			continue
		}
		var dry struct {
			Document  string         `json:"document"`
			Variables map[string]any `json:"variables"`
		}
		if err := json.Unmarshal([]byte(r.stdout), &dry); err != nil {
			t.Errorf("%s --dry-run printed no request: %v\n%s", c.Name, err, r.stdout)
			continue
		}
		doc, gerr := gqlparser.LoadQueryWithRules(schema, dry.Document, rules.NewDefaultRules())
		if gerr != nil {
			t.Errorf("%s: the schema rejects the document: %v\n%s", c.Name, gerr, dry.Document)
			continue
		}
		if _, verr := validator.VariableValues(schema, doc.Operations[0], dry.Variables); verr != nil {
			t.Errorf("%s: the operation rejects the variables %v: %v", c.Name, dry.Variables, verr)
		}
	}
}

func prefixed(group string, aliases []string) []string {
	var out []string
	for _, a := range aliases {
		if !strings.Contains(a, " ") {
			a = group + a
		}
		out = append(out, a)
	}
	return out
}

// argFlags is every flag name an argument takes.
func argFlags(a *commandspec.Arg) []string {
	if a.Flag == "" {
		return nil
	}
	if a.Secret {
		return []string{a.Flag + "-stdin"}
	}
	return []string{a.Flag}
}

// mountRun mounts a list on a bare root and runs it once, sending nothing.
func mountRun(t testing.TB, list []byte, args []string) result {
	t.Helper()
	var out, errOut bytes.Buffer
	root := &cobra.Command{Use: "corpus"}
	a, err := Mount(root, decodeList(t, list), Options{
		Send: func(context.Context, *cobra.Command, Request) (*Response, error) {
			return nil, errors.New("the gate sends nothing")
		},
		Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errOut, Terminal: &Terminal{},
	})
	if err != nil {
		t.Fatalf("Mount: %v", err)
	}
	code := a.Run(args)
	return result{code: code, stdout: out.String(), stderr: errOut.String()}
}

// sampleArgs fills every required argument of a command with a sample
// value: input objects through their whole-object flag (all required
// fields, recursively), the rest through their flag or position.
func sampleArgs(schema *ast.Schema, c *commandspec.Command) ([]string, error) {
	var root *ast.Definition
	switch c.Kind {
	case commandspec.KindQuery:
		root = schema.Query
	case commandspec.KindMutation:
		root = schema.Mutation
	}
	if root == nil {
		return nil, nil
	}
	f := root.Fields.ForName(c.Field)
	if f == nil {
		return nil, fmt.Errorf("no root field %s", c.Field)
	}
	var flags, positional []string
	posAt := map[int]string{}
	for _, a := range f.Arguments {
		if !a.Type.NonNull || a.DefaultValue != nil {
			continue
		}
		def := schema.Types[a.Type.Name()]
		if def != nil && def.Kind == ast.InputObject && a.Type.Elem == nil {
			var whole *commandspec.Arg
			for _, x := range c.Args {
				if x.Var == a.Name && (x.Kind == commandspec.ArgObject || x.Name == a.Name) {
					whole = x
				}
			}
			if whole == nil || whole.Flag == "" {
				return nil, fmt.Errorf("required input %s has no flag", a.Name)
			}
			b, _ := json.Marshal(sampleInput(schema, def, 0))
			flags = append(flags, "--"+whole.Flag, string(b))
			continue
		}
		var arg *commandspec.Arg
		for _, x := range c.Args {
			if x.Name == a.Name {
				arg = x
			}
		}
		if arg == nil {
			return nil, fmt.Errorf("required argument %s is not in the command", a.Name)
		}
		v := sampleText(schema, a.Type, arg)
		switch {
		case arg.Positional > 0:
			posAt[arg.Positional] = v
		case arg.Source != nil:
			// filled by a value or resolver: not in a no-config list
		case arg.Kind == commandspec.ArgBool:
			flags = append(flags, "--"+arg.Flag+"="+v)
		default:
			flags = append(flags, "--"+arg.Flag, v)
		}
	}
	for i := 1; i <= len(posAt); i++ {
		positional = append(positional, posAt[i])
	}
	return append(positional, flags...), nil
}

// sampleText is a flag's text for a sample value of type t.
func sampleText(schema *ast.Schema, t *ast.Type, a *commandspec.Arg) string {
	named := t
	for named.Elem != nil {
		named = named.Elem
	}
	if a != nil && len(a.Choices) > 0 {
		return a.Choices[0]
	}
	if a != nil && a.Kind == commandspec.ArgJSON {
		one := t
		if a.List && t.Elem != nil {
			one = t.Elem // a list flag takes one item per use
		}
		b, _ := json.Marshal(sampleValue(schema, one, 0))
		return string(b)
	}
	switch named.NamedType {
	case "Int":
		return "1"
	case "Float":
		return "1.5"
	case "Boolean":
		return "true"
	}
	if d := schema.Types[named.NamedType]; d != nil && d.Kind == ast.Enum {
		return d.EnumValues[0].Name
	}
	return "x"
}

// sampleValue is a JSON sample of type t.
func sampleValue(schema *ast.Schema, t *ast.Type, depth int) any {
	if t.Elem != nil {
		return []any{sampleValue(schema, t.Elem, depth)}
	}
	switch t.NamedType {
	case "Int":
		return 1
	case "Float":
		return 1.5
	case "Boolean":
		return true
	case "String", "ID":
		return "x"
	}
	d := schema.Types[t.NamedType]
	switch {
	case d == nil:
		return "x"
	case d.Kind == ast.Enum:
		return d.EnumValues[0].Name
	case d.Kind == ast.InputObject:
		return sampleInput(schema, d, depth+1)
	}
	return "x"
}

// sampleInput fills every required field of an input object.
func sampleInput(schema *ast.Schema, def *ast.Definition, depth int) map[string]any {
	out := map[string]any{}
	if depth > 20 {
		return out
	}
	for _, f := range def.Fields {
		if f.Type.NonNull && f.DefaultValue == nil {
			out[f.Name] = sampleValue(schema, f.Type, depth)
		}
	}
	return out
}

// FuzzSchemas builds random valid schemas (objects, enums, inputs that
// may contain themselves, interfaces' worth of shapes, argument names
// from a pool of hard ones) and runs the gate on each. The seeds run in
// the suite; run longer with: go test -run '^$' -fuzz FuzzSchemas -fuzztime 2m
func FuzzSchemas(f *testing.F) {
	for _, seed := range []int64{1, 2, 3, 5, 8, 13, 21, 34, 55, 89} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, seed int64) {
		sdl := randomSchema(rand.New(rand.NewSource(seed)), false)
		dir := t.TempDir()
		p := filepath.Join(dir, "schema.graphql")
		if err := os.WriteFile(p, []byte(sdl), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := schemagql.GetSchema([]string{p}); err != nil {
			t.Fatalf("randomSchema made an invalid schema (a bug in the fuzz builder): %v\n%s", err, sdl)
		}
		checkNeverBreaks(t, []string{p})
		if t.Failed() {
			t.Logf("schema:\n%s", sdl)
		}
	})
}

// fuzzNames are the names random fields and arguments take: ordinary ones
// and ones that clash with keywords, cobra and the runner's flags, or each
// other after kebab-casing.
var fuzzNames = []string{"id", "name", "type", "func", "limit", "all", "output", "help", "version", "json", "jq", "yes", "select", "user_id", "userId", "first", "after", "offset", "page", "data", "items", "node", "list", "dry_run", "no_headers", "show_secrets", "token", "password", "_", "x"}

// fuzzOps are root field names: verbs, plurals, collisions after
// splitting, and names the runner or cobra already use.
var fuzzOps = []string{"widgets", "widget", "listWidgets", "widgetList", "getWidget", "createWidget", "widgetCreate", "deleteWidget", "removeWidgets", "help", "api", "describe", "completion", "commands", "ping", "doThing", "frobnicate", "search", "items", "item", "_", "x"}

// randomSchema is a random valid schema. wide adds interfaces, unions,
// lists of lists, defaults and deprecated fields; it draws from r only when
// on, so the committed seeds of FuzzSchemas keep their schemas.
func randomSchema(r *rand.Rand, wide bool) string {
	var b strings.Builder
	pick := func(s []string) string { return s[r.Intn(len(s))] }
	nEnums, nObjs, nInputs := r.Intn(3), 1+r.Intn(3), r.Intn(3)
	scalars := []string{"String", "Int", "Float", "Boolean", "ID", "DateTime"}
	b.WriteString("scalar DateTime\n")
	var enums []string
	for i := 0; i < nEnums; i++ {
		name := fmt.Sprintf("E%d", i)
		enums = append(enums, name)
		var vals []string
		for j := 0; j <= r.Intn(5); j++ {
			vals = append(vals, fmt.Sprintf("V%d", j))
		}
		fmt.Fprintf(&b, "enum %s { %s }\n", name, strings.Join(vals, " "))
	}
	leaf := func() string {
		if len(enums) > 0 && r.Intn(4) == 0 {
			return pick(enums)
		}
		return pick(scalars)
	}
	wrap := func(t string) string {
		switch r.Intn(4) {
		case 0:
			return t + "!"
		case 1:
			return "[" + t + "!]"
		case 2:
			return "[" + t + "]!"
		}
		if wide && r.Intn(8) == 0 {
			return "[[" + t + "!]!]"
		}
		return t
	}
	dressed := func(typ string) string {
		switch {
		case !wide || r.Intn(3) > 0:
			return ""
		case strings.TrimSuffix(typ, "!") == "Int":
			return " = 3"
		case strings.TrimSuffix(typ, "!") == "String":
			return ` = "a \"b\""`
		case typ == "Boolean":
			return " = true"
		case typ == "[String!]":
			return ` = ["a", "b"]`
		}
		return ""
	}
	objs := make([]string, nObjs)
	for i := range objs {
		objs[i] = fmt.Sprintf("O%d", i)
	}
	for _, o := range objs {
		fields := []string{"id: ID!"}
		used := map[string]bool{"id": true}
		for j := 0; j < 1+r.Intn(4); j++ {
			n := pick(fuzzNames)
			if used[n] {
				continue
			}
			used[n] = true
			t := leaf()
			if r.Intn(3) == 0 {
				t = pick(objs)
			}
			t = wrap(t)
			if wide && r.Intn(6) == 0 {
				t += ` @deprecated(reason: "old")`
			}
			fields = append(fields, n+": "+t)
		}
		of := ""
		if wide {
			of = " implements Any"
		}
		fmt.Fprintf(&b, "type %s%s { %s }\n", o, of, strings.Join(fields, " "))
	}
	answers := objs
	if wide {
		fmt.Fprintf(&b, "interface Any { id: ID! }\nunion Either = %s\n", strings.Join(objs, " | "))
		answers = append(slices.Clone(objs), "Any", "Either")
	}
	var inputs []string
	for i := 0; i < nInputs; i++ {
		name := fmt.Sprintf("I%d", i)
		var fields []string
		used := map[string]bool{}
		for j := 0; j < 1+r.Intn(4); j++ {
			n := pick(fuzzNames)
			if used[n] {
				continue
			}
			used[n] = true
			t := wrap(leaf())
			switch {
			case r.Intn(4) == 0:
				t = name // itself, nullable
			case len(inputs) > 0 && r.Intn(3) == 0:
				t = wrap(pick(inputs)) // an earlier input: no required cycle
			}
			fields = append(fields, n+": "+t+dressed(t))
		}
		inputs = append(inputs, name)
		fmt.Fprintf(&b, "input %s { %s }\n", name, strings.Join(fields, " "))
	}
	ret := func() string {
		switch r.Intn(4) {
		case 0:
			return wrap(leaf())
		default:
			return wrap(pick(answers))
		}
	}
	root := func(kind string, n int) {
		var fields []string
		used := map[string]bool{}
		for i := 0; i < n; i++ {
			name := pick(fuzzOps)
			if used[name] {
				continue
			}
			used[name] = true
			var args []string
			argUsed := map[string]bool{}
			for j := 0; j < r.Intn(5); j++ {
				a := pick(fuzzNames)
				if argUsed[a] {
					continue
				}
				argUsed[a] = true
				t := wrap(leaf())
				if len(inputs) > 0 && r.Intn(3) == 0 {
					t = wrap(pick(inputs))
				}
				args = append(args, a+": "+t+dressed(t))
			}
			sig := name
			if len(args) > 0 {
				sig += "(" + strings.Join(args, ", ") + ")"
			}
			fields = append(fields, sig+": "+ret())
		}
		if len(fields) == 0 && kind == "Query" {
			fields = []string{"_: Boolean"} // a schema needs one query field
		}
		if len(fields) == 0 {
			return
		}
		fmt.Fprintf(&b, "type %s { %s }\n", kind, strings.Join(fields, "\n  "))
	}
	root("Query", r.Intn(6))
	root("Mutation", r.Intn(4))
	return b.String()
}
