package commands

import (
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/jqx"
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
