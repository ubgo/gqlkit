package commandgen

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"
)

// isBuiltin is whether a format is one every command has.
func isBuiltin(name string) bool {
	return name == commandspec.FormatJSON || name == commandspec.FormatYAML || name == commandspec.FormatTable
}

// outputOf is a command's output settings, never nil.
func outputOf(c *commandspec.Command) commandspec.CommandOutput {
	if c.Output == nil {
		return commandspec.CommandOutput{}
	}
	return *c.Output
}

// formatsOf are the formats a command takes, sorted.
func (g *generator) formatsOf(c *commandspec.Command) []string {
	o := outputOf(c)
	names := slices.Clone(o.Formats)
	if len(names) == 0 {
		// table is also how a plain value prints without its quotes.
		names = append(sortedKeys(o.Define), commandspec.FormatJSON, commandspec.FormatYAML)
		if c.Selection == "" || !g.onlyNested(c) || added(c) || len(o.Columns) > 0 {
			names = append(names, commandspec.FormatTable)
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// defaultFormat is the format without -o, "" for JSON: the hook's, else one of
// Formats where those leave JSON out.
func (g *generator) defaultFormat(c *commandspec.Command) string {
	o := outputOf(c)
	switch {
	case o.Default != "" || len(o.Formats) == 0 || slices.Contains(o.Formats, commandspec.FormatJSON):
		return o.Default
	case g.tableOnTerminal(c):
		return commandspec.FormatTable
	}
	return o.Formats[0]
}

// onlyNested is whether a row has nothing but objects and lists in it, so a
// table could print none of it, which a change would find out after it ran.
func (g *generator) onlyNested(c *commandspec.Command) bool {
	root := g.rootOf(c)
	if root == nil || c.Paging != nil || outputOf(c).From != "" {
		return false
	}
	return !slices.ContainsFunc(root.SelectionSet, func(s ast.Selection) bool {
		f, ok := s.(*ast.Field)
		return !ok || f.Definition == nil || len(f.SelectionSet) == 0 && f.Definition.Type.Elem == nil
	})
}

// printsBuiltin is whether a command has a format of its answer as it is,
// not one that reads fields of its own.
func (g *generator) printsBuiltin(c *commandspec.Command) bool {
	return slices.ContainsFunc(g.formatsOf(c), func(name string) bool { return isBuiltin(name) && outputOf(c).Define[name] == nil })
}

func (g *generator) hasTable(c *commandspec.Command) bool {
	return slices.Contains(g.formatsOf(c), commandspec.FormatTable) && outputOf(c).Define[commandspec.FormatTable] == nil
}

// tableOnTerminal is whether a list prints as a table where nobody names a
// format. One whose rows are lists, or may be any JSON, reads better as indented
// JSON.
func (g *generator) tableOnTerminal(c *commandspec.Command) bool {
	if outputOf(c).Default != "" || !c.List || !g.hasTable(c) {
		return false
	}
	op := g.ops[c]
	if op == nil || op.Field.Type.Elem == nil || outputOf(c).From != "" {
		return true
	}
	t := op.Field.Type
	return t.Elem.Elem == nil && g.kindOf(t.Name()) != commandspec.ArgJSON && !g.anyScalar(t.Name())
}

// hasHeaders is whether the table has a header row to leave out: a plain value
// has none.
func (g *generator) hasHeaders(c *commandspec.Command) bool {
	return g.hasTable(c) && (c.Selection != "" || added(c) || len(outputOf(c).Columns) > 0)
}

// takesSelect is whether --select does something.
func (g *generator) takesSelect(c *commandspec.Command) bool {
	return !added(c) && !ownRequest(c) && c.Selection != "" && g.printsBuiltin(c) && !slices.Contains(c.NoFlags, commandspec.FlagSelect)
}

// rowsPath is jq from the answer to the rows of a table: Output.From, else a
// paged command's items.
func rowsPath(c *commandspec.Command, itemsList string) string {
	if from := outputOf(c).From; from != "" {
		return commandspec.FieldPath(from)
	}
	return itemsList
}

// itemsPath is jq to a paged command's items: ".rows", ".edges[].node".
func (g *generator) itemsPath(c *commandspec.Command) string {
	if c.Paging == nil || c.Paging.Items == "" {
		return ""
	}
	path, t := "", g.ops[c].Field.Type
	names := strings.Split(c.Paging.Items, ".")
	for i, name := range names {
		t = g.schema.Types[t.Name()].Fields.ForName(name).Type
		path += "." + name
		if t.Elem != nil && i < len(names)-1 {
			path += "[]"
		}
	}
	return path
}

// rootOf is the root field of a command's document, read against the schema;
// nil when it does not fit.
func (g *generator) rootOf(c *commandspec.Command) *ast.Field {
	doc, errs := gqlparser.LoadQueryWithRules(g.schema, c.Document, nil)
	if len(errs) > 0 || len(doc.Operations) != 1 {
		return nil
	}
	root, _ := doc.Operations[0].SelectionSet[0].(*ast.Field)
	return root
}

// columnsOf are a command's table columns: a hook's, else the plain fields of
// a row.
func (g *generator) columnsOf(c *commandspec.Command) []commandspec.Column {
	if cols := outputOf(c).Columns; len(cols) > 0 || added(c) || outputOf(c).From != "" {
		return cols
	}
	root := g.rootOf(c)
	if root == nil {
		return nil
	}
	set := root.SelectionSet
	t := root.Definition.Type
	if c.Paging != nil && c.Paging.Items != "" {
		for _, name := range strings.Split(c.Paging.Items, ".") {
			f := fieldNamed(set, name)
			if f == nil {
				return nil
			}
			set, t = f.SelectionSet, f.Definition.Type
		}
	}
	if t.Elem != nil && t.Elem.Elem != nil {
		return nil // a row is a list
	}
	var cols []commandspec.Column
	for _, s := range set {
		f, ok := s.(*ast.Field)
		if !ok {
			return nil // of a union: the rows differ, and the table shows the fields they have
		}
		if len(f.SelectionSet) > 0 || f.Definition == nil || f.Definition.Type.Elem != nil {
			continue
		}
		if cols = append(cols, commandspec.ColumnFromPath(f.Alias)); len(cols) == g.list.Output.Table.MaxColumns {
			break
		}
	}
	return cols
}

func fieldNamed(set ast.SelectionSet, name string) *ast.Field {
	for _, s := range set {
		if f, ok := s.(*ast.Field); ok && f.Alias == name {
			return f
		}
	}
	return nil
}

// checkOutput checks a command's selection and what its output reads of it.
func (g *generator) checkOutput(c *commandspec.Command) error {
	var errs []error
	bad := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }
	if !added(c) {
		if _, faults := gqlparser.LoadQueryWithRules(g.schema, c.Document, nil); len(faults) > 0 {
			return fmt.Errorf("Select: the selection %q does not fit the schema: %s", c.Selection, faults[0].Message)
		}
	}
	if !slices.Contains(append(commandspec.SecretsValues, ""), c.Secrets) {
		bad("Secrets %q is not one of %s", c.Secrets, strings.Join(commandspec.SecretsValues, ", "))
	}
	for _, key := range c.NoFlags {
		switch {
		case !slices.Contains(commandspec.GlobalFlagValues, key):
			bad("NoFlags: %q is not one of %s", key, strings.Join(commandspec.GlobalFlagValues, ", "))
		case c.Paging != nil && (key == commandspec.FlagAll || key == commandspec.FlagLimit):
			bad("NoFlags drops --%s, which Paging needs", key)
		case asks(c) && key == commandspec.FlagYes:
			bad("NoFlags drops --%s, which %s needs: without a terminal nobody could answer", key, asker(c))
		case risky(c) && key == commandspec.FlagForce:
			bad("NoFlags drops --%s, which %s needs: --yes alone does not answer there", key, riskyBy(c))
		case key == commandspec.FlagOutput && c.Output != nil && len(g.formatsOf(c)) > 1 && c.Output.FormatFlag == "":
			bad("NoFlags drops --%s, and Output has the formats %s, which nobody could choose", key, strings.Join(g.formatsOf(c), ", "))
		}
	}
	if asks(c) && g.cfg.Flags[commandspec.FlagYes].Off {
		bad("Config.Flags turns off --yes, which %s needs: without a terminal nobody could answer", asker(c))
	}
	if risky(c) && g.cfg.Flags[commandspec.FlagForce].Off {
		bad("Config.Flags turns off --force, which %s needs: --yes alone does not answer there", riskyBy(c))
	}
	if c.Output == nil {
		return errors.Join(errs...)
	}
	errs = append(errs, g.checkFormats(c)...)
	switch {
	case len(errs) > 0:
	case added(c):
		errs = append(errs, checkTexts(c))
	default:
		errs = append(errs, g.checkReads(c)...)
	}
	return errors.Join(errs...)
}

func (g *generator) checkFormats(c *commandspec.Command) []error {
	o := c.Output
	var errs []error
	bad := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }
	names := g.formatsOf(c)
	for _, name := range o.Formats {
		if !isBuiltin(name) && o.Define[name] == nil {
			bad("Output.Formats has %q, and there is no such format: it is json, table, yaml or one of Output.Define", name)
		}
	}
	if o.Default != "" && !slices.Contains(names, o.Default) {
		bad("Output.Default is %q, which is not one of its formats, %s", o.Default, strings.Join(names, ", "))
	}
	if o.FormatShort != "" && o.FormatFlag == "" {
		bad("Output.FormatShort %q and no FormatFlag; set both", o.FormatShort)
	}
	for _, name := range sortedKeys(o.Define) {
		f := o.Define[name]
		switch {
		case f == nil:
			bad("Output.Define[%q] is nil", name)
			continue
		case !commandspec.FlagPattern.MatchString(name):
			bad("Output.Define: %q is no word to type", name)
		case len(o.Formats) > 0 && !slices.Contains(o.Formats, name):
			bad("Output.Define has %q, and Output.Formats leaves it out", name)
		}
		errs = append(errs, checkFormat(name, f)...)
	}
	errs = append(errs, checkColumns(o.Columns)...)
	if len(o.Columns) > 0 && !slices.Contains(names, commandspec.FormatTable) {
		bad("Output.Columns are a table's, and Output.Formats leaves table out")
	}
	return errs
}

func checkColumns(columns []commandspec.Column) []error {
	var errs []error
	bad := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }
	for _, col := range columns {
		switch {
		case col.Title == "":
			bad("Output.Columns has a column without a title")
		case (col.Path == "") == (col.Code == ""):
			bad("Output.Columns: %s needs a Path or a Code, one of them", col.Title)
		case col.Code != "" && !isCodeName(col.Code):
			bad("Output.Columns: %s: %q is not an exported Go name", col.Title, col.Code)
		}
	}
	return errs
}

