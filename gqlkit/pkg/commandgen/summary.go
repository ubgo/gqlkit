package commandgen

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

// Hint kinds: what a hook could switch on.
const (
	HintPaging  = "paging"
	HintConfirm = "confirm"
	HintSecret  = "secret"
	HintScalar  = "scalar"
	HintTable   = "table"
)

// Summary is what a generation reports, for the caller to print (Text), so
// a wrong guess shows at once: the paged commands and their style, the
// list-like queries left unpaged (each fetches once, as the server
// answers), hints (shapes and names a hook could act on; a hint changes
// nothing) and notes (a flag or command renamed because its name was
// taken, an API argument that keeps a translation flag's name, a skipped
// subscription), and, from Generate, the changes since the list it wrote
// into Config.Output last time (none on a first generation, or when
// nothing a command line uses changed).
type Summary struct {
	Paged   []SummaryPaged   `json:"paged"`
	Unpaged []SummaryCommand `json:"unpaged"`
	Hints   []SummaryHint    `json:"hints"`
	Notes   []string         `json:"notes"`
	Changes []SummaryChange  `json:"changes,omitempty"`
}

// SummaryPaged is one paged command.
type SummaryPaged struct {
	Command string `json:"command"`
	Field   string `json:"field"`
	Style   string `json:"style"`
}

// SummaryCommand names a command.
type SummaryCommand struct {
	Command string `json:"command"`
	Field   string `json:"field"`
}

// SummaryHint is one thing a hook could switch on.
type SummaryHint struct {
	Kind    string `json:"kind"`
	Command string `json:"command,omitempty"`
	Field   string `json:"field,omitempty"`
	Text    string `json:"text"`
}

// Text renders the summary for a terminal.
func (s Summary) Text() string {
	var b strings.Builder
	if len(s.Paged) == 0 {
		b.WriteString("paged: none (nothing is paged unless a hook says so)\n")
	} else {
		b.WriteString("paged:\n")
		for _, p := range s.Paged {
			fmt.Fprintf(&b, "  %s (%s): %s\n", p.Command, p.Field, p.Style)
		}
	}
	if len(s.Unpaged) > 0 {
		b.WriteString("not paged (fetched once, as the server answers):\n")
		for _, c := range s.Unpaged {
			fmt.Fprintf(&b, "  %s (%s)\n", c.Command, c.Field)
		}
	}
	if len(s.Hints) > 0 {
		b.WriteString("hints (nothing changed; a hook can switch these on):\n")
		for _, h := range s.Hints {
			fmt.Fprintf(&b, "  %s\n", h.Text)
		}
	}
	if len(s.Notes) > 0 {
		b.WriteString("notes:\n")
		for _, n := range s.Notes {
			fmt.Fprintf(&b, "  %s\n", n)
		}
	}
	for _, part := range []struct {
		heading string
		breaks  bool
	}{{changesHeading, true}, {keepsHeading, false}} {
		heading := part.heading + "\n"
		for _, c := range s.Changes {
			if c.Breaks == part.breaks {
				fmt.Fprintf(&b, "%s  %s\n", heading, c.Text)
				heading = ""
			}
		}
	}
	return b.String()
}

// pageLike reports whether an unpaged command's answer is an object that
// holds a list of objects and the command takes a whole-number argument:
// it may be a page in a shape the generator does not know (pageNo and
// totalPages, maxResults and nextToken), so the summary lists it as not
// paged.
func (g *generator) pageLike(cmd *commandspec.Command, sh shape) bool {
	if cmd.Kind != commandspec.KindQuery || sh.itemType == nil || sh.itemType.Kind != ast.Object {
		return false
	}
	if f, _ := g.listField(sh.itemType, ""); f == "" {
		return false
	}
	return slices.ContainsFunc(cmd.Args, func(a *commandspec.Arg) bool { return a.Kind == commandspec.ArgInt && !a.List })
}

