package commandgen

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// checkAdded checks a command the app writes in Go: its words, its flags and
// the names both get in the struct its handler is given.
func checkAdded(c *commandspec.Command) error {
	x := c.Custom
	words, err := customWords(c)
	if err != nil {
		return err
	}
	if x.Passthrough && slices.ContainsFunc(words, func(w customWord) bool { return w.list }) {
		return errors.New("Custom.Passthrough and a list in Custom.Positional do not go together: both take every word")
	}
	var errs []error
	for _, name := range sortedKeys(x.Flags) {
		f := x.Flags[name]
		if f == nil {
			errs = append(errs, fmt.Errorf("Custom.Flags[%q] is nil", name))
			continue
		}
		if _, ok := customTypes[f.Type]; !ok {
			errs = append(errs, fmt.Errorf("Custom.Flags[%q].Type %q is not one of %s", name, f.Type, strings.Join(commandspec.CustomFlagValues, ", ")))
		} else if len(f.Choices) > 0 && f.Type != commandspec.CustomFlagString && f.Type != commandspec.CustomFlagList {
			errs = append(errs, fmt.Errorf("Custom.Flags[%q].Choices are for the types string and strings, and it is %s", name, f.Type))
		}
	}
	return errors.Join(append(errs, sameVariables(c, words))...)
}

// customTypes are the Go types of the flags of a command written in Go.
var customTypes = map[string]string{
	commandspec.CustomFlagString: "string", commandspec.CustomFlagBool: "bool", commandspec.CustomFlagInt: "int",
	commandspec.CustomFlagList: "[]string", commandspec.CustomFlagDuration: "time.Duration",
}

// customWord is one word of a command written in Go: "KEY", "[KEY]",
// "KEY...".
type customWord struct {
	name           string
	optional, list bool
}

func readWord(text string) (customWord, bool) {
	w := customWord{name: text}
	if in, ok := strings.CutPrefix(text, "["); ok {
		if w.name, ok = strings.CutSuffix(in, "]"); !ok {
			return w, false
		}
		w.optional = true
	}
	w.name, w.list = strings.CutSuffix(w.name, "...")
	return w, commandspec.FlagPattern.MatchString(w.name)
}

// customWords are the words of a command written in Go. An optional one
// stands after the required ones, and a list last.
func customWords(c *commandspec.Command) ([]customWord, error) {
	var out []customWord
	for i, text := range c.Custom.Positional {
		w, ok := readWord(text)
		switch {
		case !ok:
			return nil, fmt.Errorf("Custom.Positional %q is not a word: write KEY, [KEY], or KEY... for a list", text)
		case w.list && i != len(c.Custom.Positional)-1:
			return nil, fmt.Errorf("Custom.Positional %q is a list, which must be the last", text)
		case !w.optional && i > 0 && out[i-1].optional:
			return nil, fmt.Errorf("Custom.Positional %q is required and stands after an optional one", text)
		}
		out = append(out, w)
	}
	return out, nil
}

// sameVariables refuses two names of a command written in Go that give one
// Go name ("a-b" and "a_b").
func sameVariables(c *commandspec.Command, words []customWord) error {
	was := map[string]string{}
	if c.Custom.Passthrough {
		was["Passthrough"] = "Custom.Passthrough"
	}
	names := sortedKeys(c.Custom.Flags)
	for _, w := range words {
		names = append(names, w.name)
	}
	slices.Sort(names)
	for _, n := range names {
		if other, has := was[goName(n)]; has {
			return fmt.Errorf("the names %s and %s of Custom are one name in Go, %s; rename one", other, n, goName(n))
		}
		was[goName(n)] = n
	}
	return nil
}
