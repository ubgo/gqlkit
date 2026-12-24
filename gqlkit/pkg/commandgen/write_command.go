package commandgen

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

// command writes everything of one command: its request and its function.
func (p *plan) command(f *goFile, c *commandspec.Command) {
	if added(c) {
		p.added(f, c)
		return
	}
	p.operation(f, c)
	p.function(f, c)
}

// maxOnOneLine is where a list of texts gets a line for each.
const maxOnOneLine = 60

// operation writes the request.
func (p *plan) operation(f *goFile, c *commandspec.Command) {
	g := p.g
	kind := "commands.KindQuery"
	if c.Kind == commandspec.KindMutation {
		kind = "commands.KindMutation"
	}
	f.p("// %s is the request of `%s`.", p.ops[c], p.typed(c))
	f.p("var %s = &commands.Operation[%s, %s]{", p.ops[c], p.vars[c].name, p.results[c])
	f.use(p.results[c])
	f.p("Command: %q, Field: %q, Kind: %s,", c.Name, c.Field, kind)
	f.p("Document: %q,", c.Document)
	if c.Selection != "" {
		at := ""
		if c.Paging != nil && c.Paging.Items != "" {
			at = fmt.Sprintf(" SelectAt: %q,", c.Paging.Items)
		}
		f.p("Selection: %q,%s", c.Selection, at)
	}
	if p.nullable(c) {
		f.p("Nullable: true,")
	}
	if p.nullAnswer(c) {
		f.p("NullAnswer: true,")
	}
	if paths := g.unprinted(c); len(paths) > 0 {
		f.p("Unprinted: []string{%s},", quotedList(paths))
	}
	if samples, anyJSON := g.samples(c); len(samples) > 0 {
		for i := range samples {
			samples[i] = quotedText(samples[i])
		}
		one, end := strings.Join(samples, ", "), ""
		if len(one) > maxOnOneLine {
			one, end = "\n"+strings.Join(samples, ",\n"), ",\n"
		}
		f.p("Samples: []string{%s%s},", one, end)
		if anyJSON {
			f.p("AnyJSON: true,")
		}
	}
	secretFields(f, g.secretPaths(g.rootOf(c)))
	var shows []string
	if c.Secrets == commandspec.SecretsShow {
		shows = append(shows, "ShowSecrets: true")
	}
	if c.Sensitive {
		shows = append(shows, "Sensitive: true")
	}
	if len(shows) > 0 {
		f.p("%s,", strings.Join(shows, ", "))
	}
	f.p("}\n")
}

// secretFields writes the secret fields of an operation's answer.
func secretFields(f *goFile, secrets []secretPath) {
	if len(secrets) == 0 {
		return
	}
	f.p("Secrets: []commands.SecretField{")
	for _, s := range secrets {
		when := ""
		if s.when != "" {
			when = fmt.Sprintf(", When: %q", s.when)
		}
		f.p("{Path: %q%s},", s.path, when)
	}
	f.p("},")
}

// documentsFile writes the documents of the app's own.
func (p *plan) documentsFile() *goFile {
	f := newGoFile(p.m.Package)
	for _, d := range p.g.documents {
		kind := "commands.KindQuery"
		if d.op.Operation == ast.Mutation {
			kind = "commands.KindMutation"
		}
		f.p("// %sOp is a document of the app's own.", d.name)
		f.p("var %sOp = &commands.Operation[%s, %s]{", d.name, d.vars, d.result)
		f.p("Command: %q, Kind: %s,\nDocument: %q,", d.name, kind, d.text)
		var secrets []secretPath
		for _, s := range d.op.SelectionSet {
			root, _ := s.(*ast.Field) // a fragment on the root is as rare as it is odd
			if root == nil {
				continue
			}
			for _, x := range p.g.secretPaths(root) {
				secrets = append(secrets, secretPath{strings.TrimSuffix(root.Alias+"."+x.path, "."), x.when})
			}
		}
		secretFields(f, secrets)
		f.p("}\n")
	}
	return f
}

