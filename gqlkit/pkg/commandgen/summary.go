package commandgen

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

// Hint kinds: what the config could switch on.
const (
	HintPaging  = "paging"
	HintConfirm = "confirm"
	HintSecret  = "secret"
	HintScalar  = "scalar"
	HintTable   = "table"
)

// Paging sources: where a command's paging came from.
const (
	PagingFromCommand = "commands.<field>.paging"
	PagingFromStyles  = "paging.styles"
)

// Summary is what generate-commands prints after a run, so a wrong guess
// shows at once: the paged commands and their style, the list-like
// commands left unpaged (each fetches once, as the server answers), and
// hints (shapes and names the config could act on; a hint changes nothing
// in the list).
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
	// From is the setting that pages it.
	From string `json:"from"`
}

// SummaryCommand names a command.
type SummaryCommand struct {
	Command string `json:"command"`
	Field   string `json:"field"`
}

// SummaryHint is one thing the config could switch on.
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
		b.WriteString("paged: none (nothing is paged unless the config says so)\n")
	} else {
		b.WriteString("paged:\n")
		for _, p := range s.Paged {
			fmt.Fprintf(&b, "  %s (%s): %s, from %s\n", p.Command, p.Field, p.Style, p.From)
		}
	}
	if len(s.Unpaged) > 0 {
		b.WriteString("not paged (fetched once, as the server answers):\n")
		for _, c := range s.Unpaged {
			fmt.Fprintf(&b, "  %s (%s)\n", c.Command, c.Field)
		}
	}
	if len(s.Hints) > 0 {
		b.WriteString("hints (nothing changed; add to the config to switch on):\n")
		for _, h := range s.Hints {
			fmt.Fprintf(&b, "  %s\n", h.Text)
		}
	}
	return b.String()
}

// pendingHint is a hint about a command, named once its final name is
// known.
type pendingHint struct {
	cmd  *commandspec.Command
	kind string
	text string // %s is the command name
}

// summaryState is the summary being built.
type summaryState struct {
	paged   map[*commandspec.Command]string // command to its paging source
	unpaged []*commandspec.Command
	hints   []pendingHint
}

