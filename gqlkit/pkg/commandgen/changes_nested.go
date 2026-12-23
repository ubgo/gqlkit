package commandgen

import (
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
)

// nested compares the fields of the input object one flag takes as JSON,
// at every depth (List.Inputs). A list written before Inputs has none, and
// nothing is said.
type nested struct {
	old, cur  map[string]*commandspec.InputType
	prev, now *commandspec.Command
	whole     string // the argument's name
	at        string // its flag
	add       addChange
}

// compare walks two types of the same place, whose path from the argument
// is path ("contact.", "phones[]."); seen are the types above it.
func (n *nested) compare(path, was, now string, seen []string) {
	before, after := n.old[commandspec.NamedType(was)], n.cur[commandspec.NamedType(now)]
	pair := was + " " + now
	if before == nil || after == nil || slices.Contains(seen, pair) {
		return
	}
	seen = append(slices.Clip(seen), pair)
	if path == "" {
		path = strings.Repeat("[]", strings.Count(now, "["))
	}
	if path != "" && !strings.HasSuffix(path, ".") {
		path += "."
	}
	for _, f := range before.Fields {
		if after.Field(f.Name) == nil && !hasFlag(n.prev, n.whole, path+f.Name) {
			n.add(ChangeFlagRemoved, "%s: %s removed", n.at, path+f.Name)
		}
	}
	for _, f := range after.Fields {
		p := path + f.Name
		prev := before.Field(f.Name)
		switch was := inputFacts(prev); {
		case prev == nil && f.Needed():
			n.required(p, "added, required")
		case prev == nil:
		case !hasFlag(n.prev, n.whole, p) || !hasFlag(n.now, n.whole, p):
			factChanges(n.at+": "+p, was, inputFacts(f), n.add)
		case f.Needed() && !was.needed:
			n.required(p, "is now required")
		}
		if prev != nil {
			n.compare(p+strings.Repeat("[]", strings.Count(f.Type, "[")), prev.Type, f.Type, seen)
		}
	}
}

// required reports a field each object must hold now, unless its own flag
// is one every run needs, whose line says so.
func (n *nested) required(path, how string) {
	if a := n.now.Arg(n.whole + "." + path); a == nil || a.Flag == "" || !a.Needed() {
		n.add(ChangeRequired, "%s: %s %s", n.at, path, how)
	}
}

// hasFlag is whether a field of a whole argument has a flag of its own,
// whose line says how it changed.
func hasFlag(c *commandspec.Command, whole, path string) bool {
	a := c.Arg(whole + "." + path)
	return a != nil && a.Flag != ""
}

// inputFacts reads a field's flagFacts; none for no field.
func inputFacts(f *commandspec.InputField) flagFacts {
	if f == nil {
		return flagFacts{}
	}
	return flagFacts{needed: f.Needed(), typ: f.Type, enum: f.Kind == commandspec.ArgEnum, values: f.Choices}
}

// answerChanged reports what a script reads of the answer and no longer
// finds: another type at the root, fields its default selection no longer
// asks for, and fields that became lists or stopped being ones.
func answerChanged(prev, c *commandspec.Command, add addChange) {
	was, now := strings.ReplaceAll(prev.Returns, "!", ""), strings.ReplaceAll(c.Returns, "!", "")
	if was != "" && now != "" && strings.Count(was, "[") != strings.Count(now, "[") {
		add(ChangeAnswer, "answers %s, was %s", now, was)
	}
	before, after := answerPaths(prev.Document), answerPaths(c.Document)
	if len(before) == 0 || len(after) == 0 {
		return
	}
	var gone []string
	for _, p := range before {
		if !slices.Contains(after, p) && !slices.ContainsFunc(gone, func(g string) bool { return strings.HasPrefix(p, g+".") }) {
			gone = append(gone, p)
		}
	}
	if len(gone) > 0 {
		add(ChangeAnswer, "the answer no longer holds %s", someNames(gone))
	}
	if prev.Answer == nil || c.Answer == nil {
		return
	}
	lists, listed := listFields(prev.Answer), listFields(c.Answer)
	for _, p := range before {
		if slices.Contains(after, p) && lists[p] != listed[p] {
			add(ChangeAnswer, "%s in the answer is %s, was %s", p, depthText(listed[p]), depthText(lists[p]))
		}
	}
}

// listFields is how many lists each list field of an answer is in.
func listFields(a *commandspec.AnswerTypes) map[string]int {
	out := map[string]int{}
	for _, l := range a.Lists {
		field := strings.TrimRight(l, "[]")
		out[strings.ReplaceAll(field, "[]", "")] = strings.Count(l[len(field):], "[")
	}
	return out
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

// answerPaths are the response keys a document's answer holds below its
// root field, each parent before its fields; none when it does not parse.
func answerPaths(doc string) []string {
	q, err := parser.ParseQuery(&ast.Source{Input: doc})
	if err != nil || len(q.Operations) == 0 {
		return nil
	}
	var out []string
	var walk func(prefix string, set ast.SelectionSet, spreads []string)
	walk = func(prefix string, set ast.SelectionSet, spreads []string) {
		for _, s := range set {
			switch s := s.(type) {
			case *ast.Field:
				p := prefix + s.Alias
				if !slices.Contains(out, p) {
					out = append(out, p)
				}
				walk(p+".", s.SelectionSet, spreads)
			case *ast.InlineFragment:
				walk(prefix, s.SelectionSet, spreads)
			case *ast.FragmentSpread:
				if f := q.Fragments.ForName(s.Name); f != nil && !slices.Contains(spreads, s.Name) {
					walk(prefix, f.SelectionSet, append(slices.Clip(spreads), s.Name))
				}
			}
		}
	}
	for _, s := range q.Operations[0].SelectionSet {
		if root, ok := s.(*ast.Field); ok {
			walk("", root.SelectionSet, nil)
		}
	}
	return out
}