// cobraCommand writes the cobra command itself.
func (p *plan) cobraCommand(f *goFile, c *commandspec.Command, use, args string) {
	first := fmt.Sprintf("Use: %q, Short: %q, Args: %s", use, c.Summary, args)
	var more []string
	if len(c.Aliases) > 0 {
		more = append(more, "Aliases: "+stringSlice(c.Aliases))
	}
	if doc := strings.TrimSpace(c.Doc); commandspec.LineText(doc) != commandspec.LineText(c.Summary) && doc != "" {
		more = append(more, "Long: "+strconv.Quote(doc))
	}
	if len(c.Examples) > 0 {
		more = append(more, "Example: "+strconv.Quote("  "+strings.ReplaceAll(strings.Join(c.Examples, "\n"), "\n", "\n  ")))
	}
	if c.Hidden {
		more = append(more, "Hidden: true")
	}
	if len(more) == 0 {
		f.p("cmd := &cobra.Command{%s}", first)
		return
	}
	f.p("cmd := &cobra.Command{\n%s,", first)
	for _, m := range more {
		f.p("%s,", m)
	}
	f.p("}")
}

// output writes the output flags and formats of a command.
func (p *plan) output(f *goFile, c *commandspec.Command, assign string) {
	g, o := p.g, outputOf(c)
	f.p("%sapp.Output(cmd, commands.OutputSpec{", assign)
	var gives []string
	if g.takesSelect(c) {
		gives = append(gives, "Select: true")
	}
	if g.masks(c) {
		gives = append(gives, "Secrets: true")
	}
	if len(gives) > 0 {
		f.p("%s,", strings.Join(gives, ", "))
	}
	var formats []string
	long := false
	for _, name := range g.formatsOf(c) {
		text := p.format(c, name, o.Define[name])
		long = long || strings.Contains(text, "(")
		formats = append(formats, text)
	}
	if long {
		f.p("Formats: []commands.Format{\n%s,\n},", strings.Join(formats, ",\n"))
	} else {
		f.p("Formats: []commands.Format{%s},", strings.Join(formats, ", "))
	}
	var rest []string
	add := func(name, v string) {
		if v != "" {
			rest = append(rest, fmt.Sprintf("%s: %q", name, v))
		}
	}
	add("Rows", rowsPath(c, g.itemsPath(c)))
	add("Default", g.defaultFormat(c))
	if g.tableOnTerminal(c) && g.defaultFormat(c) == "" {
		add("Terminal", commandspec.FormatTable)
	}
	add("FormatFlag", withShort(o.FormatFlag, o.FormatShort))
	if len(rest) > 0 {
		f.p("%s,", strings.Join(rest, ", "))
	}
	without := slices.Clone(c.NoFlags)
	if g.hasTable(c) && !g.hasHeaders(c) && !slices.Contains(without, commandspec.FlagNoHeaders) {
		without = append(without, commandspec.FlagNoHeaders)
	}
	if len(without) > 0 {
		var keys []string
		for _, key := range without {
			keys = append(keys, flagConst(key))
		}
		f.p("Without: []string{%s},", strings.Join(keys, ", "))
	}
	f.p("})")
}

// withShort is a flag as the library takes it: "environment,e".
func withShort(name, short string) string {
	if short == "" {
		return name
	}
	return name + "," + short
}

// format writes one format; def is nil for a builtin one.
func (p *plan) format(c *commandspec.Command, name string, def *commandspec.Format) string {
	if def == nil {
		switch name {
		case commandspec.FormatJSON:
			return "commands.JSON"
		case commandspec.FormatYAML:
			return "commands.YAML"
		}
		cols := p.g.columnsOf(c)
		if len(cols) == 0 {
			return "commands.Table()"
		}
		var b strings.Builder
		b.WriteString("commands.Table(\n")
		for _, col := range cols {
			if col.Code == "" {
				fmt.Fprintf(&b, "commands.Col(%q, %q),\n", col.Title, col.Path)
			} else {
				fmt.Fprintf(&b, "commands.ColFunc(%q, code.%s),\n", col.Title, col.Code)
			}
		}
		return b.String() + ")"
	}
	switch def.Kind {
	case commandspec.FormatTemplate:
		return fmt.Sprintf("commands.Template(%q, %q)", name, def.Text)
	case commandspec.FormatKeyValue:
		return fmt.Sprintf("commands.KeyValue(%q, commands.%s, %q, %q)", name, keyValueStyles[def.Style], def.Key, def.Value)
	}
	return fmt.Sprintf("commands.GoFormat(%q, code.%s)", name, def.Code)
}

// keyValueStyles are the library's names of the styles.
var keyValueStyles = map[string]string{
	commandspec.KVDotenv: "Dotenv", commandspec.KVPlain: "Plain", commandspec.KVJSON: "JSONObject",
	commandspec.KVYAML: "YAMLObject", commandspec.KVShell: "Shell",
}
