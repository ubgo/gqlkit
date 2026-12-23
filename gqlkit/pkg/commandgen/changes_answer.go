package commandgen

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
)

// answerField is one field of a command's answer.
type answerField struct {
	path  string // its response keys below the root field
	typ   string // its GraphQL type, "" when the list does not say
	field string // the type and field of the schema
	form  string // what a script reads there (formOf)
	lists int    // how many lists it is in, unsaidLists when the list does not say
}

// unsaidLists is the depth of a field of an older list, which holds
// neither its type nor which fields are lists (List.Outputs,
// Command.Answer).
const unsaidLists = -1

// The forms of a value a script reads; a custom scalar's is its name.
const (
	formObject = "an object"
	formText   = "text"
)

// answerChanged reports what a script reads of the answer and no longer
// finds: another type at the root or of a field, fields the default
// selection no longer asks for, null where none was, and secrets masked.
func answerChanged(old, cur *commandspec.List, prev, c *commandspec.Command, gone string, set *changeSet) {
	before, after := answerFields(old, prev), answerFields(cur, c)
	was, now := rootAnswer(old, prev, before), rootAnswer(cur, c, after)
	switch text := typeChange(was, now); {
	case was.typ == "" || now.typ == "":
	case text != "":
		set.breaks(ChangeAnswer, "answers %s, was %s%s", bareType(now.typ), bareType(was.typ), gone)
	default:
		if null := newNull(was.typ, now.typ); null != "" {
			set.breaks(ChangeAnswer, "its answer%s", null)
		}
	}
	if was.form != now.form || len(before) == 0 || len(after) == 0 {
		return // one line says it all, or an older list does not say
	}
	other, told := []string{}, map[string]bool{} // the fields another line tells of
	tell := func(p string) { other, told[p] = append(other, p), true }
	under := func(p string) bool {
		for i := strings.LastIndex(p, "."); i > 0; i = strings.LastIndex(p[:i], ".") {
			if told[p[:i]] {
				return true
			}
		}
		return false
	}
	beforeAt, afterAt := byPath(before), byPath(after)
	for _, b := range before {
		a, ok := afterAt[b.path]
		if !ok || under(b.path) {
			continue
		}
		at := place{names: []spot{{name: b.path}}, field: a.field}
		if text := typeChange(b, a); text != "" {
			tell(b.path)
			set.addAt(at, factDiff{kind: ChangeAnswer, what: "answer type", text: "in the answer is " + text, breaks: true})
		} else if null := newNull(b.typ, a.typ); null != "" {
			set.addAt(at, factDiff{kind: ChangeAnswer, what: "answer null", text: "in the answer" + null, breaks: true})
		}
	}
	var lost []string
	for _, b := range before {
		if _, ok := afterAt[b.path]; !ok && !under(b.path) {
			lost = append(lost, b.path)
			tell(b.path)
		}
	}
	if len(lost) > 0 {
		set.breaks(ChangeAnswer, "the answer no longer holds %s", someNames(lost))
	}
	columnChanges(prev, c, other, set)
	maskChanges(prev, c, beforeAt, set)
}

// rootAnswer is a command's whole answer.
func rootAnswer(l *commandspec.List, c *commandspec.Command, below []answerField) answerField {
	f := answerField{typ: c.Returns, lists: strings.Count(c.Returns, "[")}
	f.form = formOf(l, c.Returns)
	if len(below) > 0 {
		f.form = formObject
	}
	return f
}

// typeChange says what a field holds now and held before where a script
// reads it another way, "" where it does not or a list does not say.
func typeChange(was, now answerField) string {
	switch {
	case was.form != "" && now.form != "" && was.form != now.form:
		return bareType(now.typ) + ", was " + bareType(was.typ)
	case was.lists != now.lists && was.lists != unsaidLists && now.lists != unsaidLists:
		return depthText(now.lists) + ", was " + depthText(was.lists)
	}
	return ""
}

// bareType is a type without the marks of null.
func bareType(typ string) string { return strings.ReplaceAll(typ, "!", "") }

// newNull says where a value may be null now that never was: "" where
// none may, or a list does not say.
func newNull(was, now string) string {
	marks := func(typ string) []bool { // from the outermost list in
		var out []bool
		for typ != "" {
			inner, always := strings.CutSuffix(typ, "!")
			out = append(out, always)
			if !strings.HasPrefix(inner, "[") {
				break
			}
			typ = strings.TrimSuffix(strings.TrimPrefix(inner, "["), "]")
		}
		return out
	}
	before, after := marks(was), marks(now)
	if len(before) != len(after) {
		return ""
	}
	for i := range before {
		switch {
		case !before[i] || after[i]:
		case i == 0:
			return " may be null now"
		default:
			return " may hold null now"
		}
	}
	return ""
}

func depthText(depth int) string {
	switch depth {
	case 0:
		return "one value"
	case 1:
		return "a list"
	}
	return "a list of lists"
}

