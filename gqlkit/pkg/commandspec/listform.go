package commandspec

import (
	"encoding/json"
	"strings"
)

// How a list is given, in the words of help, describe and llms.txt alike.
const (
	repeatFlag  = "repeat the flag"
	orCommas    = "or separate with commas"
	commasSplit = "separate with commas"
)

// SplitsAtCommas reports whether one word of a list argument is several items
// (List.Flags.Lists.Comma). JSON never splits.
func (l *List) SplitsAtCommas(a *Arg) bool {
	return a.PlainList() && !a.Switch() && !a.Secret && splitsAtCommas(l.Flags.Lists.Comma, a.Kind == ArgEnum)
}

// splitsAtCommas is the rule itself; choices says that the list is one of
// choices.
func splitsAtCommas(comma string, choices bool) bool {
	return comma == CommaAll || comma == CommaEnums && choices
}

// ListForm says how the items of a list argument are given: "" for one that
// is no list, or whose words alone give it, one item each.
func ListForm(l *List, a *Arg) string {
	if !a.List || a.Switch() || a.Secret {
		return ""
	}
	return listForm(a.Flag != "", l.SplitsAtCommas(a))
}

// ValueListForm is ListForm of the flag of a value on c, "" where it takes
// one text. It splits where every argument it fills does.
func ValueListForm(l *List, c *Command, name string) string {
	if !c.ValueRepeats(name) {
		return ""
	}
	splits := true
	for _, a := range c.Args {
		if a.Source != nil && a.Source.Value == name {
			splits = splits && l.SplitsAtCommas(a)
		}
	}
	return listForm(true, splits)
}

// CustomListForm is ListForm of a flag that custom command c declares; "" for
// api graphql's --var, whose NAME=VALUE never splits and whose Doc says that it
// repeats.
func CustomListForm(l *List, c *Command, name string) string {
	f := c.Custom.Flags[name]
	if f.Type != CustomFlagList || c.Name == BuiltinAPIGraphQL && name == APIFlagVar {
		return ""
	}
	return listForm(true, splitsAtCommas(l.Flags.Lists.Comma, len(f.Choices) > 0))
}

func listForm(flag, commas bool) string {
	switch {
	case flag && commas:
		return repeatFlag + ", " + orCommas
	case flag:
		return repeatFlag
	case commas:
		return commasSplit
	}
	return ""
}

// ListForID reports whether the text given as one item of a list of IDs is a
// JSON list of them: an answer's ids pasted in, never one ID. "[]" is the text
// it is, as in every list that does not split.
func ListForID(a *Arg, item string) bool {
	if !a.PlainList() || NamedType(a.Type) != "ID" || !strings.HasPrefix(strings.TrimSpace(item), "[") {
		return false
	}
	var ids []json.RawMessage
	return json.Unmarshal([]byte(item), &ids) == nil && len(ids) > 0
}
