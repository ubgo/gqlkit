package commandspec

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strings"
	"testing"
)

// TestValidate has at least one case per section of the list.
func TestValidate(t *testing.T) {
	t.Parallel()
	cmd := func(c Command) *List {
		if c.Kind == "" {
			c.Kind = KindQuery
		}
		c.Name = "x"
		return &List{Commands: []*Command{&c}}
	}
	arg := func(a Arg) *List {
		if a.Kind == "" {
			a.Kind = ArgString
		}
		a.Name = "v"
		return cmd(Command{Args: []*Arg{&a}})
	}
	format := func(f Format) *List {
		return &List{Output: Output{Formats: map[string]*Format{"x": &f}}}
	}
	resolver := func(r Resolve) *List {
		return &List{Arguments: map[string]*ListBinding{"id": {Resolve: &r}}}
	}
	for _, tc := range []struct {
		name string
		in   *List
		want string
	}{
		{"app: name", &List{App: App{Name: "Acme"}}, `App.Name "Acme" must be lower case`},
		{"values: fallback", &List{Values: map[string]*Value{"w": {Fallback: &Fallback{Query: "{me{id}}"}}}}, `Values["w"].Fallback needs Query and Pick`},
		{"values: short", &List{Values: map[string]*Value{"w": {Short: "ws"}}}, `Values["w"].Short "ws" must be one letter`},
		{"arguments: no query", resolver(Resolve{}), `Arguments["id"].Resolve needs Query and Pick`},
		{"arguments: uses", resolver(Resolve{Query: "q", Pick: ".", Uses: []string{"nope"}}), `Arguments["id"].Resolve.Uses: no value named "nope"`},
		{"arguments: cache", resolver(Resolve{Query: "q", Pick: ".", Cache: "disk"}), `Arguments["id"].Resolve.Cache: "disk" is not one of run, none`},
		{"flags: comma", &List{Flags: Flags{Lists: Lists{Comma: "some"}}}, "Flags.Lists.Comma"},
		{"output: pretty", &List{Output: Output{Pretty: "yes"}}, "Output.Pretty"},
		{"output: time", &List{Output: Output{Table: TableConfig{Time: "utc"}}}, "Output.Table.Time"},
		{"output: max columns", &List{Output: Output{Table: TableConfig{MaxColumns: -1}}}, "Output.Table.MaxColumns is -1"},
		{"output: default tty", &List{Output: Output{Default: OutputDefault{TTY: "tabel"}}}, `Output.Default.TTY: "tabel" is not one of json, table, yaml`},
		{"output: default pipe", &List{Output: Output{Default: OutputDefault{Pipe: "csv"}}}, `Output.Default.Pipe: "csv"`},
		{"paging: page size", &List{Paging: Paging{PageSize: -1}}, "Paging.PageSize is -1"},
		{"paging: max items", &List{Paging: Paging{MaxItems: -5}}, "Paging.MaxItems is -5"},
		{"output: built-in name", &List{Output: Output{Formats: map[string]*Format{"json": {Kind: FormatJSON}}}}, "would replace the built-in json format"},
		{"output: format kind", format(Format{Kind: "csv"}), `Output.Formats.x.Kind: "csv"`},
		{"output: keyvalue", format(Format{Kind: FormatKeyValue}), "keyvalue needs Key and Value"},
		{"output: keyvalue style", format(Format{Kind: FormatKeyValue, Key: "k", Value: "v", Style: "ini"}), "Output.Formats.x.Style"},
		{"output: lines", format(Format{Kind: FormatLines}), "lines needs Path"},
		{"output: template", format(Format{Kind: FormatTemplate}), "template needs Text"},
		{"secrets: when", &List{Secrets: Secrets{When: map[string]string{"A.b": "c"}}}, "not in Secrets.Fields"},
		{"secrets: when names nothing", &List{Secrets: Secrets{Fields: []string{"A.b"}, When: map[string]string{"A.b": ""}}}, "names no field"},
		{"errors: exact", &List{Errors: Errors{Exact: map[string]int{"x.y": 70}}}, "Errors.Exact.x.y: exit 70"},
		{"errors: prefix", &List{Errors: Errors{Prefix: map[string]int{"x": 70}}}, "Errors.Prefix.x: exit 70"},
		{"errors: segment", &List{Errors: Errors{Segment: map[string]int{"x": 70}}}, "Errors.Segment.x: exit 70"},
		{"errors: http exit", &List{Errors: Errors{HTTP: map[string]int{"404": 70}}}, "Errors.HTTP.404: exit 70"},
		{"errors: exact 0", &List{Errors: Errors{Exact: map[string]int{"x.y": 0}}}, "Errors.Exact.x.y: exit 0 is success"},
		{"errors: prefix 0", &List{Errors: Errors{Prefix: map[string]int{"x": 0}}}, "Errors.Prefix.x: exit 0 is success"},
		{"errors: segment 0", &List{Errors: Errors{Segment: map[string]int{"x": 0}}}, "Errors.Segment.x: exit 0 is success"},
		{"errors: http 0", &List{Errors: Errors{HTTP: map[string]int{"404": 0}}}, "Errors.HTTP.404: exit 0 is success"},
		{"errors: exit 0 named", &List{Errors: Errors{Exits: map[string]string{"0": "x"}}}, "64 to 113"},
		{"errors: http status with a zero", &List{Errors: Errors{HTTP: map[string]int{"0404": 1}}}, "Errors.HTTP.0404: not an HTTP status"},
		{"errors: app exit with a sign", &List{Errors: Errors{Exits: map[string]string{"+64": "gone"}}}, "Errors.Exits.+64: app exit codes are"},
		{"errors: http status", &List{Errors: Errors{HTTP: map[string]int{"4xx": 1}}}, "Errors.HTTP.4xx: not an HTTP status"},
		{"errors: exits range", &List{Errors: Errors{Exits: map[string]string{"12": "x"}}}, "64 to 113"},
		{"hooks", &List{Hooks: Hooks{After: []HookRef{{}}}}, "hook name is required"},
		{"command: kind", cmd(Command{Kind: "subscription"}), `command x: Kind: "subscription" is not one of query, mutation, custom`},
		{"command: custom missing", cmd(Command{Kind: KindCustom}), "a custom command needs Custom"},
		{"command: custom mode", cmd(Command{Kind: KindCustom, Custom: &CustomSpec{Mode: "patch"}}), "Custom.Mode"},
		{"command: wrap", cmd(Command{Kind: KindCustom, Custom: &CustomSpec{Mode: ModeWrap}}), "mode wrap is for a generated command"},
		{"command: replace", cmd(Command{Kind: KindCustom, Custom: &CustomSpec{Mode: ModeReplace}}), "mode replace is for a generated command"},
		{"command: unknown format", cmd(Command{Output: &CommandOutput{Default: FormatJSON, Formats: []string{FormatJSON, "envv"}}}), `Output.Formats: no format named "envv"`},
		{"command: default format", cmd(Command{Output: &CommandOutput{Default: "envv"}}), `Output.Default: "envv" is not one of json, table, yaml`},
		{"command: formats without a default", cmd(Command{Output: &CommandOutput{Formats: []string{FormatYAML}}}), "Output.Default is needed: json"},
		{"command: custom flag", cmd(Command{Kind: KindCustom, Custom: &CustomSpec{Mode: ModeAdd, Flags: map[string]*CustomFlag{"n": {Type: "float"}}}}), "Custom.Flags.n.Type"},
		{"command: custom short", cmd(Command{Kind: KindCustom, Custom: &CustomSpec{Mode: ModeAdd, Flags: map[string]*CustomFlag{"n": {Type: CustomFlagBool, Short: "nn"}}}}), `Custom.Flags.n.Short "nn" must be one letter`},
		{"command: confirm placeholder", cmd(Command{Args: []*Arg{{Name: "id", Var: "id", Kind: ArgString}}, Confirm: &Confirm{Message: "Drop {idd}?"}}), "Confirm.Message: {idd} names no argument"},
		{"command: wrap positional", cmd(Command{Document: "{x}", Custom: &CustomSpec{Mode: ModeWrap, Positional: []string{"A"}}}), "a wrapped command takes the arguments of the generated one"},
		{"command: flag name", arg(Arg{Flag: "a b"}), `argument v: "a b" is not a flag name`},
		{"command: flag taken", cmd(Command{Args: []*Arg{{Name: "a", Kind: ArgString, Flag: "f"}}, Output: &CommandOutput{FormatFlag: "f"}}), "Output.FormatFlag: the flag --f is taken by argument a"},
		{"command: secret stdin taken", cmd(Command{Args: []*Arg{{Name: "a", Kind: ArgString, Flag: "p", Secret: true}, {Name: "b", Kind: ArgString, Flag: "p-stdin"}}}), "argument b: the flag --p-stdin is taken by argument a"},
		{"command: help taken", arg(Arg{Flag: "help"}), "the flag --help is taken by cobra's help"},
		{"command: short taken", cmd(Command{Args: []*Arg{{Name: "a", Kind: ArgString, Flag: "a", Short: "x"}, {Name: "b", Kind: ArgString, Flag: "b", Short: "x"}}}), "argument b: the short flag -x is taken by argument a"},
		{"command: short h", arg(Arg{Flag: "f", Short: "h"}), "the short flag -h is taken by cobra's help"},
		{"command: position gap", arg(Arg{Positional: 2}), "no argument at position 1 of 1"},
		{"command: position twice", cmd(Command{Args: []*Arg{{Name: "a", Kind: ArgString, Positional: 1}, {Name: "b", Kind: ArgString, Positional: 1}}}), "arguments a and b have the same position 1"},
		{"command: variadic", arg(Arg{Positional: 1, Variadic: true}), "a variadic argument must be a list"},
		{"command: values", cmd(Command{Values: []string{"nope"}}), `Values: no value named "nope"`},
		{"command: secrets", cmd(Command{Secrets: "hide"}), "command x: Secrets"},
		{"command: no flags", cmd(Command{NoFlags: []string{"color"}}), "command x: NoFlags"},
		{"command: format short", cmd(Command{Output: &CommandOutput{FormatFlag: "format", FormatShort: "fo"}}), "FormatShort \"fo\" must be one letter"},
		{"command: format short alone", cmd(Command{Output: &CommandOutput{FormatShort: "f"}}), "FormatShort needs Output.FormatFlag"},
		{"command: define", cmd(Command{Output: &CommandOutput{Define: map[string]*Format{"env": {Kind: "csv"}}}}), "Output.Define.env.Kind"},
		{"command: paging style", cmd(Command{Paging: &PagingSpec{Style: "pages", Items: "."}}), "Paging.Style"},
		{"command: paging items", cmd(Command{Paging: &PagingSpec{Style: PagingPage}}), "Paging.Items is required"},
		{"argument: kind", arg(Arg{Kind: "datetime"}), `command x: argument v: Kind: "datetime"`},
		{"argument: short", arg(Arg{Short: "vv"}), "one letter"},
		{"argument: needs on a string", arg(Arg{Needs: []string{"x"}}), "Needs is for a whole input-object argument"},
		{"argument: needs of an unknown type", arg(Arg{Type: "[Size!]!", Kind: ArgJSON, List: true, Needs: []string{"[].w"}}), "its type Size is not in Inputs"},
		{"argument: items on a string", arg(Arg{Items: &InputField{Kind: ArgInt}}), "Items is for a list of lists"},
		{"argument: secret positional", arg(Arg{Secret: true, Positional: 1}), "cannot be positional"},
		{"argument: secret int", arg(Arg{Kind: ArgInt, Secret: true}), "only a single string, a JSON value, an input object or a list of input objects"},
		{"argument: two sources", arg(Arg{Source: &ArgSource{Value: "a", Resolve: "b"}}), "are exclusive"},
		{"argument: unknown value", arg(Arg{Source: &ArgSource{Value: "nope"}}), `no value named "nope"`},
		{"argument: unknown resolver", arg(Arg{Source: &ArgSource{Resolve: "nope"}}), `"nope" is not in Arguments`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			FillList(tc.in)
			err := ValidateList(tc.in)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
			// One fault gives one problem: none is reported twice.
			var all interface{ Unwrap() []error }
			if errors.As(err, &all) && len(all.Unwrap()) != 1 {
				t.Errorf("one fault, %d problems:\n%v", len(all.Unwrap()), err)
			}
		})
	}
}

