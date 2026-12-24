package commands

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// The words the app's store holds, a person types, and an answer gives.
const (
	round8Pin   = "maple-river"
	round8Vault = "birch-hollow"
)

// round8TiesScenarios are ties: what fills an argument nobody gave. It joins
// tester A's schemas of values and lookups with B's mini2.
func round8TiesScenarios() []*scenario {
	return []*scenario{{
		name: "round8-ties", app: "ties",
		cfg:  commandgen.Config{Scalars: map[string]string{"Blob": commandspec.ArgJSON, "Time": commandspec.ArgTime}},
		opts: []commandgen.Option{commandgen.Hook(round8TiesValues), commandgen.Hook(round8TiesLookups), commandgen.Hook(round8TiesSecrets)},
		options: func(o *Options, r *scenRun) {
			o.Value = func(_ context.Context, _ *cobra.Command, name string) (string, bool, error) {
				if r.getenv("APP_"+name) == "locked" {
					return "", false, errors.New("the store is locked")
				}
				v, ok := r.env["APP_"+name]
				return v, ok, nil
			}
		},
		setup:      round8TiesSetup,
		resolve:    round8TiesResolve(),
		inSecrets:  map[string]string{"pin": round8Pin},
		outSecrets: map[string]string{"vault": round8Vault},
		token:      "tok-sentinel-r8t",
		probes:     round8TiesProbes(),
		steps:      slices.Concat(round8TiesFills(), round8TiesFinds(), round8TiesRuns()),
	}}
}

func round8TiesValues(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "ties", Summary: "What fills an argument"}
	err := errors.Join(
		m.FillAll("workspaceId", "workspace"), m.Fill(m.Field("todosIn"), "filter.workspaceId", "workspace"), m.Fill(m.Field("todosBy"), "filter.workspaceId", "workspace"),
		m.Fill(m.Field("todosFor"), "filter.workspaceId", "workspace"), m.Fill(m.Field("count"), "n", "count"),
		m.Page(m.Field("tasks"), commandspec.PagingSpec{Style: commandspec.PagingOffset}),
	)
	m.Values["workspace"] = &commandspec.Value{Short: "w", Doc: "workspace id", Fallback: &commandspec.Fallback{Query: "query { currentKey { workspaceId } }", Pick: ".currentKey.workspaceId"}}
	m.Values["project"] = &commandspec.Value{Doc: "project slug"}
	m.Values["team"] = &commandspec.Value{Doc: "team id"}
	m.Values["count"] = &commandspec.Value{Doc: "how far"}
	return err
}

// round8TiesLookups fills each projectId from a slug, one through the
// workspace and one through a team, and the set commands from a fact. The
// hook lists no value of a lookup in Command.Values.
func round8TiesLookups(m *commandgen.Model) error {
	project := func(of string) *commandspec.ListBinding {
		return &commandspec.ListBinding{Resolve: &commandspec.Resolve{
			Uses: []string{of, "project"}, Query: "query($" + of + ": ID!, $project: String!) { project(workspaceId: $" + of + ", slug: $project) { id } }",
			Pick: ".project.id", NotFound: "no project {project}",
		}}
	}
	m.Arguments = map[string]*commandspec.ListBinding{"projectId": project("workspace"), "byTeam": project("team")}
	for field, lookup := range map[string]string{"tasks": "projectId", "tasksReq": "projectId", "drop": "projectId", "teamTasks": "byTeam", "purgeTasks": "byTeam"} {
		m.Field(field).Arg("projectId").Source = &commandspec.ArgSource{Resolve: lookup}
	}
	for name, x := range map[string][3]string{
		"toNum": {"setNum", "n", "text"}, "toYes": {"setYes", "y", "text"}, "toSize": {"setSize", "s", "text"}, "toText": {"setText", "t", "num"},
		"toMode": {"setMode", "m", "text"}, "toSlot": {"setSlot", "slot.n", "code"},
	} {
		round8Finds(m, name, x[0], x[1], x[2])
	}
	m.Field("setMode").Arg("m").Choices = []string{"merge", "replace"}
	m.Field("drop").Confirm = &commandspec.Confirm{Message: "Drop {id}?", When: `.id == "last"`}
	return nil
}

// round8Finds fills an argument from a fact the API is asked for.
func round8Finds(m *commandgen.Model, name, field, arg, fact string) {
	m.Arguments[name] = &commandspec.ListBinding{Resolve: &commandspec.Resolve{Query: "query { facts { " + fact + " } }", Pick: ".facts." + fact}}
	m.Field(field).Arg(arg).Source = &commandspec.ArgSource{Resolve: name}
}

func round8TiesSecrets(m *commandgen.Model) error {
	m.Values["pin"] = &commandspec.Value{Flag: commandspec.Ptr("")}
	m.Values["path"] = &commandspec.Value{Flag: commandspec.Ptr(""), Fallback: &commandspec.Fallback{Query: "query { facts { path } }", Pick: ".facts.path"}}
	m.Values["vault"] = &commandspec.Value{Flag: commandspec.Ptr(""), Fallback: &commandspec.Fallback{Query: "query { facts { word } }", Pick: ".facts.word"}}
	m.Field("upload").Arg("body").File = true
	for _, field := range []string{"signIn", "signInB"} {
		m.Field(field).Arg("pin").Secret, m.Field(field).Arg("user").Short = true, "u"
	}
	m.Field("signInB").Arg("pin").Source = &commandspec.ArgSource{Value: "pin"}
	m.Field("seal").Arg("word").Secret = true
	round8Adds(m, "who", "Say which workspace", commandspec.CustomSpec{}).Values = []string{"workspace", "project"}
	round8Adds(m, "sweep", "Drop an item of the app's own workspace", commandspec.CustomSpec{}).Values = []string{"workspace", "project"}
	return errors.Join(m.Fill(m.Field("signIn"), "pin", "pin"), m.Fill(m.Field("upload"), "body", "path"), m.Fill(m.Field("store"), "blob", "path"),
		m.Fill(m.Field("say"), "text", "path"), m.Fill(m.Field("seal"), "word", "vault"))
}

func round8TiesSetup(a *App, _ *scenRun) {
	a.Handle("who", func(c *Ctx) error {
		for range 2 {
			v, source, err := c.Value("workspace")
			if err != nil {
				return err
			}
			_, _ = fmt.Fprintln(c.Stdout, v, source)
		}
		_, err := c.RequireValue("team")
		return err
	})
	a.Handle("sweep", func(c *Ctx) error {
		_, err := c.Call("drop", map[string]any{"workspaceId": "ws_2", "id": "i1"})
		return err
	})
}

// round8TiesResolve is the made-up server: the key's workspace is ws_1, and
// a project's id is named after its workspace and slug.
func round8TiesResolve() func(c *scenCall) any {
	fake := round7Fake("round8-ties", nil)
	return func(c *scenCall) any {
		switch {
		case c.Mode != "":
		case c.Field == "currentKey":
			return obj{"workspaceId": "ws_1"}
		case c.Field == "facts":
			return obj{"text": "12", "code": "42", "num": 7, "frac": 1.5, "yes": true, "word": round8Vault, "path": "notes.txt"}
		case c.Field == "project" && argStr(c.Args, "slug") == "nowhere":
			return nil
		case c.Field == "project":
			return obj{"id": argStr(c.Args, "workspaceId") + "-" + argStr(c.Args, "slug")}
		case c.Field == "count":
			return c.Args["n"]
		}
		return fake(c)
	}
}
