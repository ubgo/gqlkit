package commands

import (
	"cmp"
	"regexp"
	"strings"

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
// String or an ID (so "1234" stays the text it is), else the JSON value it
// parses as, else text; the server checks it against the type. A
// variable the document passes to a secret argument of the list (or to an
// input object whose secret field its JSON holds) is refused on --var:
// argv is visible to other users and shell history; --var-stdin takes it.
func (inv *invocation) admitVars(list *commandspec.List, doc string, raw []string, stdinVar string, fromStdin bool) (map[string]any, error) {
	q, _ := parser.ParseQuery(&ast.Source{Input: doc}) // nil: the server says what is wrong
	secrets := secretVariables(list, q)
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
		x := varValue(q, k, v)
		if a := secrets.of(k, x); a != nil {
			return nil, usage("--%s gives the secret %s of %s on the command line; pass that variable with --%s NAME and its value on stdin", specText(commandspec.APIFlagVar), specText(a.arg.Name), specText(a.cmd.Field), specText(commandspec.APIFlagVarStdin))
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
	text, err := inv.readStdin(specText("--" + commandspec.APIFlagVarStdin))
	if err != nil {
		return nil, err
	}
	text = trimNewline(text)
	stdinVars := map[string]any{stdinVar: varValue(q, stdinVar, text)}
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

// varKinds are the kinds of GraphQL's built-in scalars, as a variable of
// that type is read.
var varKinds = map[string]string{"String": commandspec.ArgString, idType: commandspec.ArgString, intType: commandspec.ArgInt, "Float": commandspec.ArgFloat, "Boolean": commandspec.ArgBool}

// admitVarTypes admits each of vars whose type the document declares as
// a built-in scalar or an input object of List.Inputs (or a list of one)
// as a field of that type is admitted (admitTyped): an Int past 32 bits,
// a value of the wrong kind or a field the input type does not have is
// exit 2 before sending, naming the flag and the variable. Of a variable
// of another type (an enum, a custom scalar) only null is checked here;
// the rest is the server's.
func (inv *invocation) admitVarTypes(q *ast.QueryDocument, vars map[string]any, flag specText) error {
	if q == nil {
		return nil
	}
	for _, k := range sortedKeys(vars) {
		for _, op := range q.Operations {
			vd := op.VariableDefinitions.ForName(k)
			if vd == nil {
				continue
			}
			name := vd.Variable
			leaf := &commandspec.Arg{Name: name, Kind: cmp.Or(varKinds[vd.Type.Name()], commandspec.ArgJSON)}
			w := &typeWalk{}
			n, err := inv.admitTyped(w, leaf, vd.Type.String(), vars[k], place{at: flag + " " + specText(name)})
			switch {
			case err != nil:
				return err
			case len(w.nulls) > 0:
				return w.nullHere()
			case len(w.missing) > 0:
				return usage("needs %s", joinedTexts(w.missingAt(), ", "))
			}
			vars[k] = n
			break
		}
	}
	return nil
}

// varValue is api graphql's value of variable name from its text: text
// where q declares the variable a String or an ID, else JSON when it
// parses (its numbers exact), else text.
func varValue(q *ast.QueryDocument, name, text string) any {
	if q != nil {
		for _, op := range q.Operations {
			if vd := op.VariableDefinitions.ForName(name); vd != nil && vd.Type.Elem == nil && (vd.Type.NamedType == "String" || vd.Type.NamedType == idType) {
				return text
			}
		}
	}
	if x, err := decodeInput([]byte(text)); err == nil {
		return x
	}
	return text
}

// admitRaw is the way in of a document written by hand: api graphql,
// Ctx.Query, a resolver's or a value's lookup. Its call's secret
// variables are the ones the document passes to a secret argument or
// input field (secretVariables), which --dry-run and hooks show as
// [redacted].
func (inv *invocation) admitRaw(command, kind, doc string, vars map[string]any) *call {
	q, _ := parser.ParseQuery(&ast.Source{Input: doc}) // nil: the server says what is wrong
	return &call{command: command, kind: kind, doc: doc, vars: vars, secretVars: secretVariables(inv.list, q).names()}
}

// secretUse is a secret argument of the list a document's variable is
// passed to: the argument (a whole object holding secret fields
// included) and the command of the root field it belongs to.
type secretUse struct {
	arg *commandspec.Arg
	cmd *commandspec.Command
	// fields are the secret fields of a whole input object, which its
	// JSON must not hold.
	fields []*commandspec.Arg
}

// secretVars are a document's variables passed to secret arguments, by
// variable name.
type secretVars map[string][]secretUse

// of is the secret use variable k with value x makes, or nil: k is
// passed to a secret argument or field, or to an input object whose JSON
// x holds a secret field of.
func (s secretVars) of(k string, x any) *secretUse {
	for i, u := range s[k] {
		if u.arg != nil && u.arg.Secret {
			return &s[k][i]
		}
		obj, _ := x.(map[string]any)
		for _, f := range u.fields {
			if obj != nil && holdsPath(obj, f.Field) {
				return &secretUse{arg: f, cmd: u.cmd}
			}
		}
	}
	return nil
}

// secretVariables finds, in each operation of q, the variables passed to
// a root field's argument that the list's command for that field marks
// secret: as the argument, as a field of an input-object literal at any
// depth or an item of a list, or as a whole input object with secret
// fields. Root fields selected through fragments count.
func secretVariables(list *commandspec.List, q *ast.QueryDocument) secretVars {
	out := secretVars{}
	if q == nil {
		return out
	}
	for _, op := range q.Operations {
		for _, f := range rootFields(q, op.SelectionSet, map[string]bool{}) {
			for _, c := range commandsOfField(list, f.Name, string(op.Operation)) {
				for _, a := range f.Arguments {
					walkVariables(a.Value, a.Name, func(path, variable string) {
						u := secretUse{cmd: c}
						for _, arg := range c.Args {
							switch {
							case arg.Name == path:
								u.arg = arg
							case arg.Secret && strings.HasPrefix(arg.Name, path+"."):
								u.fields = append(u.fields, &commandspec.Arg{Name: arg.Name, Field: strings.TrimPrefix(arg.Name, path+"."), Secret: true})
							}
						}
						if u.arg != nil && u.arg.Secret || len(u.fields) > 0 {
							out[variable] = append(out[variable], u)
						}
					})
				}
			}
		}
	}
	return out
}

// walkVariables calls fn with each variable in an argument's value and
// its path from the argument (input.token for {token: $t}).
func walkVariables(v *ast.Value, path string, fn func(path, variable string)) {
	if v == nil {
		return
	}
	switch v.Kind {
	case ast.Variable:
		fn(path, v.Raw)
	case ast.ObjectValue:
		for _, ch := range v.Children {
			walkVariables(ch.Value, path+"."+ch.Name, fn)
		}
	case ast.ListValue:
		for _, ch := range v.Children {
			walkVariables(ch.Value, path, fn)
		}
	}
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
	bad := usage("%s is not a GraphQL selection (text not shown)", label)
	lx := lexer.New(&ast.Source{Input: sel})
	depth := 0
	for {
		tok, err := lx.ReadToken()
		if err != nil {
			return bad
		}
		switch tok.Kind {
		case lexer.Comment:
			return bad
		case lexer.BraceL:
			depth++
		case lexer.BraceR:
			if depth--; depth < 0 {
				return bad
			}
		}
		if tok.Kind == lexer.EOF {
			break
		}
	}
	if depth != 0 {
		return bad
	}
	doc, err := parser.ParseQuery(&ast.Source{Input: "{ " + sel + " }"})
	if err != nil || len(doc.Operations) != 1 || len(doc.Fragments) != 0 || namesFragment(doc.Operations[0].SelectionSet) {
		return bad
	}
	return nil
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

// rootFields are the root fields an operation selects, through inline
// fragments and fragment spreads at the root.
func rootFields(q *ast.QueryDocument, set ast.SelectionSet, seen map[string]bool) []*ast.Field {
	var out []*ast.Field
	for _, sel := range set {
		switch s := sel.(type) {
		case *ast.Field:
			out = append(out, s)
		case *ast.InlineFragment:
			out = append(out, rootFields(q, s.SelectionSet, seen)...)
		case *ast.FragmentSpread:
			if f := q.Fragments.ForName(s.Name); f != nil && !seen[s.Name] {
				seen[s.Name] = true
				out = append(out, rootFields(q, f.SelectionSet, seen)...)
			}
		}
	}
	return out
}

// commandsOfField are the list's generated commands for a root field of
// an operation kind.
func commandsOfField(list *commandspec.List, field, kind string) []*commandspec.Command {
	var out []*commandspec.Command
	for _, c := range list.Commands {
		if c.Field == field && c.Document != "" && commandKind(c) == kind {
			out = append(out, c)
		}
	}
	return out
}
