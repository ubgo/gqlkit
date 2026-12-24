package commandgen

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

// The generator promises that whatever a schema or a hook says, what it writes
// compiles, and sends every value a person can type. These tests write one
// package for each schema and each way to set an argument, compile them all
// against the library in one temporary module, and walk their code.

const libraryDir = "../../../gqlkit-commands"

// fixtureSchemas are the schemas of the fixtures, the ones that must never
// break the generator and the ones of the library's scenarios.
func fixtureSchemas(t *testing.T) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	for _, pattern := range []string{"testdata/*/*.graphql", "testdata/corpus/*/*.graphql", libraryDir + "/testdata/scenarios/*/*.graphql"} {
		files, err := filepath.Glob(pattern)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			name := filepath.Base(filepath.Dir(f))
			if strings.HasPrefix(filepath.Base(f), "v") { // two versions of one schema
				name += strings.TrimSuffix(filepath.Base(f), ".graphql")
			}
			out[name] = append(out[name], f)
		}
	}
	if len(out) < 30 {
		t.Fatalf("only %d fixture schemas", len(out))
	}
	return out
}

// way is one setting of an argument.
type way struct {
	name string
	set  func(m *Model, c *commandspec.Command, a *commandspec.Arg, code string) error
}

var ways = []way{
	{"fill", func(m *Model, c *commandspec.Command, a *commandspec.Arg, code string) error {
		return m.Fill(c, a.Name, code)
	}},
	{"fill beside a flag", func(m *Model, c *commandspec.Command, a *commandspec.Arg, code string) error {
		flag := a.Flag
		err := m.Fill(c, a.Name, code)
		a.Flag = flag
		return err
	}},
	{"fill when given", func(m *Model, c *commandspec.Command, a *commandspec.Arg, code string) error {
		return m.FillWhenGiven(c, a.Name, code)
	}},
	{"set", func(m *Model, c *commandspec.Command, a *commandspec.Arg, _ string) error {
		return m.Set(c, a.Name, m.g.example(c, a))
	}},
	{"default", func(m *Model, c *commandspec.Command, a *commandspec.Arg, _ string) error {
		a.Default = m.g.example(c, a)
		return nil
	}},
	{"word", func(m *Model, c *commandspec.Command, a *commandspec.Arg, _ string) error {
		return m.Positional(c, a.Name)
	}},
	{"word alone", func(m *Model, c *commandspec.Command, a *commandspec.Arg, _ string) error {
		a.Flag = ""
		return m.Positional(c, a.Name)
	}},
	{"secret", func(_ *Model, _ *commandspec.Command, a *commandspec.Arg, _ string) error {
		a.Secret = true
		return nil
	}},
	{"file", func(_ *Model, _ *commandspec.Command, a *commandspec.Arg, _ string) error { a.File = true; return nil }},
	{"invert", func(_ *Model, _ *commandspec.Command, a *commandspec.Arg, _ string) error {
		a.Invert = &commandspec.Invert{}
		return nil
	}},
	{"bool", func(m *Model, c *commandspec.Command, a *commandspec.Arg, _ string) error {
		a.Bool = &commandspec.BoolMap{True: "on", False: "off"}
		if own := m.g.ownChoices(c, a); len(own) > 1 {
			a.Bool.True, a.Bool.False = own[0], own[1]
		}
		return nil
	}},
	{"choices", func(m *Model, c *commandspec.Command, a *commandspec.Arg, _ string) error {
		a.Choices = []string{"one", "two"}
		if own := m.g.ownChoices(c, a); len(own) > 1 {
			a.Choices = own[:1]
		}
		return nil
	}},
	{"no flag", func(_ *Model, _ *commandspec.Command, a *commandspec.Arg, _ string) error { a.Flag = ""; return nil }},
	{"in a question", func(_ *Model, c *commandspec.Command, a *commandspec.Arg, code string) error {
		if c.Confirm == nil {
			c.Confirm = &commandspec.Confirm{Message: "Sure?", If: "Ask" + goName(c.Name), With: map[string]string{}}
		}
		c.Confirm.Message += " {" + a.Name + "}"
		return nil
	}},
}

// example is a value an argument takes.
func (g *generator) example(c *commandspec.Command, a *commandspec.Arg) any {
	s := &sampler{g: g, scalar: "text"}
	t := g.typeOf(c, a)
	var of func(name string, depth int) any
	of = func(name string, depth int) any {
		switch g.kindOf(name) {
		case commandspec.ArgObject:
			o := map[string]any{}
			for _, f := range g.schema.Types[name].Fields {
				if f.Type.NonNull && f.DefaultValue == nil || depth < 1 {
					if v := of(f.Type.Name(), depth+1); f.Type.Elem != nil && f.Type.Elem.Elem != nil {
						o[f.Name] = []any{[]any{v}}
					} else {
						o[f.Name] = v
					}
				}
			}
			return o
		case commandspec.ArgInt:
			return 3
		case commandspec.ArgFloat:
			return 1.5
		case commandspec.ArgBool:
			return true
		case commandspec.ArgTime, commandspec.ArgDate:
			return "2026-01-31"
		case commandspec.ArgJSON:
			return map[string]any{"a": []any{1, "b"}}
		case commandspec.ArgEnum:
			return enumValues(g.schema.Types[name])[0]
		}
		return s.scalar
	}
	v := of(t.Name(), 0)
	for ; t.Elem != nil; t = t.Elem {
		v = []any{v}
	}
	return v
}

