package commands

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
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

// builtinFormats are the formats every app has (yaml only when on).
func (inv *invocation) builtinFormats() map[string]commandspec.Format {
	m := map[string]commandspec.Format{
		commandspec.FormatJSON:  {Kind: commandspec.FormatJSON},
		commandspec.FormatTable: {Kind: commandspec.FormatTable},
	}
	if commandspec.IsTrue(inv.list.Output.YAML) {
		m[commandspec.FormatYAML] = commandspec.Format{Kind: commandspec.FormatYAML}
	}
	return m
}

// formatNames lists the format names a command allows.
func (inv *invocation) formatNames(c *commandspec.Command) []string {
	if c != nil && c.Output != nil && len(c.Output.Formats) > 0 {
		return c.Output.Formats
	}
	names := map[string]bool{}
	for n := range inv.builtinFormats() {
		names[n] = true
	}
	for n := range inv.list.Output.Formats {
		names[n] = true
	}
	if c != nil && c.Output != nil {
		for n := range c.Output.Define {
			names[n] = true
		}
	}
	return slices.Sorted(maps.Keys(names))
}

// formatFor resolves the output format: -o / --json / the command's
// format flag, the command's default, then the terminal
// or pipe default.
func (inv *invocation) formatFor(c *commandspec.Command, isList bool) (format, error) {
	name, compact := "", false
	if c != nil && c.Output != nil && c.Output.FormatFlag != "" && inv.flags != nil {
		if s, ok := inv.flags.valueFlag(c.Output.FormatFlag); ok {
			name = s
		}
	}
	switch {
	case name != "":
	case inv.g.output != "":
		name = inv.g.output
	case inv.g.json:
		name, compact = commandspec.FormatJSON, true
	case c != nil && c.Output != nil && c.Output.Default != "":
		name = c.Output.Default
	case inv.app.stdoutTTY():
		name = inv.list.Output.Default.TTY
		if name == "" {
			name = commandspec.FormatJSON
			if isList {
				name = commandspec.FormatTable
			}
		}
	default:
		name, compact = inv.list.Output.Default.Pipe, true
	}
	if c != nil && c.Output != nil && len(c.Output.Formats) > 0 && !slices.Contains(c.Output.Formats, name) {
		return format{}, usage("%s: format %q is not one of %s", c.Name, name, strings.Join(c.Output.Formats, ", "))
	}
	if c != nil && c.Output != nil {
		if f, ok := c.Output.Define[name]; ok {
			return format{name: name, def: *f, compact: compact || !inv.pretty()}, nil
		}
	}
	if f, ok := inv.list.Output.Formats[name]; ok {
		return format{name: name, def: *f, compact: compact || !inv.pretty()}, nil
	}
	if f, ok := inv.builtinFormats()[name]; ok {
		return format{name: name, def: f, compact: compact || !inv.pretty()}, nil
	}
	return format{}, usage("unknown output format %q; use one of %s", name, strings.Join(inv.formatNames(c), ", "))
}

