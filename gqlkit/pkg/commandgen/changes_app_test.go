package commandgen

import (
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Blind test 7 (I13): a value whose default or lookup went was told as
// "not sent when left out", or not at all, where every run without it is
// exit 2. Each way a value is found for each other, filling a required and
// an optional argument, itself or by a lookup, with a flag and without.
func TestChangesOfAValue(t *testing.T) {
	t.Parallel()
	const required, optional = "type Region { id: ID! } type Query { me: Region region(name: String!): Region ok(region: ID!): Int }", "type Region { id: ID! } type Query { me: Region region(name: String!): Region ok(region: ID): Int }"
	found := map[string]func(v *commandspec.Value){
		"nothing":   func(*commandspec.Value) {},
		"a default": func(v *commandspec.Value) { v.Default = commandspec.Ptr("eu") },
		"a lookup": func(v *commandspec.Value) {
			v.Fallback = &commandspec.Fallback{Query: "{ me { id } }", Pick: ".me.id"}
		},
	}
	const needed = " is now required, unless the app's settings give it"
	want := map[bool]map[string]string{
		true: {
			"a default>nothing": needed, "a lookup>nothing": needed,
			"a default>a lookup": ` is looked up when left out, was "eu"`, "a lookup>a default": ` is "eu" when left out, was looked up`,
		},
		false: {
			"a default>nothing": ` is not sent when left out, was "eu"`, "nothing>a default": ` is "eu" when left out, was not sent`,
			"a default>a lookup": ` is not sent when left out, was "eu"`, "a lookup>a default": ` is "eu" when left out, was not sent`,
		},
	}
	for _, sdl := range []string{required, optional} {
		for _, flag := range []string{"region", ""} {
			for _, resolved := range []bool{false, true} {
				for was, before := range found {
					for now, after := range found {
						hook := func(give func(v *commandspec.Value)) func(m *Model) error {
							return func(m *Model) error {
								m.Commands = []*commandspec.Command{m.Field("ok")}
								v := &commandspec.Value{Flag: commandspec.Ptr(flag)}
								give(v)
								m.Values = map[string]*commandspec.Value{"region": v}
								if !resolved {
									return m.Fill(m.Commands[0], "region", "region")
								}
								m.Arguments = map[string]*commandspec.ListBinding{"regionId": {Resolve: &commandspec.Resolve{Uses: []string{"region"}, Query: "query($region: String!) { region(name: $region) { id } }", Pick: ".region.id"}}}
								m.Commands[0].Arg("region").Source = &commandspec.ArgSource{Resolve: "regionId"}
								m.Commands[0].Arg("region").Flag = ""
								m.Commands[0].Values = []string{"region"}
								return nil
							}
						}
						name := map[string]string{"region": "--region", "": "the value region"}[flag]
						var lists []string
						if text := want[sdl == required][was+">"+now]; text != "" {
							lists = []string{"ok get: " + name + text}
						}
						if got := lines(t, sdl, sdl, hook(before), hook(after)); !slices.Equal(got, lists) {
							t.Errorf("required %v, flag %q, resolved %v, %s for %s:\n  %s\nwant\n  %s", sdl == required, flag, resolved, now, was, strings.Join(got, "\n  "), strings.Join(lists, "\n  "))
						}
					}
				}
			}
		}
	}
}

// The settings of the whole list that a script notices are named once,
// and only where something is read or printed so.
func TestChangesOfTheListSettings(t *testing.T) {
	t.Parallel()
	const all, none = "enum E { A } scalar When type Query { ok(e: E, es: [E!], names: [String!], at: When): [Int] }", "type Query { ok(n: Int): [Int] }"
	off := func(p **bool) { *p = commandspec.Ptr(false) }
	for _, tc := range []struct {
		name    string
		set     func(l *commandspec.List)
		on, off string // switched on, and off again
		always  bool   // named whatever the commands take
	}{
		{"commas split no list", func(l *commandspec.List) { l.Flags.Lists.Comma = commandspec.CommaNone }, "commas split the values of no list, was enum lists", "commas split the values of enum lists, was no list", false},
		{"commas split every list", func(l *commandspec.List) { l.Flags.Lists.Comma = commandspec.CommaAll }, "commas split the values of every list, was enum lists", "commas split the values of enum lists, was every list", false},
		{"enums as written", func(l *commandspec.List) { off(&l.Flags.Enums.CaseInsensitive) }, "enum values and choices are taken only in the case help shows", "", false},
		{"no ages", func(l *commandspec.List) { off(&l.Flags.Time.Relative) }, "times are no longer taken as an age (7d)", "", false},
		{"no describe", func(l *commandspec.List) { off(&l.Agents.Describe) }, "describe: removed", keeps + "describe: added", true},
		{"no api graphql", func(l *commandspec.List) { off(&l.Agents.RawAPI) }, "api graphql: removed", keeps + "api graphql: added", true},
		{"the root field kept", func(l *commandspec.List) { off(&l.Output.Unwrap) }, "JSON has the root field's name around it now", "JSON is the root field's value now", true},
		{"lists whole", func(l *commandspec.List) { off(&l.Output.ListStream) }, "a list in a pipe is one JSON array now", "a list in a pipe is one JSON line per item now", true},
	} {
		for _, sdl := range []string{all, none} {
			times := func(m *Model) error {
				if a := m.Commands[0].Arg("at"); a != nil {
					a.Kind = commandspec.ArgTime
				}
				return nil
			}
			hook := hooks(times, func(m *Model) error { tc.set(m.List); return nil })
			for _, way := range []struct {
				was, now func(m *Model) error
				want     string
			}{{times, hook, tc.on}, {hook, times, tc.off}, {hook, hook, ""}} {
				var want []string
				if way.want != "" && (tc.always || sdl == all) {
					want = []string{way.want}
				}
				if got := lines(t, sdl, sdl, way.was, way.now); !slices.Equal(got, want) {
					t.Errorf("%s:\n  %s\nwant\n  %s", tc.name, strings.Join(got, "\n  "), strings.Join(want, "\n  "))
				}
			}
		}
	}
}

// Choices of a text argument and of a custom command's flag are matched as an
// enum's values are (blind test 8, J5), so the setting is named for them too.
func TestChangesOfTheCaseOfChoices(t *testing.T) {
	t.Parallel()
	const sdl = "type Query { ok(name: String, n: Int): Int }"
	exact := func(m *Model) error { m.Flags.Enums.CaseInsensitive = commandspec.Ptr(false); return nil }
	for name, tc := range map[string]struct {
		set  func(m *Model) error
		said bool
	}{
		"none":             {func(*Model) error { return nil }, false},
		"a text's":         {func(m *Model) error { m.Field("ok").Arg("name").Choices = []string{"a", "b"}; return nil }, true},
		"a whole number's": {func(m *Model) error { m.Field("ok").Arg("n").Choices = []string{"1", "2"}; return nil }, false},
		"a custom command's": {func(m *Model) error {
			m.Add(&commandspec.Command{Name: "own", Kind: commandspec.KindCustom, Summary: "Own", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Flags: map[string]*commandspec.CustomFlag{"c": {Type: commandspec.CustomFlagString, Doc: "c", Choices: []string{"a"}}}}})
			return nil
		}, true},
	} {
		if got := lines(t, sdl, sdl, tc.set, hooks(tc.set, exact)); (len(got) == 1) != tc.said {
			t.Errorf("%s choices: %q", name, got)
		}
	}
}

// Blind test 7 (I21): a value gone from the enum of a list of lists was
// not named, though the runner refuses it.
func TestChangesOfAListOfLists(t *testing.T) {
	t.Parallel()
	const sdl = "enum E { LOW HIGH } enum Less { LOW } type Query { ok(cells: [[%s!]!]!): Int }"
	got := lines(t, strings.Replace(sdl, "%s", "E", 1), strings.Replace(sdl, "%s", "Less", 1), nil, nil)
	if want := []string{"ok get: --cells no longer takes HIGH"}; !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
	if got := lines(t, strings.Replace(sdl, "%s", "Less", 1), strings.Replace(sdl, "%s", "E", 1), nil, nil); len(got) > 0 {
		t.Errorf("a value added: %q", got)
	}
}
