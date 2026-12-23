package commands

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// The input stage's checks of a whole call (see instage.go for the
// contract): what one value cannot tell alone.

// admitCall checks a call's variables once every way in has given its
// values: each input-object field the object's JSON or a Call variable
// gave is admitted as its flag would be; then required arguments and
// fields at every depth, null items where a list takes none, and the page
// size.
func (inv *invocation) admitCall(c *commandspec.Command, vars map[string]any) error {
	for _, a := range c.Args {
		if a.Field == "" || a.Source != nil {
			continue // a field a lookup or value fills is left to it
		}
		v, ok := getVar(vars, a)
		if !ok || v == nil {
			continue
		}
		n, err := inv.admit(a, inValue{way: inData, data: v, label: a.Name})
		if err != nil {
			return err
		}
		setVar(vars, a, n)
	}
	if err := checkRequired(c, vars); err != nil {
		return err
	}
	return checkPageSize(c, vars)
}

// admitArgv refuses a secret argument, or the JSON of an object that
// holds a secret field, given on the command line: argv is visible to
// other users and shell history. It runs before anything is read
// (resolver lookups included), so a refused call sends nothing.
func (inv *invocation) admitArgv(fs Flags, c *commandspec.Command, preset map[string]any) error {
	for _, a := range c.Args {
		if _, ok := preset[a.Name]; ok || a.Positional > 0 || a.Flag == "" || !fs.Changed(a.Flag) {
			continue
		}
		if a.Secret {
			return usage("--%s is secret and cannot be given on the command line; use --%s-stdin or run on a terminal to be asked.", a.Flag, a.Flag)
		}
		if text := fs.String(a.Flag); inv.inlineJSON(a, text) {
			if f := heldSecret(c, a, text); f != nil {
				return usage("--%s holds the secret %s and cannot be given inline on the command line; use --%s - (stdin) or a file, or --%s-stdin for the field.", a.Flag, f.Name, a.Flag, f.Flag)
			}
		}
	}
	return nil
}

// heldSecret is the secret field argument of a whole-object argument that
// the object's JSON text holds (null included), or nil. JSON that does not
// parse holds a field when the field's name shows quoted in it; JSON that
// is not an object holds none (admit refuses it as not an object).
func heldSecret(c *commandspec.Command, whole *commandspec.Arg, text string) *commandspec.Arg {
	if whole.Kind != commandspec.ArgObject || whole.Field != "" || whole.Secret {
		return nil
	}
	var v any
	broken := json.Unmarshal([]byte(text), &v) != nil
	obj, isObj := v.(map[string]any)
	for _, a := range c.Args {
		if a.Var != whole.Var || a.Field == "" || !a.Secret {
			continue
		}
		name := a.Field[strings.LastIndex(a.Field, ".")+1:]
		if broken && strings.Contains(text, `"`+name+`"`) || isObj && holdsPath(obj, a.Field) {
			return a
		}
	}
	return nil
}

// holdsPath says whether a JSON object has a value, null included, at a
// dotted path.
func holdsPath(obj map[string]any, path string) bool {
	head, rest, nested := strings.Cut(path, ".")
	v, ok := obj[head]
	if !ok || !nested {
		return ok
	}
	inner, isObj := v.(map[string]any)
	return isObj && holdsPath(inner, rest)
}

// checkRequired refuses a call that leaves out a required argument, a
// required input object no flag gave, or a required field only the
// object's JSON gives (Arg.Needs), naming the flag that gives it.
func checkRequired(c *commandspec.Command, vars map[string]any) error {
	for _, a := range c.Args {
		if !a.Required || a.Kind == commandspec.ArgObject {
			continue
		}
		if _, ok := getVar(vars, a); !ok {
			return usage("%s: %s is required", c.Name, argLabel(a))
		}
	}
	for _, a := range c.Args {
		if a.Field != "" || a.Kind != commandspec.ArgObject && len(a.Needs) == 0 && len(a.NonNullItems) == 0 {
			continue
		}
		obj, sent := vars[a.Var]
		if !sent {
			if a.Kind == commandspec.ArgObject && a.Needed() {
				return usage("%s: %s is required: give %s or its field flags", c.Name, a.Name, argLabel(a))
			}
			continue
		}
		if err := checkNullItems(c, a, obj); err != nil {
			return err
		}
		var missing, labels []string
		for _, p := range a.Needs {
			m := missingAt(obj, strings.Split(p, "."), a.Name)
			// A field under an optional object can have a flag of its own.
			if i := slices.IndexFunc(c.Args, func(f *commandspec.Arg) bool { return f.Var == a.Var && f.Field == p && f.Flag != "" }); i >= 0 && len(m) > 0 {
				labels = append(labels, argLabel(c.Args[i]))
			}
			missing = append(missing, m...)
		}
		missing = capNamed(missing)
		give := strings.Join(append(labels, argLabel(a)), " or ")
		switch {
		case len(missing) == 1:
			return usage("%s: needs %s: give it in %s", c.Name, missing[0], give)
		case len(missing) > 1:
			return usage("%s: needs %s: give them in %s", c.Name, strings.Join(missing, ", "), give)
		}
	}
	return checkFieldsOfSentObjects(c, vars)
}

