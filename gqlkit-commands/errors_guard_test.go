package commands

import (
	"go/ast"
	"go/parser"
	"go/token"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// isErrStageFile says whether a file is the error stage's (errors.go and
// errors_text.go): the files that build an Error from its fields, turn
// library text into parts and write an error to stderr.
func isErrStageFile(name string) bool {
	return strings.HasPrefix(name, "errors") && !strings.HasSuffix(name, "_test.go")
}

// specFields are the fields whose value is a name from the command list or
// the code: a specText may be made of them (Items, Next, HasNext: a
// PagingSpec's paths; From: a format's; command and field: a call's command name and root
// field; Full, Plain: a jqshape.Reason, whose words are its own and the names
// of the list's path, Plain those of a --jq with none of its names).
var specFields = []string{"Name", "Flag", "Short", "Shorthand", "FormatFlag", "Formats", "Choices", "Key", "Value", "Path", "Field", "name", "Items", "Next", "HasNext", "TotalPages", "Keep", "command", "field", "From", "Full", "Plain"}

// specFuncs are the functions whose result is a name from the list or the
// code, made from the list's entries: a specText may be made of them.
var specFuncs = []string{"valueFlag", "argLabel", "secretLabel", "commandName", "CommandPath", "Name", "flagName", "EnvName", "MatchLabel", "TimeForms", "FormatNames", "Join", "Itoa", "TemplateReads", "Type", "LookupFault", "rowsFrom"}

// specIdents are the variables, by the function that has them, that hold
// a name from the list or the code: a flag as mounted (flagText), a named
// value's name. Each is reviewed; a new one needs a reason here.
var specIdents = map[string][]string{
	"confirmMatch":     {"flag"},         // inv.flagText: the confirm flag as mounted
	"noTerminalYes":    {"flag"},         // inv.flagText: the yes flag as mounted
	"next":             {"flag"},         // inv.flagText: --limit as mounted
	"noColumns":        {"s"},            // inv.flagText: --select as mounted
	"value":            {"name"},         // a named value's name: the list's Values key
	"findValue":        {"name"},         // a named value's name: the list's Values key
	"appValue":         {"name"},         // a named value's name: the list's Values key
	"needless":         {"v"},            // a named value's name: the list's Values key
	"sendLookup":       {"name"},         // a named value's name or a list lookup's key
	"notAChoice":       {"choices"},      // an argument's or a custom flag's Choices
	"varLabel":         {"name"},         // a variable the document declares: a GraphQL name
	"admitCustom":      {"names"},        // the custom command's Positional names
	"readPath":         {"name", "path"}, // the Paging setting and its path
	"wrongShape":       {"path", "kind"}, // a Paging path; the kind is the pager's constant word
	"resolve":          {"key"},          // the list's Arguments key of a resolver
	"rowsKept":         {"missing"},      // a field the command's own document asks for
	"jsonHint":         {"n"},            // the mounted name of the output flag
	"withShort":        {"flag"},         // inv.flagName or a command's Output.FormatFlag: a flag as mounted
	"bracketed":        {"names"},        // declared and registered names: the list's custom commands, hooks and formats
	"cutError":         {"says"},         // the paging's HasNext or TotalPages path
	"checkHooked":      {"key"},          // as checkObject
	"checkObject":      {"key"},          // a key of the answer the request's document asks for (answerNode.kid found it): a field name or alias, never an answer's value
	"tableMisfit":      {"from"},         // the format's or the command's From path
	"admitSelectKeeps": {"keep", "path"}, // fields of the command's Paging.Keep
	"admitObject":      {"name"},         // an input object type's name: a List.Inputs key
	"filledValue":      {"key"},          // as resolve
	"notSet":           {"name"},         // a List.Values key
	"splitError":       {"name"},         // a named value's name: the list's Values key
}

// partBuilders are the calls whose format is a runner message's: the
// format is a constant with %s verbs only (parts give all the rest).
var partBuilders = map[string]int{"usage": 0, "internal": 0, "failure": 2, "note": 0, "confirmRefused": 0}

// stderrUsers are the files besides the error stage that may touch the
// app's stderr: mount.go sets it up, input.go asks at a prompt, ctx.go
// hands it to a custom command (the app's own stream).
var stderrUsers = []string{"mount.go", "input.go", "ctx.go"}

// mountErrFuncs are the functions that may make an error with fmt.Errorf
// or errors.New: they run when the app mounts the list (the app author's
// mistakes, never a run's error line), or are a handler's Go API.
var mountErrFuncs = []string{"Mount", "mount", "ensureGroups", "registrations", "expressions", "mountGroups", "groupFor", "translationFlags", "checkGlobalArgs", "Decode"}

// verbRe finds a format's verbs.
var verbRe = regexp.MustCompile(`%.`)

// errorStageBypasses lists every place outside the error stage that makes
// an error line's text on its own: an Error built from its fields, a
// runner message whose format is not a constant with %s verbs, a specText
// made from something that is not a name, a write to stderr, and an error
// made with fmt.Errorf or errors.New where a run can return it.
func errorStageBypasses(fset *token.FileSet, files map[string]*ast.File) []string {
	consts := map[string]bool{}
	for _, f := range files {
		for _, d := range f.Decls {
			if g, ok := d.(*ast.GenDecl); ok && g.Tok == token.CONST {
				for _, s := range g.Specs {
					for _, n := range s.(*ast.ValueSpec).Names {
						consts[n.Name] = true
					}
				}
			}
		}
	}
	var out []string
	for name, f := range files {
		if isErrStageFile(name) {
			continue
		}
		for _, d := range f.Decls {
			fd, isFunc := d.(*ast.FuncDecl)
			fn := ""
			if isFunc {
				fn = fd.Name.Name
			}
			ast.Inspect(d, func(n ast.Node) bool {
				at := func(what string) { out = append(out, fset.Position(n.Pos()).String()+": "+what) }
				switch n := n.(type) {
				case *ast.CompositeLit:
					if id, ok := n.Type.(*ast.Ident); ok && id.Name == "Error" {
						at("builds an Error from its fields")
					} else if ok && id.Name == "text" {
						at("builds a message's text")
					}
				case *ast.SelectorExpr:
					switch n.Sel.Name {
					case "errOut", "ErrOrStderr", "SetErr":
						if !slices.Contains(stderrUsers, name) {
							at("touches stderr (" + n.Sel.Name + ")")
						}
					case "Stderr":
						if x, ok := n.X.(*ast.Ident); ok && x.Name == "os" && name != "mount.go" {
							at("touches os.Stderr")
						}
					case "Message":
						// Reading a message is fine; setting one is not
						// (see AssignStmt).
					}
				case *ast.AssignStmt:
					for _, l := range n.Lhs {
						if s, ok := l.(*ast.SelectorExpr); ok && s.Sel.Name == "Message" {
							at("sets an error's Message")
						}
					}
				case *ast.CallExpr:
					callee := calleeName(n.Fun)
					if i, ok := partBuilders[callee]; ok && len(n.Args) > i {
						lit, isLit := n.Args[i].(*ast.BasicLit)
						if !isLit || lit.Kind != token.STRING {
							at(callee + "'s format is not a constant")
						} else if text, err := strconv.Unquote(lit.Value); err == nil {
							for _, v := range verbRe.FindAllString(text, -1) {
								if v != "%s" && v != "%%" {
									at(callee + "'s format has the verb " + v + "; parts give the text (%s)")
								}
							}
						}
					}
					switch callee {
					case "own", "theirs", "saying":
						if _, plain := n.Fun.(*ast.Ident); plain {
							at(callee + " says what is the runner's text; only the error stage does")
						}
					case "specText", "joined":
						if len(n.Args) > 0 && !specOrigin(n.Args[0], consts, specIdents[fn]) {
							at(callee + " of something that is not a name from the list or the code")
						}
					case "field":
						if len(n.Args) > 0 && !specOrigin(n.Args[0], consts, specIdents[fn]) {
							at("a field path of something that is not a name")
						}
					case "fmt.Errorf", "errors.New":
						if !slices.Contains(mountErrFuncs, fn) && !authorError(n) {
							at(callee + " makes an error a run can return; use usage, internal, failure or foreign")
						}
					case "fmt.Fprint", "fmt.Fprintf", "fmt.Fprintln":
						if len(n.Args) > 0 && touchesStderr(n.Args[0]) && !slices.Contains(stderrUsers, name) {
							at("writes to stderr")
						}
					}
				}
				return true
			})
		}
	}
	slices.Sort(out)
	return out
}

// authorError says whether fmt.Errorf or errors.New makes an error for the
// app's author: its text starts with errPrefix.
func authorError(call *ast.CallExpr) bool {
	if len(call.Args) == 0 {
		return false
	}
	b, ok := call.Args[0].(*ast.BinaryExpr)
	if !ok {
		return false
	}
	id, ok := b.X.(*ast.Ident)
	return ok && id.Name == "errPrefix"
}

// calleeName is a call's function as written: "usage", "fmt.Errorf",
// "field" (a method's name).
func calleeName(fun ast.Expr) string {
	switch f := fun.(type) {
	case *ast.Ident:
		return f.Name
	case *ast.SelectorExpr:
		if x, ok := f.X.(*ast.Ident); ok && (x.Name == "fmt" || x.Name == "errors") {
			return x.Name + "." + f.Sel.Name
		}
		return f.Sel.Name
	}
	return ""
}

// touchesStderr says whether an expression is the app's stderr.
func touchesStderr(e ast.Expr) bool {
	found := false
	ast.Inspect(e, func(n ast.Node) bool {
		if s, ok := n.(*ast.SelectorExpr); ok && (s.Sel.Name == "errOut" || s.Sel.Name == "Stderr") {
			found = true
		}
		return true
	})
	return found
}

// specOrigin says whether an expression is made only of names from the
// list or the code: string literals, constants, the specFields of a value,
// the results of specFuncs (strings.Join of such names), the reviewed
// specIdents of the function, and + of those.
func specOrigin(e ast.Expr, consts map[string]bool, idents []string) bool {
	switch x := e.(type) {
	case *ast.BasicLit:
		return x.Kind == token.STRING
	case *ast.Ident:
		return consts[x.Name] || slices.Contains(idents, x.Name)
	case *ast.ParenExpr:
		return specOrigin(x.X, consts, idents)
	case *ast.StarExpr:
		return specOrigin(x.X, consts, idents)
	case *ast.BinaryExpr:
		return x.Op == token.ADD && specOrigin(x.X, consts, idents) && specOrigin(x.Y, consts, idents)
	case *ast.SelectorExpr:
		if pkg, ok := x.X.(*ast.Ident); ok && pkg.Name == "commandspec" {
			return true
		}
		return slices.Contains(specFields, x.Sel.Name) && !strings.Contains(exprText(x.X), "inv.g")
	case *ast.CallExpr:
		callee := calleeName(x.Fun)
		if callee == "specText" || callee == "string" {
			return len(x.Args) == 1 && specOrigin(x.Args[0], consts, idents)
		}
		if callee == "Join" {
			return len(x.Args) == 2 && specOrigin(x.Args[0], consts, idents)
		}
		return slices.Contains(specFuncs, callee)
	}
	return false
}

// exprText is a selector chain as written ("inv.g").
func exprText(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.Ident:
		return x.Name
	case *ast.SelectorExpr:
		return exprText(x.X) + "." + x.Sel.Name
	}
	return ""
}

