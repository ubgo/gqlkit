package commands

import (
	"cmp"
	"errors"
	"regexp"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/lexer"
	"github.com/vektah/gqlparser/v2/parser"
)

// The input stage's way in for api graphql (see instage.go for the
// contract): its --var values.

// graphQLName is a GraphQL variable's name.
var graphQLName = regexp.MustCompile(`^[_A-Za-z][_0-9A-Za-z]*$`)

// admitVars reads api graphql's variables: each --var NAME=VALUE and the
// one --var-stdin NAME reads from stdin. NAME is a GraphQL variable name,
// given once. A value is text where the document declares its variable a
// String, an ID or a scalar of kind string (so "1234" stays the text it
// is), else the JSON value it parses as, else text; admitVarTypes checks it
// against the type. A variable the document passes to a secret argument of the list (or to an
// input object whose secret field its JSON holds) is refused on --var:
// argv is visible to other users and shell history; --var-stdin takes it.
func (inv *invocation) admitVars(list *commandspec.List, doc string, raw []string, stdinVar string, fromStdin bool) (map[string]any, error) {
	q, _ := parser.ParseQuery(&ast.Source{Input: doc}) // nil: the server says what is wrong
	secrets := secretVars(commandspec.SecretsIn(list, q).Vars)
	vars, declared := map[string]any{}, declaredVars(q)
	for _, kv := range raw {
		k, v, ok := strings.Cut(kv, "=")
		switch {
		case !ok:
			return nil, usage("--%s takes NAME=VALUE (a JSON value, or text)", specText(commandspec.APIFlagVar))
		case !graphQLName.MatchString(k):
			return nil, usage("--%s takes NAME=VALUE, NAME a GraphQL variable name (letters, digits and _, not starting with a digit)", specText(commandspec.APIFlagVar))
		}
		if err := utf8Text(specText("--"+commandspec.APIFlagVar), v); err != nil {
			return nil, err
		}
		if _, twice := vars[k]; twice {
			return nil, usage("--%s gives a variable twice; give each once", specText(commandspec.APIFlagVar))
		}
		x, err := varValue(list, declared, k, v)
		if err != nil {
			return nil, halfText(specText("--" + commandspec.APIFlagVar))
		}
		if a := secrets.of(k, x); a != nil {
			return nil, usage("--%s gives the secret %s of %s on the command line; pass that variable with --%s NAME and its value on stdin", specText(commandspec.APIFlagVar), specText(a.Arg.Name), specText(a.Cmd.Field), specText(commandspec.APIFlagVarStdin))
		}
		vars[k] = x
	}
	if err := inv.admitVarTypes(q, vars, specText("--"+commandspec.APIFlagVar)); err != nil {
		return nil, err
	}
	if !fromStdin {
		return vars, nil
	}
	if !graphQLName.MatchString(stdinVar) {
		return nil, usage("--%s takes NAME, a GraphQL variable name (letters, digits and _, not starting with a digit)", specText(commandspec.APIFlagVarStdin))
	}
	if _, twice := vars[stdinVar]; twice {
		return nil, usage("--%s and --%s both give the variable%s; give it once", specText(commandspec.APIFlagVar), specText(commandspec.APIFlagVarStdin), userWord(stdinVar))
	}
	text, err := inv.stdinVarText(inv.isInputVar(q, stdinVar))
	if err != nil {
		return nil, err
	}
	x, err := varValue(list, declared, stdinVar, text)
	if err != nil {
		return nil, halfText(specText("--" + commandspec.APIFlagVarStdin))
	}
	stdinVars := map[string]any{stdinVar: x}
	// A value read as text is the variable's whole value, kept out of
	// every line as a secret; a JSON object or list keeps its field names
	// readable and only the leaves the document passes to a secret
	// argument or field are secret.
	if _, plain := stdinVars[stdinVar].(string); plain {
		inv.seen.secret(text)
	} else {
		inv.seen.secretVars(stdinVars, secrets.names())
	}
	if strings.TrimSpace(text) == "" {
		return nil, usage("--%s read nothing (or only spaces); give the variable's value on stdin", specText(commandspec.APIFlagVarStdin))
	}
	if err := inv.admitVarTypes(q, stdinVars, specText("--"+commandspec.APIFlagVarStdin)); err != nil {
		return nil, err
	}
	vars[stdinVar] = stdinVars[stdinVar]
	return vars, nil
}