// maxMissingNamed caps the fields an error names; the rest are counted.
const maxMissingNamed = 10

// capNamed keeps the first maxMissingNamed places and counts the rest.
func capNamed(at []string) []string {
	if len(at) <= maxMissingNamed {
		return at
	}
	return append(at[:maxMissingNamed], fmt.Sprintf("%d more", len(at)-maxMissingNamed))
}

// missingAt walks one Arg.Needs path (split at its dots; a part ends in
// [] for each list level) through v, the value at at, and returns where
// its last field is missing: in every item of a list and wherever its
// parent is sent (a parent left out is named by its own path when it is
// required), as phones[1].number.
func missingAt(v any, path []string, at string) []string {
	obj, ok := v.(map[string]any)
	if !ok || len(path) == 0 {
		return nil // not an object (a null item): the server's to check
	}
	name := strings.TrimRight(path[0], "[]")
	here := at + "." + name
	val, ok := obj[name]
	if !ok || val == nil {
		if len(path) == 1 {
			return []string{here}
		}
		return nil
	}
	type item struct {
		v  any
		at string
	}
	items := []item{{val, here}}
	for range strings.Count(path[0][len(name):], "[]") {
		var next []item
		for _, it := range items {
			l, _ := it.v.([]any)
			for i, x := range l {
				next = append(next, item{x, fmt.Sprintf("%s[%d]", it.at, i)})
			}
		}
		items = next
	}
	var out []string
	for _, it := range items {
		out = append(out, missingAt(it.v, path[1:], it.at)...)
	}
	return out
}

// checkFieldsOfSentObjects refuses an input object that is sent without a
// field its type requires (non-null, no default) where that field has a
// flag of its own: Arg.Required is false on it when the object is
// optional, and Needs leaves it out since the flag gives it, so `{}`
// through the object's JSON or Call vars would reach the server. A field
// is needed only where its parent object is sent.
func checkFieldsOfSentObjects(c *commandspec.Command, vars map[string]any) error {
	for _, a := range c.Args {
		if a.Field == "" || a.Default != nil || a.Source != nil || !strings.HasSuffix(a.Type, "!") {
			continue
		}
		parent, ok := vars[a.Var].(map[string]any)
		parts := strings.Split(a.Field, ".")
		for _, p := range parts[:len(parts)-1] {
			if !ok {
				break
			}
			parent, ok = parent[p].(map[string]any)
		}
		if !ok {
			continue // the parent is not sent: nothing is needed of it
		}
		if v, has := parent[parts[len(parts)-1]]; !has || v == nil {
			give := argLabel(a)
			if w := wholeOf(c, a); w != nil {
				give += " or " + argLabel(w)
			}
			return usage("%s: needs %s: give it in %s", c.Name, a.Name, give)
		}
	}
	return nil
}

// wholeOf is the whole-object argument a field argument belongs to.
func wholeOf(c *commandspec.Command, f *commandspec.Arg) *commandspec.Arg {
	for _, a := range c.Args {
		if a.Var == f.Var && a.Field == "" && a.Kind == commandspec.ArgObject {
			return a
		}
	}
	return nil
}

// nullItemsAt walks one Arg.NonNullItems path (split at its dots; a part
// ends in [] per list level, the last [] the level whose items may not be
// null) through v, the value at at, and returns where an item is null, as
// shelves[0] or shelves[1].sections[2].
func nullItemsAt(v any, path []string, at string) []string {
	obj, ok := v.(map[string]any)
	if !ok || len(path) == 0 {
		return nil
	}
	name := strings.TrimRight(path[0], "[]")
	levels := strings.Count(path[0][len(name):], "[]")
	type item struct {
		v  any
		at string
	}
	items := []item{{obj[name], at + "." + name}}
	var out []string
	for level := 1; level <= levels; level++ {
		var next []item
		for _, it := range items {
			l, _ := it.v.([]any)
			for i, x := range l {
				here := fmt.Sprintf("%s[%d]", it.at, i)
				if x == nil && level == levels && len(path) == 1 {
					out = append(out, here)
				}
				next = append(next, item{x, here})
			}
		}
		items = next
	}
	if len(path) == 1 {
		return out
	}
	for _, it := range items {
		out = append(out, nullItemsAt(it.v, path[1:], it.at)...)
	}
	return out
}