// everyWay gives the i-th argument of a list the way (i+turn), where the two
// go together: over len(ways) turns every argument has had every way.
func everyWay(t *testing.T, cfg Config, turn int, opts ...Option) ([]Option, map[string]int) {
	t.Helper()
	type at struct{ field, arg string }
	base, err := Build(cfg)
	if err != nil {
		t.Fatal(err)
	}
	var args []at
	for _, c := range base.Model.Commands {
		for _, a := range c.Args {
			args = append(args, at{c.Kind + " " + c.Field, a.Name})
		}
	}
	used := map[string]int{}
	for i, x := range args {
		w := ways[(i+turn)%len(ways)]
		try := append(opts[:len(opts):len(opts)], Hook(func(m *Model) error {
			kind, field, _ := strings.Cut(x.field, " ")
			c := m.fieldOf(field, kind)
			a, err := argOf("everyWay", c, x.arg)
			if err != nil {
				return err
			}
			return w.set(m, c, a, "Fill"+goName(c.Name)+goName(strings.ReplaceAll(a.Name, ".", "-")))
		}))
		if _, err := Build(cfg, try...); err == nil {
			opts = try
			used[w.name]++
		}
	}
	return opts, used
}

// frontWays page a list and wrap a command in some of the turns.
func frontWays(turn int) []Option {
	return []Option{Hook(func(m *Model) error {
		if turn%2 == 1 {
			if err := m.Page(m.Field("widgets"), offsets()); err != nil {
				return err
			}
		}
		if turn%3 == 1 {
			m.Field("createWidget").Custom = &commandspec.CustomSpec{Mode: commandspec.ModeWrap}
			m.Field("names").Custom = &commandspec.CustomSpec{Mode: commandspec.ModeWrap}
		}
		return nil
	})}
}

// module is a temporary module that uses the library of this repository.
func module(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	mod, err := os.ReadFile(filepath.Join(libraryDir, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	sum, err := os.ReadFile(filepath.Join(libraryDir, "go.sum"))
	if err != nil {
		t.Fatal(err)
	}
	library, err := filepath.Abs(libraryDir)
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Replace(string(mod), "module "+commandsPath, "module example.com/fixtures", 1)
	text = strings.Replace(text, "=> ../gqlkit", "=> "+filepath.Join(library, "../gqlkit"), 1)
	text += fmt.Sprintf("\nrequire %s v0.0.0\n\nreplace %s => %s\n", commandsPath, commandsPath, library)
	for name, b := range map[string]string{"go.mod": text, "go.sum": string(sum)} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(b), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func goIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "go", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=mod", "GOPROXY=off")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go %s: %v\n%.6000s", strings.Join(args, " "), err, out)
	}
}

// textScalars reads every custom scalar of a schema as text.
func textScalars(t *testing.T, cfg Config) map[string]string {
	t.Helper()
	res, err := Build(cfg)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for name, d := range res.Model.Schema.Types {
		if d.Kind == ast.Scalar && !d.BuiltIn {
			out[name] = commandspec.ArgString
		}
	}
	return out
}

// TestEverythingCompiles writes and compiles the package of every schema with
// no settings, with the names of GroupVerb, and with every argument set in
// every way.
func TestEverythingCompiles(t *testing.T) {
	t.Parallel()
	dir := module(t)
	used, packages := map[string]int{}, 0
	put := func(name string, cfg Config, opts ...Option) {
		res, err := Build(cfg, opts...)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			return
		}
		to := filepath.Join(dir, fmt.Sprintf("p%d", packages))
		packages++
		if err := res.write(to); err != nil {
			t.Fatal(err)
		}
		for _, fault := range walk(res) {
			t.Errorf("%s: %s", name, fault)
		}
	}
	for name, files := range fixtureSchemas(t) {
		cfg := Config{Schema: files, Package: "list"}
		put(name, cfg)
		cfg.Naming, cfg.InputObjects.Flatten = Naming{Command: GroupVerb()}, commandspec.Ptr(2)
		put(name+", grouped", cfg)
		if cfg.Scalars = textScalars(t, cfg); len(cfg.Scalars) > 0 {
			put(name+", each scalar a text", cfg)
		}
	}
	front := filepath.Join(t.TempDir(), "front.graphql")
	if err := os.WriteFile(front, []byte(frontSDL), 0o600); err != nil {
		t.Fatal(err)
	}
	ids := filepath.Join(t.TempDir(), "ids.graphql")
	if err := os.WriteFile(ids, []byte(idsSDL), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, schema := range []string{front, ids, "testdata/words/schema.graphql", "testdata/shapes/schema.graphql"} {
		cfg := scalars()
		cfg.Schema, cfg.Package, cfg.InputObjects.Flatten = []string{schema}, "list", commandspec.Ptr(2)
		if schema != front {
			cfg.Scalars = nil
		}
		if schema == ids {
			cfg.Scalars = textScalars(t, cfg)
		}
		for turn := range ways {
			var first []Option
			if schema == front {
				first = frontWays(turn)
			}
			opts, set := everyWay(t, cfg, turn, first...)
			for name, n := range set {
				used[name] += n
			}
			put(fmt.Sprintf("%s, turn %d", schema, turn), cfg, opts...)
		}
	}
	for _, w := range ways {
		if used[w.name] < 3 {
			t.Errorf("the way %q was set %d times: the test does not reach it", w.name, used[w.name])
		}
	}
	goIn(t, dir, "vet", "-p", "2", "./...")
}
