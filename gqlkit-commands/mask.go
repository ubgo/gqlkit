package commands

import (
	"maps"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
)

// showSecrets reports whether secrets print unmasked for a command, in
// every format alike: a format the app defines (keyvalue, lines, template,
// go) masks as json does, since a format cannot tell a value that is meant
// to be handed over from one printed by mistake. --show-secrets unmasks;
// a command whose Secrets is SecretsShow prints them on purpose in every
// format but the table.
func (inv *invocation) showSecrets(c *commandspec.Command, f commandspec.Format) bool {
	if inv.forceMask() {
		// The app's mask mode (an agent at the keyboard) masks in every
		// format, over --show-secrets and Command.Secrets SecretsShow.
		return false
	}
	if inv.g.showSecrets {
		return true
	}
	return c != nil && c.Secrets == commandspec.SecretsShow && f.Kind != commandspec.FormatTable
}

// forceMask reports whether the app turned its mask mode on for this run
// (Options.MaskSecrets).
func (inv *invocation) forceMask() bool {
	return inv.app.opts.MaskSecrets != nil && inv.app.opts.MaskSecrets()
}

// mask returns an answer with its secret fields masked (in place, except a
// scalar answer that is itself secret). A command's answer is masked at the
// secret paths of what it asked for, --select included; an answer whose shape the list does not know (api
// graphql, a custom command's c.Print of a raw value: byName) is masked by
// field name, in any case, every field named like a List.Secrets field,
// aliases of the documents written by hand followed.
func (inv *invocation) mask(c *commandspec.Command, data any, byName bool) any {
	text := inv.list.Secrets.Mask
	data = inv.joined.masked(data, text)
	if byName {
		c = nil
	}
	if noPaths(c) {
		// A handler prints a secret list of an answer it got as the list it
		// is, item by item, as the Result does.
		named := inv.namedSecrets(c)
		maps.Copy(named.Lists, inv.heldLists())
		output.MaskKeysWhen(data, named, text)
		return data
	}
	at := inv.secretsOf(c)
	data = output.MaskWhen(data, at.paths, at.when, text)
	if !at.known {
		// The person's own selection, of a list that says no types.
		named := inv.namedSecrets(c)
		maps.Copy(named.Lists, secretLists(c, at.paths))
		output.MaskKeysWhen(data, named, text)
	}
	if inv.did.hooked.Load() {
		// What an after hook added is at no path: by name, that of a secret
		// field or the key the command's own document gives one.
		named := inv.secretKeys(inv.list.Secrets.Fields)
		for _, p := range at.paths {
			if key := output.Fold(strings.TrimRight(p[strings.LastIndex(p, ".")+1:], "[]")); key != "" {
				named.Keys[key] = true
			}
		}
		output.MaskAdded(data, named, text)
	}
	return data
}

// askedSecrets is where the secret fields of a document of the command c are
// (Command.SecretPaths, SecretWhen). known is false for a --select whose
// types the list does not say: the default's paths, and the names, mask it.
type askedSecrets struct {
	c     *commandspec.Command
	paths []string
	when  map[string]string
	known bool
}

// secretsAsked is askedSecrets of c's own document, or of c's document with
// a --select in it.
func secretsAsked(l *commandspec.List, c *commandspec.Command, doc string) askedSecrets {
	at := askedSecrets{c: c, paths: c.SecretPaths, when: c.SecretWhen, known: true}
	if doc == c.Document {
		return at
	}
	at.known = false
	q, err := parser.ParseQuery(&ast.Source{Input: doc})
	if err != nil || !commandspec.SecretTypesKnown(l) {
		return at
	}
	root, ok := q.Operations[0].SelectionSet[0].(*ast.Field)
	if !ok {
		return at
	}
	top := "."
	if strings.HasPrefix(c.Returns, "[") {
		top = ".[]"
	}
	at.paths, at.when = commandspec.SecretFieldsAsked(l, commandspec.NamedType(c.Returns), top, root.SelectionSet, q.Fragments)
	at.known = true
	if slices.Contains(c.SecretPaths, top) { // the whole answer is secret
		at.paths = append(at.paths, top)
	}
	return at
}

// secretsOf is where the secrets of c's answers are in this run.
func (inv *invocation) secretsOf(c *commandspec.Command) askedSecrets {
	if at := inv.picked.Load(); at != nil && at.c == c {
		return *at
	}
	return secretsAsked(inv.list, c, c.Document)
}

// noPaths reports whether c has no secret paths to mask an answer at.
func noPaths(c *commandspec.Command) bool {
	return c == nil || c.Kind == commandspec.KindCustom && len(c.SecretPaths) == 0
}