// checkNullItems refuses a null item in a list of an input object whose
// items may not be null (Arg.NonNullItems), at every depth.
func checkNullItems(c *commandspec.Command, a *commandspec.Arg, obj any) error {
	var nulls []string
	for _, p := range a.NonNullItems {
		nulls = append(nulls, nullItemsAt(obj, strings.Split(p, "."), a.Name)...)
	}
	if len(nulls) == 0 {
		return nil
	}
	slices.Sort(nulls)
	return usage("%s: %s is null, and its list takes no null items: give it in %s", c.Name, strings.Join(capNamed(nulls), ", "), argLabel(a))
}

// checkPageSize refuses a page size below 1 given through a paged
// command's page-size argument, as --limit 0 is refused: --all would
// otherwise replace it silently, and one page would send it as given. A
// page-size argument --limit fills is checked too: Call vars may give it.
// The generator's default, sent as it is, is not the person's.
func checkPageSize(c *commandspec.Command, vars map[string]any) error {
	if c.Paging == nil {
		return nil
	}
	a := c.Arg(c.Paging.Limit)
	if a == nil {
		return nil
	}
	v, ok := getVar(vars, a)
	if !ok || v == nil {
		return nil
	}
	n, isInt := toInt(v)
	if def, defInt := toInt(a.Default); a.SendDefault && defInt && n == def {
		return nil
	}
	if isInt && !pageSizeOK(n) {
		return usage("%s takes %s (the page size)", argLabel(a), pageSizeNoun)
	}
	return nil
}

// admitCustom refuses a run of a custom command the handler should never
// see: words beyond a new command's Positional (unless MoreArgs or
// Passthrough), a Required flag not given, a value outside a flag's
// Choices (exactly: a custom flag's choices are not enums), a duration
// that does not parse.
func (inv *invocation) admitCustom(cc *cobra.Command, c *commandspec.Command, ctx *Ctx) error {
	cu := c.Custom
	if cu.Mode == commandspec.ModeAdd && !cu.MoreArgs && !cu.Passthrough && len(ctx.Args) > len(cu.Positional) {
		want := "no arguments"
		if len(cu.Positional) > 0 {
			names := make([]string, len(cu.Positional))
			for i, p := range cu.Positional {
				names[i] = commandspec.EnvName(p)
			}
			want = fmt.Sprintf("%d argument(s): %s", len(cu.Positional), strings.Join(names, " "))
		}
		return usage("%s takes %s; got %d", c.Name, want, len(ctx.Args))
	}
	for _, name := range sortedKeys(cu.Flags) {
		d := cu.Flags[name]
		fl := cc.Flags().Lookup(name)
		if fl == nil {
			continue
		}
		if !fl.Changed {
			if d.Required {
				return usage("%s: --%s is required", c.Name, name)
			}
			continue
		}
		switch {
		case d.Type == commandspec.CustomFlagDuration:
			if _, ok := parseAge(fl.Value.String()); !ok {
				return usage("--%s takes a length of time (90m, 1h30m, 7d, 2w)", name)
			}
		case len(d.Choices) > 0:
			vals := []string{ctx.Flags.String(name)}
			if d.Type == commandspec.CustomFlagList {
				vals = ctx.Flags.Strings(name)
			}
			for _, v := range vals {
				if _, ok := matchChoice(d.Choices, v, false); !ok {
					return notAChoice("--"+name, d.Choices)
				}
			}
		}
	}
	return nil
}

// Strings is a list flag's values. They are read from the flag itself:
// GetStringArray goes through one line of CSV, where a single "" is lost
// and a line end inside a value changes. A custom command's list flag is
// split at commas as List.Flags.Lists.Comma says, as an argument's is.
func (f Flags) Strings(name string) []string {
	fl := f.lookup(name)
	if fl == nil {
		return nil
	}
	v, ok := fl.Value.(pflag.SliceValue)
	if !ok {
		return nil
	}
	items := v.GetSlice()
	d := f.custom[name]
	if d == nil {
		return items
	}
	return commaItems(f.comma, items, len(d.Choices) > 0)
}

// Duration is a duration flag's value (CustomFlagDuration): a Go duration
// or days and weeks ("7d", "2w"); 0 when not given.
func (f Flags) Duration(name string) time.Duration {
	d, _ := parseAge(f.String(name))
	return d
}
