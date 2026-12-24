package commandgen

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

// narrows is whether a hook left values of an argument out with Choices.
func (g *generator) narrows(c *commandspec.Command, a *commandspec.Arg) bool {
	return len(a.Choices) > 0 && plain(a) && !slices.Equal(a.Choices, g.ownChoices(c, a))
}

// checkOf is the check of an input object in this command: the one of its type,
// or where a hook set Choices on a field in it a function of the command's own,
// since another command may take the type with other choices. prefix is the
// object's path in the argument, "" or "style.".
func (w *fn) checkOf(in *ast.Definition, prefix string, fields []*commandspec.Arg) string {
	inside := func(prefix string) bool {
		return slices.ContainsFunc(fields, func(a *commandspec.Arg) bool {
			return strings.HasPrefix(a.Field, prefix) && w.g.narrows(w.c, a)
		})
	}
	if !inside(prefix) {
		return "check" + exported(in.Name)
	}
	name := "check" + exported(in.Name) + "Of" + goName(w.c.Name) + goName(strings.ReplaceAll(prefix, ".", "-"))
	var b strings.Builder
	fmt.Fprintf(&b, "// %s checks %s %s as `%s` takes it.\n", name, article(strings.ToLower(in.Name)), in.Name, w.typed(w.c))
	fmt.Fprintf(&b, "func %s(o *commands.Object) error {\nreturn commands.CheckFields(o, commands.Fields{\n", name)
	for _, x := range in.Fields {
		required := x.Type.NonNull && x.DefaultValue == nil
		check := w.check(x.Type, required)
		at := slices.IndexFunc(fields, func(a *commandspec.Arg) bool { return a.Field == prefix+x.Name })
		switch below := w.g.inputType(x.Type.Name()); {
		case at >= 0 && w.g.narrows(w.c, fields[at]):
			check = mayBe(x.Type, required, w.choicesCheck(x.Type, fields[at]))
		case below != nil && x.Type.Elem == nil && inside(prefix+x.Name+"."):
			check = mayBe(x.Type, required, "commands.CheckObject("+w.checkOf(below, prefix+x.Name+".", fields)+")")
		}
		fmt.Fprintf(&b, "%q: %s,\n", x.Name, check)
	}
	b.WriteString("})\n}\n")
	w.checks = append(w.checks, b.String())
	return name
}

// choicesCheck is the check of a value that is one of a hook's choices, or a list
// of them.
func (w *fn) choicesCheck(t *ast.Type, a *commandspec.Arg) string {
	if t.Elem != nil {
		return "commands.CheckList(" + mayBe(t.Elem, false, w.choicesCheck(t.Elem, a)) + ")"
	}
	check := "commands.CheckEnum(" + quotedList(a.Choices) + ")"
	if near := w.g.nearChoices(a, t); len(near) > 0 {
		check += ".Without(" + quotedList(near) + ")"
	}
	return check
}