// stdinVarText is what --var-stdin reads. One of an input object that is no
// JSON is refused for its start, as it would be whole.
func (inv *invocation) stdinVarText(object bool) (string, error) {
	label := specText("--" + commandspec.APIFlagVarStdin)
	if object {
		text, starts, err := inv.jsonStart()
		if err == nil {
			err = utf8Text(label, text)
		}
		if err != nil || !starts {
			return trimNewline(text), err
		}
	}
	text, err := inv.readStdin(label, inv.app.limits.input)
	return trimNewline(text), err
}

// isInputVar reports whether the document declares variable name an input
// object the list knows, or a list of them: nothing but JSON gives one.
func (inv *invocation) isInputVar(q *ast.QueryDocument, name string) bool {
	return q != nil && slices.ContainsFunc(q.Operations, func(op *ast.OperationDefinition) bool {
		vd := op.VariableDefinitions.ForName(name)
		return vd != nil && inv.list.Inputs[vd.Type.Name()] != nil
	})
}

// varKinds are the kinds of GraphQL's built-in scalars, as a variable of
// that type is read.
var varKinds = map[string]string{"String": commandspec.ArgString, idType: commandspec.ArgString, intType: commandspec.ArgInt, "Float": commandspec.ArgFloat, "Boolean": commandspec.ArgBool}

// admitVarTypes admits each of vars whose type the document declares as
// a type the list knows (a built-in scalar, an enum, a custom scalar with
// a kind, an input object of List.Inputs, or a list of one) as a field of
// that type is admitted (admitTyped): an Int past 32 bits, an enum value
// its type has not, or a field the input type does not have is exit 2
// before sending, naming the flag and the variable. Of a variable of
// another type only null is checked here; the rest is the server's.
func (inv *invocation) admitVarTypes(q *ast.QueryDocument, vars map[string]any, flag specText) error {
	declared := declaredVars(q)
	for _, k := range sortedKeys(vars) {
		if len(declared[k]) == 0 {
			continue
		}
		vd := declared[k][0]
		w := newWalk()
		n, err := inv.admitTyped(w, inv.varLeaf(vd), vd.Type.String(), vars[k], place{at: flag + " " + specText(vd.Variable)})
		switch {
		case err != nil:
			return err
		case len(w.nulls) > 0:
			return w.nullHere()
		case len(w.missing) > 0:
			return usage("needs %s", joinedTexts(w.missingAt(), ", "))
		}
		vars[k] = n
	}
	return nil
}

// declaredVars are the variables a document declares, by name: one of each
// operation that has it. None for a document that does not parse.
func declaredVars(q *ast.QueryDocument) map[string][]*ast.VariableDefinition {
	out := map[string][]*ast.VariableDefinition{}
	if q == nil {
		return out
	}
	for _, op := range q.Operations {
		for _, vd := range op.VariableDefinitions {
			out[vd.Variable] = append(out[vd.Variable], vd)
		}
	}
	return out
}

// varLeaf is how the innermost value of a document's variable is read: by
// its built-in scalar's kind, else as the list says of its type
// (List.TypeNamed), else as JSON, for the server to check.
func (inv *invocation) varLeaf(vd *ast.VariableDefinition) *commandspec.Arg {
	leaf := &commandspec.Arg{Name: vd.Variable, Kind: varKinds[vd.Type.Name()]}
	if leaf.Kind == "" {
		if t := inv.choices.named(vd.Type.Name()); t != nil {
			leaf.Kind, leaf.Choices = t.Kind, t.Choices
		}
	}
	leaf.Kind = cmp.Or(leaf.Kind, commandspec.ArgJSON)
	return leaf
}

