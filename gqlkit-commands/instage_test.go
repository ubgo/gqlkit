package commands

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// stageEntries are the input stage's functions code outside it may call.
var stageEntries = []string{"admit", "admitCall", "admitArgv", "refuseTwoStdinReaders", "admitCustom", "admitVars", "admitSelect", "admitSelectPaged", "admitSelectItems", "admitRaw", "admitReadSecret", "admitStart", "admitSwitchWords", "admitTypedDocument", "sameSwitch", "asServed", "labelOf", "admitLookupVar", "parentSent", "commandFirst", "refuseBothWays", "explainWord", "admitValueFlags", "admitTypedValues"}

// stageReaders are receivers whose methods the stage's files declare for
// everyone: the Flags readers a handler calls, and --limit's pflag.Value.
var stageReaders = []string{"Flags", "itemCount"}

// parsersOfText are the calls that read an argument's text as a kind; only
// the input stage makes them.
var parsersOfText = map[string][]string{
	"strconv": {"Atoi", "ParseBool", "ParseComplex", "ParseFloat", "ParseInt", "ParseUint"},
	"time":    {"Parse", "ParseDuration", "ParseInLocation"},
	"strings": {"EqualFold"},

	"commandspec": {"ReadWord", "ReadTime", "ReadAge", "SplitItems", "ListItems"},
}

// typedFlagDefiner is a pflag FlagSet method that mounts a flag pflag
// parses itself (a number, a bool, a duration, an IP...): its value would
// be read outside the stage.
var typedFlagDefiner = regexp.MustCompile(`^(Bool|Int|Int8|Int16|Int32|Int64|Uint|Uint8|Uint16|Uint32|Uint64|Float32|Float64|Duration|Count|IP|IPMask|IPNet|BytesHex|BytesBase64)(Slice)?(Var)?P?$`)

// switchMounters are the functions that may mount pflag bool flags: the
// runner's own switches (--json, --all, --yes...: on every command too), a secret's
// --<flag>-stdin and describe's --json and --llms. They take no value;
// every flag that takes one is mounted as text the stage reads.
var switchMounters = []string{"translationFlags", "defineEverywhere", "argFlags", "describeCommand"}

// enclosing is the name of the function of f that holds pos.
func enclosing(f *ast.File, pos token.Pos) string {
	for _, d := range f.Decls {
		if fd, ok := d.(*ast.FuncDecl); ok && fd.Pos() <= pos && pos < fd.End() {
			return fd.Name.Name
		}
	}
	return ""
}

// isStageFile says whether a file of the package is one of the stage's.
func isStageFile(name string) bool {
	return strings.HasPrefix(filepath.Base(name), "instage") && !strings.HasSuffix(name, "_test.go")
}

// stageBypasses lists every place outside the stage's files that checks
// or normalises an input value itself: it parses text as a kind, matches
// a value against Choices, or calls a function of the stage that is not
// an entry point (the kind parsers, the walk of List.Inputs,
// the page-size and empty-secret checks).
func stageBypasses(fset *token.FileSet, files map[string]*ast.File) []string {
	internal := map[string]bool{}
	for name, f := range files {
		if !isStageFile(name) {
			continue
		}
		for _, d := range f.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || slices.Contains(stageEntries, fd.Name.Name) || fd.Recv != nil && slices.Contains(stageReaders, recvName(fd.Recv)) {
				continue
			}
			internal[fd.Name.Name] = true
		}
	}
	var out []string
	for name, f := range files {
		if isStageFile(name) {
			continue
		}
		ast.Inspect(f, func(n ast.Node) bool {
			at := func(what string) { out = append(out, fset.Position(n.Pos()).String()+": "+what) }
			switch n := n.(type) {
			case *ast.RangeStmt:
				if isChoices(n.X) {
					at("ranges over Choices")
				}
			case *ast.CallExpr:
				switch fn := n.Fun.(type) {
				case *ast.Ident:
					if internal[fn.Name] {
						at("calls the stage's " + fn.Name)
					}
				case *ast.SelectorExpr:
					if pkg, ok := fn.X.(*ast.Ident); ok && slices.Contains(parsersOfText[pkg.Name], fn.Sel.Name) {
						at("calls " + pkg.Name + "." + fn.Sel.Name)
					}
					if pkg, ok := fn.X.(*ast.Ident); ok && pkg.Name == "slices" && slices.ContainsFunc(n.Args, isChoices) {
						at("matches Choices with slices." + fn.Sel.Name)
					}
					if internal[fn.Sel.Name] {
						at("calls the stage's " + fn.Sel.Name)
					}
					if typedFlagDefiner.MatchString(fn.Sel.Name) && len(n.Args) >= 3 && (!strings.HasPrefix(fn.Sel.Name, "Bool") || !slices.Contains(switchMounters, enclosing(f, n.Pos()))) {
						at("mounts a flag pflag parses as " + fn.Sel.Name + "; mount its text and let the stage read it")
					}
				}
			}
			return true
		})
	}
	slices.Sort(out)
	return out
}

