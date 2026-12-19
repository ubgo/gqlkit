package commands

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// The runner tests generate their lists with commandgen, as an app's
// gen/main.go does: GroupVerb names, and every setting through a hook.

// genResult runs the generator on inline SDL.
func genResult(t testing.TB, sdl string, opts ...commandgen.Option) *commandgen.Result {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, "schema.graphql")
	if err := os.WriteFile(p, []byte(sdl), 0o600); err != nil {
		t.Fatal(err)
	}
	return genFrom(t, []string{p}, nil, opts...)
}

// genFrom runs the generator on schema files.
func genFrom(t testing.TB, schema []string, scalars map[string]string, opts ...commandgen.Option) *commandgen.Result {
	t.Helper()
	res, err := commandgen.Build(commandgen.Config{
		Schema: schema, Output: filepath.Join(t.TempDir(), "cmdlist"), Package: "cmdlist",
		Scalars: scalars, Naming: commandgen.Naming{Command: commandgen.GroupVerb()},
	}, opts...)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// genList generates a command list and returns it as JSON: each run of a
// test env decodes a fresh copy, as each run of an app calls List().
func genList(t testing.TB, sdl string, opts ...commandgen.Option) []byte {
	t.Helper()
	return listJSON(t, genResult(t, sdl, opts...).Model.List)
}

// listJSON encodes a list for env and the testapp binary.
func listJSON(t testing.TB, l *commandspec.List) []byte {
	t.Helper()
	b, err := json.Marshal(l)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// decodeList is a fresh list from listJSON's bytes.
func decodeList(t testing.TB, b []byte) *commandspec.List {
	t.Helper()
	var l commandspec.List
	if err := json.Unmarshal(b, &l); err != nil {
		t.Fatal(err)
	}
	return &l
}

// hook is commandgen.Hook.
func hook(f func(m *commandgen.Model) error) commandgen.Option { return commandgen.Hook(f) }

// field runs f on the command of a root field.
func field(m *commandgen.Model, name string, f func(c *commandspec.Command) error) error {
	c := m.Field(name)
	if c == nil {
		return fmt.Errorf("no command for %s", name)
	}
	return f(c)
}

// do runs steps in order, stopping at the first error.
func do(steps ...error) error {
	for _, err := range steps {
		if err != nil {
			return err
		}
	}
	return nil
}

// name renames a root field's command.
func name(m *commandgen.Model, f, n string) error {
	return field(m, f, func(c *commandspec.Command) error { c.Name = n; return nil })
}

// pos makes a root field's arguments positional.
func pos(m *commandgen.Model, f string, args ...string) error {
	return field(m, f, func(c *commandspec.Command) error { return m.Positional(c, args...) })
}

// pageBy pages a root field's command in a style.
func pageBy(m *commandgen.Model, f string, p commandspec.PagingOverride) error {
	return field(m, f, func(c *commandspec.Command) error { return m.Page(c, p) })
}

// confirm asks before a root field's command runs.
func confirm(m *commandgen.Model, f, message, when string) error {
	return field(m, f, func(c *commandspec.Command) error {
		c.Confirm = &commandspec.Confirm{Message: message, When: when}
		return nil
	})
}

// fillAll fills the argument arg of every command that has it from the
// app's value of the same name.
func fillAll(m *commandgen.Model, arg string) error {
	for _, c := range m.Commands {
		if c.Arg(arg) != nil {
			if err := m.Fill(c, arg, arg); err != nil {
				return err
			}
		}
	}
	return nil
}

// resolveAll fills the argument arg of every command that has it by a
// lookup (keyed by the argument's name); its flag stays, hidden, to give
// the id directly.
func resolveAll(m *commandgen.Model, arg string, r *commandspec.Resolve) {
	m.Arguments[arg] = &commandspec.ListBinding{Resolve: r, FlagOverride: true}
	for _, c := range m.Commands {
		if a := c.Arg(arg); a != nil {
			a.Source, a.HiddenFlag = &commandspec.ArgSource{Resolve: arg}, true
			c.Values = append(c.Values, r.Uses...)
		}
	}
}

// columnsOf builds columns from field names or "TITLE=.path".
func columnsOf(specs ...string) []commandspec.Column {
	var out []commandspec.Column
	for _, s := range specs {
		if title, path, ok := strings.Cut(s, "="); ok {
			out = append(out, commandspec.Column{Title: title, Path: path})
			continue
		}
		out = append(out, commandspec.ColumnFromPath(s))
	}
	return out
}

// shopSettings is the shop app: its values, lookups, names, paging,
// confirmations, secrets, formats and error codes.
func shopSettings(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "acme", Summary: "Acme shop"}
	m.Values = map[string]*commandspec.Value{
		"workspaceId": {Flag: commandspec.Ptr("")},
		"project":     {Flag: commandspec.Ptr("project"), Short: "p"},
		"environment": {Flag: commandspec.Ptr("env"), Short: "e", Default: commandspec.Ptr("dev")},
	}
	m.Groups = map[string][]string{"var": {"vars"}}
	m.Output.Formats = map[string]*commandspec.Format{
		"env":    {Kind: commandspec.FormatKeyValue, From: ".values", Key: "key", Value: "value", Style: commandspec.KVDotenv},
		"docker": {Kind: commandspec.FormatKeyValue, From: ".values", Key: "key", Value: "value", Style: commandspec.KVPlain},
		"emails": {Kind: commandspec.FormatLines, Path: ".customer.email"},
	}
	m.Secrets.Fields = []string{"Variable.value", "Entry.value"}
	m.Errors.Exact = map[string]int{"ORDER_ALREADY_SHIPPED": 6, "record.not_found": 5}
	m.Errors.Prefix = map[string]int{"auth.": 3}
	if err := fillAll(m, "workspaceId"); err != nil {
		return err
	}
	resolveAll(m, "environmentId", &commandspec.Resolve{
		Uses:     []string{"workspaceId", "project", "environment"},
		Query:    "query($workspaceId: ID!, $project: String!) { project(workspaceId: $workspaceId, slug: $project) { environments { id slug } } }",
		Pick:     ".project.environments[] | select(.slug == $environment) | .id",
		NotFound: "Project {project} has no environment {environment}.",
	})
	return do(
		name(m, "orders", "order list"),
		pageBy(m, "orders", commandspec.PagingOverride{Style: commandspec.PagingRelay}),
		field(m, "orders", func(c *commandspec.Command) error {
			c.Output = &commandspec.CommandOutput{Columns: columnsOf("number", "status", "CUSTOMER=.customer.email")}
			return nil
		}),
		pos(m, "order", "id"),
		pageBy(m, "customers", commandspec.PagingOverride{Style: commandspec.PagingCursor}),
		pageBy(m, "products", commandspec.PagingOverride{Style: commandspec.PagingOffset}),
		name(m, "cancelOrder", "order cancel"),
		pos(m, "cancelOrder", "id"),
		confirm(m, "cancelOrder", "Cancel order {id}?", ""),
		name(m, "variables", "var list"),
		name(m, "setVariable", "var set"),
		pos(m, "setVariable", "key"),
		field(m, "setVariable", func(c *commandspec.Command) error { c.Arg("value").Secret = true; return nil }),
		name(m, "deleteVariable", "var delete"),
		pos(m, "deleteVariable", "key"),
		confirm(m, "deleteVariable", "Delete {key} from {project}/{environment}?", ""),
		name(m, "exportEnvironment", "export"),
		field(m, "exportEnvironment", func(c *commandspec.Command) error {
			if err := do(m.Fill(c, "project", "project"), m.Fill(c, "environment", "environment")); err != nil {
				return err
			}
			c.Secrets, c.Sensitive = commandspec.SecretsShow, true
			c.Output = &commandspec.CommandOutput{Default: "env", FormatFlag: "format", Formats: []string{"env", "docker", "json", "yaml", "table"}, From: ".values"}
			return nil
		}),
		name(m, "importEnv", "import"),
		pos(m, "importEnv", "text"),
		field(m, "importEnv", func(c *commandspec.Command) error {
			c.Arg("text").File = true
			mode := c.Arg("mode")
			mode.Bool, mode.Flag = &commandspec.BoolMap{Flag: "replace", True: "replace", False: "merge"}, "replace"
			apply := c.Arg("apply")
			apply.Invert, apply.Flag = &commandspec.Invert{Flag: "preview"}, "preview"
			apply.Default, apply.SendDefault = true, true
			return nil
		}),
		confirm(m, "importEnv", "Replace every key?", `.mode == "replace" and .apply`),
		field(m, "project", func(c *commandspec.Command) error { c.Hidden = true; return nil }),
		name(m, "me", "key current"),
		field(m, "me", func(c *commandspec.Command) error { c.Hidden = true; return nil }),
	)
}

// shop is the shop app's generator options.
var shop = []commandgen.Option{commandgen.Hook(shopSettings)}

// with is shop plus more hooks.
func with(hooks ...func(m *commandgen.Model) error) []commandgen.Option {
	out := append([]commandgen.Option{}, shop...)
	for _, h := range hooks {
		out = append(out, commandgen.Hook(h))
	}
	return out
}

// customSettings adds custom commands, a wrapper, hooks and a Go format to
// the shop.
func customSettings(m *commandgen.Model) error {
	m.Add(&commandspec.Command{
		Name: "order summary", Kind: commandspec.KindCustom, Summary: "Count orders by status",
		Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Flags: map[string]*commandspec.CustomFlag{"status": {Type: commandspec.CustomFlagList, Doc: "only these statuses"}}},
	})
	m.Add(&commandspec.Command{
		Name: "var rotate", Kind: commandspec.KindCustom, Summary: "Set a secret variable to a new value", Values: []string{"environment", "project"},
		Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Positional: []string{"KEY"}, Flags: map[string]*commandspec.CustomFlag{"value-stdin": {Type: commandspec.CustomFlagBool, Doc: "read the value from stdin"}}},
	})
	show := m.Field("order")
	show.Name = "order show"
	show.Custom = &commandspec.CustomSpec{Mode: commandspec.ModeReplace, Replaces: "order", Positional: []string{"ID"}}
	m.Command("var list").Custom = &commandspec.CustomSpec{Mode: commandspec.ModeWrap, Wraps: "var list"}
	m.Hooks.Before = []commandspec.HookRef{{Hook: "stamp", Commands: []string{"*", "!var *"}}}
	m.Hooks.After = []commandspec.HookRef{{Hook: "upper", Commands: []string{"order show"}}}
	m.Output.Formats["count"] = &commandspec.Format{Kind: commandspec.FormatGo}
	return nil
}

// custom is the shop with customSettings.
var custom = with(customSettings)
