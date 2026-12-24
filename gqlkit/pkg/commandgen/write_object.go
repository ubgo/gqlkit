package commandgen

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// fieldsOf are the arguments that are fields of a whole object.
func (w *fn) fieldsOf(whole *commandspec.Arg) []*commandspec.Arg {
	var out []*commandspec.Arg
	for _, a := range w.c.Args {
		if a.Field != "" && a.Var == whole.Var {
			out = append(out, a)
		}
	}
	return out
}

// always is whether an object is sent in every run: the schema requires it,
// or a field of it is always given.
func (w *fn) always(whole *commandspec.Arg) bool {
	if w.g.givenBy(whole) != "" {
		return false // the hook gives it whole, where nobody else does
	}
	return whole.Required || slices.ContainsFunc(w.fieldsOf(whole), w.g.alwaysSent)
}

// object writes how a whole input object is read: its JSON, the flags of its
// fields, its check, and the values a hook fixed.
func (w *fn) object(whole *commandspec.Arg) {
	f, g := w.f, w.g
	fields := w.fieldsOf(whole)
	if !has(whole) && !slices.ContainsFunc(fields, func(a *commandspec.Arg) bool {
		return has(a) || g.givenBy(a) != "" || g.pageStart[a] != nil
	}) {
		w.give(whole)
		return
	}
	obj := w.names.pick(lowerName(whole.Name), "Object")
	w.objects[whole.Name] = obj
	if has(whole) {
		w.define(obj, fmt.Sprintf("%s.Object(%q)", w.flags[whole], whole.Name))
	} else {
		f.p("%s := commands.NewObject(%q)", obj, whole.Name)
	}
	for _, a := range fields {
		if !w.askedOnce(a) {
			w.readField(a, obj)
		}
	}
	for _, a := range fields { // once it is known whether their object is there
		if w.askedOnce(a) {
			w.block(fmt.Sprintf("%s.Given() || %s.Given() && %s.Lacks(%q)", w.flags[a], obj, obj, a.Field), func() {
				w.try(fmt.Sprintf("%s.Into(c, %s, %q)", w.flags[a], obj, a.Field))
			})
		}
	}
	settle := func() {
		w.required(whole, fields, obj)
		w.neededBeside(fields, obj)
		w.checkObject(whole, fields, obj)
		if w.always(whole) || !w.filled(whole) {
			w.decode(whole, fields, obj)
		}
	}
	w.pageNeeds(whole, obj)
	if w.always(whole) {
		settle()
	} else {
		w.block(obj+".Given()", settle)
	}
	w.giveWhole(whole)
}

// giveWhole puts a hook's Default for the object where the person gave none
// of it.
func (w *fn) giveWhole(whole *commandspec.Arg) {
	v, _ := w.fixed(whole)
	if v == nil {
		return
	}
	at, x := w.field(whole)
	w.f.p("if !%s.Given() {\n%s = %s\n}", w.objects[whole.Name], at, x.wrapped(w.literal(w.f, x.typ, v)))
}

// askedOnce is whether an argument is a secret that its object needs, where the
// object may be left out: nobody is asked for it before the object is there.
func (w *fn) askedOnce(a *commandspec.Arg) bool { return a.Secret && has(a) && w.g.neededBeside(a) }

// readField writes how one field's flag goes into the object.
func (w *fn) readField(a *commandspec.Arg, obj string) {
	flag := w.flags[a]
	into := func(c string) string { return fmt.Sprintf("%s.Into(%s%s, %q)", flag, c, obj, a.Field) }
	switch {
	case flag == "":
	case a.Positional > 0:
		w.try(fmt.Sprintf("%s.WordInto(words, %d, %s, %q)", flag, a.Positional-1, obj, a.Field))
	case a.Secret && w.must(a):
		w.try(into("c, "))
	case a.Secret:
		w.block(flag+".Given()", func() { w.try(into("c, ")) })
	default:
		w.try(into(""))
	}
}

// decode makes the checked object its Go value, puts the values a hook fixed
// into it, and the whole into the request, unless a fill comes after.
func (w *fn) decode(whole *commandspec.Arg, fields []*commandspec.Arg, obj string) {
	at, x := w.field(whole)
	typ := w.typeNames[x.typ.Name()]
	call := fmt.Sprintf("commands.Decode[%s](%s)", typ, obj)
	value := at
	if x.omit {
		value = w.names.pick(lowerName(whole.Name), "Value")
		w.define(value, call)
	} else {
		w.assign(at, call)
	}
	w.values[whole.Name] = value
	for _, a := range fields {
		w.giveField(a, obj, value)
	}
	if x.omit && !w.filled(whole) {
		w.f.p("%s = &%s", at, value)
	}
}

