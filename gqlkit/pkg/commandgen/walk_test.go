package commandgen

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// walk reads the generated Go and says what breaks its promise: a flag that is
// declared and not read, one that is read and goes nowhere, a variable of the
// request that nothing sets without a line in the summary, an any or a map.
func walk(res *Result) []string {
	var faults []string
	bad := func(format string, args ...any) { faults = append(faults, fmt.Sprintf(format, args...)) }
	fset := token.NewFileSet()
	structs := map[string][]string{} // the fields of the Vars types
	var funcs []*ast.FuncDecl
	for _, name := range sortedKeys(res.Files) {
		if !strings.HasSuffix(name, ".go") {
			continue
		}
		file, err := parser.ParseFile(fset, name, res.Files[name], 0)
		if err != nil {
			bad("%v", err)
			continue
		}
		ast.Inspect(file, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.TypeSpec:
				if s, ok := x.Type.(*ast.StructType); ok && strings.HasSuffix(x.Name.Name, "Vars") {
					structs[x.Name.Name] = []string{}
					for _, f := range s.Fields.List {
						structs[x.Name.Name] = append(structs[x.Name.Name], f.Names[0].Name)
					}
				}
			case *ast.Ident:
				if x.Name == "any" && x.Obj == nil {
					bad("%s: any", fset.Position(x.Pos()))
				}
			case *ast.InterfaceType:
				bad("%s: interface{}", fset.Position(x.Pos()))
			case *ast.FuncDecl:
				funcs = append(funcs, x)
			}
			return true
		})
	}
	commands := map[string]*commandspec.Command{}
	p := res.Model.g.settled
	for c, name := range p.funcs {
		commands[name] = c
	}
	for _, fn := range funcs {
		c := commands[fn.Name.Name]
		if c == nil {
			continue
		}
		flow := follow(fn)
		for _, flag := range flow.flags {
			if !flow.lands[flag] {
				bad("%s: %s is not put into the request", fn.Name.Name, flag)
			}
		}
		if p.vars[c] == nil {
			continue
		}
		for i, field := range structs[p.vars[c].name] {
			arg := p.vars[c].fields[i].json
			paged := slices.ContainsFunc(c.Args, func(a *commandspec.Arg) bool { return a.Var == arg && res.Model.g.pagedBy(c, a) != "" })
			told := slices.Contains(res.Summary.Notes, "command "+c.Name+": argument "+arg+" is never sent: it has no flag and nothing fills it")
			if set := flow.lands["vars."+field]; set == told && !paged {
				bad("%s: vars.%s is set: %v, and the summary says it is never sent: %v", fn.Name.Name, field, set, told)
			}
		}
	}
	return faults
}

// flow is where the values of a command's function go.
type flow struct {
	flags []string
	lands map[string]bool // the names whose value reaches the request or the handler
}

// follow finds what reaches vars, in (a handler's input) or the paging: each
// assignment and call hands the names it uses on to the one it sets.
func follow(fn *ast.FuncDecl) flow {
	out := flow{lands: map[string]bool{}}
	to := map[string][]string{} // a name to the ones its value goes into
	names := func(n ast.Node) (all []string) {
		ast.Inspect(n, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.SelectorExpr:
				if id, ok := x.X.(*ast.Ident); ok && (id.Name == "vars" || id.Name == "in") {
					all = append(all, id.Name+"."+x.Sel.Name)
					return false
				}
			case *ast.Ident:
				all = append(all, x.Name)
			}
			return true
		})
		return all
	}
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.AssignStmt:
			for _, l := range x.Lhs {
				target := names(l)
				if len(target) == 0 {
					continue
				}
				first := target[0]
				if x.Tok == token.DEFINE && strings.HasSuffix(first, "Flag") {
					out.flags = append(out.flags, first)
					continue
				}
				if first == "err" || first == "_" || first == "given" {
					continue
				}
				if strings.HasPrefix(first, "vars.") {
					out.lands[first] = true
				}
				for _, r := range x.Rhs {
					for _, from := range names(r) {
						to[from] = append(to[from], first)
					}
				}
			}
		case *ast.CallExpr:
			sel, ok := x.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "Into" && sel.Sel.Name != "WordInto" {
				return true
			}
			for _, from := range names(sel.X) {
				for _, arg := range x.Args {
					to[from] = append(to[from], names(arg)...) // the object it goes into
				}
			}
		case *ast.KeyValueExpr:
			if key, ok := x.Key.(*ast.Ident); ok && (key.Name == "Limit" || key.Name == "All") {
				for _, from := range names(x.Value) {
					if strings.HasSuffix(from, "Flag") {
						out.lands[from] = true
					}
				}
			}
		}
		return true
	})
	var reaches func(name string, seen map[string]bool) bool
	reaches = func(name string, seen map[string]bool) bool {
		if strings.HasPrefix(name, "vars.") || strings.HasPrefix(name, "in.") {
			return true
		}
		if seen[name] {
			return false
		}
		seen[name] = true
		return slices.ContainsFunc(to[name], func(next string) bool { return reaches(next, seen) })
	}
	for from := range to {
		if !strings.HasPrefix(from, "vars.") && reaches(from, map[string]bool{}) {
			out.lands[from] = true
		}
	}
	return out
}

// TestWalkSees guards the guard: a flag nobody reads, one whose value goes
// nowhere, a variable nobody sets, an any.
func TestWalkSees(t *testing.T) {
	t.Parallel()
	const file = "widget_gen.go"
	for _, tc := range []struct{ name, was, now, want string }{
		{"as it is", "", "", ""},
		{"an unread flag", "if vars.Force, err = forceFlag.Optional(); err != nil {", "if vars.Force, err = other(); err != nil {", "forceFlag is not put into the request"},
		{"a lost value", "vars.ID = idValue", "", "idFlag is not put into the request"},
		{"a lost object", "vars.Filter = &filterValue", "", "tagsFlag is not put into the request"},
		{"a variable nobody sets", "if vars.WorkspaceID, err = commands.Fill(c, \"workspaceId\", code.WorkspaceID); err != nil {", "if err := other(); err != nil {", "vars.WorkspaceID is set: false"},
		{"a page size nobody reads", "Limit: limitFlag, ", "", "limitFlag is not put into the request"},
		{"an any", "var vars WidgetGetVars", "var vars WidgetGetVars; var x any", "any"},
	} {
		res, err := Build(sampleConfig(), sampleHooks()...)
		if err != nil {
			t.Fatal(err)
		}
		text := string(res.Files[file])
		if !strings.Contains(text, tc.was) {
			t.Fatalf("%s: the sample has no %q", tc.name, tc.was)
		}
		res.Files[file] = []byte(strings.Replace(text, tc.was, tc.now, 1))
		faults := strings.Join(walk(res), "\n")
		if tc.want == "" && faults != "" || !strings.Contains(faults, tc.want) {
			t.Errorf("%s: %q, want %q", tc.name, faults, tc.want)
		}
	}
}