// pretty applies output.pretty.
func (inv *invocation) pretty() bool {
	switch inv.list.Output.Pretty {
	case commandspec.PrettyAlways:
		return true
	case commandspec.PrettyNever:
		return false
	}
	return inv.app.stdoutTTY()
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

// print writes one value through the selected format.
func (inv *invocation) print(c *commandspec.Command, data any, isList bool) error {
	f, err := inv.formatFor(c, isList)
	if err != nil {
		return err
	}
	if !inv.showSecrets(c, f.def) {
		inv.mask(c, data)
	}
	if inv.g.limit > 0 {
		data = truncate(c, data, inv.g.limit)
	}
	if inv.g.jq != "" {
		res, err := jqx.Run(inv.g.jq, output.Plain(data), nil)
		if err != nil {
			return usage("--jq: %v", err)
		}
		if len(res) == 1 {
			data = res[0]
		} else {
			for _, x := range res {
				if err := inv.write(c, x, f); err != nil {
					return err
				}
			}
			return nil
		}
	}
	return inv.write(c, data, f)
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
func truncate(c *commandspec.Command, data any, n int) any {
	if arr, ok := data.([]any); ok {
		if len(arr) > n {
			return arr[:n]
		}
		return arr
	}
	return data
}

// orderedItems extracts page items keeping key order, for the item paths
// the generator writes: ".", ".field", "[.a[].b]". Other paths go through
// jq (keys then print sorted).
func orderedItems(data any, path string) []any {
	switch {
	case path == "." || path == "":
		if arr, ok := data.([]any); ok {
			return arr
		}
		return []any{data}
	case strings.HasPrefix(path, "[.") && strings.HasSuffix(path, "]") && strings.Count(path, "[]") == 1:
		inner := strings.TrimSuffix(strings.TrimPrefix(path, "[."), "]")
		listField, itemField, _ := strings.Cut(inner, "[].")
		var out []any
		for _, x := range listAt(data, listField) {
			if o, ok := x.(*output.Object); ok {
				if v, ok := o.Get(itemField); ok {
					out = append(out, v)
				}
			}
		}
		return out
	case strings.HasPrefix(path, ".") && !strings.ContainsAny(path[1:], ".[]|( "):
		return listAt(data, path[1:])
	}
	res, err := jqx.Run(path, output.Plain(data), nil)
	if err != nil {
		return nil
	}
	if len(res) == 1 {
		if arr, ok := res[0].([]any); ok {
			return arr
		}
	}
	return res
}

func listAt(data any, field string) []any {
	o, ok := data.(*output.Object)
	if !ok {
		return nil
	}
	v, _ := o.Get(field)
	arr, _ := v.([]any)
	return arr
}

// runPaged follows pages for --all (and for --limit above the page-size
// maximum). In a pipe with List.Output.ListStream (and a JSON format) every
// item is one JSON line as it arrives; otherwise the items are collected
// and printed as one list only when every page came back, so a failing
// page prints nothing. A cursor the server already gave is never followed
// again: the run stops with an error instead of looping.
func (inv *invocation) runPaged(c *commandspec.Command, cl *call, mayStream bool) (*Result, error) {
	spec := c.Paging
	pageSize := inv.list.Paging.PageSize
	if spec.Max > 0 && pageSize > spec.Max {
		pageSize = spec.Max
	}
	maxItems := inv.list.Paging.MaxItems
	byLimit := false
	if inv.g.limit > 0 && inv.g.limit < maxItems {
		maxItems, byLimit = inv.g.limit, true
	}
	f, err := inv.formatFor(c, true)
	if err != nil {
		return nil, err
	}
	stream := mayStream && !inv.app.stdoutTTY() && commandspec.IsTrue(inv.list.Output.ListStream) && f.def.Kind == commandspec.FormatJSON
	limitArg, cursorArg, offsetArg, pageArg := argByName(c, spec.Limit), argByName(c, spec.Cursor), argByName(c, spec.Offset), argByName(c, spec.Page)
	var all []any
	count, offset, page := 0, 0, spec.Start
	var cursor any
	seen := map[string]bool{}
	for n := 1; ; n++ {
		vars := cloneAny(cl.vars).(map[string]any)
		size := pageSize
		if rest := maxItems - count; rest < size {
			size = rest
		}
		if limitArg != nil {
			setVar(vars, limitArg, size)
		}
		if cursorArg != nil && cursor != nil {
			setVar(vars, cursorArg, cursor)
		}
		if offsetArg != nil && spec.Style == commandspec.PagingOffset {
			setVar(vars, offsetArg, offset)
		}
		if pageArg != nil {
			setVar(vars, pageArg, page)
		}
		pg := *cl
		pg.vars = vars
		ans, err := inv.send(&pg)
		if err != nil {
			return nil, err
		}
		data, err := inv.unwrap(&pg, ans)
		if err != nil {
			return nil, err
		}
		if !inv.showSecrets(c, f.def) {
			inv.mask(c, data)
		}
		items := orderedItems(data, spec.Items)
		for _, it := range items {
			if count >= maxItems {
				break
			}
			count++
			if stream {
				if err := inv.streamItem(it); err != nil {
					return nil, err
				}
				continue
			}
			all = append(all, it)
		}
		if count >= maxItems {
			if !byLimit {
				fmt.Fprintf(inv.app.errOut, "stopped at %d items, the most one run collects; pass --limit to choose a lower stop\n", count)
			}
			break
		}
		if len(items) == 0 {
			break
		}
		next, more := nextPage(data, spec, len(items), size, page)
		if !more {
			break
		}
		switch spec.Style {
		case commandspec.PagingOffset:
			offset += len(items)
		case commandspec.PagingPage:
			page++
		default:
			key := fmt.Sprint(next)
			if seen[key] {
				return nil, &Error{Code: CodePagingLoop, Message: fmt.Sprintf("%s: page %d gave a next cursor the server already gave; stopped instead of reading the same pages again", c.Name, n), Exit: commandspec.ExitAPIError}
			}
			seen[key] = true
			cursor = next
		}
	}
	if stream {
		return nil, nil
	}
	if all == nil {
		all = []any{}
	}
	limit := inv.g.limit
	inv.g.limit = 0 // already applied
	err = inv.print(c, all, true)
	inv.g.limit = limit
	return nil, err
}

// streamItem writes one item as a JSON line (with --jq applied).
func (inv *invocation) streamItem(it any) error {
	if inv.g.jq == "" {
		return output.WriteJSONLine(inv.app.out, it)
	}
	res, err := jqx.Run(inv.g.jq, output.Plain(it), nil)
	if err != nil {
		return usage("--jq: %v", err)
	}
	for _, x := range res {
		if err := output.WriteJSONLine(inv.app.out, x); err != nil {
			return err
		}
	}
	return nil
}

// nextPage reads where the next page starts and whether there is one: a
// short page ends offset paging; the page style ends on hasNext false,
// the last page (totalPages), else a short page; relay ends on hasNext
// false; cursor styles end without a next cursor.
func nextPage(data any, spec *commandspec.PagingSpec, got, size, page int) (any, bool) {
	plain := output.Plain(data)
	switch spec.Style {
	case commandspec.PagingOffset:
		return nil, got >= size
	case commandspec.PagingPage:
		switch {
		case spec.HasNext != "":
			v, ok, _ := jqx.One(spec.HasNext, plain, nil)
			return nil, ok && jqx.Truthy(v)
		case spec.TotalPages != "":
			v, ok, _ := jqx.One(spec.TotalPages, plain, nil)
			total, isNum := toInt(v)
			// Pages count from spec.Start: the last one is Start+total-1.
			return nil, ok && isNum && page < spec.Start+total-1
		}
		return nil, spec.Limit != "" && got >= size
	}
	if spec.HasNext != "" {
		if v, ok, _ := jqx.One(spec.HasNext, plain, nil); !ok || !jqx.Truthy(v) {
			return nil, false
		}
	}
	v, ok, _ := jqx.One(spec.Next, plain, nil)
	if !ok || v == nil || v == "" {
		return nil, false
	}
	return v, true
}

// toInt reads a JSON number as an int.
func toInt(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case int64:
		return int(n), true
	case float64:
		return int(n), true
	case json.Number:
		i, err := n.Int64()
		return int(i), err == nil
	}
	return 0, false
}