// recvName is a method receiver's type name.
func recvName(r *ast.FieldList) string {
	t := r.List[0].Type
	if s, ok := t.(*ast.StarExpr); ok {
		t = s.X
	}
	if id, ok := t.(*ast.Ident); ok {
		return id.Name
	}
	return ""
}

// isChoices says whether an expression is x.Choices.
func isChoices(e ast.Expr) bool {
	s, ok := e.(*ast.SelectorExpr)
	return ok && s.Sel.Name == "Choices"
}

// parsePackage parses the package's non-test files.
func parsePackage(t *testing.T, fset *token.FileSet) map[string]*ast.File {
	t.Helper()
	names, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]*ast.File{}
	for _, name := range names {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if files[name], err = parser.ParseFile(fset, name, src, 0); err != nil {
			t.Fatal(err)
		}
	}
	return files
}

// Round 1 and 2 fixed input checks where each way in had its own: Call
// vars, JSON fields, --<flag>-stdin, the prompt, --limit and a custom
// command's flags each parsed, matched choices or refused an empty secret
// in their own code, and every blind round found a way that missed one.
// One input stage (instage*.go) now does it; nothing else in the package
// may parse an argument's text as a kind, match Choices, or reach past
// the stage's entry points.
func TestInputStageHasNoBypass(t *testing.T) {
	t.Parallel()
	fset := token.NewFileSet()
	files := parsePackage(t, fset)
	declared := map[string]bool{}
	for name, f := range files {
		if isStageFile(name) {
			for _, d := range f.Decls {
				if fd, ok := d.(*ast.FuncDecl); ok {
					declared[fd.Name.Name] = true
				}
			}
		}
	}
	for _, e := range stageEntries {
		if !declared[e] {
			t.Fatalf("the input stage declares no %s; update stageEntries", e)
		}
	}
	for _, b := range stageBypasses(fset, files) {
		t.Errorf("input checked outside the input stage: %s", b)
	}

	// The scan finds each kind of bypass.
	bad := `package commands
func (inv *invocation) x(a *commandspec.Arg, s string) {
	_, _ = strconv.Atoi(s)
	_, _ = time.ParseDuration(s)
	_ = strings.EqualFold(s, "A")
	_ = slices.Contains(a.Choices, s)
	for range a.Choices {}
	_, _ = commandspec.ReadAge(s)
	_ = inv.admitWord(a, s, "")
	_ = checkRequired(nil, nil, nil)
	_ = fs.IntP("count", "", 0, "")
	_ = fs.BoolP("force", "", false, "")
}
`
	f, err := parser.ParseFile(fset, "bypass.go", bad, 0)
	if err != nil {
		t.Fatal(err)
	}
	files["bypass.go"] = f
	var found []string
	for _, b := range stageBypasses(fset, files) {
		if strings.HasPrefix(b, "bypass.go") {
			found = append(found, b)
		}
	}
	if len(found) != 10 {
		t.Errorf("the scan found %d of the 10 bypasses: %v", len(found), found)
	}
}
