package shape

import (
	"fmt"
	"slices"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

// Mistake names one wrong change to the shop's options, for `go run ./gen
// -mistake <name>`: each shows the error generation fails with, so the
// guide quotes real text and the tests keep it true.
type Mistake string

// The mistakes gen/main.go can make.
const (
	// MistakeDropRequired filters out a required argument.
	MistakeDropRequired Mistake = "drop-required"
	// MistakeNameClash gives two commands one name.
	MistakeNameClash Mistake = "name-clash"
	// MistakeNoHelp adds a custom command whose flag has no help.
	MistakeNoHelp Mistake = "no-help"
	// MistakeBadNoFlag names a translation flag that does not exist.
	MistakeBadNoFlag Mistake = "bad-noflag"
	// MistakeFlagClash gives an argument a flag another one has.
	MistakeFlagClash Mistake = "flag-clash"
)

// Mistakes are every Mistake, in the guide's order.
var Mistakes = []Mistake{MistakeDropRequired, MistakeNameClash, MistakeFlagClash, MistakeNoHelp, MistakeBadNoFlag}

// MistakeOptions are the shop's options with one mistake made.
func MistakeOptions(mk Mistake) ([]commandgen.Option, error) {
	if !slices.Contains(Mistakes, mk) {
		return nil, fmt.Errorf("unknown mistake %q; one of %v", mk, Mistakes)
	}
	opts := Options()
	switch mk {
	case MistakeDropRequired:
		opts = append(opts, commandgen.FilterArgs(dropDeleteID))
	case MistakeNameClash:
		opts = append(opts, commandgen.Hook(nameClash))
	case MistakeFlagClash:
		opts = append(opts, commandgen.Hook(flagClash))
	case MistakeNoHelp:
		opts = append(opts, commandgen.Hook(importWithoutHelp))
	case MistakeBadNoFlag:
		opts = append(opts, commandgen.Hook(badNoFlag))
	}
	return opts, nil
}

// dropDeleteID drops deleteWidget's id, which the schema requires.
// ds:def id=shaping-dropdeleteid-vpevbhrj
func dropDeleteID(op *commandgen.Operation, arg *ast.ArgumentDefinition) bool {
	return op.Name != "deleteWidget" || arg.Name != "id"
}

// nameClash names the count command like the list.
// ds:def id=shaping-nameclash-y9yhsaus
func nameClash(m *commandgen.Model) error {
	return m.Rename("widgetCount", "widget ls")
}

// flagClash names the height flag like the width's.
func flagClash(m *commandgen.Model) error {
	return m.Edit("createWidget", func(c *commandspec.Command) error {
		c.Arg("input.size.height").Flag = "width"
		return nil
	})
}

// importWithoutHelp declares a custom command and forgets its flag's Doc.
// ds:def id=shaping-importwithouthelp-76zytfjp
func importWithoutHelp(m *commandgen.Model) error {
	m.Add(&commandspec.Command{
		Name: "widget import", Kind: commandspec.KindCustom,
		Summary: "Create widgets from a CSV file",
		Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Flags: map[string]*commandspec.CustomFlag{
			"file": {Type: commandspec.CustomFlagString},
		}},
	})
	return nil
}

// badNoFlag misspells --dry-run in a NoFlags list.
// ds:def id=shaping-badnoflag-h8en58bp
func badNoFlag(m *commandgen.Model) error {
	return m.Edit("salesReport", func(c *commandspec.Command) error {
		c.NoFlags = append(c.NoFlags, "dryrun")
		return nil
	})
}
