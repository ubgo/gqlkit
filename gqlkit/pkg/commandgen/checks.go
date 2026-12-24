package commandgen

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

// checkArgs refuses the settings of a generated command's arguments that
// disagree, naming both, and reads the values its hooks give.
func (g *generator) checkArgs(c *commandspec.Command) []error {
	var errs []error
	for _, a := range c.Args {
		if g.flagUnknown(c, a) {
			errs = append(errs, fmt.Errorf("argument %s is not of the schema; an argument cannot be added", a.Name))
			continue
		}
		before := len(errs)
		errs = append(errs, g.checkArg(c, a)...)
		if len(errs) == before {
			errs = append(errs, g.readSettings(c, a)...)
		}
	}
	optional := ""
	for i, a := range c.PositionalArgs() {
		if !g.needed(a) {
			optional = commandspec.EnvName(a.Name)
		} else if optional != "" {
			errs = append(errs, fmt.Errorf("argument %s is required and stands after the optional word %s; name it first in m.Positional", a.Name, optional))
		}
		if a.Positional != i+1 {
			errs = append(errs, fmt.Errorf("argument %s: Positional is %d, and the words before it are %d; use m.Positional, which counts them", a.Name, a.Positional, i))
		}
	}
	errs = append(errs, g.checkLeftOut(c)...)
	if len(errs) > 0 {
		return errs
	}
	return g.checkObjects(c)
}

// flagUnknown is whether a hook made the argument itself.
func (g *generator) flagUnknown(_ *commandspec.Command, a *commandspec.Arg) bool {
	_, ours := g.flags[a]
	return !ours
}

// setting is one setting of an argument and what a message calls it.
type setting struct {
	name string
	on   bool
}

// pairs are the settings of the two lists that are both on.
func pairs(a *commandspec.Arg, one, two []setting) []error {
	var errs []error
	for i, x := range one {
		for j, y := range two {
			same := len(one) == len(two) && one[i].name == two[i].name && one[len(one)-1].name == two[len(two)-1].name
			if x.on && y.on && x.name != y.name && (!same || i < j) {
				errs = append(errs, fmt.Errorf("argument %s has both %s and %s; use one", a.Name, x.name, y.name))
			}
		}
	}
	return errs
}

func (g *generator) checkArg(c *commandspec.Command, a *commandspec.Arg) []error {
	secret := setting{"Secret", a.Secret}
	file, boolMap, invert := setting{"File", a.File}, setting{"Bool", a.Bool != nil}, setting{"Invert", a.Invert != nil}
	positional := setting{"Positional", a.Positional > 0}
	def := setting{"Default", g.chosen[a]}
	choices := setting{"Choices", !slices.Equal(a.Choices, g.ownChoices(c, a))}
	if g.spread[a] {
		secret.name = "Secret (of another command)"
	}
	fill, set := setting{"Fill", a.Fill != nil}, setting{"Set", a.Set != nil}
	if a.Fill != nil {
		fill.name = fillText(a.Fill)
	}
	ways := []setting{file, boolMap, invert}
	errs := pairs(a, []setting{secret}, []setting{positional, def, file, boolMap, invert, choices})
	errs = append(errs, pairs(a, ways, ways)...)
	// A default is sent as it is: a path would go out as the text of the file.
	errs = append(errs, pairs(a, []setting{file}, []setting{def})...)
	errs = append(errs, pairs(a, ways, []setting{choices})...)
	errs = append(errs, pairs(a, []setting{boolMap, invert}, []setting{positional})...) // a file can be a word: import FILE
	errs = append(errs, pairs(a, []setting{fill, set}, []setting{positional, def, secret})...)
	errs = append(errs, pairs(a, []setting{fill}, []setting{set})...)
	bad := func(format string, args ...any) {
		errs = append(errs, fmt.Errorf("argument "+a.Name+": "+format, args...))
	}
	for _, s := range []setting{fill, set, def} {
		if whole := parentOf(a.Name); s.on && strings.Contains(a.Field, ".") {
			bad("%s is for a field one object deep at most: further down, null and an object left out could not be told from one the app gives. Give the object from the app's Go, m.Fill(c, %q, ...), with no flags for its fields, or write a command of your own (ModeAdd)", s.name, whole)
		}
	}
	for _, by := range []setting{fill, set} {
		for _, s := range []setting{choices, file, boolMap, invert} {
			if by.on && s.on && a.Flag == "" && mappedFlag(a) == "" && (fill.on || !choices.on) {
				bad("%s and %s, and no flag it could be for; set Flag too, or leave %s out", by.name, s.name, s.name)
			}
		}
	}
	if why := unfit(a, choices.on); why != "" {
		bad("%s", why)
	}
	if len(a.SecretFields) > 0 {
		errs = append(errs, g.checkSecretInputs(c, a)...)
	}
	if a.Fill != nil && !isCodeName(a.Fill.Code) {
		bad("%s: %q is not an exported Go name", fillText(a.Fill), a.Fill.Code)
	}
	if a.Short != "" && a.Flag == "" {
		bad("Short %q and no flag; set Flag too", a.Short)
	}
	if by := g.pagedBy(c, a); by != "" {
		for _, s := range []setting{fill, set, def, secret, positional} {
			if s.on {
				bad("%s, and the paging writes it (Paging.%s); use one", s.name, by)
			}
		}
	}
	return errs
}

