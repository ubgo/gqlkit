package commands

import (
	"encoding/json"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/lexer"
	"github.com/vektah/gqlparser/v2/parser"
)

// Redaction follows the secret, not the way the request was built. A
// request's variables are shown (--dry-run, the confirmation text, a hook
// without NeedsSecrets) with [redacted] in place of:
//
//   - each secret variable by name (call.secretVars): a generated
//     command's secret argument or input field (Ctx.Call and CallAll
//     too), a variable a document written by hand (api graphql,
//     Ctx.Query, a lookup) passes to a secret argument or input field of
//     the list at any depth (admitRaw), and api graphql's --var-stdin
//     variable;
//   - every value the run knows is secret (heldSecrets: read for a secret
//     from stdin or a prompt, Ctx.ReadSecret's answer, a secret variable
//     sent before, what MarkSecret named, a secret of an earlier answer),
//     wherever it stands in the variables, inside a longer text and as a
//     key too.
//
// A document is shown the same way (shownDocument): a value written into it
// in a secret argument's place, or that holds a secret the run knows.
//
// The error stage records the same values (send), so no error line
// repeats them either.

// shownRaw is the variables of a document written by hand as --dry-run
// shows them: a lookup the dry run lists but does not send.
func (inv *invocation) shownRaw(doc string, vars map[string]any) map[string]any {
	cl := inv.admitRaw("", "", doc, vars)
	return inv.shown(cl.vars, cl.secretVars)
}

// names are the secret variables as redactVars takes them: a variable
// passed to a secret argument or field ("m"), or the secret fields of a
// variable passed as a whole input object ("in.creds.token").
func (s secretVars) names() map[string]bool {
	out := map[string]bool{}
	for variable, uses := range s {
		for _, u := range uses {
			if u.Arg != nil && u.Arg.Secret {
				out[variable] = true
			}
			for _, f := range u.Fields {
				out[variable+"."+f.Field] = true
			}
		}
	}
	return out
}

// hiddenVars is what shownVars hid, which back puts in again.
type hiddenVars struct {
	// given are the variables as plain JSON values (plainValue) and names
	// the secret ones.
	given map[string]any
	names map[string]bool
	// places are those replaced for their value, by their path in given,
	// and keys the object keys, by the text that stands for each.
	places [][]any
	keys   map[string]string
	// made are the Go values of the app's that hold a secret: the hook got
	// plain JSON in place of each.
	made map[string]any
}

// shownVars is vars as --dry-run and a hook without NeedsSecrets see
// them: the secret variables by name (redactVars) and every value the run
// knows is secret replaced, inside a longer text and as an object's key
// too. hidden is for the hook, whose changes keep them (back).
func (inv *invocation) shownVars(vars map[string]any, names map[string]bool, work *effort) (map[string]any, *hiddenVars) {
	h, done := inv.heldSecrets(work)
	defer done()
	hidden := &hiddenVars{names: names, given: map[string]any{}, keys: map[string]string{}, made: map[string]any{}}
	for k, v := range vars {
		hidden.given[k] = plainValue(v)
	}
	shown := redactVars(hidden.given, names)
	texts := textSet{}
	eachText(shown, func(text string) { texts[text] = true })
	found := h.holding(texts.all(), work)
	isName := inv.fieldNames()
	for k, v := range shown {
		before := len(hidden.places) + len(hidden.keys)
		shown[k] = hidden.hide(v, []any{k}, found, isName)
		if isPlain(vars[k]) {
			continue
		}
		if len(hidden.places)+len(hidden.keys) == before && !hidesUnder(names, k) {
			shown[k] = vars[k] // nothing in it is secret
			continue
		}
		hidden.made[k] = vars[k]
	}
	return shown, hidden
}

// hidesUnder reports whether a name of names is the variable or in it.
func hidesUnder(names map[string]bool, variable string) bool {
	for name := range names {
		if top, _, _ := strings.Cut(name, "."); top == variable {
			return true
		}
	}
	return false
}

// eachText calls fn with every text, number (as its NumberKey) and object
// key in a plain value.
func eachText(v any, fn func(text string)) {
	switch x := v.(type) {
	case map[string]any:
		for k, item := range x {
			fn(k)
			eachText(item, fn)
		}
	case []any:
		for _, item := range x {
			eachText(item, fn)
		}
	default:
		if text := searched(v); text != "" {
			fn(text)
		}
	}
}

// searched is the text a plain value is looked for by; "" for one that is
// no text and no number.
func searched(v any) string {
	if text, ok := v.(string); ok {
		return text
	}
	if v == nil {
		return ""
	}
	key, _ := output.NumberKey(textOf(v))
	return key
}

// hide replaces what found holds in v, which stands at the path at.
func (h *hiddenVars) hide(v any, at []any, found map[string]bool, isName func(string) bool) any {
	switch x := v.(type) {
	case map[string]any:
		for _, k := range sortedKeys(x) {
			item := h.hide(x[k], append(slices.Clip(at), k), found, isName)
			if !found[k] || isName(k) {
				x[k] = item
				continue
			}
			mark := markText(len(h.keys) + 1)
			h.keys[mark] = k
			delete(x, k)
			x[mark] = item
		}
	case []any:
		for i, item := range x {
			x[i] = h.hide(item, append(slices.Clip(at), i), found, isName)
		}
	default:
		if text := searched(v); text != "" && found[text] {
			h.places = append(h.places, at)
			return redacted
		}
	}
	return v
}