// giveField puts the value a hook or the paging fixed into a field.
func (w *fn) giveField(a *commandspec.Arg, obj, value string) {
	v, always := w.fixed(a)
	if v == nil {
		return
	}
	put := func() { w.setField(a, value, v) }
	if always {
		put()
		return
	}
	when := "!%s.Has(%q)"
	if w.g.pageStart[a] != nil && len(w.g.pageNeeds(w.c, a)) > 0 {
		when = "%s.Lacks(%q)" // the page alone would make an object that lacks another field
	}
	w.f.p("if "+when+" {", obj, a.Field)
	put()
	w.f.p("}")
}

// setField writes a value into a field of an input's Go value. Only the paging
// has a field more than one object deep: an optional object on the way is taken
// out, changed and put back.
func (w *fn) setField(a *commandspec.Arg, value string, v any) {
	t := w.inputTypes[w.g.typeOf(w.c, w.c.Whole(a.Var)).Name()]
	names := strings.Split(a.Field, ".")
	var back []string
	for i, name := range names {
		x := t.fields[slices.IndexFunc(t.fields, func(x goField) bool { return x.json == name })]
		at := value + "." + x.name
		if i == len(names)-1 {
			w.f.p("%s = %s", at, x.wrapped(w.literal(w.f, x.typ, v)))
			break
		}
		t = w.inputTypes[x.typ.Name()]
		value = at
		if x.omit {
			value = w.names.pick(lowerName(strings.Join(names[:i+1], "-")), "Value")
			get := ".Get()"
			if strings.HasPrefix(x.goType, "*") {
				w.f.p("%s := *%s", value, at)
			} else {
				w.f.p("%s, _ := %s%s", value, at, get)
			}
			back = append(back, fmt.Sprintf("%s = %s", at, x.wrapped(value)))
		}
	}
	for i := len(back) - 1; i >= 0; i-- {
		w.f.p("%s", back[i])
	}
}

// pagedObject is whether the paging writes into an object.
func (g *generator) pagedObject(c *commandspec.Command, whole *commandspec.Arg) bool {
	return c.Paging != nil && slices.ContainsFunc(pageArgs(c.Paging), func(p pagePart) bool {
		return strings.HasPrefix(p.name, whole.Name+".")
	})
}

// required refuses a run without the fields the schema requires, naming how
// each is given.
func (w *fn) required(whole *commandspec.Arg, fields []*commandspec.Arg, obj string) {
	g := w.g
	if !whole.Required || g.givenBy(whole) != "" {
		return
	}
	told := false
	for _, a := range fields {
		if !w.must(a) {
			continue
		}
		if a.Secret && has(a) {
			told = true // reading it says so
			continue
		}
		if a.Kind == commandspec.ArgObject && slices.ContainsFunc(fields, func(x *commandspec.Arg) bool {
			return strings.HasPrefix(x.Name, a.Name+".") && x.Required
		}) {
			continue // its own required fields say so
		}
		told = true
		w.missing(fmt.Sprintf("!%s.Has(%q)", obj, a.Field), a)
	}
	if told || slices.ContainsFunc(fields, g.alwaysSent) || g.pagedObject(w.c, whole) {
		return
	}
	ways := "a field of " + whole.Name
	if has(whole) {
		if ways = w.label(whole); slices.ContainsFunc(fields, has) {
			ways += " (or a flag of its fields)"
		}
	}
	w.f.p("if !%s.Given() {\nreturn commands.Missing(%q)\n}", obj, ways)
}

// neededBeside refuses an optional object that is given without a field it
// needs, naming the field's flag, which the check of the JSON does not know.
func (w *fn) neededBeside(fields []*commandspec.Arg, obj string) {
	for _, a := range fields {
		if has(a) && !a.Secret && w.g.neededBeside(a) && w.g.pageStart[a] == nil {
			w.missing(fmt.Sprintf("%s.Lacks(%q)", obj, a.Field), a)
		}
	}
}

// checkObject writes the check of the object, which knows the fields the
// command sets after it: those are refused in the JSON. One the person may
// give may only be missing.
func (w *fn) checkObject(whole *commandspec.Arg, fields []*commandspec.Arg, obj string) {
	args := w.checkOf(w.g.inputType(commandspec.NamedType(whole.Type)), "", fields)
	var set []string
	for _, a := range fields {
		v, always := w.fixed(a)
		switch {
		case a.Fill != nil && !has(a), always:
			set = append(set, a.Field)
		case (a.Fill != nil || v != nil) && strings.HasSuffix(a.Type, "!") && w.g.defaults[a] == nil:
			w.f.p("%s.MayLack(%q)", obj, a.Field)
		case a.Kind == commandspec.ArgObject && strings.HasSuffix(a.Type, "!") && w.g.defaults[a] == nil && w.pagedWithin(a, fields):
			w.f.p("%s.MayLack(%q)", obj, a.Field) // it is there with what is set in it
		}
	}
	if len(set) > 0 {
		args += ", " + quotedList(set)
	}
	w.try(fmt.Sprintf("%s.Check(%s)", obj, args))
}

