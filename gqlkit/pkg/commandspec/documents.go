package commandspec

import (
	"strings"

	"github.com/vektah/gqlparser/v2/ast"
)

// The secrets a GraphQL document holds: what it passes to an argument the
// list marks secret. The checks of a list (a value's flag must not fill
// one) and the runner (api graphql, Ctx.Query, lookups) read them here.

// SecretUse is a secret argument of the list a document's variable is
// passed to: the argument (a whole object holding secret fields
// included) and the command of the root field it belongs to.
type SecretUse struct {
	Arg *Arg
	Cmd *Command
	// Fields are the secret fields of a whole input object, which its
	// JSON must not hold.
	Fields []*Arg
}

// DocumentSecrets are the secrets of one document.
type DocumentSecrets struct {
	// Vars are the variables passed to secret arguments, by name.
	Vars map[string][]SecretUse
	// Literals are the values written in a secret argument's place, in
	// the arguments and in the variables' defaults.
	Literals []SecretLiteral
}

// SecretLiteral is one value written in a secret argument's place.
type SecretLiteral struct {
	Use SecretUse
	// Raw is the value's text; At is its token's position in the document.
	Raw string
	At  int
}

// SecretsIn finds, in each operation of q, what is passed to a root
// field's argument that the list's command for that field marks secret:
// as the argument, as a field of an input-object literal at any depth or
// an item of a list, or as a whole input object with secret fields. Root
// fields selected through fragments count, and so does a variable's
// default. A null holds no secret.
func SecretsIn(list *List, q *ast.QueryDocument) DocumentSecrets {
	out := DocumentSecrets{Vars: map[string][]SecretUse{}}
	if q == nil {
		return out
	}
	for _, op := range q.Operations {
		for _, f := range rootFields(q, op.SelectionSet, map[string]bool{}) {
			for _, c := range commandsOfField(list, f.Name, string(op.Operation)) {
				for _, a := range f.Arguments {
					out.addSecrets(c, op, a.Value, a.Name, nil)
				}
			}
		}
	}
	return out
}

// addSecrets adds the secrets of v, the value at path (input.token for
// {token: ...}) of an argument of c. in is the secret argument v is a part
// of already, or nil.
func (d *DocumentSecrets) addSecrets(c *Command, op *ast.OperationDefinition, v *ast.Value, path string, in *SecretUse) {
	if v == nil {
		return
	}
	u := SecretUse{Cmd: c}
	for _, arg := range c.Args {
		switch {
		case arg.Name == path && arg.Secret:
			u.Arg = arg
		case arg.Secret && strings.HasPrefix(arg.Name, path+"."):
			u.Fields = append(u.Fields, &Arg{Name: arg.Name, Field: strings.TrimPrefix(arg.Name, path+"."), Secret: true})
		}
	}
	if in == nil && u.Arg != nil {
		in = &u
	}
	switch v.Kind {
	case ast.Variable:
		if in != nil {
			u = *in
		}
		if u.Arg != nil || len(u.Fields) > 0 {
			d.Vars[v.Raw] = append(d.Vars[v.Raw], u)
		}
		if vd := op.VariableDefinitions.ForName(v.Raw); vd != nil {
			d.addSecrets(c, op, vd.DefaultValue, path, in)
		}
	case ast.ObjectValue:
		for _, ch := range v.Children {
			d.addSecrets(c, op, ch.Value, path+"."+ch.Name, in)
		}
	case ast.ListValue:
		for _, ch := range v.Children {
			d.addSecrets(c, op, ch.Value, path, in)
		}
	case ast.NullValue:
	default:
		if in != nil && v.Position != nil {
			d.Literals = append(d.Literals, SecretLiteral{Use: *in, Raw: v.Raw, At: v.Position.Start})
		}
	}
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
func commandsOfField(list *List, field, kind string) []*Command {
	var out []*Command
	for _, c := range list.Commands {
		if c.Field == field && c.Document != "" && CommandKind(c) == kind {
			out = append(out, c)
		}
	}
	return out
}

// CommandKind is a command's operation kind. A custom entry that
// replaces a generated command keeps that command's document, so its kind
// comes from the document.
func CommandKind(c *Command) string {
	if c.Kind == KindQuery || c.Kind == KindMutation {
		return c.Kind
	}
	return DocumentKind(c.Document)
}

// DocumentKind is the operation kind of a GraphQL document: mutation when
// its first operation is one, else query (shorthand "{ ... }" included).
// Leading blanks and comments are skipped.
func DocumentKind(doc string) string {
	for {
		doc = strings.TrimLeft(doc, " \t\r\n,\ufeff")
		if !strings.HasPrefix(doc, "#") {
			break
		}
		_, doc, _ = strings.Cut(doc, "\n")
	}
	if rest, ok := strings.CutPrefix(doc, KindMutation); ok && (rest == "" || !isNameChar(rest[0])) {
		return KindMutation
	}
	return KindQuery
}

func isNameChar(b byte) bool {
	return b == '_' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9'
}