// finishSummary builds the summary from the commands after the hooks:
// what is paged, what is list-like and not paged, and the hints that still
// apply (a hint disappears once a hook acts on it).
func (g *generator) finishSummary() {
	s := Summary{Paged: []SummaryPaged{}, Unpaged: []SummaryCommand{}, Hints: []SummaryHint{}, Notes: slices.Clone(g.notes)}
	hint := func(c *commandspec.Command, kind, text string) {
		s.Hints = append(s.Hints, SummaryHint{Kind: kind, Command: c.Name, Field: c.Field, Text: c.Name + ": " + text})
	}
	for _, c := range g.list.Commands {
		op := g.ops[c]
		if op == nil || c.Custom != nil {
			continue
		}
		sh := g.plainShape(op.Field)
		switch {
		case c.Paging != nil:
			s.Paged = append(s.Paged, SummaryPaged{Command: c.Name, Field: c.Field, Style: c.Paging.Style})
		case op.Kind == commandspec.KindQuery && (op.ListLike || g.pageLike(c, sh)):
			// A mutation is never paged: "not paged" would read as a gap.
			s.Unpaged = append(s.Unpaged, SummaryCommand{Command: c.Name, Field: c.Field})
		}
		g.hintShape(op, c, sh, hint)
		g.hintRows(op, c, hint)
		if op.Kind == commandspec.KindMutation && c.Confirm == nil && commandspec.DestructiveVerb(fieldWords(op.Name)) != "" {
			hint(c, HintConfirm, fmt.Sprintf("%s looks destructive; ask before it runs in a hook: c.Confirm = &commandspec.Confirm{}", op.Name))
		}
		hintSecrets(c, hint)
		g.hintSecretInputs(c, hint)
		if g.inputLevels() > 0 {
			s.Notes = append(s.Notes, neededNotes(g.list, c)...)
		}
	}
	slices.SortFunc(s.Unpaged, func(a, b SummaryCommand) int { return strings.Compare(a.Command, b.Command) })
	for _, name := range slices.Sorted(maps.Keys(g.scalarsSeen)) {
		s.Hints = append(s.Hints, SummaryHint{Kind: HintScalar, Text: fmt.Sprintf("scalar %s: arguments take it as a string; set Config.Scalars[%q] (one of %s) to parse it", name, name, strings.Join(commandspec.ScalarKinds, ", "))})
	}
	slices.SortStableFunc(s.Hints, func(a, b SummaryHint) int { return strings.Compare(a.Command, b.Command) })
	if s.Notes == nil {
		s.Notes = []string{}
	}
	g.summary = s
}

// hintFunc adds one hint of a kind about a command.
type hintFunc func(c *commandspec.Command, kind, text string)

// hintShape hints at an answer that looks paged, or at a connection whose
// items a table could show.
func (g *generator) hintShape(op *Operation, c *commandspec.Command, sh shape, hint hintFunc) {
	switch {
	case c.Paging == nil && op.Paging != "":
		hint(c, HintPaging, fmt.Sprintf("%s looks like %s paging; page it in a hook: m.Page(m.Field(%q), commandspec.PagingSpec{Style: %q})", op.Name, op.Paging, op.Name, op.Paging))
	case c.Paging == nil && sh.itemType != nil && g.isConnection(sh.itemType) && (c.Output == nil || c.Output.From == ""):
		from, _ := g.connectionItems(sh.itemType)
		hint(c, HintTable, fmt.Sprintf("%s returns a connection; table its items in a hook: set Output.From to %q", op.Name, from))
	}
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
		hint(c, HintTable, op.Name+" answers rows with no plain field, so a terminal prints JSON and -o table is refused; give them columns in a hook: Output.Columns (a jq path each), or Output.From for the rows")
	}
}

