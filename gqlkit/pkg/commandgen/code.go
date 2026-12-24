package commandgen

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// codeField is one function of the app's: a field of the generated Code.
type codeField struct {
	name, goType string
	role         string
	// args are the arguments it gives, commands how many; lines the other
	// things it does.
	args     []string
	commands map[string]bool
	lines    []string
}

// The roles of a Code function.
const (
	roleValue = "gives a value"
	roleAsk   = "says when to ask"
	roleRun   = "runs a command"
	roleWrap  = "runs around a command"
	roleCell  = "makes a cell"
	rolePrint = "writes a format"
)

// codeFields are the functions the app gives, by name. One function has one
// role and one type: a value may stand in a question too.
func (g *generator) codeFields(p *plan) ([]*codeField, error) {
	x := &codeUses{p: p, fields: map[string]*codeField{}, first: map[string]string{}}
	// The fills say the types; a question takes any of them.
	for _, c := range g.list.Commands {
		x.ofFills(c)
	}
	for _, c := range g.list.Commands {
		x.ofCommand(c)
	}
	fields, errs := x.fields, x.errs
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	out := make([]*codeField, 0, len(fields))
	for _, name := range sortedKeys(fields) {
		out = append(out, fields[name])
	}
	return out, nil
}

// codeUses collects what every command needs of the app's Go.
type codeUses struct {
	p      *plan
	fields map[string]*codeField
	first  map[string]string // what each was used for first
	errs   []error
}

// add is one use of a function; nil, with a fault, where it does not go with
// the uses before it.
func (x *codeUses) add(c *commandspec.Command, name, role, goType, use string) *codeField {
	if !isCodeName(name) {
		x.errs = append(x.errs, fmt.Errorf("command %s: %s: %q is not an exported Go name", c.Name, use, name))
		return nil
	}
	f := x.fields[name]
	if f == nil {
		f = &codeField{name: name, role: role, goType: goType, commands: map[string]bool{}}
		x.fields[name], x.first[name] = f, fmt.Sprintf("%s of command %s", use, c.Name)
	}
	if f.role != role || f.goType != goType {
		x.errs = append(x.errs, fmt.Errorf("the function Code.%s has two uses that need two functions: %s (%s) and %s of command %s (%s); give one another name", name, x.first[name], f.goType, use, c.Name, goType))
		return nil
	}
	return f
}

// valueFunc is the type of a function that gives a value.
func valueFunc(goType string) string { return "func(*commands.Ctx) (" + goType + ", error)" }

func (x *codeUses) ofFills(c *commandspec.Command) {
	for _, a := range c.Args {
		if a.Fill == nil {
			continue
		}
		if f := x.add(c, a.Fill.Code, roleValue, valueFunc(x.p.fillType(c, a)), fillText(a.Fill)+" for "+a.Name); f != nil {
			f.args, f.commands[c.Name] = append(f.args, a.Name), true
		}
	}
}

func (x *codeUses) ofCommand(c *commandspec.Command) {
	typed := "`" + x.p.typed(c) + "`"
	x.ofQuestion(c, typed)
	if added(c) {
		if f := x.add(c, codeName(c), roleRun, "func(*commands.Ctx, "+x.p.inputs[c]+") error", "Custom.Code"); f != nil {
			f.lines = append(f.lines, typed)
		}
	}
	if wrapped(c) {
		if f := x.add(c, codeName(c), roleWrap, "func(c *commands.Ctx, args "+x.p.args[c]+", next func() error) error", "Custom.Code"); f != nil {
			f.lines = append(f.lines, typed)
		}
	}
	for _, u := range x.p.outputCode(c) {
		if x.p.rows[c] == "" {
			x.errs = append(x.errs, fmt.Errorf("command %s: %s needs rows with a type, and the answer has none there: Output.From %q must be a plain path to objects (.rows)", c.Name, u.use, outputOf(c).From))
		} else if f := x.add(c, u.code, u.role, u.goType, u.use); f != nil {
			f.lines = append(f.lines, u.what+" of "+typed)
		}
	}
}

// ofQuestion are the functions of a command's question.
func (x *codeUses) ofQuestion(c *commandspec.Command, typed string) {
	q := c.Confirm
	if q == nil {
		return
	}
	for _, word := range sortedKeys(q.With) {
		t := valueFunc("string")
		if f := x.fields[q.With[word]]; f != nil && f.role == roleValue {
			t = f.goType // any value can stand in a question
		}
		if f := x.add(c, q.With[word], roleValue, t, "Confirm.With "+word); f != nil {
			f.lines = append(f.lines, fmt.Sprintf("{%s} in the question of %s", word, typed))
		}
	}
	if q.If != "" {
		if f := x.add(c, q.If, roleAsk, "func("+x.p.args[c]+") bool", "Confirm.If"); f != nil {
			f.lines = append(f.lines, typed)
		}
	}
}

