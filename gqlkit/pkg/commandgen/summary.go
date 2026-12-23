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
// list-like commands left unpaged (each fetches once, as the server
// answers), hints (shapes and names a hook could act on; a hint changes
// nothing) and notes (a flag or command renamed because its name was
// taken, an API argument that keeps a translation flag's name, a skipped
// subscription).
type Summary struct {
	Paged   []SummaryPaged   `json:"paged"`
	Unpaged []SummaryCommand `json:"unpaged"`
	Hints   []SummaryHint    `json:"hints"`
	Notes   []string         `json:"notes"`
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
		case op.ListLike || g.pageLike(c, sh):
			s.Unpaged = append(s.Unpaged, SummaryCommand{Command: c.Name, Field: c.Field})
		}
		g.hintShape(op, c, sh, hint)
		_, verb := g.commandName(op)
		if op.Kind == commandspec.KindMutation && c.Confirm == nil && slices.Contains(commandspec.HintConfirmVerbs, verb) {
			hint(c, HintConfirm, fmt.Sprintf("%s looks destructive; ask before it runs in a hook: c.Confirm = &commandspec.Confirm{}", op.Name))
		}
		hintSecrets(c, hint)
		s.Notes = append(s.Notes, neededNotes(c)...)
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

// hintSecrets hints at arguments named like a secret. A paging token
// (nextToken, pageToken) is not one.
func hintSecrets(c *commandspec.Command, hint hintFunc) {
	for _, a := range c.Args {
		if a.Secret || a.Source != nil || a.Kind != commandspec.ArgString || a.List {
			continue
		}
		words := commandspec.CamelWords(a.Name)
		pageToken := len(words) > 1 && slices.Contains([]string{"next", "page", "continuation", "cursor"}, words[len(words)-2])
		if len(words) > 0 && !pageToken && slices.Contains(commandspec.HintSecretWords, words[len(words)-1]) {
			hint(c, HintSecret, fmt.Sprintf("argument %s may be secret; read it only from stdin or a prompt in a hook: c.Arg(%q).Secret = true", a.Name, a.Name))
		}
	}
}

// neededNotes name, per whole-object flag, the required fields only its
// JSON gives (Arg.Needs): a person who reads the field flags in help
// would not know them. An argument with no field flags (Flatten 0) is
// all JSON and gets no note.
func neededNotes(c *commandspec.Command) []string {
	var out []string
	for _, a := range c.Args {
		if a.Kind != commandspec.ArgObject || len(a.Needs) == 0 || a.Flag == "" {
			continue
		}
		fields := make([]string, len(a.Needs))
		for i, n := range a.Needs {
			fields[i] = a.Name + "." + n
		}
		verb := "are required and only --" + a.Flag + " gives them"
		if len(fields) == 1 {
			verb = "is required and only --" + a.Flag + " gives it"
		}
		out = append(out, fmt.Sprintf("%s: %s %s", c.Name, strings.Join(fields, ", "), verb))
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
