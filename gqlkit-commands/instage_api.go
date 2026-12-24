package commands

import (
	"cmp"
	"encoding/json"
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
// given once. varValue reads its text by the type the document declares it
// as, and admitVarTypes checks it against that type. A variable the document passes to a secret argument of the list (or to an
// input object whose secret field its JSON holds) is refused on --var:
// argv is visible to other users and shell history; --var-stdin takes it.
func (inv *invocation) admitVars(list *commandspec.List, doc string, raw []string, stdinVar string, fromStdin bool) (map[string]any, error) {
	q, _ := parser.ParseQuery(&ast.Source{Input: doc}) // nil: the server says what is wrong
	secrets := secretVars(commandspec.SecretsIn(list, q).Vars)
	vars := map[string]any{}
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
		vd := declaredVar(q, k)
		x, err := inv.varValue(vd, v, varLabel(specText("--"+commandspec.APIFlagVar), vd))
		if a := secrets.of(k, x); a != nil {
			return nil, usage("--%s gives the secret %s of %s on the command line; pass that variable with --%s NAME and its value on stdin", specText(commandspec.APIFlagVar), specText(a.Arg.Name), specText(a.Cmd.Field), specText(commandspec.APIFlagVarStdin))
		}
		if err != nil {
			return nil, err
		}
		vars[k] = x
	}
	if err := inv.admitVarTypes(q, vars, specText("--"+commandspec.APIFlagVar)); err != nil {
		return nil, err
	}
	if fromStdin {
		if err := inv.admitStdinVar(q, vars, stdinVar, secrets); err != nil {
			return nil, err
		}
	}
	return vars, nil
}

// admitStdinVar adds the variable --var-stdin reads to vars.
func (inv *invocation) admitStdinVar(q *ast.QueryDocument, vars map[string]any, stdinVar string, secrets secretVars) error {
	if !graphQLName.MatchString(stdinVar) {
		return usage("--%s takes NAME, a GraphQL variable name (letters, digits and _, not starting with a digit)", specText(commandspec.APIFlagVarStdin))
	}
	if _, twice := vars[stdinVar]; twice {
		return usage("--%s and --%s both give the variable%s; give it once", specText(commandspec.APIFlagVar), specText(commandspec.APIFlagVarStdin), userWord(stdinVar))
	}
	text, err := inv.stdinVarText(inv.isInputVar(q, stdinVar))
	if err != nil {
		return err
	}
	vd := declaredVar(q, stdinVar)
	x, broken := inv.varValue(vd, text, varLabel(specText("--"+commandspec.APIFlagVarStdin), vd))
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
		return usage("--%s read nothing (or only spaces); give the variable's value on stdin", specText(commandspec.APIFlagVarStdin))
	}
	if broken != nil {
		return broken
	}
	if err := inv.admitVarTypes(q, stdinVars, specText("--"+commandspec.APIFlagVarStdin)); err != nil {
		return err
	}
	vars[stdinVar] = stdinVars[stdinVar]
	return nil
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
	vd := declaredVar(q, name)
	return vd != nil && inv.list.Inputs[vd.Type.Name()] != nil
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
	if q == nil {
		return nil
	}
	for _, k := range sortedKeys(vars) {
		vd := declaredVar(q, k)
		if vd == nil {
			continue
		}
		n, err := inv.admitVar(vd, vars[k], varLabel(flag, vd))
		if err != nil {
			return err
		}
		vars[k] = n
	}
	return nil
}

// admitVar admits one variable's value as the type its document declares.
func (inv *invocation) admitVar(vd *ast.VariableDefinition, v any, label specText) (any, error) {
	leaf, _ := inv.varLeaf(vd)
	w := &typeWalk{}
	n, err := inv.admitTyped(w, leaf, vd.Type.String(), v, place{at: label})
	switch {
	case err != nil:
		return nil, err
	case len(w.nulls) > 0:
		return nil, w.nullHere()
	case len(w.missing) > 0:
		return nil, usage("needs %s", joinedTexts(w.missingAt(), ", "))
	}
	return n, nil
}

