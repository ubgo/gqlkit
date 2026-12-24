package commandgen

import (
	"fmt"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// What two steps of the hooks say about one argument, whichever ran first.
// A helper only records what it was asked; the pairs that cannot both hold
// are found here, after the hooks, so no step quietly undoes another one.

// fill is how m.Fill or m.FillAll filled an argument.
type fill struct {
	// by is the helper, "m.Fill" or "m.FillAll".
	by string
	// flag is the flag the argument had: a secret gets it back, for
	// --<flag>-stdin.
	flag string
}

// fillArg makes value fill argument a. The flag the generator gave it goes;
// one a hook chose stays, a person's way to give the value for one run.
func (g *generator) fillArg(c *commandspec.Command, a *commandspec.Arg, value, by string) error {
	was, filled := g.filled[a]
	switch s := a.Source; {
	case s == nil || s.Value == value:
	case !filled || s.Resolve != "":
		return fmt.Errorf("%s %s: argument %s is filled by the %s, which a hook set (Arg.Source), and by the value %s: keep one, or set Source after %s to fill this command's otherwise", helperName(by), c.Name, a.Name, sourceText(s), value, by)
	case by == byFillAll && was.by == byFill:
		return fmt.Errorf("%s: argument %s of %s is filled by the value %s (%s), and by the value %s: keep one, or call %s after %s to fill this command's otherwise", helperName(by), a.Name, c.Name, s.Value, was.by, value, was.by, by)
	}
	a.Source = &commandspec.ArgSource{Value: value}
	if !filled {
		was.flag = a.Flag
	}
	was.by = by
	g.filled[a] = was
	if !g.byHook(a) {
		a.Flag = ""
	}
	return nil
}

// byFill and byFillAll are the helpers that fill an argument.
const (
	byFill    = "m.Fill"
	byFillAll = "m.FillAll"
)

// helperName is a helper as its own errors begin: Fill.
func helperName(by string) string { return by[len("m."):] }

// settleArgs refuses what two steps of the hooks ask of one argument and
// cannot both hold, naming both, and gives a filled secret its flag back.
func (g *generator) settleArgs(c *commandspec.Command) error {
	for _, a := range c.Args {
		// Before a filled secret gets its flag back, which no hook named.
		if name, setting := mappingFlag(a); name != "" && a.Flag != "" && g.byHook(a) && a.Flag != name {
			return bothAsk(c, a, fmt.Sprintf("Flag names its flag --%s", a.Flag), fmt.Sprintf("%s names it --%s", setting, name), "keep one")
		}
		flagFromMapping(a)
		f, filled := g.filled[a]
		if filled && a.Source == nil && a.Flag == "" && f.flag != "" {
			a.Flag = f.flag
			g.pending = append(g.pending, pendingNote{field: c.Field, text: fmt.Sprintf("%s filled the argument %s, and a hook set its Source to nil after: it has its own flag --%s back, and no value fills it", f.by, a.Name, a.Flag)})
		}
		if filled = filled && a.Source != nil; filled {
			if a.Secret && a.Flag == "" {
				a.Flag = f.flag // mounted as --<flag>-stdin alone
			}
			if a.Positional > 0 {
				return bothAsk(c, a, "m.Positional takes it as a word", fmt.Sprintf("%s fills it from the %s", f.by, sourceText(a.Source)), "keep one")
			}
			if a.Short != "" && a.Flag == "" {
				return bothAsk(c, a, fmt.Sprintf("Short gives it -%s", a.Short), fmt.Sprintf("%s fills it from the %s and takes its flag away", f.by, sourceText(a.Source)), "set Flag too, or drop Short")
			}
			if a.Flag == "" {
				a.HiddenFlag = false // no flag is as hidden as one can be
			}
		}
	}
	return nil
}

// bothAsk is the error for two settings of one argument that cannot both
// hold.
func bothAsk(c *commandspec.Command, a *commandspec.Arg, one, other, do string) error {
	return fmt.Errorf("command %s: argument %s: %s, and %s: %s", c.Name, a.Name, one, other, do)
}

// mappingFlag is the flag an argument's Invert or Bool names, and which of
// them does.
func mappingFlag(a *commandspec.Arg) (name, setting string) {
	switch {
	case a.Invert != nil && a.Invert.Flag != "":
		return a.Invert.Flag, "Invert.Flag"
	case a.Bool != nil && a.Bool.Flag != "":
		return a.Bool.Flag, "Bool.Flag"
	}
	return "", ""
}

// limitTaken refuses a Short or a HiddenFlag on the page-size argument that
// the runner's --limit fills: the argument's own flag is not mounted, and
// what the hook asked of it would be lost.
func limitTaken(c *commandspec.Command, a *commandspec.Arg) error {
	asks := ""
	switch {
	case a.Short != "":
		asks = "Short gives it -" + a.Short
	case a.HiddenFlag:
		asks = "HiddenFlag hides it"
	default:
		return nil
	}
	return bothAsk(c, a, asks, "m.Page gives its --limit to the runner's own flag", "set the runner's (Config.Flags and Options.Flags), or name this one another Flag")
}