// pagedWithin is whether the paging starts a field of a nested object.
func (w *fn) pagedWithin(a *commandspec.Arg, fields []*commandspec.Arg) bool {
	return slices.ContainsFunc(fields, func(x *commandspec.Arg) bool {
		return strings.HasPrefix(x.Name, a.Name+".") && w.g.pageStart[x] != nil
	})
}

// filled is whether the app's Go gives a field of the object.
func (w *fn) filled(whole *commandspec.Arg) bool {
	return slices.ContainsFunc(w.fieldsOf(whole), func(a *commandspec.Arg) bool { return a.Fill != nil })
}

// objectFills are the fills of an object's fields, and what puts it into the
// request after them.
func (w *fn) objectFills(whole *commandspec.Arg) []func() {
	if !w.filled(whole) {
		return nil
	}
	return []func(){func() {
		obj := w.objects[whole.Name]
		fields := w.fieldsOf(whole)
		at, x := w.field(whole)
		body := func() {
			if !w.always(whole) {
				w.decode(whole, fields, obj)
			}
			// First the fields that may bring the object, then the ones that
			// are filled only where it is there.
			fill := func(always bool) {
				for _, a := range fields {
					if a.Fill != nil && w.g.alwaysSent(a) == always {
						w.fillField(a, obj, w.values[whole.Name])
					}
				}
			}
			fill(true)
			rest := func() {
				fill(false)
				if x.omit {
					w.f.p("%s = &%s", at, w.values[whole.Name])
				}
			}
			if there := w.thereByFills(whole, fields, obj); x.omit && there != "" {
				w.block(there, rest)
				return
			}
			rest()
		}
		if w.always(whole) {
			body()
			return
		}
		w.block(obj+".Given()", body)
	}}
}

// thereByFills is when an optional object is there although nobody gave it:
// once a function of the app had a value for one of its fields. "" is where
// something else is always in it.
func (w *fn) thereByFills(whole *commandspec.Arg, fields []*commandspec.Arg, obj string) string {
	when := []string{obj + ".Given()"}
	for _, a := range fields {
		if !w.g.alwaysSent(a) {
			continue
		}
		if a.Fill == nil || strings.HasSuffix(a.Type, "!") {
			return ""
		}
		when = append(when, "!"+w.values[whole.Name]+"."+w.leaf(a).name+".IsZero()")
	}
	if len(when) == 1 {
		return ""
	}
	return strings.Join(when, " || ")
}

// fillField writes the call of the app's Go for one field of an object.
func (w *fn) fillField(a *commandspec.Arg, obj, value string) {
	if has(a) {
		w.block(fmt.Sprintf("!%s.Has(%q)", obj, a.Field), func() { w.callFill(a, value) })
		return
	}
	w.callFill(a, value)
}

func (w *fn) callFill(a *commandspec.Arg, value string) {
	path := fmt.Sprintf("(c, %q, code.%s)", a.Name, a.Fill.Code)
	x := w.leaf(a)
	at := value + "." + x.name
	if strings.HasSuffix(a.Type, "!") && w.g.defaults[a] == nil {
		w.assign(at, "commands.Fill"+path)
		w.notNil(at, x)
		return
	}
	name := w.names.pick(lowerName(a.Var)+goName(a.Field), "")
	w.define(name, "commands.FillOptional"+path)
	switch {
	case strings.HasPrefix(x.goType, "[]"):
		w.f.p("if %s != nil {\n%s = *%s\n}", name, at, name)
	case strings.HasPrefix(x.goType, "commands.Opt["):
		w.f.p("%s = commands.OptOf(%s)", at, name)
	default:
		w.f.p("%s = %s", at, name) // a pointer already
	}
}

// leaf is the field of an input type that a setting gives, which is right under
// its argument.
func (w *fn) leaf(a *commandspec.Arg) goField {
	t := w.inputTypes[w.g.typeOf(w.c, w.c.Whole(a.Var)).Name()]
	return t.fields[slices.IndexFunc(t.fields, func(x goField) bool { return x.json == a.Field })]
}
