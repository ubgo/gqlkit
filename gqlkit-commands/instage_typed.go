package commands

import (
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// admitTypedValues reads what a value's typed flag names, once, where an argument of
// c that the value fills takes a file or JSON: every reader of the run, a
// lookup too, gets the text and not the name. open are the arguments nobody
// gave; the generator refuses a value that fills a file and another kind.
func (sc *valueScope) admitTypedValues(g *gathered, c *commandspec.Command, open []*commandspec.Arg) error {
	for _, a := range c.Args {
		if a.Source == nil || !a.File && !takesJSON(a) || !sc.typed(a.Source.Value) {
			continue
		}
		name := a.Source.Value
		if own, _ := kept(sc.cache, sc.cache.values, name); own.read || !slices.Contains(open, a) && len(filledBy(c, name)) == 1 {
			continue
		}
		rv, err := sc.valueOfFlag(sc.list.Values[name])
		if err != nil {
			return err
		}
		if own := slices.IndexFunc(filledBy(c, name), func(o *commandspec.Arg) bool { return sc.list.SharesFlag(o, name) }); own >= 0 && !a.PlainList() {
			// The flag is an argument's own too, which has read it.
			if x, ok := getVar(g.vars, filledBy(c, name)[own]); ok {
				rv.v, rv.read = textOf(x), true
				rv.words = []string{rv.v}
				sc.cache.keepValue(name, rv)
				continue
			}
		}
		words := slices.Clone(rv.words)
		if a.PlainList() {
			words = slices.Clone(commandspec.ListItems(sc.list, a, words))
		}
		for i, s := range words {
			if commandspec.EmptyItem(sc.list, a, s) {
				return emptyItem(sc.labelOf(a))
			}
			if words[i], err = sc.typedText(a, inText, s); err != nil {
				return err
			}
		}
		rv.v, rv.words, rv.read = strings.Join(words, ","), words, true
		sc.cache.keepValue(name, rv)
	}
	return nil
}
