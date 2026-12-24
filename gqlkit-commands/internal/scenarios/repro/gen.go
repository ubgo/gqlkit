// Package repro is the small schemas of blind test 7's repro program in one app.
// A command is named after what its finding is about.
package repro

import (
	"errors"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/hooks"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Lists are the whole program, and its rows alone where a run collects at most
// four.
func Lists() []harness.List {
	cfg := commandgen.Config{Scalars: map[string]string{"JSON": commandspec.ArgJSON, "Dt": commandspec.ArgTime, "Big": commandspec.ArgInt}}
	return []harness.List{
		{Config: cfg, Opts: []commandgen.Option{commandgen.Hook(hook), commandgen.Hook(questions), commandgen.Hook(added)}},
		{Dir: "cmdlist_four", Config: cfg, Opts: []commandgen.Option{
			commandgen.Filter(func(op *commandgen.Operation) bool { return op.Name == "rows" }),
			commandgen.Hook(func(m *commandgen.Model) error {
				m.App.Name, m.Paging.PageSize, m.Paging.MaxItems = "repro", 2, 4
				return m.Page(m.Field("rows"), byOffset)
			}),
		}},
	}
}

var byOffset = commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset"}

func hook(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "repro", Summary: "One command per finding"}
	m.RootFlags = []string{"project"}
	m.Secrets.Fields = []string{"Account.token", "Login.token"}
	c := m.Field("label")
	c.Arg("labels").Default, c.Arg("m").Default, c.Arg("h").Default = map[string]any{"by": "cli"}, []any{[]any{1, 2}}, []any{"OK", "DOWN"}
	c = m.Field("store")
	c.Arg("in.pin").Secret, c.Arg("pin").Secret = true, true
	return errors.Join(
		m.Positional(m.Field("by"), "ids"),
		m.Rename("serviceList", "service list"), m.Rename("widget", "widget get"), m.Rename("widgets", "widget list"),
		m.Fill(m.Field("serviceList"), "projectId", "Project"), m.Fill(m.Field("services"), "projectId", "Project"), m.Fill(m.Field("scale"), "projectId", "Mine"),
		m.Page(m.Field("orders"), commandspec.PagingSpec{Style: commandspec.PagingRelay, Limit: "first", Cursor: "after", Items: "edges.node"}),
		m.Page(m.Field("usage"), commandspec.PagingSpec{Style: commandspec.PagingPage, Page: "page", Limit: "perPage", TotalPages: "pages", Items: "rows"}),
		m.Page(m.Field("rows"), byOffset),
		m.Page(m.Field("lines"), commandspec.PagingSpec{Style: commandspec.PagingCursor, Limit: "limit", Cursor: "after", Next: "next", Items: "items"}),
		hooks.Define(m, "line", hooks.Template("{{range .}}{{.id}} {{printf \"%.2f\" .cpu}}{{if gt .cpu 1.0}} busy{{end}}\n{{end}}"), "probes"),
	)
}

// questions ask over what the server will use: its defaults, any item of a
// list, one two objects deep.
func questions(m *commandgen.Model) error {
	m.Field("deploy").Confirm = &commandspec.Confirm{Message: "Deploy to {env}?", If: "Production"}
	m.Field("release").Confirm = &commandspec.Confirm{Message: "Release to {env}?"}
	for field, code := range map[string]string{"setRoles": "MakesOwner", "create": "InDollars", "ports": "OverTCP", "purge": "Everything"} {
		m.Field(field).Confirm = &commandspec.Confirm{Message: "Sure?", If: code}
	}
	return nil
}

// added are the commands written in Go. Sweep is one with flags of its own.
func added(m *commandgen.Model) error {
	m.Remove(m.Field("sweep"))
	for name, words := range map[string][]string{"report": {"KEY"}, "late": nil, "uses": nil, "go-types": {"WAY"}, "keep-pin": {"WAY"}} {
		hooks.Add(m, name, "Run "+name, commandspec.CustomSpec{Positional: words, DryRun: true}).Output = &commandspec.CommandOutput{}
	}
	hooks.Add(m, "sweep", "Sweep one", commandspec.CustomSpec{Flags: map[string]*commandspec.CustomFlag{
		"id": {Type: commandspec.CustomFlagString, Required: true}, "reason": {Type: commandspec.CustomFlagString, Required: true}, "keep": {Type: commandspec.CustomFlagInt},
		"age": {Type: commandspec.CustomFlagDuration}, "scope": {Type: commandspec.CustomFlagString, Choices: []string{"cache", "all"}},
	}})
	return m.Document("Sweep", "mutation($id: ID!) { sweep(id: $id) }")
}
