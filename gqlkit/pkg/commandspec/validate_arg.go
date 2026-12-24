package commandspec

// The checks of one argument: its shape, whether it can be a secret, and the
// settings that say how its flag is read.

import (
	"strings"
)

// argShape checks what an argument says of the values inside it (Needs,
// Items).
func (ck *checker) argShape(key string, a *Arg) {
	switch {
	case len(a.Needs) == 0:
	case a.Kind != ArgObject && a.Kind != ArgJSON || a.Field != "":
		ck.bad("%s: Needs is for a whole input-object argument (kind object or json, not a field)", key)
	case ck.list.Inputs[NamedType(a.Type)] == nil:
		ck.bad("%s: Needs, but its type %s is not in Inputs, so nothing would check them", key, NamedType(a.Type))
	}
	if a.Items != nil {
		if a.Kind != ArgJSON || !a.List {
			ck.bad("%s: Items is for a list of lists (kind json, List)", key)
		}
		ck.oneOf(key+": Items.Kind", a.Items.Kind, ArgKindValues)
	}
}

// canBeSecret is whether an argument is one text on stdin: a string, or a
// JSON value, which a list of input objects is too.
func (ck *checker) canBeSecret(a *Arg) bool {
	switch a.Kind {
	case ArgString, ArgObject:
		return !a.List
	case ArgJSON:
		return !a.List || ck.list.Inputs[NamedType(a.Type)] != nil
	}
	return false
}

// argWays checks the settings that say how an argument's flag is read:
// each means something on this argument, and no two contradict.
func (ck *checker) argWays(key string, a *Arg) {
	var ways []string
	for _, w := range []struct {
		name string
		set  bool
	}{{"Secret", a.Secret}, {"Bool", a.Bool != nil}, {"Invert", a.Invert != nil}, {"File", a.File}, {"Global", a.Global != ""}} {
		if w.set {
			ways = append(ways, w.name)
		}
	}
	switch {
	case a.Secret && a.File:
		ck.bad("%s: Secret and File: a secret's text comes from stdin, a file's too (--%s-stdin < FILE); take File out", key, a.Flag)
	case len(ways) > 1:
		ck.bad("%s: %s: each says how the flag is read; keep one", key, strings.Join(ways, " and "))
	}
	if a.Secret && len(a.Choices) > 0 && ck.canBeSecret(a) {
		ck.bad("%s: Secret and Choices: help lists the choices, so the value is no secret; keep one", key)
	}
	for _, name := range ways {
		switch set := name == "Bool" || name == "Invert"; {
		case set && (a.List || strings.HasPrefix(a.Type, "[")):
			ck.bad("%s: %s: a switch sends one value, and the argument takes a list (%s); take %s out", key, name, a.Type, name)
		case set && a.Variadic:
			ck.bad("%s: %s and Variadic: a switch is one word; keep one", key, name)
		}
	}
	if a.Global != "" && (a.Kind != ArgInt || a.List) {
		ck.bad("%s: Global: --%s gives a whole number, and the argument takes %s", key, a.Global, a.Type)
	}
	if a.Global != "" && a.Source != nil {
		ck.bad("%s: Global and Source: each says what fills the argument; keep one", key)
	}
}

func (ck *checker) arg(key string, c *CommandFacts, a *Arg) {
	ck.oneOf(key+": Kind", a.Kind, ArgKindValues)
	ck.short(key+": Short", a.Short)
	if a.Secret && a.Positional > 0 {
		ck.bad("%s: a secret cannot be positional (a secret never comes from argv)", key)
	}
	ck.argShape(key, a)
	if a.Secret && !ck.canBeSecret(a) {
		ck.bad("%s: only a single string, a JSON value, an input object or a list of input objects can be secret", key)
	}
	ck.argWays(key, a)
	// The runner mounts and reads the flag named by Flag; a different name
	// here would be a flag that does not exist.
	if a.Invert != nil && a.Invert.Flag != "" && a.Invert.Flag != a.Flag {
		ck.bad("%s: Invert.Flag %q differs from Flag %q (the generator copies it into Flag; a list made by hand sets both)", key, a.Invert.Flag, a.Flag)
	}
	if a.Bool != nil && a.Bool.Flag != "" && a.Bool.Flag != a.Flag {
		ck.bad("%s: Bool.Flag %q differs from Flag %q (the generator copies it into Flag; a list made by hand sets both)", key, a.Bool.Flag, a.Flag)
	}
	s := a.Source
	if s == nil {
		return
	}
	switch {
	case s.Value != "" && s.Resolve != "":
		ck.bad("%s: Source.Value and Source.Resolve are exclusive", key)
	case s.Value != "":
		ck.valueName(key+": Source.Value", s.Value)
		if a.Secret || c.secretWhole(a) != nil {
			ck.secretValue(key, s.Value)
		}
	case s.Resolve != "":
		if _, ok := ck.list.Arguments[s.Resolve]; !ok {
			ck.bad("%s: Source.Resolve %q is not in Arguments", key, s.Resolve)
		}
	}
}