// TestEveryBaseExitMaps (regression): an error map took only the base
// exits from 0 to 11, read off the constants' order, and refused
// ExitInterrupted (130). Every base exit, and only those or the app's own,
// may be mapped, but 0: an error is no success.
func TestEveryBaseExitMaps(t *testing.T) {
	t.Parallel()
	for exit := range ExitNames {
		l := &List{Errors: Errors{Exact: map[string]int{"X": exit}}}
		FillList(l)
		if err := ValidateList(l); (err != nil) != (exit == ExitOK) {
			t.Errorf("exit %d: %v", exit, err)
		}
	}
	l := &List{Errors: Errors{Exact: map[string]int{"X": 13}}}
	FillList(l)
	if err := ValidateList(l); err == nil {
		t.Error("exit 13, neither base nor the app's, was taken")
	}
}

// TestClosedSets guards the rule of constants.go: a closed set is an
// exported *Values slice, complete, and checked somewhere.
func TestClosedSets(t *testing.T) {
	t.Parallel()
	parse := func(path string) *ast.File {
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		return f
	}

	// validate.go has no set of its own.
	used := map[string]bool{}
	ast.Inspect(parse("validate.go"), func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CompositeLit:
			a, ok := n.Type.(*ast.ArrayType)
			if !ok {
				break
			}
			if e, ok := a.Elt.(*ast.Ident); ok && e.Name == "string" {
				t.Error("validate.go has an inline set: make it a *Values slice in constants.go")
			}
		case *ast.Ident:
			used[n.Name] = true
		}
		return true
	})

	sets := map[string][]string{} // *Values slice -> its constants
	var blocks [][]string         // constant names, by const block
	for _, d := range parse("constants.go").Decls {
		g, ok := d.(*ast.GenDecl)
		if !ok {
			continue
		}
		var block []string
		for _, s := range g.Specs {
			v := s.(*ast.ValueSpec)
			name := v.Names[0].Name
			if g.Tok == token.CONST {
				block = append(block, name)
			} else if strings.HasSuffix(name, "Values") {
				for _, e := range v.Values[0].(*ast.CompositeLit).Elts {
					sets[name] = append(sets[name], e.(*ast.Ident).Name)
				}
			}
		}
		blocks = append(blocks, block)
	}
	if len(sets) < 13 {
		t.Fatalf("found only %d *Values slices: %v", len(sets), sets)
	}
	for name := range sets {
		// PagingValues is what the schema scan recognises, not a setting's
		// choices: PagingStyleValues is the checked set.
		if name != "PagingValues" && !used[name] {
			t.Errorf("%s is checked nowhere in validate.go", name)
		}
	}
	for _, block := range blocks {
		for name, set := range sets {
			if name == "PagingValues" || !slices.Contains(block, set[0]) {
				continue
			}
			for _, c := range block {
				// --help belongs to cobra: no setting may name it.
				if c != "FlagHelp" && !slices.Contains(set, c) {
					t.Errorf("%s misses %s", name, c)
				}
			}
		}
	}
}

// TestNilEntries: a hook removes an entry by setting it to nil; Mount and
// the generator used to panic on one.
func TestNilEntries(t *testing.T) {
	t.Parallel()
	l := &List{
		Values:    map[string]*Value{"v": nil},
		Arguments: map[string]*ListBinding{"a": nil},
		Output:    Output{Formats: map[string]*Format{"f": nil}},
		Commands: []*Command{nil, {
			Name: "x", Kind: KindCustom, Args: []*Arg{nil},
			Custom: &CustomSpec{Mode: ModeAdd, Flags: map[string]*CustomFlag{"n": nil}},
			Output: &CommandOutput{Define: map[string]*Format{"d": nil}},
		}},
	}
	FillList(l)
	if err := ValidateList(l); err != nil {
		t.Fatal(err)
	}
	c := l.Commands[0]
	if n := len(l.Values) + len(l.Arguments) + len(l.Output.Formats) + len(c.Args) + len(c.Custom.Flags) + len(c.Output.Define); n != 0 || len(l.Commands) != 1 {
		t.Fatalf("%d nil entries left, %d commands", n, len(l.Commands))
	}
}