// unfit says why a setting does not fit what an argument is, or "".
func unfit(a *commandspec.Arg, choices bool) string {
	text := a.Kind == commandspec.ArgString && !a.List
	switch {
	case a.Secret && !text:
		return fmt.Sprintf("Secret is for one text, and it is %s; name the secret fields of an input object in SecretFields, and take any other secret JSON in a command of the app's own (Ctx.ReadSecret)", kindText(a))
	case a.File && (!text || commandspec.NamedType(a.Type) == "ID"):
		return fmt.Sprintf("File sends a file's text, and it is %s", kindText(a))
	case a.Bool != nil && (a.List || a.Kind != commandspec.ArgEnum && a.Kind != commandspec.ArgString):
		return fmt.Sprintf("Bool makes a switch of two texts or enum values, and it is %s", kindText(a))
	case a.Invert != nil && (a.List || a.Kind != commandspec.ArgBool):
		return fmt.Sprintf("Invert is for a Boolean, and it is %s", kindText(a))
	case a.Positional > 0 && (!plain(a) || a.Kind == commandspec.ArgBool):
		return fmt.Sprintf("Positional is for texts, numbers, times and enum values, and it is %s", kindText(a))
	case a.Positional > 0 && a.List && !a.Variadic:
		return "Positional: a list takes every word left, so it must be the last"
	case choices && a.Kind != commandspec.ArgString && a.Kind != commandspec.ArgEnum:
		return fmt.Sprintf("Choices are for texts and enum values, and it is %s", kindText(a))
	}
	return ""
}

// kindText says what an argument is, for a message.
func kindText(a *commandspec.Arg) string {
	if a.List {
		return "a list (" + a.Type + ")"
	}
	return a.Type + " (" + a.Kind + ")"
}

// ownChoices are the choices the schema gives an argument.
func (g *generator) ownChoices(c *commandspec.Command, a *commandspec.Arg) []string {
	if a.Kind != commandspec.ArgEnum {
		return nil
	}
	return enumValues(g.schema.Types[g.typeOf(c, a).Name()])
}

