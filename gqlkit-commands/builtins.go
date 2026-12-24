package commands

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/gqlerror"
	"github.com/vektah/gqlparser/v2/parser"
)

// describeCommand prints what the generator wrote about the commands.
func (a *App) describeCommand() *cobra.Command {
	var llms, compact bool
	cmd := &cobra.Command{
		Use: "describe [COMMAND]", Short: "Describe the commands for programs and agents",
		Args: AnyWords(),
	}
	cmd.Flags().BoolVar(&compact, "json", false, "compact JSON")
	if a.set.Llms != nil {
		cmd.Flags().BoolVar(&llms, "llms", false, "the llms.txt page")
	}
	cmd.RunE = func(_ *cobra.Command, words []string) error {
		if llms {
			if compact || len(words) > 0 {
				return usage("--llms prints one whole page; it takes no COMMAND and no --json")
			}
			_, err := a.run.out.Write(a.set.Llms)
			return err
		}
		v, err := a.described(words)
		if err != nil {
			return err
		}
		return JSON.f.Write(a.run.out, v, output.Options{Pretty: a.terminal().Out && !compact})
	}
	return cmd
}

// described is the whole description, or with the words of a command or a group
// only the commands under that name. The generator cannot know the flags of the
// app's root, so they are added here.
func (a *App) described(words []string) (any, error) {
	v, err := output.Decode(a.set.Describe)
	all, ok := v.(*output.Object)
	if err != nil || !ok {
		return nil, internal("the description of the commands is no JSON")
	}
	if a.opts.Version != "" {
		all.Set("version", a.opts.Version)
	}
	var own []any
	a.root.PersistentFlags().VisitAll(func(f *pflag.Flag) {
		if f.Hidden {
			return
		}
		flag := &output.Object{}
		flag.Set("flag", f.Name)
		if f.Shorthand != "" {
			flag.Set("short", f.Shorthand)
		}
		flag.Set("kind", f.Value.Type())
		flag.Set("doc", f.Usage)
		own = append(own, flag)
	})
	if own != nil {
		all.Set("appFlags", own)
	}
	if len(words) == 0 {
		return all, nil
	}
	cmd, rest, err := a.root.Find(words)
	if err != nil || len(rest) > 0 {
		return nil, unknownCommand(cmd, append(rest, words...)[0])
	}
	name := a.nameOf(cmd)
	list, _ := all.Values["commands"].([]any)
	list = slices.DeleteFunc(list, func(c any) bool {
		one, _ := c.(*output.Object)
		is, _ := one.Values["name"].(string)
		return is != name && !strings.HasPrefix(is, name+" ")
	})
	if len(list) == 0 {
		return nil, usage("%s is not one of the described commands; see its --help", name)
	}
	all.Set("commands", list)
	return all, nil
}

// apiCommand is `api graphql`, which sends any document.
func (a *App) apiCommand() *cobra.Command {
	api := a.Group("api", "Call the API directly")
	cmd := &cobra.Command{
		Use: "graphql", Short: "Send a GraphQL document; prints the data object",
		Long: "Sends any document through the app's sign-in and error mapping. It asks nothing: a mutation runs unconfirmed.",
		Args: Words(0),
	}
	var query, file, secret ownFlag
	var vars []string
	query.name, file.name, secret.name = "query", "file", "var-stdin"
	addOwn(cmd, &query, query.name, "", "the document")
	addOwn(cmd, &file, file.name, "", "a file with the document, or - for stdin")
	cmd.Flags().StringArrayVar(&vars, "var", nil, "NAME=VALUE: text for a String or ID variable, else JSON when it is some (repeat it)")
	addOwn(cmd, &secret, secret.name, "", "the NAME of a variable whose value is read from stdin")
	// The app may have named one of the runner's flags as one of these.
	for key := range ownDocs {
		if name, short := a.nameOn(cmd, key); name != "" && cmd.Flags().Lookup(name) != nil {
			a.Rename(cmd, key, commandspec.ClashPrefix+name+","+short)
		}
	}
	a.Output(cmd, OutputSpec{Secrets: len(a.set.Secrets) > 0, Formats: []Format{JSON, Table(), YAML}})
	a.DryRun(cmd)
	a.Run(cmd, func(c *Ctx, _ []string) error {
		if file.text == "-" && secret.given {
			return usage("--file and --var-stdin both read stdin; give the document another way")
		}
		doc, err := c.rawDocument(query, file)
		if err != nil {
			return err
		}
		q, err := parser.ParseQuery(&ast.Source{Input: doc})
		if err != nil {
			return usage("the document cannot be read: %s", documentFault(err, file.given))
		}
		if len(q.Operations) != 1 {
			return usage("the document holds %d operations, and a request is one", len(q.Operations))
		}
		in := &rawInput{c: c, op: q.Operations[0], doc: q, vars: map[string]any{}}
		if err := in.read(vars, secret, query.given); err != nil {
			return err
		}
		raw, err := output.Marshal(in.vars)
		if err != nil {
			return internal("the variables are no JSON: %v", err)
		}
		return c.sendRaw(Request{Command: a.nameOf(cmd), Kind: string(in.op.Operation), Document: doc, Variables: raw})
	})
	api.AddCommand(cmd)
	return api
}

// documentFault is why a document does not parse. One from a file or stdin may
// hold a secret, which the parser's message would quote: then it is the place
// alone.
func documentFault(err error, hidden bool) string {
	var at *gqlerror.Error
	if !hidden {
		return err.Error()
	}
	if errors.As(err, &at) && len(at.Locations) > 0 {
		return fmt.Sprintf("a mistake at line %d, column %d", at.Locations[0].Line, at.Locations[0].Column)
	}
	return "it is no GraphQL"
}

