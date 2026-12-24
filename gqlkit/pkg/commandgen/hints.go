package commandgen

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
)

// hintFunc adds one hint of a kind about a command.
type hintFunc func(c *commandspec.Command, kind, text string)

// hintShape hints at an answer that looks paged, or at a connection whose
// items a table could show.
func (g *generator) hintShape(op *Operation, c *commandspec.Command, sh shape, hint hintFunc) {
	switch {
	case c.Paging == nil && op.Paging != "":
		// A hook may have dropped an argument the style needs, or filled
		// one: then the app says where the pages are, and no hint is due.
		if found := g.shapeOf(op.Paging, c, op.Field, g.schema.Types[op.Field.Type.Name()]); found != nil && !fillsPaging(c, found.paging) {
			hint(c, HintPaging, fmt.Sprintf("%s looks like %s paging; %s", op.Name, op.Paging, g.pageHint(op, c, *found)))
		}
	case c.Paging == nil && sh.itemType != nil && g.isConnection(sh.itemType) && (c.Output == nil || c.Output.From == ""):
		from, _ := g.connectionItems(sh.itemType)
		text := op.Name + " returns a connection; table its items in a hook: "
		if line, ok := g.rowsLine(c, from); ok {
			hint(c, HintTable, text+line)
		}
	}
}

// fillsPaging reports whether the app fills an argument that paging p would
// use.
func fillsPaging(c *commandspec.Command, p *commandspec.PagingSpec) bool {
	return slices.ContainsFunc(pagingArgs(p), func(part pagingPart) bool {
		a := c.Arg(part.text)
		return a != nil && a.Source != nil
	})
}

// pageHint is the line of a hook that pages a command whose answer has the
// shape found, or what the hook must name. The style alone is enough where
// the answer has one list, and no Relay edges, whose items are the nodes.
// Else the items are what the command's Output.From already reads.
func (g *generator) pageHint(op *Operation, c *commandspec.Command, found shape) string {
	if severalArgs(found.args) != "" {
		return g.argsToName(op, c, found)
	}
	style := commandspec.PagingSpec{Style: op.Paging}
	var specs []commandspec.PagingSpec
	nodes, _ := g.connectionItems(g.schema.Types[op.Field.Type.Name()])
	if op.Paging == commandspec.PagingRelay || op.Field.Type.Elem != nil {
		nodes = ""
	}
	if nodes != "" {
		specs = append(specs, namedParts(*found.paging, nodes))
	}
	if c.Output != nil && c.Output.From != "" {
		specs = append(specs, namedParts(*found.paging, c.Output.From))
	}
	// Of several lists, the likeliest, said to be a guess.
	guess, among := "", strings.Join(found.lists, ", ")
	if len(found.lists) > 1 && len(specs) == 0 {
		if guess = g.likelyItems(op.Field, found.lists); guess != "" {
			specs = append(specs, namedParts(*found.paging, guess))
		}
	}
	if len(found.lists) < 2 {
		at := len(specs)
		if nodes == "" {
			at = 0
		}
		specs = slices.Insert(specs, at, style)
	}
	why := ""
	for _, spec := range specs {
		no := g.refusesPage(op, c, spec)
		if no == "" {
			said := ""
			if guess != "" {
				said = fmt.Sprintf("its answer has more than one list (%s), and %s looks like the items; if it is, ", among, guess)
			}
			return said + fmt.Sprintf("page it in a hook: m.Page(%s, commandspec.PagingSpec{%s})", g.hookField(op), specText(spec))
		}
		why = cmp.Or(why, no)
	}
	if len(found.lists) > 1 {
		return fmt.Sprintf("its answer has more than one list, so the style alone cannot page it; in a hook, page it with %s and Items, the one of %s that holds the items", partsText(namedParts(*found.paging, "")), among)
	}
	return "a hook cannot page it as it is: " + strings.TrimPrefix(why, "command "+c.Name+": ")
}

// specText is a paging spec as the fields of its Go literal.
func specText(p commandspec.PagingSpec) string {
	return fmt.Sprintf("Style: %q", p.Style) + map[bool]string{true: ", " + partsText(p)}[p.NamesParts()]
}

// partsText is the parts a paging spec names, as Go fields.
func partsText(p commandspec.PagingSpec) string {
	var out []string
	for _, f := range [][2]string{{"Limit", p.Limit}, {"Cursor", p.Cursor}, {"Offset", p.Offset}, {"Next", p.Next}, {"HasNext", p.HasNext}, {"Items", p.Items}} {
		if f[1] != "" {
			out = append(out, fmt.Sprintf("%s: %q", f[0], f[1]))
		}
	}
	return strings.Join(out, ", ")
}