// readSettings reads what a hook gives an argument, as it is sent.
func (g *generator) readSettings(c *commandspec.Command, a *commandspec.Arg) []error {
	var errs []error
	read := func(name string, v any) any {
		x, err := g.readValue(c, a, v)
		if at := g.secretGiven(c, a, x); err == nil && at != "" {
			err = fmt.Errorf("gives %s, which is secret: the value would stand in the code and in help; give it from the app's Go with m.Fill", at)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("argument %s: %s %w", a.Name, name, err))
		}
		return x
	}
	own := g.ownChoices(c, a)
	for i, ch := range a.Choices {
		if one, ok := commandspec.MatchChoice(own, ch); ok {
			a.Choices[i] = one
		} else if a.Kind == commandspec.ArgEnum {
			errs = append(errs, fmt.Errorf("argument %s: Choices has %q, which is not one of %s", a.Name, ch, someNames(own)))
		}
	}
	if b := a.Bool; b != nil {
		if on, off := read("Bool.True", b.True), read("Bool.False", b.False); len(errs) == 0 {
			b.True, b.False = on.(string), off.(string)
			if on == off {
				errs = append(errs, fmt.Errorf("argument %s: Bool has %q for true and for false", a.Name, b.True))
			}
		}
	}
	if a.Set != nil {
		if a.Set = read("Set", a.Set); a.Flag != "" {
			a.Default, g.sent[a], g.fixed[a], a.Set = a.Set, a.Set, true, nil // a person may give another
		}
	}
	if g.chosen[a] && g.sent[a] == nil {
		if x := read("Default", a.Default); x != nil {
			a.Default, g.sent[a] = x, x
		}
	}
	if err := g.choicesLeaveDefault(c, a); err != nil && len(errs) == 0 {
		errs = append(errs, err)
	}
	return errs
}

// choicesLeaveDefault refuses choices without a default the schema has: it would
// hold where nobody gives the argument.
func (g *generator) choicesLeaveDefault(c *commandspec.Command, a *commandspec.Arg) error {
	if len(a.Choices) == 0 || a.Fill == nil && g.givenBy(a) != "" {
		return nil
	}
	defaults := []any{g.defaults[a]}
	for level := range strings.Split(a.Field, ".") {
		if a.Field != "" {
			v, _ := g.defaultWithout(c, a, level)
			defaults = append(defaults, v)
		}
	}
	for _, v := range defaults {
		if v != nil && checkChoices(a, v) != nil {
			if a.Fill != nil {
				return fmt.Errorf("argument %s: Choices leaves out %s, the schema's default, which holds where %s has no value (ErrNotSet); put it in the choices", a.Name, docValue(v), fillText(a.Fill))
			}
			return fmt.Errorf("argument %s: Choices leaves out %s, the schema's default, which holds where nobody gives one; set Default to one of the choices, or put it in them", a.Name, docValue(v))
		}
	}
	return nil
}

// checkLeftOut refuses a hook that took an argument away which the request
// cannot do without.
func (g *generator) checkLeftOut(c *commandspec.Command) []error {
	var errs []error
	op := g.ops[c]
	for _, a := range op.Field.Arguments {
		if g.argDropped(op, a) || !a.Type.NonNull || a.DefaultValue != nil {
			continue
		}
		if !slices.ContainsFunc(c.Args, func(x *commandspec.Arg) bool { return x.Var == a.Name }) {
			errs = append(errs, fmt.Errorf("a hook took away argument %s, which is required", a.Name))
		}
	}
	for _, a := range c.Args {
		if g.flagUnknown(c, a) || !a.Required || a.Flag != "" || a.Positional > 0 || a.Filled() || g.sent[a] != nil || g.isPagedNumber(c, a) {
			continue
		}
		if whole := c.Whole(a.Var); a.Kind != commandspec.ArgObject && (a.Field == "" || whole == nil || whole.Flag == "") {
			errs = append(errs, fmt.Errorf("argument %s is required, and has no flag, word, Fill, Set or Default", a.Name))
		}
	}
	return errs
}