// back puts the real values in next, the variables a hook left, wherever it
// kept the place of one it did not see. A Go value it did not change is the
// app's own again.
func (h *hiddenVars) back(next map[string]any) {
	if len(h.keys) > 0 {
		for k, x := range next {
			next[k] = h.keysBack(x)
		}
	}
	for name := range h.names {
		keepHidden(h.given, next, strings.Split(name, "."))
	}
	for _, at := range h.places {
		putBack(h.given, next, at)
	}
	for k, made := range h.made {
		if _, there := next[k]; there && reflect.DeepEqual(next[k], h.given[k]) {
			next[k] = made
		}
	}
}

// keysBack gives the hidden keys of v their names again.
func (h *hiddenVars) keysBack(v any) any {
	switch x := v.(type) {
	case map[string]any:
		for _, k := range sortedKeys(x) {
			item := h.keysBack(x[k])
			if real, ok := h.keys[k]; ok {
				delete(x, k)
				k = real
			}
			x[k] = item
		}
	case []any:
		for i, item := range x {
			x[i] = h.keysBack(item)
		}
	}
	return v
}

// plainValue is v as plain JSON values: a copy whose objects are maps and
// whose lists are slices, with what Go types the app's code gave (a
// struct, a []string, raw JSON) read as the JSON they are sent as. What
// cannot be written as JSON stays (sendable refuses it).
func plainValue(v any) any {
	switch x := v.(type) {
	case nil, bool, string, json.Number, int, int64, float64:
		return v
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, item := range x {
			out[k] = plainValue(item)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = plainValue(item)
		}
		return out
	}
	b, err := json.Marshal(v)
	if err != nil {
		return v
	}
	got, err := output.Decode(b)
	if err != nil {
		return v
	}
	return output.Exact(got)
}

// isPlain reports whether v holds no Go type of the app's.
func isPlain(v any) bool {
	switch x := v.(type) {
	case nil, bool, string, json.Number, int, int64, float64:
		return true
	case map[string]any:
		for _, item := range x {
			if !isPlain(item) {
				return false
			}
		}
		return true
	case []any:
		return !slices.ContainsFunc(x, func(item any) bool { return !isPlain(item) })
	}
	return false
}

// shown is shownVars for the dry run and the confirmation question.
func (inv *invocation) shown(vars map[string]any, names map[string]bool) map[string]any {
	out, _ := inv.shownVars(vars, names, nil)
	return out
}

// redactVars copies variables with the secret ones replaced. Keys of
// secret are argument names: "value", or "input.password" inside an input
// object variable, at any depth and in every item of a list on the way.
func redactVars(vars map[string]any, secret map[string]bool) map[string]any {
	out := make(map[string]any, len(vars))
	for k, v := range vars {
		out[k] = output.Clone(v)
	}
	for name := range secret {
		hideAt(out, strings.Split(name, "."))
	}
	return out
}

// hideAt replaces the value at path in v, going into every item of a list
// on the way.
func hideAt(v any, path []string) {
	switch x := v.(type) {
	case []any:
		for _, item := range x {
			hideAt(item, path)
		}
	case map[string]any:
		if _, ok := x[path[0]]; !ok {
			return
		}
		if len(path) == 1 {
			x[path[0]] = redacted
			return
		}
		hideAt(x[path[0]], path[1:])
	}
}

// keepHidden gives back, in next (the variables after a before hook), the
// real value of each place hidden from the hook by name: it saw
// [redacted], so what it left there is no change. A secret it made up
// where none was given is dropped.
func keepHidden(given, next any, path []string) {
	if items, ok := next.([]any); ok {
		was, _ := given.([]any)
		for i, item := range items {
			var g any
			if i < len(was) {
				g = was[i]
			}
			keepHidden(g, item, path)
		}
		return
	}
	n, ok := next.(map[string]any)
	if !ok {
		return
	}
	g, _ := given.(map[string]any)
	k := path[0]
	if len(path) > 1 {
		keepHidden(g[k], n[k], path[1:])
		return
	}
	v, wasGiven := g[k]
	_, there := n[k]
	switch {
	case wasGiven && there:
		n[k] = output.Clone(v)
	case !wasGiven:
		delete(n, k)
	}
}

// putBack gives back the real value at one place hidden for its value
// (shownVars), where the hook kept that place.
func putBack(given, next map[string]any, at []any) {
	var g, n any = given, next
	for i, step := range at {
		last := i == len(at)-1
		switch k := step.(type) {
		case string:
			gm, ok1 := g.(map[string]any)
			nm, ok2 := n.(map[string]any)
			if !ok1 || !ok2 {
				return
			}
			if _, there := nm[k]; !there {
				return
			}
			if last {
				nm[k] = output.Clone(gm[k])
				return
			}
			g, n = gm[k], nm[k]
		case int:
			gl, ok1 := g.([]any)
			nl, ok2 := n.([]any)
			if !ok1 || !ok2 || k >= len(gl) || k >= len(nl) {
				return
			}
			if last {
				nl[k] = output.Clone(gl[k])
				return
			}
			g, n = gl[k], nl[k]
		}
	}
}