// namedSecrets is the answer keys of c (nil for a document by hand) that
// mask by name, beside its secret paths: every secret field's where no
// path is known, those of its type under a --select whose types are not
// known, else none.
func (inv *invocation) namedSecrets(c *commandspec.Command) output.NamedSecrets {
	switch {
	case noPaths(c):
		return inv.secretKeys(inv.list.Secrets.Fields)
	case !inv.secretsOf(c).known:
		return inv.secretKeys(c.SelectSecrets)
	}
	return output.NamedSecrets{}
}

// secretKeys is the answer keys that hold secret fields (List.Secrets
// entries), folded (output.Fold: they match in any case), with the
// Boolean key beside each one that decides it. An alias
// in the document written by hand (inv.written) is followed: "v: value" is
// as secret as value. A condition counts only when it cannot be mistaken:
// the name is not in Secrets.AlwaysMask, and no alias puts another field
// under the condition's key.
func (inv *invocation) secretKeys(fields []string) output.NamedSecrets {
	keys, when, lists := map[string]bool{}, map[string]string{}, map[string]int{}
	for _, f := range fields {
		_, name, _ := strings.Cut(f, ".")
		name = output.Fold(name)
		keys[name] = true
		if depth, says := listDepth(inv.list, f); says {
			if was, ok := lists[name]; ok {
				depth = min(depth, was)
			}
			lists[name] = depth
		}
		if w := inv.list.Secrets.When[f]; w != "" {
			when[name] = output.Fold(w)
		}
	}
	for _, name := range inv.list.Secrets.AlwaysMask {
		delete(when, output.Fold(name))
	}
	aliased := map[string]bool{}
	for _, a := range inv.written.allAliases() {
		a = alias{output.Fold(a.alias), output.Fold(a.name)}
		if keys[a.name] {
			w := when[a.name]
			if keys[a.alias] && when[a.alias] != w {
				w = ""
			}
			keys[a.alias], when[a.alias] = true, w
			if depth, ok := lists[a.name]; ok {
				if was, ok := lists[a.alias]; ok {
					depth = min(depth, was)
				}
				lists[a.alias] = depth
			}
		}
		aliased[a.alias] = true
	}
	maps.DeleteFunc(when, func(_, w string) bool { return aliased[w] })
	return output.NamedSecrets{Keys: keys, When: when, Lists: lists}
}

// listDepth is how deep a secret field (a List.Secrets entry) keeps its
// lists: 1 for a list, whose items are masked each, as at a command's secret
// path, 0 for one value, whatever a custom scalar or an object holds. A
// built-in scalar says nothing: a list under its name is another field's.
func listDepth(l *commandspec.List, field string) (depth int, says bool) {
	typ, name, _ := strings.Cut(field, ".")
	switch gql := l.Secrets.Types[typ][name].Type; {
	case strings.HasPrefix(gql, "["):
		return 1, true
	default:
		return 0, commandspec.ScalarKind(bareType(gql)) == ""
	}
}

// alias is a field asked for under another key in a document written by
// hand (api graphql, --select, a custom command's c.Query).
type alias struct{ alias, name string }

// docAliases are the aliases of one document; none when it does not parse:
// the server refuses it.
func docAliases(doc string) []alias {
	var out []alias
	docFields(doc, func(f *ast.Field) {
		if f.Alias != f.Name {
			out = append(out, alias{f.Alias, f.Name})
		}
	})
	return out
}

// docNames adds the names a server may put in an error's path for one
// document: its fields, their aliases and arguments, and its variables.
func docNames(doc string, names map[string]bool) {
	q := docFields(doc, func(f *ast.Field) {
		names[f.Name], names[f.Alias] = true, true
		for _, a := range f.Arguments {
			names[a.Name] = true
		}
	})
	if q == nil {
		return
	}
	for _, op := range q.Operations {
		for _, v := range op.VariableDefinitions {
			names[v.Variable] = true
		}
	}
}

// docFields calls fn with every field of a document, at any depth; the
// result is nil when it does not parse.
func docFields(doc string, fn func(*ast.Field)) *ast.QueryDocument {
	q, err := parser.ParseQuery(&ast.Source{Input: doc})
	if err != nil {
		return nil
	}
	var walk func(set ast.SelectionSet)
	walk = func(set ast.SelectionSet) {
		for _, s := range set {
			switch v := s.(type) {
			case *ast.Field:
				fn(v)
				walk(v.SelectionSet)
			case *ast.InlineFragment:
				walk(v.SelectionSet)
			}
		}
	}
	for _, op := range q.Operations {
		walk(op.SelectionSet)
	}
	for _, f := range q.Fragments {
		walk(f.SelectionSet)
	}
	return q
}