// noteUnsent notes each variable of the request that nothing gives a value: a
// hook took its flag, and the server's default holds.
func (g *generator) noteUnsent(c *commandspec.Command) {
	op := g.ops[c]
	for _, v := range op.Field.Arguments {
		if g.argDropped(op, v) || slices.ContainsFunc(c.Args, func(a *commandspec.Arg) bool {
			return a.Var == v.Name && (has(a) || g.givenBy(a) != "" || g.pagedBy(c, a) != "")
		}) {
			continue
		}
		g.note(c, "argument %s is never sent: it has no flag and nothing fills it", v.Name)
	}
}

// checkObjects checks each input object against what its fields are given.
func (g *generator) checkObjects(c *commandspec.Command) []error {
	var errs []error
	for _, whole := range c.Args {
		if whole.Kind != commandspec.ArgObject {
			continue
		}
		by := g.givenBy(whole)
		for _, a := range c.Args {
			if by == "" || a.Var != whole.Var || !strings.HasPrefix(a.Name, whole.Name+".") {
				continue
			}
			if own := g.givenBy(a); own != "" {
				errs = append(errs, fmt.Errorf("%s of the object %s and %s of its field %s do not go together; give the fields alone", by, whole.Name, own, a.Name))
			} else if a.Flag != "" || a.Positional > 0 {
				errs = append(errs, fmt.Errorf("%s of the object %s, and its field %s has the flag --%s; use one (Config.InputObjects.Flatten 0 leaves the fields without flags, as does an empty Flag)", by, whole.Name, a.Name, a.Flag))
			}
		}
	}
	for _, a := range c.Args {
		if a.Field == "" {
			continue
		}
		if a.Fill != nil && a.Fill.WhenGiven && g.objectsOver(c, a)[0].required {
			g.there[a] = true // so the field is as well
		}
		if by := g.givenBy(a); by != "" && g.alwaysSent(a) {
			if err := g.checkAlwaysSent(c, a, by); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return errs
}

// needed is whether the command line has to give an argument.
func (g *generator) needed(a *commandspec.Arg) bool {
	return a.Required && g.givenBy(a) == "" && g.pageStart[a] == nil
}

// givenBy is the setting that gives an argument its value without the
// person, as a message names it, or "".
func (g *generator) givenBy(a *commandspec.Arg) string {
	switch {
	case a.Fill != nil:
		return fillText(a.Fill)
	case a.Set != nil || g.fixed[a]:
		return "Set"
	case g.sent[a] != nil:
		return "Default"
	}
	return ""
}

// checkSecretInputs checks Arg.SecretFields against the schema.
func (g *generator) checkSecretInputs(c *commandspec.Command, a *commandspec.Arg) []error {
	in := g.inputType(g.typeOf(c, a).Name())
	if in == nil {
		return []error{fmt.Errorf("argument %s: SecretFields are the fields of an input object, and it is %s", a.Name, kindText(a))}
	}
	var errs []error
	for _, path := range a.SecretFields {
		if g.inputField(in, path) == nil {
			errs = append(errs, fmt.Errorf("argument %s: SecretFields: %s has no field %q", a.Name, in.Name, path))
		}
	}
	return errs
}

// inputField is the field at a dotted path of an input type, through lists,
// or nil.
func (g *generator) inputField(in *ast.Definition, path string) *ast.FieldDefinition {
	name, rest, more := strings.Cut(path, ".")
	f := in.Fields.ForName(name)
	if f == nil || !more {
		return f
	}
	if in = g.inputType(f.Type.Name()); in == nil {
		return nil
	}
	return g.inputField(in, rest)
}

// isPagedNumber is whether the paging can start an argument by itself: a size
// or a number, no cursor.
func (g *generator) isPagedNumber(c *commandspec.Command, a *commandspec.Arg) bool {
	return g.pagedBy(c, a) != "" && a.Kind == commandspec.ArgInt
}

// joinErrors is errors.Join of faults told each on its own line.
func joinErrors(errs []error) error { return errors.Join(errs...) }
