package commands

import (
	"slices"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/jqx"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
)

// resolve runs a resolver (cached per run unless cache is "none") and
// returns the argument's value. In a dry run it records the lookup and
// returns a placeholder.
func (inv *invocation) resolve(key string) (any, error) {
	b := inv.list.Arguments[key]
	if b == nil || b.Resolve == nil {
		return nil, internal(`the list has no resolver "%s"`, specText(key))
	}
	r := b.Resolve
	if err := checkLookupDocument("the lookup", key, r.Query); err != nil {
		return nil, err
	}
	if r.Cache != commandspec.CacheNone || inv.g.dryRun {
		unlock, err := inv.busy.lock(inv.ctx, waitKey{waitResolver, key})
		if err != nil {
			return nil, err
		}
		defer unlock()
	}
	if x, ok := kept(inv.cache, inv.cache.resolved, key); ok && r.Cache != commandspec.CacheNone {
		return x, nil
	}
	uses := map[string]any{}
	for _, u := range r.Uses {
		rv, err := inv.value(u, true)
		if err != nil {
			return nil, err
		}
		uses[u] = rv.v
	}
	vars, err := inv.docVars(r.Query, r.Uses)
	if err != nil {
		return nil, err
	}
	if inv.g.dryRun {
		// Listed once per lookup the real run sends: the placeholder is
		// cached as a real value is (a replaced command's Call reuses it).
		inv.cache.list(dryLookup{Resolve: key, Document: inv.shownDocument(r.Query, nil), Variables: inv.shownRaw(r.Query, vars)})
		x := inv.standIn("resolved:" + key)
		keep(inv.cache, inv.cache.resolved, key, any(x))
		return x, nil
	}
	ans, err := inv.send(inv.admitRaw(commandspec.ResolveCommand+key, r.Query, vars))
	if err != nil {
		return nil, err
	}
	res, err := jqx.Run(r.Pick, output.Plain(ans.data), uses)
	if err != nil {
		return nil, err
	}
	if len(res) != 1 || res[0] == nil {
		if r.NotFound == "" {
			return nil, failure(commandspec.CodeNotFound, commandspec.ExitNotFound, "nothing found for %s", specText(key))
		}
		return nil, notFound(r.NotFound, uses)
	}
	keep(inv.cache, inv.cache.resolved, key, res[0])
	return res[0], nil
}

// checkLookupDocument refuses a lookup's document that is not one operation,
// or does more than read, before anything is sent. The generator refuses one
// in a list; Go code may have written this one.
func checkLookupDocument(what specText, name, doc string) error {
	if commandspec.OperationsFault(doc) != "" {
		return usage("the document of %s %s cannot be sent: %s", what, codeName(name), documentText(commandspec.OperationsFault(doc)))
	}
	if commandspec.LookupFault(doc) != "" {
		return internal("the document of %s %s cannot be sent: %s", what, codeName(name), specText(commandspec.LookupFault(doc)))
	}
	return nil
}

// docVars returns the variables a document declares, filled from the
// resolved values of the same name; uses are values that must be set.
func (inv *invocation) docVars(doc string, uses []string) (map[string]any, error) {
	q, err := parser.ParseQuery(&ast.Source{Input: doc})
	if err != nil {
		return nil, internal("a lookup's document does not parse")
	}
	vars := map[string]any{}
	for _, op := range q.Operations {
		for _, vd := range op.VariableDefinitions {
			if _, isValue := inv.list.Values[vd.Variable]; !isValue {
				continue
			}
			rv, err := inv.value(vd.Variable, needed(vd) || slices.Contains(uses, vd.Variable))
			if err != nil {
				return nil, err
			}
			if rv.set {
				if vars[vd.Variable], err = inv.admitLookupVar(vd, rv); err != nil {
					return nil, err
				}
			}
		}
	}
	return vars, nil
}

// fill replaces {name} placeholders from vars, each value so that it cannot
// act on the terminal or pass for the text around it (output.Visible).
func fill(msg string, vars map[string]any) string {
	return commandspec.Placeholder.ReplaceAllStringFunc(msg, func(m string) string {
		if x, ok := vars[m[1:len(m)-1]]; ok {
			return output.Visible(textOf(x))
		}
		return m
	})
}
