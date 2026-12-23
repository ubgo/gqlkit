package commands

import (
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// maxTypesShown caps the input types describe gives with one command: a
// filter type that reaches every other of a schema would bury the command.
// The page of all commands has every one.
const maxTypesShown = 50

// describeInputs sets what the JSON of an input-object flag holds: inputs,
// each input type's fields with what they take (commandspec.FieldText),
// and enums, the values of each enum in them, all of them. Both are by the
// type name a flag's type has, each once however many fields use it. all
// is how many types there are; inputsMore counts those left out.
func (inv *invocation) describeInputs(out *output.Object, types []string, all int) {
	inputs, enums, values := newObject(), newObject(), map[string][]string{}
	for _, name := range types {
		t := inv.list.Inputs[name]
		if t == nil {
			continue
		}
		fields := newObject()
		for _, f := range t.Fields {
			fields.Set(f.Name, commandspec.FieldText(inv.list, f))
			if len(f.Choices) > 0 {
				values[commandspec.NamedType(f.Type)] = f.Choices
			}
		}
		inputs.Set(name, fields)
	}
	if len(types) == 0 {
		return
	}
	out.Set("inputs", inputs)
	if more := all - len(types); more > 0 {
		out.Set("inputsMore", more)
	}
	if len(values) > 0 {
		for _, name := range sortedKeys(values) {
			enums.Set(name, values[name])
		}
		out.Set("enums", enums)
	}
}

// noteJSONEnums puts the values of the enums inside a flag's JSON
// (commandspec.JSONEnumNotes) into the help of the command args ask it
// of. They are read from the input types when help is asked for: for every
// command at Mount they would slow each run of a big schema.
func (inv *invocation) noteJSONEnums(root *cobra.Command, args []string) {
	if !asksHelp(args) {
		return
	}
	if args[0] == "help" {
		args = args[1:]
	}
	cc, _, err := root.Find(args)
	if err != nil {
		return
	}
	c := inv.specOf[cc]
	if c == nil {
		c = inv.groupList[cc]
	}
	if c == nil {
		return
	}
	for a, notes := range commandspec.JSONEnumNotes(inv.list, c) {
		name := a.Flag
		if a.Secret {
			name += "-stdin"
		}
		if f := cc.Flags().Lookup(name); f != nil {
			// The help of a JSON flag always ends with its notes.
			f.Usage = strings.TrimSuffix(f.Usage, ")") + "; " + strings.Join(notes, "; ") + ")"
		}
	}
}

// asksHelp reports whether a command line may print a command's help:
// `help ...`, --help, or a short flag group with h.
func asksHelp(args []string) bool {
	return len(args) > 0 && (args[0] == "help" || slices.ContainsFunc(args, func(a string) bool {
		return strings.HasPrefix(a, "--help") || strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") && strings.Contains(a, "h")
	}))
}
