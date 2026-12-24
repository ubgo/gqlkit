package commandgen

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

// writeDefaults writes withDefaults: a copy of the value in which what is left
// out is what the schema says the server takes for it, at every depth.
func (p *plan) writeDefaults(f *goFile, t *goType) {
	v, what := "v", "the input"
	if t.args {
		v, what = "a", "the arguments"
	}
	f.p("// withDefaults is %s with the schema's defaults of what is left out.", what)
	f.p("func (%s %s) withDefaults() %s {", v, t.name, t.name)
	for _, x := range t.fields {
		at := v + "." + x.name
		inside := ""
		if p.hasDefault[x.typ.Name()] {
			inside = p.fillInside(at, x)
		}
		if x.def == nil || x.def.Kind == ast.NullValue || x.secret {
			insideIn(f, inside)
			continue
		}
		missing := at + " == nil"
		if strings.HasPrefix(x.goType, "commands.Opt[") {
			missing = at + ".IsZero()"
		}
		f.p("if %s {\n%s = %s\n}", missing, at, x.wrapped(p.value(f, x, plainValue(x.def))))
		insideIn(f, inside) // after it: an object's default may leave fields out
	}
	f.p("return %s\n}\n", v)
}

func insideIn(f *goFile, inside string) {
	if inside != "" {
		f.p("%s", inside)
	}
}

// wrapped is a value of the field's type as the field holds it.
func (x goField) wrapped(value string) string {
	switch {
	case strings.HasPrefix(x.goType, "commands.Opt["):
		return "commands.Some(" + value + ")"
	case strings.HasPrefix(x.goType, "*"):
		return "commands.Ptr(" + value + ")"
	}
	return value
}

// fillInside fills in the defaults inside a field that holds input objects.
func (p *plan) fillInside(at string, x goField) string {
	inner := *x.typ
	inner.NonNull = true
	switch {
	case strings.HasPrefix(x.goType, "commands.Opt["):
		return fmt.Sprintf("%s = commands.DefaultIn(%s, %s)", at, at, p.filler(&inner))
	case x.typ.Elem != nil:
		return fmt.Sprintf("%s = commands.DefaultEach(%s, %s)", at, at, p.filler(x.typ.Elem))
	case strings.HasPrefix(x.goType, "*"):
		return fmt.Sprintf("if %s != nil {\n%s = commands.Ptr(%s.withDefaults())\n}", at, at, at)
	}
	return fmt.Sprintf("%s = %s.withDefaults()", at, at)
}

// filler is a Go function that fills in the defaults of one value of a type.
func (p *plan) filler(t *ast.Type) string {
	goType := wrap(t, p.baseType(t.Name(), false), inAnswer)
	switch {
	case t.Elem != nil:
		return fmt.Sprintf("func(v %s) %s { return commands.DefaultEach(v, %s) }", goType, goType, p.filler(t.Elem))
	case !t.NonNull:
		return fmt.Sprintf("func(v %s) %s {\nif v == nil {\nreturn nil\n}\nreturn commands.Ptr(v.withDefaults())\n}", goType, goType)
	}
	return goType + ".withDefaults"
}

// value is a plain JSON value as Go, of the field's type.
func (p *plan) value(f *goFile, x goField, v any) string {
	if !x.text {
		return p.literal(f, x.typ, v)
	}
	if x.typ.Elem == nil {
		return strconv.Quote(fmt.Sprint(v))
	}
	items, _ := v.([]any)
	texts := make([]string, len(items))
	for i, item := range items {
		texts[i] = fmt.Sprint(item)
	}
	return "[]string{" + quotedList(texts) + "}"
}

// literal is a plain JSON value as Go, of the type t without "may be null".
// The value was read by the type, so it fits.
func (p *plan) literal(f *goFile, t *ast.Type, v any) string {
	if t.Elem != nil {
		items, isList := v.([]any)
		if !isList {
			items = []any{v} // one value is a list of it
		}
		out := make([]string, len(items))
		for i, x := range items {
			switch out[i] = p.literal(f, t.Elem, x); {
			case x == nil:
				out[i] = "nil"
			case strings.HasPrefix(wrap(t.Elem, p.baseType(t.Name(), false), inAnswer), "*"):
				out[i] = "commands.Ptr(" + out[i] + ")"
			}
		}
		list := *t
		list.NonNull = true
		goType := wrap(&list, p.baseType(t.Name(), false), inAnswer)
		f.use(goType)
		return goType + "{" + strings.Join(out, ", ") + "}"
	}
	goType := p.baseType(t.Name(), false)
	f.use(goType)
	switch goType {
	case "json.RawMessage":
		b, _ := plainJSON(v, "")
		return "json.RawMessage(" + quotedText(string(bytes.TrimSpace(b))) + ")"
	case "json.Number":
		return fmt.Sprintf("json.Number(%q)", fmt.Sprint(v))
	case "string":
		return strconv.Quote(fmt.Sprint(v))
	case "commands.ID", "commands.Time", "commands.Date":
		return fmt.Sprintf("%s(%q)", goType, fmt.Sprint(v))
	}
	if p.g.saidText(t.Name()) {
		return fmt.Sprintf("%s(%q)", goType, fmt.Sprint(v))
	}
	if o, isObject := v.(map[string]any); isObject {
		return p.objectLiteral(f, t.Name(), o)
	}
	if p.g.kindOf(t.Name()) == commandspec.ArgEnum {
		return p.enumConst(t.Name(), fmt.Sprint(v))
	}
	b, _ := json.Marshal(v) // a whole number, true or false
	return string(b)
}

// quotedText is a text as a Go literal, in back quotes where it holds quotes.
func quotedText(s string) string {
	if strings.Contains(s, `"`) && strconv.CanBackquote(s) {
		return "`" + s + "`"
	}
	return strconv.Quote(s)
}

func (p *plan) objectLiteral(f *goFile, typeName string, o map[string]any) string {
	t := p.inputTypes[typeName]
	var parts []string
	for _, x := range t.fields {
		v, has := o[x.json]
		switch {
		case !has, x.secret:
		case v == nil:
			parts = append(parts, fmt.Sprintf("%s: commands.Null[%s]()", x.name, strings.TrimSuffix(strings.TrimPrefix(x.goType, "commands.Opt["), "]")))
		default:
			parts = append(parts, x.name+": "+x.wrapped(p.literal(f, x.typ, v)))
		}
	}
	return t.name + "{" + strings.Join(parts, ", ") + "}"
}

// enumConst is the constant of an enum value.
func (p *plan) enumConst(typeName, value string) string {
	for _, e := range p.enumTypes {
		if e.graphql != typeName {
			continue
		}
		for _, v := range e.values {
			if v[1] == value {
				return v[0]
			}
		}
	}
	return strconv.Quote(value)
}
