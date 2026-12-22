package commands

import (
	"errors"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/jqx"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// format is a resolved output format.
type format struct {
	name    string
	def     commandspec.Format
	compact bool // --json or a pipe: one-line JSON
}

// formatFor resolves the output format: -o / --json / the command's
// format flag, the command's default, then the terminal
// or pipe default.
func (inv *invocation) formatFor(c *commandspec.Command, isList bool) (format, error) {
	name, compact := "", false
	if c != nil && c.Output != nil && c.Output.FormatFlag != "" {
		name = inv.flags.String(c.Output.FormatFlag)
	}
	switch {
	case name != "":
	case inv.g.output != "":
		name = inv.g.output
	case inv.g.json:
		name, compact = commandspec.FormatJSON, true
	default:
		tty := inv.app.tty(stdout)
		name = commandspec.DefaultFormat(inv.list, c, isList, tty)
		compact = !tty && (c == nil || c.Output == nil || c.Output.Default == "")
	}
	if c != nil && c.Output != nil && len(c.Output.Formats) > 0 && !slices.Contains(c.Output.Formats, name) {
		return format{}, usage("%s: format %q is not one of %s", c.Name, name, strings.Join(c.Output.Formats, ", "))
	}
	if f, ok := commandspec.FormatDef(inv.list, c, name); ok {
		return format{name: name, def: f, compact: compact || !inv.pretty()}, nil
	}
	return format{}, usage("unknown output format %q; use one of %s", name, strings.Join(commandspec.FormatNames(inv.list, c), ", "))
}

// pretty applies output.pretty.
func (inv *invocation) pretty() bool {
	switch inv.list.Output.Pretty {
	case commandspec.PrettyAlways:
		return true
	case commandspec.PrettyNever:
		return false
	}
	return inv.app.tty(stdout)
}

// masks reports whether a format masks secret fields.
func masks(f commandspec.Format) bool {
	switch f.Kind {
	case commandspec.FormatJSON, commandspec.FormatYAML, commandspec.FormatTable:
		return true
	}
	return false
}

// showSecrets reports whether secrets print unmasked for a command.
func (inv *invocation) showSecrets(c *commandspec.Command, f commandspec.Format) bool {
	if inv.forceMask() {
		// The app's mask mode (an agent at the keyboard) masks in every
		// format, over --show-secrets and "secrets": "show".
		return false
	}
	if inv.g.showSecrets || !masks(f) {
		return true
	}
	// "secrets": "show" shows real values in the formats made to hand values
	// over; the table still masks.
	return c != nil && c.Secrets == commandspec.SecretsShow && f.Kind != commandspec.FormatTable
}

// mask masks secret fields of an answer in place.
func (inv *invocation) mask(c *commandspec.Command, data any) {
	if c == nil {
		if inv.forceMask() {
			// No command (api graphql): every field named like a secret
			// field, under its condition.
			keys, when := inv.secretFieldNames()
			output.MaskKeysWhen(data, keys, when, inv.list.Secrets.Mask)
		}
		return
	}
	if inv.g.selectSet != "" {
		output.MaskKeysWhen(data, output.LeafNames(c.SecretPaths), output.LeafWhen(c.SecretWhen), inv.list.Secrets.Mask)
		return
	}
	output.MaskWhen(data, c.SecretPaths, c.SecretWhen, inv.list.Secrets.Mask)
}

// forceMask reports whether the app turned its mask mode on for this run
// (Options.MaskSecrets).
func (inv *invocation) forceMask() bool {
	return inv.app.opts.MaskSecrets != nil && inv.app.opts.MaskSecrets()
}

// secretFieldNames is the field names of List.Secrets.Fields ("value" of
// "RevealedValue.value") with their conditions.
func (inv *invocation) secretFieldNames() (map[string]bool, map[string]string) {
	keys, when := map[string]bool{}, map[string]string{}
	for _, f := range inv.list.Secrets.Fields {
		_, name, ok := strings.Cut(f, ".")
		if !ok {
			continue
		}
		keys[name] = true
		if w := inv.list.Secrets.When[f]; w != "" {
			when[name] = w
		}
	}
	return keys, when
}

// printResult writes a command's answer: mask, --jq, --limit, format.
func (inv *invocation) printResult(c *commandspec.Command, r *Result) error {
	if err := inv.print(c, output.Clone(r.data), c != nil && c.List); err != nil {
		return err
	}
	if r.partial != nil {
		return r.partial
	}
	return nil
}

// print writes one value through the selected format, masked and cut to
// --limit.
func (inv *invocation) print(c *commandspec.Command, data any, isList bool) error {
	f, err := inv.formatFor(c, isList)
	if err != nil {
		return err
	}
	if !inv.showSecrets(c, f.def) {
		inv.mask(c, data)
	}
	if inv.g.limit > 0 {
		data = truncate(data, inv.g.limit)
	}
	return inv.printAs(c, data, f)
}

// printAs writes a value that is ready to print: --jq, then the format.
func (inv *invocation) printAs(c *commandspec.Command, data any, f format) error {
	if inv.g.jq == "" {
		return inv.write(c, data, f)
	}
	res, err := jqx.Run(inv.g.jq, output.Plain(data), nil)
	if err != nil {
		return usage("--jq: %v", err)
	}
	for _, x := range res {
		if err := inv.write(c, x, f); err != nil {
			return err
		}
	}
	return nil
}

// write renders one value.
func (inv *invocation) write(c *commandspec.Command, data any, f format) error {
	o := output.Options{
		Format:     f.def,
		Pretty:     !f.compact,
		MaxColumns: inv.list.Output.Table.MaxColumns,
		NoHeaders:  inv.g.noHeaders,
		TimeMode:   inv.list.Output.Table.Time,
		Now:        inv.app.now,
		Renderers:  inv.app.renderers,
	}
	if c != nil && c.Output != nil {
		o.Columns, o.From = c.Output.Columns, c.Output.From
	}
	if o.From == "" && c != nil && c.Paging != nil && f.def.Kind == commandspec.FormatTable && inv.g.jq == "" {
		if _, isList := data.([]any); !isList {
			data = orderedItems(data, c.Paging.Items)
		}
	}
	err := output.Write(inv.app.out, data, o)
	if errors.Is(err, output.ErrUsage) {
		return usage("%s", strings.TrimPrefix(err.Error(), output.ErrUsage.Error()+": "))
	}
	return err
}

// truncate keeps the first n items of a list answer (or its page items).
func truncate(data any, n int) any {
	if arr, ok := data.([]any); ok {
		if len(arr) > n {
			return arr[:n]
		}
		return arr
	}
	return data
}