// checkFormat checks one format of Output.Define by its kind.
func checkFormat(name string, f *commandspec.Format) []error {
	var errs []error
	bad := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }
	for _, x := range []struct{ what, value, kind string }{
		{"Style", f.Style, commandspec.FormatKeyValue}, {"Key", f.Key, commandspec.FormatKeyValue}, {"Value", f.Value, commandspec.FormatKeyValue},
		{"Text", f.Text, commandspec.FormatTemplate}, {"Code", f.Code, commandspec.FormatGo},
	} {
		if x.value != "" && x.kind != f.Kind {
			bad("Output.Define[%q].%s is for the kind %s, and this one's is %q", name, x.what, x.kind, f.Kind)
		}
	}
	switch f.Kind {
	case commandspec.FormatKeyValue:
		setDefault(&f.Style, commandspec.KVDotenv)
		if !slices.Contains(commandspec.KVStyleValues, f.Style) {
			bad("Output.Define[%q].Style %q is not one of %s", name, f.Style, strings.Join(commandspec.KVStyleValues, ", "))
		}
		for _, p := range []struct{ what, path string }{{"Key", f.Key}, {"Value", f.Value}} {
			if !commandspec.IsFieldName(p.path) {
				bad("Output.Define[%q].%s %q is not the path of a field (name, owner.name)", name, p.what, p.path)
			}
		}
	case commandspec.FormatTemplate:
		if f.Text == "" {
			bad("Output.Define[%q] is a template without Text", name)
		}
	case commandspec.FormatGo:
		if !isCodeName(f.Code) {
			bad("Output.Define[%q].Code %q is not an exported Go name", name, f.Code)
		}
	default:
		bad("Output.Define[%q].Kind %q is not one of keyvalue, template, go", name, f.Kind)
	}
	return errs
}

