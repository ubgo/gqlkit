package commands

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// flagRule is one piece of translation flag logic and the only functions
// (by "dir:Func" or "dir:Recv.Func") allowed to use it.
type flagRule struct {
	what    string
	match   func(n ast.Node, parents []ast.Node) bool
	allowed []string
}

// refersTo matches an identifier or a selector's name.
func refersTo(name string) func(ast.Node, []ast.Node) bool {
	return func(n ast.Node, _ []ast.Node) bool {
		switch n := n.(type) {
		case *ast.Ident:
			return n.Name == name
		case *ast.SelectorExpr:
			return n.Sel.Name == name
		}
		return false
	}
}

// selects matches reading the field name of a value (x.NoFlags).
func selects(field string) func(ast.Node, []ast.Node) bool {
	return func(n ast.Node, _ []ast.Node) bool {
		s, ok := n.(*ast.SelectorExpr)
		return ok && s.Sel.Name == field
	}
}

// prefixJoin matches the clash prefix joined to a name with +.
func prefixJoin(n ast.Node, _ []ast.Node) bool {
	b, ok := n.(*ast.BinaryExpr)
	if !ok || b.Op != token.ADD {
		return false
	}
	isPrefix := func(e ast.Expr) bool {
		switch e := e.(type) {
		case *ast.Ident:
			return strings.EqualFold(e.Name, "clashPrefix")
		case *ast.SelectorExpr:
			return strings.EqualFold(e.Sel.Name, "clashPrefix")
		case *ast.CallExpr:
			s, ok := e.Fun.(*ast.SelectorExpr)
			return ok && strings.EqualFold(s.Sel.Name, "clashPrefix")
		}
		return false
	}
	return isPrefix(b.X) || isPrefix(b.Y)
}

// Which translation flags a command takes, under which name and short
// form, is decided in one function, commandspec.MountFlags: the runner
// mounts what it returns, and describe (text, --json, --llms), the
// generated llms.txt and ListFlagGaps describe what it returns, so the
// mount and its description cannot disagree. Before, describe, the gaps
// of each flag, llms.txt and the mount each worked out scope, NoFlags, the
// clash name and the short form on their own, and they drifted (describe
// did not show the short form a clash kept). This scan fails when code
// outside MountFlags does that work again: reads NoFlags, decides a scope,
// lists a command's own flags, joins the clash prefix, or (in the runner)
// reads the app's flag settings itself.
func TestFlagLogicHasOneSource(t *testing.T) {
	const spec, gen, runner = "commandspec", "commandgen", "commands"
	rules := []flagRule{
		{"NoFlags read", selects("NoFlags"), []string{spec + ":MountFlags", spec + ":Command.drops", spec + ":checker.command"}},
		{"a flag's scope", refersTo("flagInScope"), []string{spec + ":MountFlags", spec + ":flagInScope"}},
		{"a command's own flags", refersTo("ownFlags"), []string{spec + ":MountFlags", spec + ":ownFlags", spec + ":checker.commandFlags", spec + ":YieldFlags"}},
		{"the clash prefix joined to a name", prefixJoin, []string{spec + ":MountFlags"}},
		// The runner reads the app's flag settings only through
		// MountFlags (and the app-level flag list).
		{"FlagFor in the runner", func(n ast.Node, p []ast.Node) bool { return inPkg(p, runner) && refersTo("FlagFor")(n, p) }, nil},
		{"Everywhere in the runner", func(n ast.Node, p []ast.Node) bool {
			s, ok := n.(*ast.SelectorExpr)
			return ok && inPkg(p, runner) && s.Sel.Name == "Everywhere" && isPkg(s.X, "commandspec")
		}, nil},
		// The runner computes the set only where it mounts; describe
		// reads what was mounted.
		{"MountFlags in the runner", func(n ast.Node, p []ast.Node) bool {
			s, ok := n.(*ast.SelectorExpr)
			return ok && inPkg(p, runner) && s.Sel.Name == "MountFlags"
		}, []string{runner + ":invocation.translationFlags", runner + ":invocation.mountEverywhere", runner + ":App.everywhere", runner + ":checkGlobalArgs"}},
		// The generator's FlagFor names arguments (isTranslationName), it
		// decides no command's runner flags; appFlags names the app's flags
		// for the Changes lines, not which command takes one.
		{"FlagFor in the generator", func(n ast.Node, p []ast.Node) bool { return inPkg(p, gen) && refersTo("FlagFor")(n, p) }, []string{gen + ":generator.isTranslationName", gen + ":appFlags"}},
	}
	dirs := map[string]string{runner: ".", spec: "../gqlkit/pkg/commandspec", gen: "../gqlkit/pkg/commandgen"}
	hits := map[string]int{}
	for pkg, dir := range dirs {
		files, err := filepath.Glob(filepath.Join(dir, "*.go"))
		if err != nil || len(files) == 0 {
			t.Fatalf("no Go files in %s (%v)", dir, err)
		}
		for _, file := range files {
			if strings.HasSuffix(file, "_test.go") {
				continue
			}
			f, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			for _, d := range f.Decls {
				fn, ok := d.(*ast.FuncDecl)
				if !ok {
					continue
				}
				where := pkg + ":" + funcName(fn)
				root := &pkgNode{pkg: pkg}
				var stack []ast.Node
				ast.Inspect(fn, func(n ast.Node) bool {
					if n == nil {
						stack = stack[:len(stack)-1]
						return true
					}
					parents := append([]ast.Node{root}, stack...)
					for _, r := range rules {
						if !r.match(n, parents) {
							continue
						}
						if !slices.Contains(r.allowed, where) {
							t.Errorf("%s (%s): %s outside commandspec.MountFlags; read the FlagMount it returns", file, where, r.what)
						}
						hits[r.what]++
					}
					stack = append(stack, n)
					return true
				})
			}
		}
	}
	// The scan sees the code it guards: each allowed use is found.
	for _, r := range rules {
		if len(r.allowed) > 0 && hits[r.what] == 0 {
			t.Errorf("%s: found nowhere, the scan no longer sees it", r.what)
		}
	}
}

