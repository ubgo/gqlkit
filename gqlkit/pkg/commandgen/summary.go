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
		g.hintSecrets(c, hint)
		g.hintSecretInputs(c, hint)
		if g.inputLevels() > 0 {
			s.Notes = append(s.Notes, neededNotes(g.list, c)...)
		}
	}
	for _, c := range g.list.Commands {
		if a := commandspec.OpenMatch(commandspec.FactsOf(g.list, c)); a != nil {
			s.Notes = append(s.Notes, fmt.Sprintf("%s: Confirm.Match: a run may have no value for argument %s, and one that asks is then exit 2; make it Required or give it a Default", c.Name, a.Name))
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

// neededNotes name, per whole-object flag, the required fields only its
// JSON gives (Arg.Needs): a person who reads the field flags in help
// would not know them. A field of an optional object is noted with that
// object (commandspec.NeedsOf). With Flatten 0 every argument is all JSON
// and gets no note.
func neededNotes(l *commandspec.List, c *commandspec.Command) []string {
	var out []string
	facts, flagged := commandspec.FactsOf(l, c), map[string]bool{}
	for _, a := range c.Args {
		flagged[a.Var+"."+a.Field] = flagged[a.Var+"."+a.Field] || a.Flag != ""
	}
	for _, a := range c.Args {
		if a.Kind != commandspec.ArgObject || len(a.Needs) == 0 || a.Flag == "" {
			continue
		}
		fields := map[string][]string{} // by the object they go with
		for _, n := range commandspec.NeedsOf(facts, a) {
			// A field under an optional object may have its own flag.
			if !flagged[a.Var+"."+n.Field] {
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
