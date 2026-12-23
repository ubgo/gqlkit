package commandspec

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// parts records what a list made or changed by hand lacks before anything
// of it can be read: the list itself, a nil entry FillList did not drop,
// and a command without a name.
func (ck *checker) parts() {
	if ck.list == nil {
		ck.bad("the command list is nil")
		return
	}
	for _, at := range nilParts(ck.list) {
		ck.bad("%s is nil; give it a value or remove it", at)
	}
	for i, c := range ck.list.Commands {
		if c != nil && strings.TrimSpace(c.Name) == "" {
			what := strings.TrimSpace(c.Kind + " " + c.Field)
			if what != "" {
				what = " (" + what + ")"
			}
			ck.bad("Commands[%d]%s has no Name; give it its words (\"widget list\")", i, what)
		}
	}
}

// nilParts are the places of the list that hold a nil entry, in order.
func nilParts(l *List) []string {
	out := nilKeys("Values", l.Values)
	out = append(out, nilKeys("Arguments", l.Arguments)...)
	out = append(out, nilKeys("Output.Formats", l.Output.Formats)...)
	for _, name := range slices.Sorted(maps.Keys(l.Inputs)) {
		if t := l.Inputs[name]; t != nil { // a nil type is told by checker.inputs
			out = append(out, nilItems(fmt.Sprintf("Inputs[%q].Fields", name), t.Fields)...)
		}
	}
	out = append(out, nilItems("Commands", l.Commands)...)
	for _, c := range l.Commands {
		if c == nil {
			continue
		}
		key := "command " + c.Name + ": "
		out = append(out, nilItems(key+"Args", c.Args)...)
		if c.Custom != nil {
			out = append(out, nilKeys(key+"Custom.Flags", c.Custom.Flags)...)
		}
		if c.Output != nil {
			out = append(out, nilKeys(key+"Output.Define", c.Output.Define)...)
		}
	}
	return out
}

func nilKeys[T any](at string, m map[string]*T) []string {
	var out []string
	for _, k := range slices.Sorted(maps.Keys(m)) {
		if m[k] == nil {
			out = append(out, fmt.Sprintf("%s[%q]", at, k))
		}
	}
	return out
}

func nilItems[T any](at string, items []*T) []string {
	var out []string
	for i, v := range items {
		if v == nil {
			out = append(out, fmt.Sprintf("%s[%d]", at, i))
		}
	}
	return out
}

// withoutNil is the list as the runner reads it: l itself, or a copy
// without its nil entries (FillList drops them).
func withoutNil(l *List) *List {
	if len(nilParts(l)) == 0 {
		return l
	}
	l = Clone(l)
	dropNil(l)
	for _, t := range l.Inputs {
		if t != nil {
			t.Fields = slices.DeleteFunc(t.Fields, func(f *InputField) bool { return f == nil })
		}
	}
	return l
}