// codeName is the Code field of a command written in Go: InitCommand, and
// Whoami for a wrapper.
func codeName(c *commandspec.Command) string {
	switch {
	case c.Custom.Code != "":
		return c.Custom.Code
	case wrapped(c):
		return goName(c.Name)
	}
	return goName(c.Name) + "Command"
}

// doc is what a Code field's comment says after its name.
func (f *codeField) doc() string {
	switch f.role {
	case roleAsk:
		return "says when " + joinAnd(f.lines) + " asks."
	case roleRun:
		return "runs " + joinAnd(f.lines) + "."
	case roleWrap:
		return "runs around " + joinAnd(f.lines) + "."
	case roleCell:
		return "is " + joinAnd(f.lines) + "."
	case rolePrint:
		return "writes " + joinAnd(f.lines) + "."
	}
	var says []string
	if len(f.args) > 0 {
		slices.SortFunc(f.args, func(a, b string) int {
			if d := strings.Count(a, ".") - strings.Count(b, "."); d != 0 {
				return d
			}
			return strings.Compare(a, b)
		})
		commands := "1 command"
		if n := len(f.commands); n != 1 {
			commands = fmt.Sprintf("%d commands", n)
		}
		says = append(says, strings.Join(slices.Compact(f.args), ", ")+": "+commands+".")
	}
	if len(f.lines) > 0 {
		says = append(says, joinAnd(f.lines)+".")
	}
	return "gives " + strings.Join(says, " It gives ")
}

func joinAnd(items []string) string {
	if len(items) < 2 {
		return strings.Join(items, "")
	}
	return strings.Join(items[:len(items)-1], ", ") + " and " + items[len(items)-1]
}

// fillType is the Go type of what the app gives for an argument: the type of
// its field without "may be left out".
func (p *plan) fillType(c *commandspec.Command, a *commandspec.Arg) string {
	t := *p.g.typeOf(c, a)
	t.NonNull = true
	if a.Field == "" && p.textScalar(&t) {
		return wrap(p.flagType(&t), "string", inRequest)
	}
	if a.Field == "" {
		t = *p.flagType(&t)
	}
	return wrap(&t, p.baseType(t.Name(), p.secretField(c, a)), inRequest)
}

// secretField is whether an argument is a field of an input type that a
// command marks secret: the type is one for all of them.
func (p *plan) secretField(c *commandspec.Command, a *commandspec.Arg) bool {
	over := p.g.objectsOver(c, a)
	return len(over) > 0 && p.secret[over[len(over)-1].def.Name+"."+a.Field[strings.LastIndex(a.Field, ".")+1:]]
}

// checkSecretFields refuses a value written into the code for a field that is
// a secret in another command.
func (p *plan) checkSecretFields() error {
	var errs []error
	for _, c := range p.g.list.Commands {
		for _, a := range c.Args {
			if by := p.g.givenBy(a); a.Fill == nil && by != "" && p.secretField(c, a) {
				errs = append(errs, fmt.Errorf("command %s: argument %s: %s writes it into the code, and another command marks this field Secret; use m.Fill", c.Name, a.Name, by))
			}
		}
	}
	return errors.Join(errs...)
}

// codeUse is one function an output setting names.
type codeUse struct{ code, role, goType, use, what string }

// outputCode are the functions a command's output needs, typed by its rows.
func (p *plan) outputCode(c *commandspec.Command) []codeUse {
	if added(c) {
		return nil
	}
	var out []codeUse
	row := p.rows[c]
	for _, col := range outputOf(c).Columns {
		if col.Code != "" {
			out = append(out, codeUse{col.Code, roleCell, "func(" + row + ") string", "Output.Columns " + col.Title, "the column " + col.Title})
		}
	}
	for _, name := range sortedKeys(outputOf(c).Define) {
		if f := c.Output.Define[name]; f.Kind == commandspec.FormatGo {
			out = append(out, codeUse{f.Code, rolePrint, "func(io.Writer, []" + row + ") error", fmt.Sprintf("Output.Define[%q]", name), "the format " + name})
		}
	}
	return out
}