// refusesPage says why generation would refuse a command paged so, "" when
// it would not.
func (g *generator) refusesPage(op *Operation, c *commandspec.Command, spec commandspec.PagingSpec) string {
	var errs []error
	why := g.refuses(c, func(x *commandspec.Command) {
		g.ops[x], g.selects[x], g.columns[x] = op, g.selects[c], g.columns[c]
		if err := (&Model{List: g.list, g: g}).Page(x, spec); err != nil {
			errs = []error{err}
			return
		}
		// The other checks read the new document; the last one stays loaded.
		q, bad := gqlparser.LoadQueryWithRules(g.schema, x.Document, nil)
		if len(bad) > 0 {
			errs = []error{errors.New(bad[0].Message)}
			return
		}
		g.docs[x.Document] = q
		errs = g.pagingFits(x)
	})
	for _, err := range errs {
		if note := (softError{}); err != nil && !errors.As(err, &note) {
			return err.Error()
		}
	}
	return why
}

// hookField is how a hook names the command of an operation: m.Field, or
// m.Query and m.Mutation where both have a field of the name.
func (g *generator) hookField(op *Operation) string {
	helper := "Field"
	if q, m := g.schema.Query, g.schema.Mutation; q != nil && m != nil && q.Fields.ForName(op.Name) != nil && m.Fields.ForName(op.Name) != nil {
		helper = "Query"
		if op.Kind == commandspec.KindMutation {
			helper = "Mutation"
		}
	}
	return fmt.Sprintf("m.%s(%q)", helper, op.Name)
}

// rowsLine is the line of a hook that makes a table's rows the items at
// from; ok is false where generation would refuse it.
func (g *generator) rowsLine(c *commandspec.Command, from string) (line string, ok bool) {
	line = fmt.Sprintf("c.Output = &commandspec.CommandOutput{From: %q}", from)
	if c.Output != nil {
		line = fmt.Sprintf("c.Output.From = %q", from)
	}
	return line, g.refuses(c, func(x *commandspec.Command) {
		if x.Output == nil {
			x.Output = &commandspec.CommandOutput{}
		}
		x.Output.From = from
	}) == ""
}

// columnsLine is the line of a hook that gives the rows of a command one
// column: the first plain field of an object in its selection, or a list of
// plain values. from is Output.From where the rows need one (itemRows).
// ok is false where there is none.
func (g *generator) columnsLine(c *commandspec.Command, from string) (line string, ok bool) {
	q, err := parser.ParseQuery(&ast.Source{Input: c.SelectionText()})
	if err != nil || len(q.Operations) == 0 {
		return "", false
	}
	var paths []string
	var walk func(prefix string, set ast.SelectionSet)
	walk = func(prefix string, set ast.SelectionSet) {
		for _, s := range set {
			if f, isField := s.(*ast.Field); isField {
				if len(f.SelectionSet) == 0 {
					paths = append(paths, prefix+"."+f.Alias)
				}
				walk(prefix+"."+f.Alias, f.SelectionSet)
			}
		}
	}
	walk("", q.Operations[0].SelectionSet)
	for _, path := range paths {
		columns := fmt.Sprintf("commandspec.Columns(%q)", path)
		switch {
		case c.Output == nil && from == "":
			line = "c.Output = &commandspec.CommandOutput{Columns: " + columns + "}"
		case c.Output == nil:
			line = fmt.Sprintf("c.Output = &commandspec.CommandOutput{From: %q, Columns: %s}", from, columns)
		case from == "":
			line = "c.Output.Columns = " + columns
		default:
			line = fmt.Sprintf("c.Output.From, c.Output.Columns = %q, %s", from, columns)
		}
		if g.refuses(c, func(x *commandspec.Command) {
			if x.Output == nil {
				x.Output = &commandspec.CommandOutput{}
			}
			x.Output.From, x.Output.Columns = from, commandspec.Columns(path)
		}) == "" {
			return line, true
		}
	}
	return "", false
}

// itemRows is the Output.From that makes every item of a list of lists a
// row, "" for any other answer: its rows are lists, which no column path
// reads. A list inside that may be null is passed over.
func itemRows(c *commandspec.Command, t *ast.Type) string {
	if c.Paging != nil || t.Elem == nil || t.Elem.Elem == nil {
		return ""
	}
	from := ".[]"
	for t = t.Elem; t.Elem != nil; t = t.Elem {
		if t.NonNull {
			from += "[]"
		} else {
			from += " | values | .[]"
		}
	}
	return "[" + from + "]"
}