// Round 1 and 2 cleaned error text in several places of their own (the
// flag errors, cobra's argument errors, the --jq reason, the output
// stage's wording, %q of words in usage calls), and each blind round found
// an error line that repeated a value one of them missed. One error stage
// (errors*.go) now makes every runner message from parts and scrubs the
// rest at one exit point; nothing else in the package may build an error
// line's text or write to stderr.
func TestErrorsHaveOneSanitiser(t *testing.T) {
	t.Parallel()
	fset := token.NewFileSet()
	files := parsePackage(t, fset)
	for _, b := range errorStageBypasses(fset, files) {
		t.Errorf("an error made outside the error stage: %s", b)
	}

	// The scan finds each kind of bypass.
	bad := `package commands
func (inv *invocation) x(c *commandspec.Command, s string, err error) error {
	_ = &Error{Code: "usage", Message: s}
	_ = usage(s)
	_ = usage("%q of %v", specText(c.Name), specText(c.Name))
	_ = specText(s)
	_ = specText(inv.g.output)
	_ = specText(err.Error())
	_ = joined(inv.flags.Strings("x"), ", ")
	_, _ = fmt.Fprintln(inv.app.errOut, s)
	e := usage("x")
	e.Message = s
	_ = specText(c.Name).field(specText(s))
	_ = saying("usage", 2, own(s))
	_ = text{format: s}
	return fmt.Errorf("bad %s", s)
}
`
	f, err := parser.ParseFile(fset, "bypass.go", bad, 0)
	if err != nil {
		t.Fatal(err)
	}
	files["bypass.go"] = f
	var found []string
	for _, b := range errorStageBypasses(fset, files) {
		if strings.HasPrefix(b, "bypass.go") {
			found = append(found, b)
		}
	}
	// specText(s) in field() is found twice: as a conversion and as a
	// field path.
	if want := 17; len(found) != want {
		t.Errorf("the scan found %d of the %d bypasses:\n%s", len(found), want, strings.Join(found, "\n"))
	}
}
