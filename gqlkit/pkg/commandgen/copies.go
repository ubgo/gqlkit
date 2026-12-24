package commandgen

import (
	"maps"
	"slices"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// ownCopies gives the list its own copy of every slice, map and struct a hook
// may have handed over: the checks below settle them in place, and a hook may
// give one value to two commands, or use it in a second run.
func ownCopies(l *commandspec.List) {
	l.Commands = slices.Clone(l.Commands)
	for _, c := range l.Commands {
		if c == nil {
			continue
		}
		c.Args, c.Aliases, c.NoFlags, c.Examples = slices.Clone(c.Args), slices.Clone(c.Aliases), slices.Clone(c.NoFlags), slices.Clone(c.Examples)
		c.Confirm, c.Paging = copyOf(c.Confirm), copyOf(c.Paging)
		if c.Confirm != nil {
			c.Confirm.With = maps.Clone(c.Confirm.With)
		}
		if c.Output = copyOf(c.Output); c.Output != nil {
			o := c.Output
			o.Formats, o.Columns, o.Define = slices.Clone(o.Formats), slices.Clone(o.Columns), copiesOf(o.Define)
		}
		if c.Custom = copyOf(c.Custom); c.Custom != nil {
			c.Custom.Positional, c.Custom.Flags = slices.Clone(c.Custom.Positional), copiesOf(c.Custom.Flags)
		}
		for _, a := range c.Args {
			if a != nil {
				a.Choices, a.SecretFields = slices.Clone(a.Choices), slices.Clone(a.SecretFields)
				a.Bool, a.Invert, a.Fill = copyOf(a.Bool), copyOf(a.Invert), copyOf(a.Fill)
			}
		}
	}
}

func copyOf[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func copiesOf[T any](m map[string]*T) map[string]*T {
	out := maps.Clone(m)
	for k, v := range out {
		out[k] = copyOf(v)
	}
	return out
}
