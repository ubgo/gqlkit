package commandgen

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/formatter"
)

// A hook gets structs that hold settings and, beside them, what the generator
// read from the schema: a query's Kind, an argument's Type. Those are facts. A
// changed one would make a command that says one thing and does another, so it
// fails, each by its name.

// The facts of a command and of an argument; every field of an Operation is one.
var (
	commandFacts   = []string{"Kind", "Field", "Returns", "List", "Document", "Selection", "Paging"}
	argFacts       = []string{"Name", "Var", "Field", "Type", "Kind", "List", "Required"}
	operationFacts = []string{"Name", "Kind", "Field", "ListLike"}
)

// writtenBy are the facts a method of the model writes.
var writtenBy = map[string]string{
	"Document":  "use m.Select for the fields, and a command of your own (ModeAdd) for another document",
	"Selection": "use m.Select",
	"Paging":    "use m.Page",
}

// facts are the values the generator wrote into one struct, in the order of
// their names.
type facts []any

func readFacts(from any, names []string) facts {
	v := reflect.ValueOf(from).Elem()
	var out facts
	for _, name := range names {
		x := v.FieldByName(name).Interface()
		if p, ok := x.(*commandspec.PagingSpec); ok {
			x = copyOf(p) // a hook may change it in place
		}
		out = append(out, x)
	}
	return out
}

// changed are the names of the facts that are not what the generator wrote, with
// what that was.
func (was facts) changed(from any, names []string, do func(name string, was any)) {
	for i, x := range readFacts(from, names) {
		if field, ok := x.(*ast.FieldDefinition); ok && field == was[i] {
			continue
		}
		if !reflect.DeepEqual(x, was[i]) {
			do(names[i], was[i])
		}
	}
}

// beforeWriting is called before a method of the model writes a command's facts
// anew, which would hide a change of the hook's.
func (g *generator) beforeWriting(c *commandspec.Command) {
	if err := g.checkCommandFacts(c); err != nil {
		g.refused = append(g.refused, err)
	}
}

// keepFacts remembers a command as the generator wrote it.
func (g *generator) keepFacts(c *commandspec.Command) {
	g.facts[c] = readFacts(c, commandFacts)
}

// checkFacts refuses every fact of the model that a hook, or a filter, changed.
func (g *generator) checkFacts(m *Model) error {
	var errs []error
	if m.List != g.list {
		errs = append(errs, errors.New("a hook replaced the model's List; change the one that is there"))
	}
	if m.Schema != g.schema || g.schemaText != schemaText(m.Schema) {
		errs = append(errs, errors.New("a hook changed the schema, which is for reading; change the schema's files, or use Filter, FilterArgs and FilterFields"))
	}
	for _, c := range g.list.Commands {
		if c != nil {
			errs = append(errs, g.checkCommandFacts(c))
		}
	}
	return errors.Join(errs...)
}

// schemaText is a schema as text, "" for none.
func schemaText(s *ast.Schema) string {
	if s == nil {
		return ""
	}
	var b strings.Builder
	formatter.NewFormatter(&b).FormatSchema(s)
	return b.String()
}

func (g *generator) checkCommandFacts(c *commandspec.Command) error {
	var errs []error
	bad := func(format string, args ...any) {
		errs = append(errs, fmt.Errorf("command "+c.Name+": "+format, args...))
	}
	op := g.ops[c]
	if op == nil { // the app's own, or none that checkKind takes
		for i, x := range readFacts(c, commandFacts) {
			if name := commandFacts[i]; !reflect.ValueOf(x).IsZero() && x != commandspec.KindCustom && name != "Paging" {
				bad("%s is written by the generator, for a command it makes itself; a hook cannot set it", name)
			}
		}
		return errors.Join(errs...)
	}
	g.facts[op].changed(op, operationFacts, func(name string, was any) {
		if f, ok := was.(*ast.FieldDefinition); ok {
			was = f.Name
		}
		bad("%s of its Operation is the schema's, %v; a hook or a filter cannot change it", name, was)
	})
	g.facts[c].changed(c, commandFacts, func(name string, was any) {
		if how := writtenBy[name]; how != "" {
			bad("a hook changed %s; %s", name, how)
			return
		}
		bad("%s is the schema's, %v; a hook cannot change it", name, was)
	})
	for i, a := range c.Args {
		if a == nil {
			continue
		}
		was, ours := g.facts[a]
		switch {
		case !ours: // checkArgs says that it is not of the schema
			continue
		case g.commandOf[a] != c:
			bad("argument %s is of another command; m.Copy makes a second command with its arguments", a.Name)
		case slices.Contains(c.Args[:i], a):
			bad("argument %s stands in Args twice", a.Name)
		}
		was.changed(a, argFacts, func(name string, is any) {
			if name == "Required" {
				is = was[slices.Index(argFacts, "Type")]
			}
			bad("argument %s: %s is the schema's, %v; a hook cannot change it", was[0], name, is)
		})
	}
	return errors.Join(errs...)
}

// refuse keeps an error of a method of the model: it fails the generation also
// where the hook drops it, since what the hook asked for is then not done.
func (m *Model) refuse(err *error) {
	if *err != nil && m.g != nil { // a Model a test of a hook made has none
		m.g.refused = append(m.g.refused, *err)
	}
}

// allRefused is what a hook gave back with every refusal it dropped, each told
// once: one inside another's text is there already.
func allRefused(given error, refused []error) error {
	var errs []error
	if given != nil {
		errs = append(errs, fmt.Errorf("hook: %w", given))
	}
	for i, err := range refused {
		text := err.Error()
		if given != nil && strings.Contains(given.Error(), text) || slices.ContainsFunc(refused[:i], func(x error) bool { return x.Error() == text }) ||
			slices.ContainsFunc(refused, func(x error) bool { return x.Error() != text && strings.Contains(x.Error(), text) }) {
			continue
		}
		errs = append(errs, fmt.Errorf("hook: %w", err))
	}
	return errors.Join(errs...)
}