// varValue is api graphql's value of variable name from its text: text
// where the document declares the variable an ID or text (List.IsText), else JSON when it
// parses (its numbers exact), else text. An error is output.ErrHalf.
func varValue(list *commandspec.List, declared map[string][]*ast.VariableDefinition, name, text string) (any, error) {
	for _, vd := range declared[name] {
		if vd.Type.Elem == nil && (vd.Type.NamedType == idType || list.IsText(vd.Type.NamedType)) {
			return text, nil
		}
	}
	x, err := decodeInput([]byte(text))
	if err != nil && !errors.Is(err, output.ErrHalf) {
		return text, nil
	}
	return x, err
}

// admitRaw is the way in of a document written by hand: api graphql,
// Ctx.Query, a resolver's or a value's lookup. Its call's secret
// variables are the ones the document passes to a secret argument or
// input field (commandspec.SecretsIn), which --dry-run and hooks show as [redacted];
// those, and one written into the document's text, are known as secret from
// here on. Its kind is read from the document (commandspec.DocumentKind).
func (inv *invocation) admitRaw(command, doc string, vars map[string]any) *call {
	q, _ := parser.ParseQuery(&ast.Source{Input: doc}) // nil: the server says what is wrong
	secrets := commandspec.SecretsIn(inv.list, q)
	for _, l := range secrets.Literals {
		inv.seen.secret(l.Raw)
	}
	names := secretVars(secrets.Vars).names()
	inv.seen.secretVars(vars, names)
	return &call{command: command, kind: commandspec.DocumentKind(doc), doc: doc, vars: vars, secretVars: names}
}

// secretVars are a document's variables passed to secret arguments, by
// variable name.
type secretVars map[string][]commandspec.SecretUse

// of is the secret use variable k with value x makes, or nil: k is
// passed to a secret argument or field, or to an input object whose JSON
// x holds a secret field of.
func (s secretVars) of(k string, x any) *commandspec.SecretUse {
	for i, u := range s[k] {
		if u.Arg != nil && u.Arg.Secret {
			return &s[k][i]
		}
		obj, _ := x.(map[string]any)
		for _, f := range u.Fields {
			if obj != nil && holdsPath(obj, f.Field) {
				return &commandspec.SecretUse{Arg: f, Cmd: u.Cmd}
			}
		}
	}
	return nil
}

// admitSelect checks --select (label is the flag as mounted): exactly one
// selection set's contents, which the document's own braces close. Its
// braces must balance without ever closing more than it opened (`id }
// mutation { ... ` would close the item's braces and add an operation),
// it holds no comment (one would hide the document's closing braces), it
// parses as the one selection set of a shorthand query, and it names no
// fragment (the document defines none). Nothing is sent when it fails.
func admitSelect(label specText, sel string) error {
	if err := utf8Text(label, sel); err != nil {
		return err
	}
	if why := selectFault(sel); why != "" {
		return usage("%s is not a GraphQL selection: %s (text not shown)", label, why)
	}
	return nil
}

// Why --select refuses a text (selectFault), said without the text.
const (
	selectEmpty    specText = "it names no field"
	selectOuter    specText = "leave out the outer braces, as in 'id name'"
	selectBraces   specText = "its braces do not match"
	selectComment  specText = "it holds a comment"
	selectFragment specText = "it uses a named fragment; write its fields, or an inline '... on Type { id }'"
	selectParse    specText = "it does not read as field names, as in 'id owner { name }'"
)

// selectFault is why a text is not one selection set's contents, "" when it
// is.
func selectFault(sel string) specText {
	lx := lexer.New(&ast.Source{Input: sel})
	depth, tokens := 0, 0
	// outer: the text is one pair of braces and what is in it.
	outer := false
	for ; ; tokens++ {
		tok, err := lx.ReadToken()
		if err != nil {
			return selectParse
		}
		if tok.Kind == lexer.EOF {
			break
		}
		outer = outer && depth > 0 || tokens == 0 && tok.Kind == lexer.BraceL
		switch tok.Kind {
		case lexer.Comment:
			return selectComment
		case lexer.BraceL:
			depth++
		case lexer.BraceR:
			if depth--; depth < 0 {
				return selectBraces
			}
		}
	}
	switch {
	case tokens == 0:
		return selectEmpty
	case depth != 0:
		return selectBraces
	case outer:
		return selectOuter
	}
	doc, err := parser.ParseQuery(&ast.Source{Input: "{ " + sel + " }"})
	switch {
	case err != nil || len(doc.Operations) != 1 || len(doc.Fragments) != 0:
		return selectParse
	case namesFragment(doc.Operations[0].SelectionSet):
		return selectFragment
	}
	return ""
}

