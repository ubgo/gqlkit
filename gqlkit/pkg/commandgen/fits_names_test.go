package commandgen

import (
	"fmt"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Blind test 6 (H13, H14, H15, H19): names that nobody can type, aliases
// that stood somewhere else than the list said, and a command that hid a
// whole group passed generation.
func TestNamesCanBeTyped(t *testing.T) {
	t.Parallel()
	alias := func(names ...string) func(m *Model) error {
		return edit("ws", func(c *commandspec.Command) { c.Aliases = names })
	}
	group := func(names ...string) func(m *Model) error {
		return func(m *Model) error { m.Groups = map[string][]string{"ws": names}; return nil }
	}
	short := func(s string) func(m *Model) error {
		return edit("ws", func(c *commandspec.Command) { c.Arg("limit").Short = s })
	}
	format := func(name string, own bool) func(m *Model) error {
		return func(m *Model) error {
			f := map[string]*commandspec.Format{name: {Kind: commandspec.FormatJSON}}
			if own {
				m.Field("ws").Output = &commandspec.CommandOutput{Define: f}
			} else {
				m.Output.Formats = f
			}
			return nil
		}
	}
	rename := func(name string) func(m *Model) error {
		return func(m *Model) error { return m.Rename("drop", name) }
	}
	add := func(name string, c commandspec.CustomSpec, args ...*commandspec.Arg) func(m *Model) error {
		return func(m *Model) error {
			c.Mode = commandspec.ModeAdd
			m.Add(&commandspec.Command{Name: name, Kind: commandspec.KindCustom, Custom: &c, Args: args})
			return nil
		}
	}
	cases := []fitCase{
		{"alias", alias("ls", "all"), "", ""},
		{"alias with its own group", alias("ws ls"), "", ""},
		{"alias in another group", alias("org ls"), `Aliases: "org ls" is not beside the command: an alias is one word in the command's group ("ls" gives "ws ls")`, ""},
		{"alias of two words", alias("look up"), `Aliases: "look up" is not beside`, ""},
		{"alias of two words at the top", edit("drop", func(c *commandspec.Command) { c.Aliases = []string{"look up"} }), `("up" gives "up")`, ""},
		{"group alias", group("w"), "", ""},
		{"group alias of two words", group("w s"), `Groups["ws"]: "w s" is not one word; a group's other name stands beside it`, ""},
		{"a command over a group", rename("ws"), `command "ws" (mutation drop) is also the group of "ws list" (query ws)`, ""},
		{"an added command over a group", add("ws", commandspec.CustomSpec{}), `command "ws" (custom ws) is also the group of "ws list"`, ""},
		{"an alias over a group", func(m *Model) error {
			m.Field("drop").Aliases = []string{"ws"}
			return nil
		}, `command "ws" (mutation drop) is also the group of "ws list"`, ""},
		{"a group under a generated command", rename("me get now"), "", ""},
		{"capitals and letters", rename("Löschen Log-In"), "", ""},
		{"digits and signs", rename("v2 a.b_c:d"), "", ""},
		{"add with arguments", add("nuke", commandspec.CustomSpec{}, &commandspec.Arg{Name: "id", Var: "id", Type: "ID!", Kind: commandspec.ArgString, Flag: "id"}), "Custom: mode add takes Positional and Flags, not Args (id); on a generated command, use replace or wrap", ""},
		{"add with a format flag", func(m *Model) error {
			if err := add("nuke", commandspec.CustomSpec{})(m); err != nil {
				return err
			}
			m.Command("nuke").Output = &commandspec.CommandOutput{FormatFlag: "format"}
			return nil
		}, "Output.FormatFlag: mode add takes no --format from it; name the flag in Custom.Flags", ""},
		{"replace with a format flag", edit("drop", func(c *commandspec.Command) {
			c.Custom, c.Output = &commandspec.CustomSpec{Mode: commandspec.ModeReplace}, &commandspec.CommandOutput{FormatFlag: "format"}
		}), "", ""},
		{"add on a generated command", edit("drop", func(c *commandspec.Command) { c.Custom = &commandspec.CustomSpec{Mode: commandspec.ModeAdd} }), "not Args (id, force, note)", ""},
		{"replace on a generated command", edit("drop", func(c *commandspec.Command) { c.Custom = &commandspec.CustomSpec{Mode: commandspec.ModeReplace} }), "", ""},
		{"a global flag that fills nothing", edit("ws", func(c *commandspec.Command) { c.Arg("limit").Global = "size" }), `argument limit: Global: "size" fills nothing; only limit does`, ""},
		{"a short form of no flag", edit("ws", func(c *commandspec.Command) { c.Arg("limit").Flag, c.Arg("limit").Short = "", "n" }), "argument limit: Short: -n needs a flag", ""},
		{"a value's short form of no flag", func(m *Model) error {
			m.Values = map[string]*commandspec.Value{"v": {Flag: commandspec.Ptr(""), Short: "v"}}
			return nil
		}, `Values["v"].Short: -v needs a flag`, ""},
		{"a column of no width", edit("me", func(c *commandspec.Command) {
			c.Output = &commandspec.CommandOutput{Columns: []commandspec.Column{{Title: "A", Path: ".id", Width: -1}}}
		}), "Output: column A: Width: -1; it must be 0 (no limit) or more", ""},
		{"an empty value name", func(m *Model) error { m.Values = map[string]*commandspec.Value{"": {}}; return nil }, `Values[""]: a name is needed`, ""},
	}
	for _, own := range []bool{false, true} {
		cases = append(cases, fitCase{fmt.Sprintf("format, own %v", own), format("csv-2", own), "", ""})
		for bad, why := range map[string]string{"": "is empty", "a b": "holds a blank", "-x": "starts with a dash"} {
			cases = append(cases, fitCase{fmt.Sprintf("format %q, own %v", bad, own), format(bad, own), fmt.Sprintf("the format name %q %s", bad, why), ""})
		}
	}
	for _, s := range []string{"n", "N", "1", "?"} {
		cases = append(cases, fitCase{"short " + s, short(s), "", ""})
	}
	for _, s := range []string{"-", " ", "é", "nn", "\t"} {
		cases = append(cases, fitCase{fmt.Sprintf("short %q", s), short(s), fmt.Sprintf("Short %q must be one letter", s), ""})
	}
	// Every place a word of a command line is named × every word no shell or
	// cobra passes on.
	for bad, why := range map[string]string{"-x": "starts with a dash", "a\x01": "holds a control character", "a$b": `holds "$"`, "a;b": `holds ";"`, "a'b": `holds "'"`, "a*": `holds "*"`, "a|b": `holds "|"`, "(a": `holds "("`} {
		cases = append(cases,
			fitCase{fmt.Sprintf("name %q", bad), rename("box " + bad), why, ""},
			fitCase{fmt.Sprintf("group name %q", bad), rename(bad + " one"), why, ""},
			fitCase{fmt.Sprintf("alias %q", bad), alias(bad), why, ""},
			fitCase{fmt.Sprintf("group alias %q", bad), group(bad), why, ""},
		)
	}
	cases = append(cases, fitCase{"empty alias", alias(""), "is empty", ""}, fitCase{"empty group alias", group(""), "is empty", ""})
	runFits(t, fitsSDL, cases)
}