// pkgNode carries the package being scanned at the bottom of the stack.
type pkgNode struct {
	ast.BadExpr
	pkg string
}

func inPkg(parents []ast.Node, pkg string) bool {
	p, ok := parents[0].(*pkgNode)
	return ok && p.pkg == pkg
}

func isPkg(e ast.Expr, name string) bool {
	id, ok := e.(*ast.Ident)
	return ok && id.Name == name
}

// funcName is "Func" or "Recv.Func".
func funcName(fn *ast.FuncDecl) string {
	if fn.Recv == nil || len(fn.Recv.List) == 0 {
		return fn.Name.Name
	}
	t := fn.Recv.List[0].Type
	if s, ok := t.(*ast.StarExpr); ok {
		t = s.X
	}
	if id, ok := t.(*ast.Ident); ok {
		return id.Name + "." + fn.Name.Name
	}
	return fn.Name.Name
}

// A bare group runs its list command, so it takes that command's
// translation flags and no other, a flag set Everywhere included: where
// the list command's NoFlags drops --yes, `acme widget --yes` is refused
// like `acme widget list --yes`, and describe --json, describe --llms and
// the generated llms.txt list both as "not on". Before, Mount put the
// Everywhere --yes on the group anyway (it treated the group as a command
// outside the list) while the generated llms.txt said the group had none:
// the mount and the description disagreed.
func TestBareGroupTakesItsListCommandsFlags(t *testing.T) {
	t.Parallel()
	const sdl = "type Widget { id: ID! name: String }\ntype Query { widgets: [Widget!]! }\n"
	set := map[string]FlagName{commandspec.FlagYes: {Everywhere: true}}
	cfg := commandgen.Config{Flags: set, Naming: commandgen.Naming{Command: commandgen.GroupVerb()}}
	list := genListWith(t, sdl, cfg, commandgen.Hook(func(m *commandgen.Model) error {
		m.Field("widgets").NoFlags = []string{commandspec.FlagYes}
		return nil
	}))
	// The page the generator writes (commandgen's render) for this list.
	l := decodeList(t, list)
	l.App.Name = "acme"
	commandspec.FillList(l)
	built := commandspec.LlmsWith(l, commandspec.LlmsOptions{Flags: set, BuildTime: true, Gaps: commandspec.ListFlagGaps(l, set, "")})
	var out bytes.Buffer
	mount := func() *App { return mountQuiet(t, appRoot(), list, set, "", &out) }
	for _, args := range [][]string{{"widget", "list", "--yes"}, {"widget", "--yes"}} {
		out.Reset()
		if code := mount().Run(args); code != commandspec.ExitUsage {
			t.Errorf("%v: exit %d, want %d (usage): %s", args, code, commandspec.ExitUsage, out.String())
		}
	}
	out.Reset()
	if code := mount().Run([]string{"describe", "--llms"}); code != 0 {
		t.Fatalf("describe --llms: exit %d", code)
	}
	for name, page := range map[string]string{"describe --llms": out.String(), "generated llms.txt": built} {
		for _, cmd := range []string{"acme widget list", "acme widget"} {
			if !strings.Contains(page, "  - not on `"+cmd+"`\n") {
				t.Errorf("%s does not list %s as not taking --yes", name, cmd)
			}
		}
	}
}