// summarise records a command's paging, and hints for what the config
// could switch on: a recognised paging shape, a delete-like mutation, a
// password-like argument.
func (g *generator) summarise(cmd *commandspec.Command, rf rootField, sh shape, looks, verb string, listLike bool) {
	st := &g.state
	if st.paged == nil {
		st.paged = map[*commandspec.Command]string{}
	}
	field := rf.def.Name
	switch {
	case cmd.Paging != nil:
		from := PagingFromStyles
		if cc := g.cfg.Commands.Fields[field]; cc != nil && cc.Paging != nil {
			from = PagingFromCommand
		}
		st.paged[cmd] = from
	case listLike || g.pageLike(cmd, sh):
		st.unpaged = append(st.unpaged, cmd)
	}
	if looks != "" {
		st.hints = append(st.hints, pendingHint{cmd, HintPaging, fmt.Sprintf("%%s: %s looks like %s paging; add \"commands\": { %q: { \"paging\": { \"style\": %q } } } to page it", field, looks, field, looks)})
	} else if cmd.Paging == nil && sh.itemType != nil && g.isConnection(sh.itemType) {
		from, _ := g.connectionItems(sh.itemType)
		st.hints = append(st.hints, pendingHint{cmd, HintTable, fmt.Sprintf("%%s: %s returns a connection; add \"commands\": { %q: { \"output\": { \"from\": %q } } } to table its items", field, field, from)})
	}
	confirmed := false
	if cc := g.cfg.Commands.Fields[field]; cc != nil && cc.Confirm != nil {
		confirmed = true
	}
	if rf.kind == commandspec.KindMutation && !confirmed && slices.Contains(commandspec.HintConfirmVerbs, verb) {
		st.hints = append(st.hints, pendingHint{cmd, HintConfirm, fmt.Sprintf("%%s: %s looks destructive; add \"commands\": { %q: { \"confirm\": {} } } to ask before it runs", field, field)})
	}
	for _, a := range cmd.Args {
		if a.Secret || a.Source != nil || a.Kind != commandspec.ArgString || a.List {
			continue
		}
		words := commandspec.CamelWords(a.Name)
		pageToken := len(words) > 1 && slices.Contains([]string{"next", "page", "continuation", "cursor"}, words[len(words)-2])
		if len(words) > 0 && !pageToken && slices.Contains(commandspec.HintSecretWords, words[len(words)-1]) {
			st.hints = append(st.hints, pendingHint{cmd, HintSecret, fmt.Sprintf("%%s: argument %s may be secret; add \"commands\": { %q: { \"args\": { %q: { \"secret\": true } } } } to read it only from stdin or a prompt", a.Name, field, a.Name)})
		}
	}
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

// finishSummary builds the summary with every command's final name.
func (g *generator) finishSummary() {
	st := &g.state
	s := Summary{Paged: []SummaryPaged{}, Unpaged: []SummaryCommand{}, Hints: []SummaryHint{}, Notes: slices.Clone(g.notes)}
	for _, c := range g.list.Commands {
		if from, ok := st.paged[c]; ok {
			s.Paged = append(s.Paged, SummaryPaged{Command: c.Name, Field: c.Field, Style: c.Paging.Style, From: from})
		}
	}
	for _, c := range st.unpaged {
		s.Unpaged = append(s.Unpaged, SummaryCommand{Command: c.Name, Field: c.Field})
	}
	slices.SortFunc(s.Unpaged, func(a, b SummaryCommand) int { return strings.Compare(a.Command, b.Command) })
	for _, h := range st.hints {
		s.Hints = append(s.Hints, SummaryHint{Kind: h.kind, Command: h.cmd.Name, Field: h.cmd.Field, Text: fmt.Sprintf(h.text, h.cmd.Name)})
	}
	for _, name := range slices.Sorted(maps.Keys(g.scalarsSeen)) {
		s.Hints = append(s.Hints, SummaryHint{Kind: HintScalar, Text: fmt.Sprintf("scalar %s: arguments take it as a string; set \"schema\": { \"scalars\": { %q: \"<kind>\" } } (one of %s) to parse it", name, name, strings.Join(commandspec.ScalarKinds, ", "))})
	}
	slices.SortStableFunc(s.Hints, func(a, b SummaryHint) int { return strings.Compare(a.Command, b.Command) })
	if s.Notes == nil {
		s.Notes = []string{}
	}
	g.summary = s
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

// pagedLimit maps --limit to a paged command's page-size argument when
// that argument's own flag would be --limit: one flag, filled by the
// runner (page size and stop). Any other argument keeps its flag.
func (g *generator) pagedLimit(cmd *commandspec.Command) {
	if cmd.Paging == nil || cmd.Paging.Limit == "" {
		return
	}
	for _, a := range cmd.Args {
		if a.Name == cmd.Paging.Limit && a.Flag == commandspec.FlagLimit && a.Kind == commandspec.ArgInt && !a.List && a.Source == nil && a.Positional == 0 {
			a.Flag, a.Short, a.Global = "", "", commandspec.FlagLimit
		}
	}
}

// reservedWords are top-level words a generated command may not take:
// cobra's own help and completion, and the runner's built-ins.
func (g *generator) reservedWords() []string {
	out := []string{commandspec.FlagHelp, "completion", "commands"}
	if commandspec.IsTrue(g.cfg.Agents.Describe) {
		out = append(out, commandspec.BuiltinDescribe)
	}
	if commandspec.IsTrue(g.cfg.Agents.RawAPI) {
		out = append(out, commandspec.BuiltinAPI)
	}
	return out
}

// resolveNames renames a generated command whose name is taken: by a
// command the config names, by an earlier generated one (schema order), by
// a built-in, or because it is a group of another command or the other way
// round. The new name is the field's name in kebab case at the top level
// (then with the kind, then a number), with a note. Names from the config
// are never changed: their clashes fail in checkNames.
func (g *generator) resolveNames() {
	leaves := map[string]bool{}
	groups := map[string]bool{}
	add := func(name string) {
		leaves[name] = true
		w := strings.Fields(name)
		for i := 1; i < len(w); i++ {
			groups[strings.Join(w[:i], " ")] = true
		}
	}
	reserved := g.reservedWords()
	taken := func(name string) bool {
		w := strings.Fields(name)
		if len(w) == 0 || slices.Contains(reserved, w[0]) || leaves[name] || groups[name] {
			return true
		}
		for i := 1; i < len(w); i++ {
			if leaves[strings.Join(w[:i], " ")] {
				return true
			}
		}
		return false
	}
	for _, c := range g.list.Commands {
		if !g.generated[c] || c.Custom != nil {
			add(c.Name)
			for _, a := range c.Aliases {
				add(a)
			}
		}
	}
	for _, c := range g.list.Commands {
		if !g.generated[c] || c.Custom != nil {
			continue
		}
		if !taken(c.Name) {
			add(c.Name)
			continue
		}
		flat := strings.Join(fieldWords(c.Field), "-")
		candidates := []string{flat, flat + "-" + c.Kind}
		for i := 2; i <= len(g.list.Commands)+2; i++ {
			candidates = append(candidates, fmt.Sprintf("%s-%s-%d", flat, c.Kind, i))
		}
		for _, n := range candidates {
			if !taken(n) {
				g.notes = append(g.notes, fmt.Sprintf("command %s: %s %s would be %q, which is taken; named %q (set commands.%s.name to choose)", n, c.Kind, c.Field, c.Name, n, c.Field))
				c.Name = n
				add(n)
				break
			}
		}
	}
}

// customScalar records an argument type that is a custom scalar with no
// schema.scalars kind, for the hints.
func (g *generator) customScalar(def *ast.Definition) {
	if def != nil && def.Kind == ast.Scalar && !slices.Contains(builtinScalars, def.Name) {
		if _, ok := g.cfg.Schema.Scalars[def.Name]; !ok {
			g.scalarsSeen[def.Name] = true
		}
	}
}
