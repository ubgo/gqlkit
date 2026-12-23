package commands

import (
	"cmp"
	"maps"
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
//   - every value the run knows is secret (read for a secret from stdin
//     or a prompt, Ctx.ReadSecret's answer, a secret variable sent
//     before), wherever it stands in the variables, inside a longer text
//     too.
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

// shownVars is vars as --dry-run and a hook without NeedsSecrets see
// them: the secret variables by name (redactVars) and every value the
// run knows is secret replaced. byValue are the places replaced for
// their value, which runBeforeHooks gives back their real value.
func (inv *invocation) shownVars(vars map[string]any, names map[string]bool) (shown map[string]any, byValue [][]any) {
	shown = redactVars(vars, names)
	known := inv.knownSecrets()
	if len(known) == 0 {
		return shown, nil
	}
	var walk func(v any, at []any) any
	walk = func(v any, at []any) any {
		switch x := v.(type) {
		case map[string]any:
			for k, item := range x {
				x[k] = walk(item, append(append([]any{}, at...), k))
			}
		case []any:
			for i, item := range x {
				x[i] = walk(item, append(append([]any{}, at...), i))
			}
		case string:
			if known.in(x) {
				byValue = append(byValue, at)
				return redacted
			}
		}
		return v
	}
	for k, v := range shown {
		shown[k] = walk(v, []any{k})
	}
	return shown, byValue
}

// secretTexts are the values the run knows as secret, each as it was read
// and without the spaces around it.
type secretTexts map[string]bool

// knownSecrets are the run's secretTexts.
func (inv *invocation) knownSecrets() secretTexts {
	out := secretTexts{}
	for _, s := range inv.seen.secrets {
		for _, v := range []string{s, trimNewline(s), strings.TrimSpace(s)} {
			if v != "" && v != redacted {
				out[v] = true
			}
		}
	}
	return out
}

// in reports whether text holds a secret: it is one, or one of at least
// minSecretRun characters stands in it ("Bearer <token>").
func (s secretTexts) in(text string) bool {
	if s[text] {
		return true
	}
	for v := range s {
		if len(v) >= minSecretRun && strings.Contains(text, v) {
			return true
		}
	}
	return false
}

// cut is text with each secret replaced where it stands, the longest
// first (a short one only where it stands as a word).
func (s secretTexts) cut(text string) string {
	for _, v := range slices.SortedFunc(maps.Keys(s), func(a, b string) int { return cmp.Or(len(b)-len(a), strings.Compare(a, b)) }) {
		text = replaceValue(text, v, len(v) >= minSecretRun)
	}
	return strings.ReplaceAll(text, notShown, redacted)
}

// shown is shownVars without the places.
func (inv *invocation) shown(vars map[string]any, names map[string]bool) map[string]any {
	out, _ := inv.shownVars(vars, names)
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

// shownDocument is a request's document as --dry-run and a hook without
// NeedsSecrets see it: every value written in a secret argument's place,
// and every string, number and comment that holds a value the run knows is
// secret, is "[redacted]". The document that is sent stays as it is.
func (inv *invocation) shownDocument(doc string) string {
	q, _ := parser.ParseQuery(&ast.Source{Input: doc})
	marked := map[int]bool{}
	for _, l := range commandspec.SecretsIn(inv.list, q).Literals {
		marked[l.At] = true
	}
	known := inv.knownSecrets()
	if len(marked) == 0 && len(known) == 0 {
		return doc
	}
	if q == nil {
		// Not a document: the text itself is searched.
		return known.cut(doc)
	}
	raws := docToken.FindAllStringIndex(doc, -1)
	lx := lexer.New(&ast.Source{Input: doc})
	var b strings.Builder
	from := 0
	for {
		tok, err := lx.ReadToken()
		if err != nil || tok.Kind == lexer.EOF {
			break
		}
		hide := marked[tok.Pos.Start]
		switch tok.Kind {
		case lexer.String, lexer.BlockString, lexer.Comment, lexer.Int, lexer.Float:
			hide = hide || known.in(tok.Value)
		case lexer.Name:
		default:
			continue
		}
		if len(raws) == 0 {
			return known.cut(doc)
		}
		at := raws[0]
		raws = raws[1:]
		if !hide {
			continue
		}
		b.WriteString(doc[from:at[0]])
		if tok.Kind == lexer.Comment {
			b.WriteString("# " + redacted)
		} else {
			b.WriteString(`"` + redacted + `"`)
		}
		from = at[1]
	}
	b.WriteString(doc[from:])
	// A secret with a quote or a space in it, put between quotes as it is,
	// is several tokens.
	for v := range known {
		if len(v) < minSecretRun || !strings.ContainsAny(v, "\" \\\n") {
			delete(known, v)
		}
	}
	return known.cut(b.String())
}