// checkErrors checks the exit codes the hooks map.
func (g *generator) checkErrors() error {
	var errs []error
	bad := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }
	e := &g.list.Errors
	names := map[int]string{}
	for _, key := range sortedKeys(e.Exits) {
		n, ok := commandspec.ReadWord(commandspec.ArgInt, key)
		code, _ := n.(int64)
		switch was, twice := names[int(code)]; {
		case !ok || code < commandspec.ExitAppMin || code > commandspec.ExitAppMax:
			bad("Errors.Exits[%q]: an app's own exit codes are %d to %d", key, commandspec.ExitAppMin, commandspec.ExitAppMax)
		case twice:
			bad("Errors.Exits names the exit code %d twice, %q and %q", code, was, e.Exits[key])
		default:
			names[int(code)] = e.Exits[key]
		}
	}
	for _, m := range []struct {
		name  string
		codes map[string]int
	}{{"Exact", e.Exact}, {"Prefix", e.Prefix}, {"Segment", e.Segment}, {"HTTP", e.HTTP}} {
		for _, key := range sortedKeys(m.codes) {
			code := m.codes[key]
			_, named := names[code]
			_, base := commandspec.ExitNames[code]
			switch {
			case key == "":
				bad("Errors.%s has an empty key", m.name)
			case code == 0:
				bad("Errors.%s[%q] is exit 0, which says that all went well", m.name, key)
			case !base && !named:
				bad("Errors.%s[%q] is exit %d, which has no name; name it in Errors.Exits (%d to %d)", m.name, key, code, commandspec.ExitAppMin, commandspec.ExitAppMax)
			case m.name == "HTTP" && key != commandspec.HTTP5xx && !httpStatus.MatchString(key):
				bad("Errors.HTTP[%q] is not an HTTP status (\"404\") or %q", key, commandspec.HTTP5xx)
			case m.name == "Segment" && strings.Contains(key, "."):
				bad("Errors.Segment[%q]: a segment is one part of a code, between its dots; use Exact or Prefix", key)
			}
		}
	}
	return errors.Join(errs...)
}

var httpStatus = regexp.MustCompile(`^[1-5]\d\d$`)