// docToken matches the raw text of the tokens a secret may stand in, one
// for one with the lexer's: a block string, a string, a comment, a number
// or a name.
var docToken = regexp.MustCompile(`"""(?s:(?:\\"""|.)*?)"""|"(?:\\.|[^"\\\n\r])*"|#[^\n\r]*|-?[0-9][-+.0-9A-Za-z_]*|[A-Za-z_][0-9A-Za-z_]*`)

// docWord is one of those tokens in a document: its raw text's place, and
// what it is searched for (texts, none for a name of the schema's).
type docWord struct {
	at     []int
	kind   lexer.Type
	marked bool
	texts  []string
}

// docWords reads the tokens of a document; ok is false when they do not
// match the lexer's. marked are the places of the values in a secret
// argument's place, and free those of the names a person chose (a key of a
// JSON value, an enum value, an alias).
func docWords(doc string, marked, free map[int]bool) (words []docWord, ok bool) {
	raws := docToken.FindAllStringIndex(doc, -1)
	lx := lexer.New(&ast.Source{Input: doc})
	for {
		tok, err := lx.ReadToken()
		if err != nil || tok.Kind == lexer.EOF {
			return words, true
		}
		w := docWord{kind: tok.Kind, marked: marked[tok.Pos.Start]}
		switch tok.Kind {
		case lexer.String, lexer.BlockString, lexer.Comment:
			w.texts = []string{tok.Value}
		case lexer.Int, lexer.Float:
			w.texts = []string{tok.Value, searched(json.Number(tok.Value))}
		case lexer.Name:
			if free[tok.Pos.Start] {
				w.texts = []string{tok.Value}
			}
		default:
			continue
		}
		if len(raws) == 0 {
			return nil, false
		}
		w.at, raws = raws[0], raws[1:]
		words = append(words, w)
	}
}

// freeNames are the places of the names in a document that are no field's,
// argument's or type's.
func freeNames(q *ast.QueryDocument, doc string) map[int]bool {
	free := map[int]bool{}
	var walk func(v *ast.Value)
	walk = func(v *ast.Value) {
		if v == nil {
			return
		}
		if v.Kind == ast.EnumValue && v.Position != nil {
			free[v.Position.Start] = true
		}
		for _, c := range v.Children {
			if v.Kind == ast.ObjectValue && c.Position != nil {
				free[c.Position.Start] = true
			}
			walk(c.Value)
		}
	}
	docFields(doc, func(f *ast.Field) {
		if f.Alias != f.Name && f.Position != nil {
			free[f.Position.Start] = true
		}
		for _, a := range f.Arguments {
			walk(a.Value)
		}
	})
	for _, op := range q.Operations {
		for _, d := range op.VariableDefinitions {
			walk(d.DefaultValue)
		}
	}
	return free
}

// shownDocument is a request's document as --dry-run and a hook without
// NeedsSecrets see it: every value written in a secret argument's place,
// and every string, number, comment and JSON key that holds a value the run
// knows is secret, is "[redacted]". The document that is sent stays as it
// is.
func (inv *invocation) shownDocument(doc string, work *effort) string {
	q, _ := parser.ParseQuery(&ast.Source{Input: doc})
	marked := map[int]bool{}
	for _, l := range commandspec.SecretsIn(inv.list, q).Literals {
		marked[l.At] = true
	}
	h, done := inv.heldSecrets(work)
	defer done()
	if len(marked) == 0 && len(h.told) == 0 {
		return doc
	}
	if q == nil {
		// Not a document: the text itself is searched.
		return cutTold(doc, h.told, work)
	}
	words, ok := docWords(doc, marked, freeNames(q, doc))
	if !ok {
		return cutTold(doc, h.told, work)
	}
	texts := textSet{}
	for _, w := range words {
		for _, t := range w.texts {
			texts[t] = true
		}
	}
	found := h.holding(texts.all(), work)
	var b strings.Builder
	from := 0
	for _, w := range words {
		if !w.marked && !slices.ContainsFunc(w.texts, func(t string) bool { return found[t] }) {
			continue
		}
		b.WriteString(doc[from:w.at[0]])
		if w.kind == lexer.Comment {
			b.WriteString("# " + redacted)
		} else {
			b.WriteString(`"` + redacted + `"`)
		}
		from = w.at[1]
	}
	b.WriteString(doc[from:])
	// A secret with a quote or a space in it, put between quotes as it is,
	// is several tokens.
	return cutTold(b.String(), h.odd, work)
}

// cutTold is text without the secrets told, in any encoding, found as an
// error line finds them (hider).
func cutTold(text string, told []string, work *effort) string {
	h := newHider(nil, nil, work)
	for _, s := range told {
		h.add(s)
	}
	return strings.ReplaceAll(h.hide(text), notShown, redacted)
}
