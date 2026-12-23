package commands

import (
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

// What an after hook made of an answer. The server's answer was checked in
// full before the hooks ran (admitAnswer); a hook may then add, drop,
// rename and reshape fields. Only what masking stands on is checked again.
// A generated command's secrets are masked at the paths its document
// selects, so a plain value where a path leads on to a secret (a team made
// into one text) is refused: nothing could tell the secret in it. What no
// path describes, a key the hook added and an object in a field that has
// no selection, is marked (output.Object.MarkAdded) and masked by field
// name (invocation.mask). A secret put under another name shows: that is
// the app's choice.

// hookedAnswer decodes and checks the data the after hooks left.
func (inv *invocation) hookedAnswer(c *call, n *answerNode, resp *Response) (any, error) {
	name := specText(c.command)
	if len(resp.Data) == 0 {
		return nil, nil
	}
	data, err := output.Decode(resp.Data)
	if err != nil {
		return nil, failure(commandspec.CodeHook, commandspec.ExitAPIError, "%s: the data an after hook left is not JSON", name)
	}
	if data == nil {
		return nil, nil
	}
	if _, ok := data.(*output.Object); !ok {
		return nil, failure(commandspec.CodeHook, commandspec.ExitAPIError, "%s: an after hook left %s as the data, which must be an object or null", name, valueKind(data))
	}
	inv.did.hooked.Store(true)
	if n == nil {
		markAdded(data)
		return data, nil
	}
	h := hookedCheck{call: c, secret: map[string]bool{}}
	for _, f := range inv.list.Secrets.Fields {
		_, field, _ := strings.Cut(f, ".")
		h.secret[output.Fold(field)] = true
	}
	if m := h.checkHooked(n, data); m != nil {
		return nil, failure(commandspec.CodeHook, commandspec.ExitAPIError, "%s: an after hook left %s at data%s, where secret fields are masked; leave an object, a list of them or null", name, m.got, m.path)
	}
	return data, nil
}

// hookedCheck is one check of a hook's data; secret are the names of the
// list's secret fields, folded.
type hookedCheck struct {
	call   *call
	secret map[string]bool
}

// checkHooked marks what no secret path describes and refuses a plain value
// that stands in place of a secret's parents.
func (h hookedCheck) checkHooked(n *answerNode, v any) *misshape {
	if len(n.sets) == 0 {
		markAdded(v)
		return nil
	}
	switch t := v.(type) {
	case nil:
		return nil
	case []any:
		return eachItem(t, func(x any) *misshape { return h.checkHooked(n, x) })
	case *output.Object:
		for _, key := range t.Keys {
			k := n.kid(key)
			if k == nil {
				t.MarkAdded(key)
				continue
			}
			k.mark(t, key)
			if m := h.checkHooked(k, t.Values[key]); m != nil {
				return m.under(specText("").field(specText(key)))
			}
		}
		return nil
	}
	if h.leadsToSecret(n) {
		return &misshape{got: valueKind(v)}
	}
	return nil
}

// leadsToSecret reports whether a secret field is selected below n: by the
// command's secret paths for its own document, else by field name.
func (h hookedCheck) leadsToSecret(n *answerNode) bool {
	if h.call.own {
		return slices.ContainsFunc(h.call.secretPaths, func(p string) bool {
			p = strings.Trim(strings.ReplaceAll(p, "[]", ""), ".")
			p = strings.ReplaceAll(p, "..", ".")
			return p != "" && (n.path == "" || strings.HasPrefix(p, n.path+"."))
		})
	}
	seen := map[*ast.Field]bool{} // a document's fragments may contain themselves
	found := false
	var walk func(set ast.SelectionSet)
	walk = func(set ast.SelectionSet) {
		eachField(set, n.frags, func(f *ast.Field) {
			if found || seen[f] {
				return
			}
			seen[f] = true
			found = h.secret[output.Fold(f.Name)]
			walk(f.SelectionSet)
		})
	}
	for _, set := range n.sets {
		walk(set)
	}
	return found
}

// markAdded marks every key of the objects a value is or lists.
func markAdded(v any) {
	switch t := v.(type) {
	case []any:
		for _, x := range t {
			markAdded(x)
		}
	case *output.Object:
		for _, key := range t.Keys {
			t.MarkAdded(key)
		}
	}
}
