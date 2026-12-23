package commands

import (
	"strings"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/jqx"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// confirmAsks reports whether a command's confirmation asks for a request
// with these variables: always without a condition, as Confirm.If says, or
// when any result of Confirm.When is true (jqx.Any: `.roles[] == "owner"`
// gives one per role). A When that fails refuses the run: a guard never
// lets one through because it could not be worked out.
func confirmAsks(c *commandspec.Command, vars map[string]any) (bool, error) {
	switch {
	case c.Confirm.If != nil:
		return c.Confirm.If(vars), nil
	case c.Confirm.When == "":
		return true, nil
	}
	asks, err := jqx.Any(c.Confirm.When, vars, nil)
	if err != nil {
		// The app's expression failed, not the API: nothing was sent.
		return false, underPrefix(commandspec.CodeInternal, commandspec.ExitAPIError, errPrefix+specText(c.Name)+": Confirm.When: ", err)
	}
	return asks, nil
}

// withDefaults is a copy of a call's variables with each argument left
// out that has a default (the schema's, or a hook's) set to it: a field of
// an input object only where the object is sent.
func withDefaults(c *commandspec.Command, vars map[string]any) map[string]any {
	out, _ := output.Clone(vars).(map[string]any)
	if out == nil {
		out = map[string]any{}
	}
	for _, a := range c.Args {
		if a.Default == nil || a.Source != nil {
			continue
		}
		if _, ok := getVar(out, a); ok {
			continue
		}
		if a.Field != "" {
			parts := strings.Split(a.Field, ".")
			parent := &commandspec.Arg{Var: a.Var, Field: strings.Join(parts[:len(parts)-1], ".")}
			p, _ := getVar(out, parent)
			if _, isObj := p.(map[string]any); !isObj {
				continue // the object is not sent: the server applies no field default
			}
		}
		setVar(out, a, output.Clone(a.Default))
	}
	return out
}
