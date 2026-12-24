package commandspec

import (
	"regexp"
	"slices"
	"strings"
)

// jqWord is a name in a jq expression.
var jqWord = regexp.MustCompile(`[A-Za-z_]\w*`)

// conditionLooksUp reports whether the condition of c's confirmation may read
// an argument that a value or a lookup fills, which a dry run cannot judge.
func conditionLooksUp(c *Command) bool {
	words := jqWord.FindAllString(c.Confirm.When, -1)
	return slices.ContainsFunc(c.Args, func(a *Arg) bool {
		if a.Source == nil {
			return false
		}
		names := append(strings.Split(a.Field, "."), a.Var)
		return c.Confirm.If != nil || slices.ContainsFunc(names, func(n string) bool { return slices.Contains(words, n) })
	})
}

// conditionText says when a conditional confirmation asks.
func conditionText(c *Confirm) string {
	if c.If != nil {
		return ConfirmInCode + " decides"
	}
	return "only when the jq expression `" + strings.NewReplacer("\r", " ", "\n", " ").Replace(c.When) + "` is true of the variables, defaults included"
}
