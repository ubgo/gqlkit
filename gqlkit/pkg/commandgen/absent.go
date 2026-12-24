package commandgen

import (
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// A field of an input object has two defaults where the argument, or an object
// on the way, has one of its own: `opts: Opts = {days: 0}` over `days: Int = 30`
// is 0 when nobody gives opts, and 30 once another field of it is given.

// defaultWithout is what the server takes for a field when nobody gives the
// object at the level: 0 is the argument, 1 the object in it that leads to the
// field. set is false where that object has no default of its own, so that
// nothing of it is sent.
func (g *generator) defaultWithout(c *commandspec.Command, a *commandspec.Arg, level int) (v any, set bool) {
	t := g.typeOf(c, a)
	for _, arg := range g.ops[c].Field.Arguments {
		if arg.Name == a.Var {
			t = arg.Type
			if arg.DefaultValue != nil {
				v, set = plainValue(arg.DefaultValue), true
			}
		}
	}
	for i, name := range strings.Split(a.Field, ".") {
		def := g.inputType(t.Name()).Fields.ForName(name)
		t = def.Type
		if i < level {
			if v, set = nil, def.DefaultValue != nil; set {
				v = plainValue(def.DefaultValue)
			}
			continue
		}
		if !set {
			return nil, false
		}
		o, _ := v.(map[string]any)
		if inner, has := o[name]; has {
			v = inner
		} else if v = nil; def.DefaultValue != nil {
			v = plainValue(def.DefaultValue)
		}
	}
	return v, set
}

// twoDefaults are a field's default when its argument is left out, where that is
// another than its own.
func (g *generator) twoDefaults(c *commandspec.Command, a *commandspec.Arg) (without any, differs bool) {
	if a.Field == "" || a.Kind == commandspec.ArgObject || g.ops[c] == nil {
		return nil, false
	}
	without, set := g.defaultWithout(c, a, 0)
	return without, set && docValue(without) != docValue(a.Default)
}
