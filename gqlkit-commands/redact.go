package commands

import (
	"encoding/json"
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
//     wherever it stands in the variables: the whole text or key that holds
//     it is replaced, as what is around a secret is often a part of one (a
//     user before a password, the quotes of a JSON text).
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
	return inv.shown(cl.vars, cl.secretVars, nil)
}

// names are the secret variables as hideVars takes them: a variable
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

// jsonValue is v as plain JSON values: a copy whose objects are maps and
// whose lists are slices, with what Go types the app's code gave (a
// struct, a []string, raw JSON) read as the JSON they are sent as. What
// cannot be written as JSON stays (sendable refuses it).
func jsonValue(v any) any {
	switch x := v.(type) {
	case nil, bool, string, json.Number, int, int64, float64:
		return v
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, item := range x {
			out[k] = jsonValue(item)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = jsonValue(item)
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
		return h.cut(doc, work)
	}
	words, ok := docWords(doc, marked, freeNames(q, doc))
	if !ok {
		return h.cut(doc, work)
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
	return cutTold(b.String(), h.odd, nil, work)
}

// shownText is a question of the app's own words (Ctx.Confirm, the prompt of
// Ctx.ReadSecret, a value to type back) as the terminal shows it: each secret
// the run knows, and it alone, is [redacted]. The sentence is the app's, so
// what stands around the secret stays.
func (inv *invocation) shownText(text string) string {
	h, done := inv.heldSecrets(nil)
	defer done()
	if len(h.told) == 0 {
		return text
	}
	return h.cut(text, nil)
}

// cut is text without the secrets a hook does not see.
func (h *heldSecrets) cut(text string, work *effort) string {
	return cutTold(text, h.told, h.hider.numbers, work)
}

// cutTold is text without the secrets told, in any encoding, and the
// numbers of those keys, found as an error line finds them (hider).
func cutTold(text string, told []string, numbers map[string]bool, work *effort) string {
	h := newHider(nil, nil, work)
	h.numbers = numbers
	for _, s := range told {
		h.add(s)
	}
	return strings.ReplaceAll(h.hide(text), notShown, redacted)
}
