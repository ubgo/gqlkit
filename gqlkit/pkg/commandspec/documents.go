package commandspec

import (
	"cmp"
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
		defs := make(map[string]*ast.VariableDefinition, len(op.VariableDefinitions))
		for _, vd := range op.VariableDefinitions {
			defs[vd.Variable] = vd
		}
		for _, f := range rootFields(q, op.SelectionSet, map[string]bool{}) {
			for _, c := range commandsOfField(list, f.Name, string(op.Operation)) {
				held := secretsOf(c)
				for _, a := range f.Arguments {
					out.addSecrets(held, defs, a.Value, a.Name, nil)
				}
			}
		}
	}
	return out
}

// commandSecrets are the secret arguments of a command: by name, and those
// that are fields of the object at a path.
type commandSecrets struct {
	*Command
	named map[string]*Arg
	under map[string][]*Arg
}

func secretsOf(c *Command) commandSecrets {
	s := commandSecrets{c, map[string]*Arg{}, map[string][]*Arg{}}
	for _, a := range c.Args {
		if !a.Secret {
			continue
		}
		s.named[a.Name] = a
		for path := a.Name; strings.Contains(path, "."); {
			path = path[:strings.LastIndex(path, ".")]
			s.under[path] = append(s.under[path], a)
		}
	}
	return s
}

// addSecrets adds the secrets of v, the value at path (input.token for
// {token: ...}) of an argument of c. in is the secret argument v is a part
// of already, or nil.
func (d *DocumentSecrets) addSecrets(c commandSecrets, defs map[string]*ast.VariableDefinition, v *ast.Value, path string, in *SecretUse) {
	if v == nil {
		return
	}
	u := SecretUse{Cmd: c.Command, Arg: c.named[path]}
	for _, arg := range c.under[path] {
		u.Fields = append(u.Fields, &Arg{Name: arg.Name, Field: strings.TrimPrefix(arg.Name, path+"."), Secret: true})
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
		if vd := defs[v.Raw]; vd != nil {
			d.addSecrets(c, defs, vd.DefaultValue, path, in)
		}
	case ast.ObjectValue:
		for _, ch := range v.Children {
			d.addSecrets(c, defs, ch.Value, path+"."+ch.Name, in)
		}
	case ast.ListValue:
		for _, ch := range v.Children {
			d.addSecrets(c, defs, ch.Value, path, in)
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
	for _, k := range operationKinds(doc) {
		if k != string(ast.Query) {
			return "it holds a " + k + ", and a lookup only reads (it is sent before the command asks for its confirmation): make it a query"
		}
	}
	return OperationsFault(doc)
}

// OperationsFault is why a document cannot be sent for how many operations
// it holds, "" when it can: a request names no operation (there is no
// operationName), so a server that follows the spec refuses one with two.
// Fragments beside the one operation are fine, and a document nobody can
// read is the server's to refuse.
func OperationsFault(doc string) string {
	ops, whole := operations(doc)
	if len(ops) < 2 || !whole {
		return ""
	}
	var names []string
	for _, op := range ops {
		names = append(names, cmp.Or(op.name, "one with no name"))
	}
	if more := len(names) - maxNamed; more > 0 {
		names = append(names[:maxNamed], fmt.Sprintf("%d more", more))
	}
	return fmt.Sprintf("it holds %d operations (%s), and a request names none: keep one", len(ops), strings.Join(names, ", "))
}

// maxNamed is how many of a document's operations a message names.
const maxNamed = 5

// operation is one operation of a document: its kind and its name, if any.
type operation struct{ kind, name string }

// operationKinds are the kinds of a document's operations, in order.
func operationKinds(doc string) []string {
	var out []string
	ops, _ := operations(doc)
	for _, op := range ops {
		out = append(out, op.kind)
	}
	return out
}

// operations are a document's operations, in order. One the parser does not
// read is read word by word; whole is false when that failed too.
func operations(doc string) (out []operation, whole bool) {
	if q, err := parser.ParseQuery(&ast.Source{Input: doc}); err == nil {
		for _, op := range q.Operations {
			out = append(out, operation{string(op.Operation), op.Name})
		}
		return out, true
	}
	lx := lexer.New(&ast.Source{Input: doc})
	depth, before := 0, lexer.Token{Kind: lexer.BraceR}
	for {
		tok, err := lx.ReadToken()
		if err != nil && mutationWord.MatchString(doc) {
			return append(out, operation{kind: string(ast.Mutation)}), false
		}
		if err != nil || tok.Kind == lexer.EOF {
			return out, err == nil
		}
		switch tok.Kind {
		case lexer.Comment, lexer.String, lexer.BlockString:
			continue // a description starts no operation and ends none
		case lexer.BraceL, lexer.ParenL, lexer.BracketL:
			if depth == 0 && tok.Kind == lexer.BraceL && before.Kind == lexer.BraceR {
				out = append(out, operation{kind: string(ast.Query)}) // the shorthand
			}
			depth++
		case lexer.BraceR, lexer.ParenR, lexer.BracketR:
			depth = max(depth-1, 0)
		case lexer.Name:
			if depth == 0 {
				out = nextName(out, before, tok.Value)
			}
		}
		before = tok
	}
}

// nextName adds to a document's operations a name outside every bracket: one
// that starts an operation, or the name of the last one.
func nextName(out []operation, before lexer.Token, word string) []operation {
	kinds := []string{"query", "mutation", "subscription"}
	switch opened := before.Kind == lexer.Name && slices.Contains(kinds, before.Value); {
	case opened && len(out) > 0:
		out[len(out)-1].name = word
	case opened, before.Kind == lexer.At, before.Kind == lexer.Name && (before.Value == "fragment" || before.Value == "on"):
	case slices.Contains(kinds, word):
		out = append(out, operation{kind: word})
	}
	return out
}

// mutationWord finds a change in a document that cannot be read to its end.
var mutationWord = regexp.MustCompile(`\bmutation\b`)

func isNameChar(b byte) bool {
	return b == '_' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9'
}