func (c *Ctx) rawDocument(query, file ownFlag) (string, error) {
	switch {
	case query.given == file.given:
		return "", usage("give the document with --query or with --file")
	case query.given:
		return query.text, nil
	}
	doc, err := c.run.readFile(file.text)
	if err != nil {
		return "", c.run.inputError("--file", err)
	}
	return doc, nil
}

func (c *Ctx) sendRaw(req Request) error {
	if err := c.ready(); err != nil {
		return err
	}
	if c.DryRun() {
		return c.run.printRequest(req)
	}
	fields, err := c.app.set.secretsOf(req.Document)
	if err != nil {
		return usage("the document cannot be read: %v", err)
	}
	resp, err := c.send(req)
	if err != nil {
		return err
	}
	a, err := c.answerOf(&operation{}, resp, fields)
	if err != nil {
		return err
	}
	if err := c.printAnswer(a.v, fields, false); err != nil {
		return err
	}
	if a.partial != nil {
		return a.partial
	}
	return nil
}

// rawInput are the variables of `api graphql`.
type rawInput struct {
	c    *Ctx
	doc  *ast.QueryDocument
	op   *ast.OperationDefinition
	vars map[string]any
}

// read takes the variables, and refuses a secret in the command line: others
// see it, and the shell keeps it.
func (in *rawInput) read(given []string, secret ownFlag, inline bool) error {
	secretVars, literals := in.secretPlaces()
	if len(literals) > 0 && inline {
		return usage("the document has a secret written in it; pass it as a variable with --var-stdin, or the document with --file")
	}
	in.c.run.secrets.add(literals...)
	for _, v := range given {
		name, text, ok := strings.Cut(v, "=")
		if !ok {
			return usage("--var takes NAME=VALUE")
		}
		x, err := in.value(name, text)
		if err != nil {
			return err
		}
		if secretVars[name] || in.holdsSecret(x) {
			return usage("--var %s holds a secret; pass it with --var-stdin %s", name, name)
		}
		in.vars[name] = x
	}
	if !secret.given {
		return nil
	}
	text, err := in.c.run.stdinSecret("--" + secret.name)
	if err != nil {
		return err
	}
	v, err := in.value(secret.text, output.Text(text.sent()))
	if err != nil {
		return err
	}
	// It may be an object: what is in it is hidden too, each text by itself.
	in.c.run.secrets.add(textsAt(output.Plain(v), "")...)
	in.vars[secret.text] = v
	return nil
}

// value is a variable's text by its type in the document.
func (in *rawInput) value(name, text string) (any, error) {
	def := in.op.VariableDefinitions.ForName(name)
	switch _, twice := in.vars[name]; {
	case def == nil:
		return nil, usage("the document has no variable $%s", name)
	case twice:
		return nil, usage("the variable %s is given twice", name)
	case def.Type.NamedType == "String" || def.Type.NamedType == "ID":
		return text, nil
	}
	if read := rawReaders[def.Type.NamedType]; read != nil && text != "null" {
		v, err := read(text)
		if err != nil {
			return nil, usage("--var %s %v", name, err)
		}
		return v, nil
	}
	v, err := output.Decode([]byte(text))
	if err != nil && strings.ContainsAny(strings.TrimSpace(text)[:min(1, len(strings.TrimSpace(text)))], `{["`) {
		// Meant as JSON. As a text a scalar that takes any JSON would store it.
		return nil, usage("--var %s is not JSON: %v", name, err)
	}
	if err != nil {
		return text, nil
	}
	return v, nil
}

// rawReaders read a variable of GraphQL's own scalars as a flag of a command
// reads it.
var rawReaders = map[string]func(text string) (any, error){
	"Int":     func(text string) (any, error) { n, err := readInt(text); return json.Number(strconv.Itoa(n)), err },
	"Float":   func(text string) (any, error) { return readFloat(text) },
	"Boolean": func(text string) (any, error) { return readBool(text) },
}

// secretPlaces are the variables that fill a secret argument or input field, and
// the texts written in such a place.
func (in *rawInput) secretPlaces() (vars map[string]bool, literals []string) {
	vars = map[string]bool{}
	var walk func(v *ast.Value, secret bool)
	walk = func(v *ast.Value, secret bool) {
		if v == nil {
			return
		}
		switch {
		case v.Kind == ast.Variable:
			vars[v.Raw] = vars[v.Raw] || secret
			if def := in.op.VariableDefinitions.ForName(v.Raw); def != nil {
				walk(def.DefaultValue, secret)
			}
		case v.Kind == ast.ObjectValue || v.Kind == ast.ListValue:
			for _, child := range v.Children {
				walk(child.Value, secret || in.isSecret(child.Name))
			}
		case secret && v.Kind != ast.NullValue:
			literals = append(literals, v.Raw)
		}
	}
	var fields func(set ast.SelectionSet, depth int)
	fields = func(set ast.SelectionSet, depth int) {
		for _, f := range fieldsOf(in.doc, set, nil) {
			for _, arg := range f.Arguments {
				walk(arg.Value, in.isSecret(arg.Name))
			}
			if depth < maxDepth {
				fields(f.SelectionSet, depth+1)
			}
		}
	}
	fields(in.op.SelectionSet, 0)
	return vars, literals
}

func (in *rawInput) isSecret(name string) bool {
	return slices.Contains(in.c.app.set.SecretInputs, name)
}

// holdsSecret is whether a JSON value has a field with a secret input's name.
func (in *rawInput) holdsSecret(v any) bool {
	switch t := v.(type) {
	case []any:
		return slices.ContainsFunc(t, in.holdsSecret)
	case *output.Object:
		return slices.ContainsFunc(t.Keys, func(k string) bool { return in.isSecret(k) || in.holdsSecret(t.Values[k]) })
	}
	return false
}
