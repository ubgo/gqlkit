package shape

import (
	"errors"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// listVerb is the verb of the shop's list commands: "widget ls", as the
// shell's ls.
const listVerb = "ls"

// Names gives the commands the names people type: the shop's verbs, a
// group alias, a list alias, and a name for the operations the
// generator's names do not fit.
// ds:def id=shaping-names-vhuznjwr
func Names(m *commandgen.Model) error {
	for field, name := range map[string]string{
		"widgets":        "widget " + listVerb,
		"tagWidgets":     "widget tag",
		"archiveWidgets": "widget archive",
		"widgetCount":    "widget count",
		"salesReport":    "report sales",
		"help":           "help-topic",
	} {
		// Rename fails naming the field when the schema no longer has it.
		if err := m.Rename(field, name); err != nil {
			return err
		}
	}
	// A bare `shop widget` runs `widget ls`; `shop w ls` is `shop widget ls`.
	m.ListVerb = listVerb
	m.Groups = map[string][]string{"widget": {"w"}}
	return errors.Join(
		m.Edit("widgets", func(c *commandspec.Command) error {
			c.Aliases = []string{commandspec.DefaultQueryList} // widget list still works
			return nil
		}),
		m.Edit("salesReport", func(c *commandspec.Command) error {
			c.Arg("help").Flag = "explain" // --help is cobra's: the generator said --arg-help
			return nil
		}),
	)
}

// Positions takes ids and tags by position: `shop widget get w1`,
// `shop widget tag sale w1 w2`. A name ending in ... takes the rest.
// ds:def id=shaping-positions-meudztve
func Positions(m *commandgen.Model) error {
	return errors.Join(
		m.Edit("widget", func(c *commandspec.Command) error { return m.Positional(c, "id") }),
		m.Edit("deleteWidget", func(c *commandspec.Command) error { return m.Positional(c, "id") }),
		m.Edit("tagWidgets", func(c *commandspec.Command) error { return m.Positional(c, "tag", "ids...") }),
	)
}

// Flags shapes single flags: a short form, a default that is sent, and one
// switch for the two sort orders.
// ds:def id=shaping-flags-k2v7qd4m
func Flags(m *commandgen.Model) error {
	return errors.Join(
		m.Edit("widgets", func(c *commandspec.Command) error {
			c.Arg("color").Short = "c"
			sort := c.Arg("sort")
			sort.Bool = &commandspec.BoolMap{Flag: "newest", True: "NEWEST", False: "NAME"}
			return nil
		}),
		m.Edit("createWidget", func(c *commandspec.Command) error {
			c.Arg("input.color").Default = "GREEN"
			return nil
		}),
	)
}

// Safety asks before the mutations that lose data: always before every widget
// of a color is archived, and before a delete only when the app's
// DeletesOrders (main.go) says so.
// ds:def id=shaping-safety-stpyuqf6
func Safety(m *commandgen.Model) error {
	return errors.Join(
		m.Edit("archiveWidgets", func(c *commandspec.Command) error {
			c.Confirm = &commandspec.Confirm{Message: "Archive the {color} widgets?"}
			return nil
		}),
		m.Edit("deleteWidget", func(c *commandspec.Command) error {
			c.Confirm = &commandspec.Confirm{Message: "Delete widget {id} and the orders that name it?", If: "DeletesOrders"}
			return nil
		}),
	)
}

// Trim leaves out what nobody should type: a mutation the API team never
// described is not ready for the command line, the demo reset stays
// callable but out of help, and the plain-text report loses the flags
// that only make sense on JSON.
// ds:def id=shaping-trim-s8f9bu74
func Trim(m *commandgen.Model) error {
	var undescribed []*commandspec.Command
	for _, c := range m.Commands {
		if op := m.Operation(c); op != nil && op.Kind == commandspec.KindMutation && op.Field.Description == "" {
			undescribed = append(undescribed, c)
		}
	}
	for _, c := range undescribed { // collected first: Remove changes m.Commands
		m.Remove(c)
	}
	return errors.Join(
		m.Edit("resetDemo", func(c *commandspec.Command) error {
			c.Hidden = true
			return nil
		}),
		m.Edit("salesReport", func(c *commandspec.Command) error {
			c.NoFlags = []string{commandspec.FlagJQ, commandspec.FlagJSON}
			return nil
		}),
	)
}