// hintSecrets hints at arguments named like a secret. A paging token
// (nextToken, pageToken) is not one, and an argument with no flag or word
// (a field of an object that is secret itself) is on no command line.
func hintSecrets(c *commandspec.Command, hint hintFunc) {
	for _, a := range c.Args {
		if a.Secret || a.Source != nil || a.Kind != commandspec.ArgString || a.List || a.Flag == "" && a.Positional == 0 {
			continue
		}
		if looksSecret(a.Name) {
			hint(c, HintSecret, fmt.Sprintf("argument %s may be secret; read it only from stdin or a prompt in a hook: c.Arg(%q).Secret = true", a.Name, a.Name))
		}
	}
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
		var paths []string
		for _, p := range g.secretLookingFields(def, "", map[string]bool{}, new(int)) {
			i := slices.IndexFunc(c.Args, func(f *commandspec.Arg) bool { return f.Var == a.Var && f.Field == p && f.Flag != "" })
			switch {
			case i < 0:
				paths = append(paths, a.Name+"."+p)
			case !c.Args[i].Secret && !looksSecret(c.Args[i].Name):
				// A value of a secret-named type: hintSecrets reads names only.
				f := c.Args[i]
				hint(c, HintSecret, fmt.Sprintf("argument %s may be secret; read it only from stdin or a prompt in a hook: c.Arg(%q).Secret = true", f.Name, f.Name))
			}
		}
		if len(paths) == 0 {
			continue
		}
		how := fmt.Sprintf("mark it secret in a hook: c.Arg(%q).Secret = true", a.Name)
		if a.Kind == commandspec.ArgObject {
			how = fmt.Sprintf("mark the whole object secret in a hook: c.Whole(%q).Secret = true", a.Name)
		}
		hint(c, HintSecret, fmt.Sprintf("--%s can carry %s, which may be secret; %s", a.Flag, strings.Join(paths, ", "), how))
	}
}

// secretLookingFields are the fields of an input object, at any depth
// (dotted), named or described like a secret, or "value" in a type named
// or described like one.
// walked counts the objects entered, at most maxInputPaths.
func (g *generator) secretLookingFields(def *ast.Definition, prefix string, seen map[string]bool, walked *int) []string {
	if seen[def.Name] || *walked >= maxInputPaths {
		return nil
	}
	*walked++
	seen[def.Name] = true
	defer delete(seen, def.Name)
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
	var out []string
	for _, f := range def.Fields {
		p := f.Name
		if prefix != "" {
			p = prefix + "." + f.Name
		}
		// A description counts on a plain value only: an id or an object
		// "whose secret is replaced" is not the secret.
		fd := g.schema.Types[f.Type.Name()]
		plain := f.Type.Name() != "ID" && (fd == nil || fd.Kind == ast.Scalar || fd.Kind == ast.Enum)
		if looksSecret(f.Name) || plain && saysSecret(f.Description) || f.Name == "value" && (secretWord(def.Name) || saysSecret(def.Description)) {
			out = append(out, p)
		}
		if fd != nil && fd.Kind == ast.InputObject {
			out = append(out, g.secretLookingFields(fd, p, seen, walked)...)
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

// neededNotes name, per whole-object flag, the required fields only its
// JSON gives (Arg.Needs): a person who reads the field flags in help
// would not know them. A field of an optional object is noted with that
// object (commandspec.NeedsOf). With Flatten 0 every argument is all JSON
// and gets no note.
func neededNotes(l *commandspec.List, c *commandspec.Command) []string {
	var out []string
	for _, a := range c.Args {
		if a.Kind != commandspec.ArgObject || len(a.Needs) == 0 || a.Flag == "" {
			continue
		}
		fields := map[string][]string{} // by the object they go with
		for _, n := range commandspec.NeedsOf(l, a) {
			// A field under an optional object may have its own flag.
			if !slices.ContainsFunc(c.Args, func(f *commandspec.Arg) bool { return f.Var == a.Var && f.Field == n.Field && f.Flag != "" }) {
				fields[n.When] = append(fields[n.When], a.Name+"."+n.Field)
			}
		}
		flag := "--" + a.Flag
		if a.Secret {
			flag += "-stdin"
		}
		for _, when := range slices.Sorted(maps.Keys(fields)) {
			is, it := "are required", "them"
			if len(fields[when]) == 1 {
				is, it = "is required", "it"
			}
			switch when {
			case "":
			case a.Name:
				is += " when " + a.Name + " is given"
			default:
				is += " when " + a.Name + "." + when + " is given"
			}
			out = append(out, fmt.Sprintf("%s: %s %s and only %s gives %s", c.Name, strings.Join(fields[when], ", "), is, flag, it))
		}
	}
	return out
}

// noteSkipped notes the subscriptions, which never become commands.
func (g *generator) noteSkipped() {
	if g.schema.Subscription == nil {
		return
	}
	for _, f := range g.schema.Subscription.Fields {
		if !strings.HasPrefix(f.Name, "__") {
			g.notes = append(g.notes, fmt.Sprintf("subscription %s: skipped (subscriptions are not commands)", f.Name))
		}
	}
}