// refuses says why generation would refuse a command a hook set further
// with set, "" when it would not: a hint names a line only when the line
// works. The command itself is not changed.
func (g *generator) refuses(c *commandspec.Command, set func(x *commandspec.Command)) string {
	pending := g.pending
	defer func() { g.pending = pending }()
	try := func(set func(x *commandspec.Command)) []string {
		l := *g.list
		l.Commands = commandspec.Clone(&commandspec.List{Commands: []*commandspec.Command{c}}).Commands
		x := l.Commands[0]
		set(x)
		g.secretObjects(x)
		for _, a := range x.Args {
			flagFromMapping(a)
		}
		var out []string
		for _, err := range slices.Concat([]error{commandspec.ValidateList(&l)}, g.argsFit(x), g.outputFits(x)) {
			if err != nil {
				out = append(out, strings.Split(err.Error(), "\n")...)
			}
		}
		return out
	}
	before := try(func(*commandspec.Command) {})
	for _, why := range try(set) {
		if !slices.Contains(before, why) {
			return why
		}
	}
	return ""
}

// hintRows hints at a command whose rows have no plain field to show in a
// table (every field it selects is an object or a list) and that no hook
// gave columns or a row path: the runner prints JSON on a terminal instead
// and refuses -o table. A single object whose every field is an object is
// not one: the runner tables it by key, a row per field. Nor are a union's
// or an interface's rows, nor a command a paging or connection hint is
// about.
func (g *generator) hintRows(op *Operation, c *commandspec.Command, hint hintFunc) {
	sh, ok := g.shapes[c]
	// A union's or an interface's rows have each type's fields; a paging
	// or connection hint already names what gives the rows.
	if !ok || sh.itemType == nil || sh.itemType.Kind != ast.Object || c.SelectPlaceholder == "" {
		return
	}
	if c.Paging == nil && (op.Paging != "" || g.isConnection(sh.itemType)) {
		return
	}
	if c.Paging != nil && sh.otherRows {
		return // the rows' type is not known here
	}
	if o := c.Output; o != nil && (len(o.Columns) > 0 || o.From != "") {
		return
	}
	table := false
	for _, name := range commandspec.FormatNames(g.list, c) {
		if f, ok := commandspec.FormatDef(g.list, c, name); ok && f.Kind == commandspec.FormatTable {
			table = true
		}
	}
	if !table || len(g.defaultColumns(sh, g.selects[c])) > 0 {
		return
	}
	rows := sh.list || c.Paging != nil
	if !rows {
		for _, f := range g.selectable(sh.itemType) {
			if f.Type.Elem != nil {
				rows = true
			}
		}
	}
	if rows {
		how := "give them columns (Output.Columns, a jq path each) or other rows (Output.From) in a hook"
		from, give := itemRows(c, op.Field.Type), "give them columns, a jq path each"
		if from != "" {
			give = "make every item a row, with columns, a jq path each"
		}
		if line, ok := g.columnsLine(c, from); ok {
			how = give + ", in a hook: " + line
		}
		hint(c, HintTable, op.Name+" answers rows with no plain field, so a terminal prints JSON and -o table is refused; "+how)
	}
}

// hintSecrets hints at arguments named like a secret. A paging token
// (nextToken, pageToken) is not one, and an argument with no flag or word
// (a field of an object that is secret itself) is on no command line.
func (g *generator) hintSecrets(c *commandspec.Command, hint hintFunc) {
	for _, a := range c.Args {
		if a.Secret || a.Source != nil || a.Kind != commandspec.ArgString || a.List || a.Flag == "" && a.Positional == 0 {
			continue
		}
		if looksSecret(a.Name) {
			hint(c, HintSecret, g.secretHint(c, a))
		}
	}
}

// secretHint is the hint at one argument that may be secret.
func (g *generator) secretHint(c *commandspec.Command, a *commandspec.Arg) string {
	return fmt.Sprintf("argument %s may be secret; %s", a.Name,
		g.secretLine(c, a, "read it only from stdin or a prompt in a hook: ", fmt.Sprintf("c.Arg(%q).Secret = true", a.Name)))
}

// secretLine is the line of a hook that marks argument a secret, after
// how, or what is in the way of it.
func (g *generator) secretLine(c *commandspec.Command, a *commandspec.Arg, how, line string) string {
	at := slices.Index(c.Args, a)
	why := g.refuses(c, func(x *commandspec.Command) { x.Args[at].Secret = true })
	if why == "" {
		return how + line
	}
	why = strings.TrimPrefix(why, "command "+c.Name+": ")
	return "a hook cannot mark it so as it is: " + strings.TrimPrefix(why, "argument "+a.Name+": ")
}

// looksSecret reports whether a name reads like a secret
// (commandspec.SecretName: apiKey, adminPassword, pin) and is not a
// paging token.
func looksSecret(name string) bool {
	words := commandspec.CamelWords(name)
	pageToken := len(words) > 1 && slices.Contains([]string{"next", "page", "continuation", "cursor"}, words[len(words)-2])
	return !pageToken && commandspec.SecretName(words)
}