// admitSelectPaged refuses a --select that leaves out a field the paging of c
// reads (Paging.Keep) for a run that follows pages: its rows would be
// filtered away, or the pages end early, without a word.
func (inv *invocation) admitSelectPaged(c *commandspec.Command, doc string) error {
	return inv.admitSelectKeeps(c, doc, c.Paging.Keep)
}

// admitSelectItems is admitSelectPaged for a run of one page whose format
// prints the page's items: what Items reads must stay.
func (inv *invocation) admitSelectItems(c *commandspec.Command, doc string) error {
	reads, _ := namesRead(c.Paging.Items, false)
	return inv.admitSelectKeeps(c, doc, slices.DeleteFunc(slices.Clone(c.Paging.Keep), func(path string) bool {
		return slices.ContainsFunc(strings.Split(path, "."), func(name string) bool { return !slices.Contains(reads, name) })
	}))
}

// admitSelectKeeps refuses a --select without one of the fields keep: each
// must be asked for itself, on every run (asksItself). Another field under
// its name would be taken for it, and a cursor of another field skips rows.
func (inv *invocation) admitSelectKeeps(c *commandspec.Command, doc string, keep []string) error {
	if doc == c.Document || len(keep) == 0 {
		return nil
	}
	given, own := selectionOf(inv.g.selectSet), selectionOf(c.SelectPlaceholder)
	flag := specText(inv.flagName(commandspec.FlagSelect))
	i := slices.IndexFunc(keep, func(path string) bool { return !asksItself(given, own, strings.Split(path, ".")) })
	if given == nil || i < 0 {
		return nil // admitSelect said what does not parse
	}
	path := keep[i]
	if _, missing := (rowShape{known: true, set: given}).at("." + path); !missing {
		return usage("%s must ask for %s itself, with no other field under that name and no @skip or @include: the pages of %s are read by it", flag, specText(path), specText(c.Name))
	}
	return usage("%s must ask for %s, which the pages of %s are read by", flag, joined(keep, ", "), specText(c.Name))
}

// selectionOf is the selection set a --select text stands for.
func selectionOf(text string) ast.SelectionSet {
	q, err := parser.ParseQuery(&ast.Source{Input: "{ " + text + " }"})
	if err != nil || len(q.Operations) != 1 {
		return nil
	}
	return q.Operations[0].SelectionSet
}

// namesFragment reports whether a selection set spreads a named fragment,
// at any depth.
func namesFragment(set ast.SelectionSet) bool {
	for _, s := range set {
		switch s := s.(type) {
		case *ast.FragmentSpread:
			return true
		case *ast.Field:
			if namesFragment(s.SelectionSet) {
				return true
			}
		case *ast.InlineFragment:
			if namesFragment(s.SelectionSet) {
				return true
			}
		}
	}
	return false
}

// admitTypedDocument refuses a document given on the command line (--query)
// that holds a secret argument's value: argv is visible to other users and
// shell history, as for --var.
func (inv *invocation) admitTypedDocument(doc string) error {
	q, _ := parser.ParseQuery(&ast.Source{Input: doc}) // nil: the server says what is wrong
	for _, l := range commandspec.SecretsIn(inv.list, q).Literals {
		return usage("--%s holds the secret %s of %s on the command line; make it a variable and pass that with --%s NAME, or give the document with --%s", specText(commandspec.APIFlagQuery), specText(l.Use.Arg.Name), specText(l.Use.Cmd.Field), specText(commandspec.APIFlagVarStdin), specText(commandspec.APIFlagFile))
	}
	return nil
}
