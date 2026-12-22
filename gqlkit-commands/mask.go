package commands

import (
	"maps"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
)

// masks reports whether a format masks secret fields.
func masks(f commandspec.Format) bool {
	switch f.Kind {
	case commandspec.FormatJSON, commandspec.FormatYAML, commandspec.FormatTable:
		return true
	}
	return false
}

// showSecrets reports whether secrets print unmasked for a command.
func (inv *invocation) showSecrets(c *commandspec.Command, f commandspec.Format) bool {
	if inv.forceMask() {
		// The app's mask mode (an agent at the keyboard) masks in every
		// format, over --show-secrets and Command.Secrets SecretsShow.
		return false
	}
	if inv.g.showSecrets || !masks(f) {
		return true
	}
	// SecretsShow shows real values in the formats made to hand values
	// over; the table still masks.
	return c != nil && c.Secrets == commandspec.SecretsShow && f.Kind != commandspec.FormatTable
}

// forceMask reports whether the app turned its mask mode on for this run
// (Options.MaskSecrets).
func (inv *invocation) forceMask() bool {
	return inv.app.opts.MaskSecrets != nil && inv.app.opts.MaskSecrets()
}

// mask returns an answer with its secret fields masked (in place, except a
// scalar answer that is itself secret).
func (inv *invocation) mask(c *commandspec.Command, data any) any {
	text := inv.list.Secrets.Mask
	switch {
	case c == nil && !inv.forceMask():
		return data // api graphql: raw answers outside the mask mode
	case c == nil:
		// The runner has no schema, so every field named like a secret one.
		keys, when := inv.secretKeys(inv.list.Secrets.Fields)
		output.MaskKeysWhen(data, keys, when, text)
		return data
	}
	data = output.MaskWhen(data, c.SecretPaths, c.SecretWhen, text)
	if inv.g.selectSet != "" {
		// The person's own selection: the paths above are the default's.
		keys, when := inv.secretKeys(c.SelectSecrets)
		output.MaskKeysWhen(data, keys, when, text)
	}
	return data
}

// secretKeys is the answer keys that hold secret fields (List.Secrets
// entries), with the Boolean key beside each one that decides it. An alias
// in the document written by hand (inv.written) is followed: "v: value" is
// as secret as value. A condition counts only when it cannot be mistaken:
// the name is not in Secrets.AlwaysMask, and no alias puts another field
// under the condition's key.
func (inv *invocation) secretKeys(fields []string) (map[string]bool, map[string]string) {
	keys, when := map[string]bool{}, map[string]string{}
	for _, f := range fields {
		_, name, _ := strings.Cut(f, ".")
		keys[name] = true
		if w := inv.list.Secrets.When[f]; w != "" {
			when[name] = w
		}
	}
	for _, name := range inv.list.Secrets.AlwaysMask {
		delete(when, name)
	}
	aliased := map[string]bool{}
	for _, a := range inv.aliases() {
		if keys[a.name] {
			w := when[a.name]
			if keys[a.alias] && when[a.alias] != w {
				w = ""
			}
			keys[a.alias], when[a.alias] = true, w
		}
		aliased[a.alias] = true
	}
	maps.DeleteFunc(when, func(_, w string) bool { return aliased[w] })
	return keys, when
}

// alias is a field asked for under another key.
type alias struct{ alias, name string }

// aliases are the aliases of the document the person wrote (api graphql,
// --select). A document that does not parse has none: the server refuses
// it.
func (inv *invocation) aliases() []alias {
	if inv.written == "" {
		return nil
	}
	q, err := parser.ParseQuery(&ast.Source{Input: inv.written})
	if err != nil {
		return nil
	}
	var out []alias
	var walk func(set ast.SelectionSet)
	walk = func(set ast.SelectionSet) {
		for _, s := range set {
			switch v := s.(type) {
			case *ast.Field:
				if v.Alias != v.Name {
					out = append(out, alias{v.Alias, v.Name})
				}
				walk(v.SelectionSet)
			case *ast.InlineFragment:
				walk(v.SelectionSet)
			}
		}
	}
	for _, op := range q.Operations {
		walk(op.SelectionSet)
	}
	for _, f := range q.Fragments {
		walk(f.SelectionSet)
	}
	return out
}