// hintSecretInputs hints at a whole-object or JSON input argument whose
// fields look secret (named like HintSecretWords, or a value of a type so
// named) and have no flag of their own: its JSON flag would carry them on
// the command line. A field with its own flag has its own hint, and a
// secret one already keeps the object's JSON off the command line.
func (g *generator) hintSecretInputs(c *commandspec.Command, hint hintFunc) {
	for _, a := range c.Args {
		if a.Secret || a.Field != "" || a.Flag == "" || a.Kind != commandspec.ArgObject && a.Kind != commandspec.ArgJSON {
			continue
		}
		def := g.schema.Types[strings.Trim(a.Type, "[]!")]
		if def == nil || def.Kind != ast.InputObject {
			continue
		}
		var deep []commandspec.DeepField // those with no flag of their own
		for _, p := range g.secretLookingFields(def, "", commandspec.FieldFlagLevels(c, a), newInputWalk()) {
			i := slices.IndexFunc(c.Args, func(f *commandspec.Arg) bool { return f.Var == a.Var && f.Field == p.Path && f.Flag != "" })
			switch {
			case i < 0:
				p.Path = a.Name + "." + p.Path
				deep = append(deep, p)
			case !c.Args[i].Secret && !looksSecret(c.Args[i].Name):
				// A value of a secret-named type: hintSecrets reads names only.
				f := c.Args[i]
				hint(c, HintSecret, g.secretHint(c, f))
			}
		}
		paths := commandspec.NearestFields(deep, maxInputPaths)
		if len(paths) == 0 {
			continue
		}
		how, line := "mark it secret in a hook: ", fmt.Sprintf("c.Arg(%q).Secret = true", a.Name)
		if a.Kind == commandspec.ArgObject {
			how, line = "mark the whole object secret in a hook: ", fmt.Sprintf("c.Whole(%q).Secret = true", a.Name)
		}
		hint(c, HintSecret, fmt.Sprintf("--%s can carry %s, which may be secret; %s", a.Flag, strings.Join(paths, ", "), g.secretLine(c, a, how, line)))
	}
}

// secretLookingFields are the fields of an input object, at any depth
// (dotted), named or described like a secret, or "value" in a type named
// or described like one. The fields of the first flagLevels levels have
// flags of their own.
func (g *generator) secretLookingFields(def *ast.Definition, prefix string, flagLevels int, w *inputWalk) []commandspec.DeepField {
	leave, again, ok := w.enter(def, flagLevels <= 0)
	if !ok {
		return nil
	}
	defer leave()
	// A type is named like a secret where a run of its words is one
	// (ApiKeyInput, SecretValue).
	secretWord := func(name string) bool {
		words := commandspec.CamelWords(name)
		for i := range words {
			if commandspec.SecretName(words[:i+1]) {
				return true
			}
		}
		return false
	}
	var out []commandspec.DeepField
	for _, f := range def.Fields {
		p := strings.TrimPrefix(prefix+"."+f.Name, ".")
		// A description counts on a plain value only: an id or an object
		// "whose secret is replaced" is not the secret.
		fd := g.schema.Types[f.Type.Name()]
		plain := f.Type.Name() != "ID" && (fd == nil || fd.Kind == ast.Scalar || fd.Kind == ast.Enum)
		if looksSecret(f.Name) || plain && saysSecret(f.Description) || f.Name == "value" && (secretWord(def.Name) || saysSecret(def.Description)) {
			out = append(out, commandspec.DeepField{Path: p, Field: def.Name + "." + f.Name, Again: again})
		}
		if fd != nil && fd.Kind == ast.InputObject {
			out = append(out, g.secretLookingFields(fd, p, flagLevels-1, w)...)
		}
	}
	return out
}

// saysSecret reports whether a description has a sentence that names one
// of HintSecretWords (or its plural) and does not deny it ("not secret",
// "never a token", "no password").
func saysSecret(desc string) bool {
	for _, sentence := range strings.FieldsFunc(strings.ToLower(desc), func(r rune) bool { return r == '.' || r == '\n' }) {
		words := strings.FieldsFunc(sentence, func(r rune) bool { return r < 'a' || r > 'z' })
		denied := slices.ContainsFunc(words, func(w string) bool { return w == "not" || w == "never" || w == "no" })
		named := slices.ContainsFunc(words, func(w string) bool {
			return slices.Contains(commandspec.HintSecretWords, strings.TrimSuffix(w, "s"))
		})
		if named && !denied {
			return true
		}
	}
	return false
}
