package commandspec

import (
	"encoding/json"
	"slices"
	"time"
	"unicode"
)

// Words are the choices a text is matched against, read once: a list of a
// thousand items is then not compared with each of a thousand choices.
type Words struct {
	exact map[string]bool
	folds map[string][]string // by their text in one case, nil where case counts
}

// WordsOf are choices as MatchChoice reads them.
func WordsOf(choices []string, fold bool) Words {
	w := Words{exact: make(map[string]bool, len(choices))}
	if fold {
		w.folds = make(map[string][]string, len(choices))
	}
	for _, ch := range choices {
		if w.exact[ch] {
			continue
		}
		w.exact[ch] = true
		if fold {
			w.folds[foldText(ch)] = append(w.folds[foldText(ch)], ch)
		}
	}
	return w
}

// Match is the choice s names: the one written exactly so, else, with fold,
// the one it is in another case. A word that could be two of them (Low, of
// low and LOW) names none.
func (w Words) Match(s string) (string, bool) {
	if w.exact[s] {
		return s, true
	}
	if same := w.folds[foldText(s)]; len(same) == 1 {
		return same[0], true
	}
	return "", false
}

// foldText is one text for all that strings.EqualFold calls equal.
func foldText(s string) string {
	out := []rune(s)
	for i, r := range out {
		least := r
		for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
			least = min(least, f)
		}
		out[i] = least
	}
	return string(out)
}

// MatchChoice is Match of one text.
func MatchChoice(choices []string, s string, fold bool) (string, bool) {
	return WordsOf(choices, fold).Match(s)
}

// Choices are the choices of an argument, read once for all the texts given
// for it.
type Choices struct {
	none bool
	own  Words
	enum *Words // every value of the enum, where the argument is of one
	// byValue has the first choice of each value of a kind that is no word.
	byValue map[any]string
	value   func(s string) (any, bool)
}

// ChoicesOf reads argument a's choices, ages from now; named is the list's
// TypesNamed, kept by a caller that reads the choices of many arguments.
//
// A text's or an enum's are words, in any case where the list says so. An
// enum's word is read as a value of the enum first: Choices may leave out
// one of two values that differ only in case, and that one is refused, not
// sent as the other. Any other kind's are values, however they are written:
// 05 and 5, a time in another zone, an age and the time it means.
func ChoicesOf(l *List, named func(name string) *InputField, a *Arg, now time.Time) *Choices {
	c := &Choices{none: len(a.Choices) == 0}
	if c.none {
		return c
	}
	switch a.Kind {
	case ArgTime, ArgDate:
		c.value = func(s string) (any, bool) {
			t, ok := ReadTime(s, a.Kind, IsTrue(l.Flags.Time.Relative), now)
			return timeKey(t), ok
		}
	case ArgInt, ArgFloat:
		c.value = func(s string) (any, bool) {
			v, ok := ReadWord(a.Kind, s)
			if n, exact := v.(json.Number); exact {
				v, _ = n.Float64()
			}
			return v, ok
		}
	default:
		fold := IsTrue(l.Flags.Enums.CaseInsensitive)
		c.own = WordsOf(a.Choices, fold)
		if name := NamedType(a.Type); fold && !slices.Contains(plainScalars, name) {
			if t := named(name); t != nil && t.Kind == ArgEnum {
				all := WordsOf(t.Choices, true)
				c.enum = &all
			}
		}
		return c
	}
	c.own = WordsOf(a.Choices, false)
	c.byValue = make(map[any]string, len(a.Choices))
	for _, ch := range a.Choices {
		if v, ok := c.value(ch); ok {
			if _, has := c.byValue[v]; !has {
				c.byValue[v] = ch
			}
		}
	}
	return c
}

// Take is the choice that s, a text of the argument's kind, names (s itself
// where it has none), and whether there is one.
func (c *Choices) Take(s string) (choice string, ok bool) {
	switch {
	case c.none:
		return s, true
	case c.value != nil:
		if v, isOne := c.value(s); isOne {
			if choice, ok = c.byValue[v]; ok {
				return choice, true
			}
		}
		return c.own.Match(s)
	case c.enum == nil || c.own.exact[s]:
		return c.own.Match(s)
	}
	v, ok := c.enum.Match(s)
	return v, ok && c.own.exact[v]
}

// TakesChoice is Take of one text.
func TakesChoice(l *List, a *Arg, s string, now time.Time) (choice string, ok bool) {
	return ChoicesOf(l, l.TypesNamed(), a, now).Take(s)
}
