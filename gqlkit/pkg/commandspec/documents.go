package commandspec

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/lexer"
	"github.com/vektah/gqlparser/v2/parser"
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

// CommandKind is the operation kind of what a command sends: that of its
// document, which a hook may have written, else its Kind.
func CommandKind(c *Command) string {
	if c.Document == "" && c.Kind != KindCustom {
		return c.Kind
	}
	return DocumentKind(c.Document)
}

// DocumentKind is what sending a GraphQL document may do: KindMutation when
// any operation in it is one, wherever it stands (a request names no
// operation, and a caller that repeats a query must never repeat a change),
// else KindQuery. A document this parser does not read is read word by word:
// a newer server may run it.
func DocumentKind(doc string) string {
	if slices.Contains(operationKinds(doc), string(ast.Mutation)) {
		return KindMutation
	}
	return KindQuery
}

// LookupFault is why a document cannot be a lookup (a value's Fallback, a
// list lookup's Query, commands.Query), "" when it can. A lookup runs before
// the confirmation, in a command that may only read, so it must be one query.
func LookupFault(doc string) string {
	kinds := operationKinds(doc)
	for _, k := range kinds {
		if k != string(ast.Query) {
			return "it holds a " + k + ", and a lookup only reads (it is sent before the command asks for its confirmation): make it a query"
		}
	}
	if len(kinds) > 1 {
		return fmt.Sprintf("it holds %d operations, and a request names none: keep one", len(kinds))
	}
	return ""
}

// operationKinds are the kinds of a document's operations, in order.
func operationKinds(doc string) []string {
	var out []string
	if q, err := parser.ParseQuery(&ast.Source{Input: doc}); err == nil {
		for _, op := range q.Operations {
			out = append(out, string(op.Operation))
		}
		return out
	}
	lx := lexer.New(&ast.Source{Input: doc})
	depth, before := 0, lexer.Token{Kind: lexer.BraceR}
	for {
		tok, err := lx.ReadToken()
		if err != nil && mutationWord.MatchString(doc) {
			return append(out, string(ast.Mutation))
		}
		if err != nil || tok.Kind == lexer.EOF {
			return out
		}
		switch tok.Kind {
		case lexer.Comment, lexer.String, lexer.BlockString:
			continue // a description starts no operation and ends none
		case lexer.BraceL, lexer.ParenL, lexer.BracketL:
			if depth == 0 && tok.Kind == lexer.BraceL && before.Kind == lexer.BraceR {
				out = append(out, string(ast.Query)) // the shorthand
			}
			depth++
		case lexer.BraceR, lexer.ParenR, lexer.BracketR:
			depth = max(depth-1, 0)
		case lexer.Name:
			named := before.Kind == lexer.At || before.Kind == lexer.Name && slices.Contains([]string{"query", "mutation", "subscription", "fragment", "on"}, before.Value)
			if depth == 0 && !named && slices.Contains([]string{"query", "mutation", "subscription"}, tok.Value) {
				out = append(out, tok.Value)
			}
		}
		before = tok
	}
}

// mutationWord finds a change in a document that cannot be read to its end.
var mutationWord = regexp.MustCompile(`\bmutation\b`)

func isNameChar(b byte) bool {
	return b == '_' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9'
}
