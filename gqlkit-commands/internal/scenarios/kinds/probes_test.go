package kinds_test

import (
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/hooks"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

func kindsProbes() []h.Probe {
	arg := hooks.ArgProbe
	byDefault := func(v any) func(a *commandspec.Arg) { return func(a *commandspec.Arg) { a.Default = v } }
	return []h.Probe{
		arg("K56: a decimal for a list of lists of Int", "setGrid", "f", "5.0", byDefault("5.0")),
		arg("K9, K68: an age as a page once showed it", "find", "at", "is not a time", byDefault("7d ago")),
		arg("K18: Required taken off", "setGrid", "f", "f", func(a *commandspec.Arg) { a.Required = false }),
		arg("ok: a default out of the enum", "widgets", "color", "GREEN", byDefault("GREEN")),
		arg("ok: a word for a number", "widgets", "first", "ten", byDefault("ten")),
		arg("ok: a switch on an enum that sends no value of it", "widgets", "color", "GREEN", func(a *commandspec.Arg) { a.Bool = &commandspec.BoolMap{Flag: "red", True: "RED", False: "GREEN"} }),
	}
}