// varLabel names a variable of a flag: the flag alone for one the document
// does not declare.
func varLabel(flag specText, vd *ast.VariableDefinition) specText {
	if vd == nil {
		return flag
	}
	name := vd.Variable
	return flag + " " + specText(name)
}

// declaredVar is a document's declaration of a variable, nil for none.
func declaredVar(q *ast.QueryDocument, name string) *ast.VariableDefinition {
	if q != nil {
		for _, op := range q.Operations {
			if vd := op.VariableDefinitions.ForName(name); vd != nil {
				return vd
			}
		}
	}
	return nil
}

// varLeaf is how the innermost value of a document's variable is read: by
// its built-in scalar's kind, else as the list says of its type
// (List.TypeNamed), else (known is false) as JSON, for the server to check.
func (inv *invocation) varLeaf(vd *ast.VariableDefinition) (leaf *commandspec.Arg, known bool) {
	name := vd.Type.Name()
	leaf = &commandspec.Arg{Name: vd.Variable, Kind: varKinds[name]}
	switch t := inv.list.TypeNamed(name); {
	case leaf.Kind != "":
	case inv.list.Inputs[name] != nil:
		leaf.Kind = commandspec.ArgObject
	case t != nil:
		leaf.Kind, leaf.Choices = t.Kind, t.Choices
	}
	// A scalar with no Config.Scalars kind has a flag that takes text; what
	// it is, is the server's to say.
	known = leaf.Kind != "" && (leaf.Kind != commandspec.ArgString || name == idType || inv.list.IsText(name))
	leaf.Kind = cmp.Or(leaf.Kind, commandspec.ArgJSON)
	return leaf, known
}

// varValue is a variable's value from its text, by the type its document
// declares (vd; nil where it declares none): one the flags know is read from
// the text as a flag reads it, so "1" is a Boolean's true and a broken JSON
// is refused where JSON goes (a list of lists is); null, a list and "RED" in quotes are the
// JSON they are (staysJSON). Any other type's is the JSON the text parses
// as, else the text. With an error, the text is returned too.
func (inv *invocation) varValue(vd *ast.VariableDefinition, text string, label specText) (any, error) {
	leaf, known := &commandspec.Arg{}, false
	if vd != nil {
		leaf, known = inv.varLeaf(vd)
		if vd.Type.Elem == nil && leaf.Kind == commandspec.ArgString && known {
			return text, nil
		}
	}
	x, err := decodeInput([]byte(text))
	isJSON := known && (takesJSON(leaf) || vd.Type.Elem != nil && vd.Type.Elem.Elem != nil)
	switch {
	case errors.Is(err, output.ErrHalf), err != nil && isJSON:
		return text, notJSON(label, err)
	case err == nil && (isJSON || !known):
		return x, nil
	case !known:
		return text, nil
	}
	if err == nil && staysJSON(x, leaf.Kind, vd.Type.Elem != nil) {
		return x, nil
	}
	if vd.Type.Elem != nil && leaf.Kind == commandspec.ArgEnum {
		items := []any{} // RED,BLUE, as the flag's
		for _, s := range commandspec.ListItems(inv.list, &commandspec.Arg{Type: vd.Type.String(), Kind: leaf.Kind, List: true}, []string{text}) {
			items = append(items, s)
		}
		return items, nil
	}
	return text, nil
}

// staysJSON reports whether a variable's text that is the JSON x is read as
// it, not as its flag's text: "1" is a Boolean's true, but true is itself.
func staysJSON(x any, kind string, list bool) bool {
	switch x.(type) {
	case nil, string:
		return true
	case json.Number:
		return kind == commandspec.ArgInt || kind == commandspec.ArgFloat
	case bool:
		return kind == commandspec.ArgBool
	case []any:
		return list
	}
	return false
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
