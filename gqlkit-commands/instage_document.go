package commands

import (
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
)

// The input stage's view of the secrets a document written by hand holds
// (see instage.go for the contract): the variables it passes to a secret
// argument, and the secrets written into its text.

// docSecrets are the secrets of one document.
type docSecrets struct {
	// vars are the variables passed to secret arguments.
	vars secretVars
	// literals are the values written in a secret argument's place, in
	// the arguments and in the variables' defaults.
	literals []docLiteral
}

// docLiteral is one value written in a secret argument's place.
type docLiteral struct {
	use secretUse
	// raw is the value's text; at is its token's position in the document.
	raw string
	at  int
}

// secretsIn finds, in each operation of q, what is passed to a root
// field's argument that the list's command for that field marks secret:
// as the argument, as a field of an input-object literal at any depth or
// an item of a list, or as a whole input object with secret fields. Root
// fields selected through fragments count, and so does a variable's
// default. A null holds no secret.
func secretsIn(list *commandspec.List, q *ast.QueryDocument) docSecrets {
	out := docSecrets{vars: secretVars{}}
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
func (d *docSecrets) addSecrets(c *commandspec.Command, op *ast.OperationDefinition, v *ast.Value, path string, in *secretUse) {
	if v == nil {
		return
	}
	u := secretUse{cmd: c}
	for _, arg := range c.Args {
		switch {
		case arg.Name == path && arg.Secret:
			u.arg = arg
		case arg.Secret && strings.HasPrefix(arg.Name, path+"."):
			u.fields = append(u.fields, &commandspec.Arg{Name: arg.Name, Field: strings.TrimPrefix(arg.Name, path+"."), Secret: true})
		}
	}
	if in == nil && u.arg != nil {
		in = &u
	}
	switch v.Kind {
	case ast.Variable:
		if in != nil {
			u = *in
		}
		if u.arg != nil || len(u.fields) > 0 {
			d.vars[v.Raw] = append(d.vars[v.Raw], u)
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
			d.literals = append(d.literals, docLiteral{use: *in, raw: v.Raw, at: v.Position.Start})
		}
	}
}

// admitTypedDocument refuses a document given on the command line (--query)
// that holds a secret argument's value: argv is visible to other users and
// shell history, as for --var.
func (inv *invocation) admitTypedDocument(doc string) error {
	q, _ := parser.ParseQuery(&ast.Source{Input: doc}) // nil: the server says what is wrong
	for _, l := range secretsIn(inv.list, q).literals {
		return usage("--%s holds the secret %s of %s on the command line; make it a variable and pass that with --%s NAME, or give the document with --%s", specText(commandspec.APIFlagQuery), specText(l.use.arg.Name), specText(l.use.cmd.Field), specText(commandspec.APIFlagVarStdin), specText(commandspec.APIFlagFile))
	}
	return nil
}