// formOf is what a script reads of a value of a type: an object, text (an
// ID and an enum are text), a number, true or false, or what the custom
// scalar is; "" when the list does not say (List.Outputs).
func formOf(l *commandspec.List, typ string) string {
	name := commandspec.NamedType(typ)
	fields, ok := l.Outputs[name]
	switch {
	case name == "ID" || name == "String" || ok && len(fields) == 0:
		return formText
	case ok:
		return formObject
	case l.Outputs != nil || slices.Contains(builtinScalars, name):
		return name
	}
	return ""
}

// byPath finds a field by its path: an answer has as many fields as its
// types have together, so a search of the list for each is their square.
func byPath(fields []answerField) map[string]answerField {
	at := make(map[string]answerField, len(fields))
	for _, f := range fields {
		at[f.path] = f
	}
	return at
}

// answerFields are the fields a command's document asks for below its root
// field, each parent before its fields; none when it does not parse.
func answerFields(l *commandspec.List, c *commandspec.Command) []answerField {
	q, err := parser.ParseQuery(&ast.Source{Input: c.Document})
	if err != nil || len(q.Operations) == 0 {
		return nil
	}
	depths := map[string]int{}
	if c.Answer != nil {
		for _, p := range c.Answer.Lists {
			field := strings.TrimRight(p, "[]")
			depths[field] = strings.Count(p[len(field):], "[")
		}
	}
	lists := func(f answerField) int {
		switch {
		case f.typ != "":
			return strings.Count(f.typ, "[")
		case c.Answer == nil && l.Outputs == nil:
			return unsaidLists
		}
		return depths[f.path]
	}
	var out []answerField
	seen := map[string]bool{}
	var walk func(prefix, typ string, set ast.SelectionSet, spreads []string)
	walk = func(prefix, typ string, set ast.SelectionSet, spreads []string) {
		for _, s := range set {
			switch s := s.(type) {
			case *ast.Field:
				f := answerField{path: prefix + s.Alias, typ: l.Outputs[typ][s.Name], field: typ + "." + s.Name}
				f.lists = lists(f)
				f.form = formOf(l, f.typ)
				if len(s.SelectionSet) > 0 {
					f.form = formObject
				}
				if !seen[f.path] {
					out, seen[f.path] = append(out, f), true
				}
				walk(f.path+".", commandspec.NamedType(f.typ), s.SelectionSet, spreads)
			case *ast.InlineFragment:
				on := s.TypeCondition
				if on == "" {
					on = typ
				}
				walk(prefix, on, s.SelectionSet, spreads)
			case *ast.FragmentSpread:
				if f := q.Fragments.ForName(s.Name); f != nil && !slices.Contains(spreads, s.Name) {
					walk(prefix, f.TypeCondition, f.SelectionSet, append(slices.Clip(spreads), s.Name))
				}
			}
		}
	}
	for _, s := range q.Operations[0].SelectionSet {
		if root, ok := s.(*ast.Field); ok {
			walk("", commandspec.NamedType(c.Returns), root.SelectionSet, nil)
		}
	}
	return out
}

// columnChanges reports the columns a table no longer has, but those of
// fields another line tells of, and rows read from another place.
func columnChanges(prev, c *commandspec.Command, told []string, set *changeSet) {
	if prev.Output == nil || c.Output == nil || len(prev.Output.Columns) == 0 || len(c.Output.Columns) == 0 {
		return
	}
	var gone []string
	for _, col := range prev.Output.Columns {
		path := strings.TrimPrefix(col.Path, ".")
		if !slices.ContainsFunc(c.Output.Columns, func(n commandspec.Column) bool { return n.Title == col.Title }) &&
			!slices.ContainsFunc(told, func(t string) bool { return path != "" && strings.HasSuffix("."+t, "."+path) }) {
			gone = append(gone, col.Title)
		}
	}
	if len(gone) > 0 {
		set.breaks(ChangeFormat, "a table no longer has the column %s", someNames(gone))
	}
	if was, now := prev.Output.From, c.Output.From; was != now {
		set.breaks(ChangeFormat, "a table's rows come from %s, was %s", rowsText(now), rowsText(was))
	}
}

func rowsText(from string) string {
	if from == "" {
		return "the answer"
	}
	return "`" + from + "`"
}

// maskChanges reports the fields a script read that are secret now.
func maskChanges(prev, c *commandspec.Command, before map[string]answerField, set *changeSet) {
	bare := func(paths []string) []string {
		var out []string
		for _, p := range paths {
			out = append(out, strings.TrimLeft(strings.ReplaceAll(p, "[]", ""), "."))
		}
		return out
	}
	was := map[string]bool{}
	for _, p := range bare(prev.SecretPaths) {
		was[p] = true
	}
	for _, p := range bare(c.SecretPaths) {
		_, read := before[p]
		switch {
		case was[p]:
		case p == "":
			set.breaks(ChangeAnswer, "the answer is secret now and printed as a mask")
		case read:
			set.breaks(ChangeAnswer, "%s", fmt.Sprintf("%s in the answer is secret now and printed as a mask", p))
		}
	}
}
