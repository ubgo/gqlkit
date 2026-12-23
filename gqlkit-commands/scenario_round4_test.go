package commands

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strconv"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Blind test 4 (2026-12-23): the examples as their READMEs run them (the
// acme example's list, rebuilt here from its gen/main.go), an app that
// upgrades from schema v1 to v2, and an agent app (custom commands with
// Ctx.Call, Ctx.Query and Ctx.ReadSecret, secrets in and out, --yes
// everywhere, the mask mode). Report: docsi/reviews/2026-12-23-blind-test-4.md
// (private).

// round4ExitWrongEndpoint is the acme example's own exit (HTTP 404).
const round4ExitWrongEndpoint = 70

func round4Scenarios() []*scenario {
	examples := &scenario{
		name: "round4-examples",
		app:  "acme",
		cfg: commandgen.Config{
			Scalars: map[string]string{"DateTime": commandspec.ArgTime, "Metadata": commandspec.ArgJSON},
			Naming:  commandgen.Naming{Command: commandgen.GroupVerb()},
		},
		opts: []commandgen.Option{
			commandgen.Filter(func(op *commandgen.Operation) bool { return op.Name != "node" }),
			commandgen.Hook(round4ExamplesHook),
		},
		root: func(root *cobra.Command) {
			root.PersistentFlags().String("host", "", "server URL")
		},
		setup: round4ExamplesSetup,
		resolve: func(c *scenCall) any {
			if c.Mode == "404" {
				return scenRaw{Status: 404, Body: "404 page not found", Type: "text/plain"}
			}
			if c.Mode == "bodyerr" {
				return scenRaw{Status: 400, Body: `{"error":{"code":"BAD","message":"nope"}}`}
			}
			return todoResolve(c)
		},
		inSecrets: map[string]string{"message": "hunter2sentinel", "message2": "Topsecret.Reason_4"},
		token:     "tok-sentinel-r4",
		steps:     round4ExamplesSteps(),
	}
	upgradeCfg := commandgen.Config{Naming: commandgen.Naming{Command: commandgen.GroupVerb()}}
	v1 := &scenario{
		name: "round4-upgrade-v1", dir: "round4-upgrade", app: "gizmo", schemas: []string{"v1.graphql"},
		cfg:     upgradeCfg,
		opts:    []commandgen.Option{commandgen.Hook(round4UpgradeHook(1))},
		resolve: round4UpgradeResolve,
		steps: []step{
			ln("v1: help", "--help"),
			ln("v1: get", "widget get w1"),
			ln("v1: list", "widget list --limit 2"),
			ln("v1: count", "gadget-count get"),
			ln("v1: create", "widget create --name A --dry-run"),
			ln("v1: llms.txt", "describe --llms"),
		},
	}
	v2 := &scenario{
		name: "round4-upgrade-v2", dir: "round4-upgrade", app: "gizmo", schemas: []string{"v2.graphql"},
		cfg:     upgradeCfg,
		opts:    []commandgen.Option{commandgen.Hook(round4UpgradeHook(2))},
		resolve: round4UpgradeResolve,
		probes: []scenProbe{
			positionalProbe("E15: a positional naming an argument the schema renamed", "widget", "id"),
		},
		steps: []step{
			ln("E9: v2 help", "--help"),
			ln("E9: the old flag is gone", "widget get --id w1"),
			ln("E9: the new one", "widget get --widget-id w1"),
			ln("E9: the old paging flags", "widget list --limit 2 --offset 1"),
			ln("E9: the new paging", "widget list --all"),
			ln("E9: the removed command", "gadget-count get"),
			ln("E9: the new required field", "widget create --name A --dry-run"),
			ln("E9: given", "widget create --name A --owner-id o1 --dry-run"),
			ln("E9: llms.txt", "describe --llms"),
		},
	}
	agent := &scenario{
		name: "round4-agent",
		app:  "gadgetry",
		cfg:  commandgen.Config{Naming: commandgen.Naming{Command: commandgen.GroupVerb()}},
		opts: []commandgen.Option{commandgen.Hook(round4AgentHook)},
		flags: map[string]FlagName{
			commandspec.FlagYes: {Everywhere: true},
		},
		setup:      round4AgentSetup,
		resolve:    round4AgentResolve,
		inSecrets:  map[string]string{"reason": "topsecretreason"},
		outSecrets: map[string]string{"apikey": "wkey-sentinel-"},
		token:      "tok-sentinel-r4a",
		steps:      round4AgentSteps(),
	}
	return []*scenario{examples, v1, v2, agent}
}

// round4ExamplesHook is the acme example's generator settings
// (examples/commands/acme/gen/main.go: app, names, behaviour, inputs and
// errorCodes).
func round4ExamplesHook(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "acme", Summary: "Todos and users of the mock API"}
	m.Errors.Exact = map[string]int{
		"MOCK_FAILURE": commandspec.ExitAPIError, "UNAUTHENTICATED": commandspec.ExitUnauthenticated, "FORBIDDEN": commandspec.ExitForbidden,
		"CONFLICT": commandspec.ExitConflict, "RATE_LIMITED": commandspec.ExitRateLimited,
	}
	m.Errors.Segment = map[string]int{"NOT_FOUND": commandspec.ExitNotFound}
	m.Errors.HTTP = maps.Clone(commandspec.DefaultHTTPExits)
	m.Errors.HTTP["404"] = round4ExitWrongEndpoint
	m.Errors.Exits = map[string]string{strconv.Itoa(round4ExitWrongEndpoint): "wrong_endpoint"}
	m.Errors.Messages = map[string]string{
		"wrong_endpoint": "no GraphQL API at this address ({message}); check --host or ACME_HOST",
		"RATE_LIMITED":   "the API is busy, try again in a minute ({message})",
	}
	m.Hooks.Before = []commandspec.HookRef{{Hook: "trace", Commands: []string{"*"}}}
	m.Add(&commandspec.Command{
		Name: "todo stats", Kind: commandspec.KindCustom, Summary: "Count open and done todos",
		Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Flags: map[string]*commandspec.CustomFlag{
			"by-user": {Type: commandspec.CustomFlagBool, Doc: "count per user"},
		}},
	})
	m.Flags.Lists.Comma = commandspec.CommaAll
	var errs []error
	for field, name := range map[string]string{
		"todosConnection": "todo page", "ping": "ping", "fail": "fail", "search": "search", "echo": "echo",
		"sum": "sum", "serverInfo": "server-info", "requestHeader": "request-header",
		"upsertUser": "user upsert", "completeAllTodos": "todo complete-all",
	} {
		errs = append(errs, m.Rename(field, name))
	}
	for field, args := range map[string][]string{
		"todo": {"id"}, "user": {"id"}, "search": {"term"}, "sum": {"a", "b"},
		"requestHeader": {"name"}, "updateTodo": {"id"}, "deleteTodo": {"id"},
	} {
		errs = append(errs, m.Edit(field, func(c *commandspec.Command) error { return m.Positional(c, args...) }))
	}
	confirm := func(field, message string) error {
		return m.Edit(field, func(c *commandspec.Command) error { c.Confirm = &commandspec.Confirm{Message: message}; return nil })
	}
	errs = append(errs,
		m.Edit("todos", func(c *commandspec.Command) error {
			if err := m.Page(c, commandspec.PagingSpec{Style: commandspec.PagingOffset}); err != nil {
				return err
			}
			c.Output.Columns = commandspec.Columns("id", "text", "done", "priority", "USER=.user.name")
			done := c.Arg("filter.done")
			done.Invert, done.Doc = &commandspec.Invert{Flag: "open"}, "only todos not done"
			return nil
		}),
		m.Edit("todosConnection", func(c *commandspec.Command) error {
			c.Output = &commandspec.CommandOutput{From: "[.edges[].node]", Columns: commandspec.Columns("id", "text", "done", "priority", "createdAt", "metadata")}
			return nil
		}),
		confirm("deleteTodo", "Delete todo {id}?"),
		confirm("completeAllTodos", "Mark every todo done?"),
		m.Edit("echo", func(c *commandspec.Command) error {
			message := c.Arg("message")
			message.Secret, message.Doc = true, "the message, read from stdin"
			return nil
		}),
		m.Edit("updateTodo", func(c *commandspec.Command) error {
			text := c.Arg("input.text")
			text.File, text.Flag, text.Doc = true, "text-file", "the new text, read from a file"
			return nil
		}),
		m.Edit("upsertUser", func(c *commandspec.Command) error {
			c.Arg("role").Default = "GUEST"
			c.Arg("name").Short = "n"
			c.Arg("id").HiddenFlag = true
			return nil
		}),
	)
	return errors.Join(errs...)
}

// round4ExamplesSetup registers the example's trace hook (ACME_TRACE=1
// prints each request's variables, a redacted copy) and todo stats.
func round4ExamplesSetup(a *App, r *scenRun) {
	a.Hook("trace", func(h *HookCtx) error {
		if r.getenv("ACME_TRACE") != "1" {
			return nil
		}
		b, err := json.Marshal(map[string]any{"command": h.Command, "document": h.Document, "variables": h.Variables})
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(r.stderr, string(b))
		return err
	})
	a.Handle("todo stats", func(c *Ctx) error {
		res, err := c.CallAll("todo list", nil)
		if err != nil || res == nil {
			return err
		}
		var all []struct {
			Done bool `json:"done"`
			User struct {
				Name string `json:"name"`
			} `json:"user"`
		}
		if err := res.Decode(&all); err != nil {
			return err
		}
		type counts struct {
			Open int `json:"open"`
			Done int `json:"done"`
		}
		add := func(c *counts, done bool) {
			if done {
				c.Done++
			} else {
				c.Open++
			}
		}
		if !c.Flags.Bool("by-user") {
			var total counts
			for _, t := range all {
				add(&total, t.Done)
			}
			return c.Print(total)
		}
		per := map[string]*counts{}
		for _, t := range all {
			if per[t.User.Name] == nil {
				per[t.User.Name] = &counts{}
			}
			add(per[t.User.Name], t.Done)
		}
		return c.Print(per)
	})
}

func round4ExamplesSteps() []step {
	ty := "in,out,err"
	return []step{
		ln("E1: a secret variable of api graphql is redacted in a dry run", "api graphql --query 'query($m: String!){ echo(message: $m) }' --var-stdin m --dry-run").input("«message»\n"),
		ln("E1: and to a hook without NeedsSecrets", "api graphql --query 'query($m: String!){ echo(message: $m) }' --var-stdin m").input("«message»\n").with("ACME_TRACE").echoes(),
		ln("E1: the generated command redacts it", "echo --message-stdin --dry-run").input("«message»\n"),
		ln("E1: and its trace", "echo --message-stdin").input("«message»\n").with("ACME_TRACE").echoes(),
		ln("E2: a wrong kind in --input-json is exit 2 before sending", `todo create --input-json '{"text":true,"userId":"1"}'`),
		ln("E2: an unknown field", `todo create --input-json '{"text":"a","userId":"1","bogus":1}'`),
		ln("E2: an object for an ID", `todo create --input-json '{"text":"a","userId":{"x":1}}' --dry-run`),
		ln("E2: a number for a string", `todo create --input-json '{"text":5,"userId":"1"}' --dry-run`),
		ln("E2: an Int field", `todo create --input-json '{"text":"a","userId":"1","priority":"high"}'`),
		ln("E3: a terminal with no answer", "todo delete 2 --json").term(ty),
		ln("E3: a secret prompt with no answer", "echo --json").term(ty),
		ln("E7: a typo in the verb before flags", "todo creat --text hello --user-id 1"),
		ln("E7", "user craete --name bob"),
		ln("E7: without flags", "todo creat"),
		ln("E11: the human line on a terminal", "todo delete 1").term("err"),
		ln("E12: EOF at the secret prompt ends the run", "echo").term(ty),
		ln("E13: a closed pipe", "todo list --all").closeAfter(20),
		ln("E13: a closed pipe, collected", "todo list --all -o yaml").closeAfter(20),
		ln("E14: a drifted registration", "todo get 1").registered(func(a *App, _ *scenRun) {
			a.Handle("todo archive", func(*Ctx) error { return nil })
		}),
		ln("E15: -o yaml --json names -o", "todo get 1 -o yaml --json"),
		ln("E15: the default selection and a self-reference", "todo get 1 --dry-run"),
		ln("E15: a table of --select with an object", "todo list -o table --select 'id user { name }'"),

		// The example's README and the example walkthrough.
		ln("ok: todo list", "todo list"),
		ln("ok: a table", "todo list").term("out"),
		ln("ok: --open", "todo list --open"),
		ln("ok: todo get", "todo get 1"),
		ln("ok: the connection", "todo page -o table"),
		ln("ok: stats", "todo stats"),
		ln("ok: stats per user", "todo stats --by-user -o yaml"),
		ln("ok: a secret from stdin", "echo --message-stdin").input("«message»\n").echoes(),
		ln("ok: a secret on argv", "echo --message «message»"),
		ln("ok: --var for a secret argument", "api graphql --query 'query($m: String!){ echo(message: $m) }' --var m=«message»"),
		ln("ok: two stdin readers", "api graphql --file - --var-stdin m").input("«message»\n"),
		ln("ok: a server that echoes the secret", "echo --message-stdin").input("«message2»\n").mode("echoerr"),
		ln("ok: sum", "sum 2 3"),
		ln("ok: search a union", "search Bob"),
		ln("ok: server info", "server-info"),
		ln("ok: request header", "request-header User-Agent"),
		ln("ok: --tags split at commas", "todo create --text a --user-id 1 --tags docs,demo --dry-run"),
		ln("ok: --text-file", "todo update 1 --text-file «tmp»/t.txt --dry-run").file("t.txt", "from a file\n"),
		ln("ok: --text-file that is missing", "todo update 1 --text-file «tmp»/none.txt --dry-run"),
		ln("ok: user upsert sends the default", "user upsert -n Carol --dry-run"),
		ln("ok: complete-all asks", "todo complete-all"),
		ln("ok: MOCK_FAILURE is 1", "fail"),
		ln("ok: UNAUTHENTICATED is 3", "fail --code UNAUTHENTICATED"),
		ln("ok: FORBIDDEN is 4", "fail --code FORBIDDEN"),
		ln("ok: x.NOT_FOUND.y is 5", "fail --code x.NOT_FOUND.y"),
		ln("ok: NOT_FOUNDISH stays 1", "fail --code NOT_FOUNDISH"),
		ln("ok: CONFLICT is 6", "fail --code CONFLICT"),
		ln("ok: RATE_LIMITED is 7 with its message", "fail --code RATE_LIMITED"),
		ln("ok: wrong endpoint is 70", "ping").mode("404"),
		ln("ok: a non-GraphQL error body keeps its code", "ping").mode("bodyerr"),
		ln("ok: connection refused is 8", "ping").host("http://ADDR/query"),
		ln("ok: validation is 9", "api graphql --query '{ nope }'"),
		ln("ok: partial data is 11", "api graphql --query '{ ping fail }'"),
		ln("ok: one-value flags given twice", "todo create --text a --text b --user-id 1"),
		ln("ok: --select breakouts are refused", "todo get 1 --select 'id } mutation { completeAllTodos'"),
		ln("ok: --input-json '[1]'", "todo create --input-json '[1]'"),
		ln("ok: blank IDs are refused", "todo get ''"),
		ln("ok: enums in any case", "user upsert --name A --role admin --dry-run"),
		ln("ok: describe --json lists the exits", "describe --json ping"),
		ln("ok: describe by alias path", "describe --json todo get"),
		ln("ok: describe --llms", "describe --llms"),
	}
}

// round4UpgradeHook is the upgrade app's hook for schema v1 or v2.
func round4UpgradeHook(v int) func(m *commandgen.Model) error {
	return func(m *commandgen.Model) error {
		m.App = commandspec.App{Name: "gizmo", Summary: "Widgets, before and after an upgrade"}
		if v == 1 {
			return errors.Join(
				m.Edit("widget", func(c *commandspec.Command) error { return m.Positional(c, "id") }),
				m.Edit("widgets", func(c *commandspec.Command) error {
					return m.Page(c, commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset"})
				}),
			)
		}
		return errors.Join(
			m.Edit("widget", func(c *commandspec.Command) error { return m.Positional(c, "widgetId") }),
			m.Edit("widgets", func(c *commandspec.Command) error {
				return m.Page(c, commandspec.PagingSpec{Style: commandspec.PagingRelay})
			}),
		)
	}
}

func round4UpgradeResolve(c *scenCall) any {
	ws := []obj{{"id": "w1", "name": "One", "ownerId": "o1"}, {"id": "w2", "name": "Two", "ownerId": "o1"}, {"id": "w3", "name": "Three", "ownerId": "o2"}}
	switch c.Field {
	case "widget":
		id := argStr(c.Args, "id") + argStr(c.Args, "widgetId")
		for _, w := range ws {
			if w["id"] == id {
				return w
			}
		}
		return nil
	case "widgets":
		if _, ok := c.Args["first"]; ok || c.Args["after"] != nil {
			return scenRelayPage(ws, argInt(c.Args, "first", 2), argStr(c.Args, "after"))
		}
		return anys(window(ws, argInt(c.Args, "offset", 0), argInt(c.Args, "limit", 10)))
	case "gadgetCount":
		return 7
	case "createWidget":
		return ws[0]
	}
	return nil
}

func round4AgentHook(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "gadgetry", Summary: "Widgets for agents"}
	m.Secrets.Fields = []string{"Widget.apiKey"}
	m.Paging.MaxItems = 50
	m.Add(&commandspec.Command{
		Name: "widget clone", Kind: commandspec.KindCustom, Summary: "Clone a widget",
		Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Positional: []string{"id"}},
	})
	m.Add(&commandspec.Command{
		Name: "widget rotate-key", Kind: commandspec.KindCustom, Summary: "Rotate a widget's key with a secret reason",
		Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Positional: []string{"id"}, Flags: map[string]*commandspec.CustomFlag{
			"reason-stdin": {Type: commandspec.CustomFlagBool, Doc: "read the reason from stdin"},
		}},
	})
	m.Add(&commandspec.Command{
		Name: "widget report", Kind: commandspec.KindCustom, Summary: "A report by kind",
		Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Flags: map[string]*commandspec.CustomFlag{
			"kind": {Type: commandspec.CustomFlagString, Doc: "the kind", Required: true, Choices: []string{"BOLT", "NUT", "GEAR"}},
		}},
	})
	return errors.Join(
		m.Edit("widgets", func(c *commandspec.Command) error {
			c.Aliases = []string{"ls"}
			return m.Page(c, commandspec.PagingSpec{Style: commandspec.PagingRelay})
		}),
		m.Edit("widget", func(c *commandspec.Command) error { return m.Positional(c, "id") }),
		m.Edit("deleteWidget", func(c *commandspec.Command) error {
			c.Confirm = &commandspec.Confirm{}
			return m.Positional(c, "id")
		}),
		m.Edit("rotateKey", func(c *commandspec.Command) error {
			c.Arg("reason").Secret = true
			return m.Rename("rotateKey", "widget rotate-key-raw")
		}),
		m.Rename("widgetsByColor", "widget by-color"),
		m.Rename("check", "check"),
	)
}

func round4AgentSetup(a *App, _ *scenRun) {
	a.Handle("widget clone", func(c *Ctx) error {
		res, err := c.Call("widget get", map[string]any{"id": c.Args[0]})
		if err != nil || res == nil {
			return err
		}
		var w map[string]any
		if err := res.Decode(&w); err != nil {
			return err
		}
		res, err = c.Call("widget create", map[string]any{"name": fmt.Sprint(w["name"], " copy"), "kind": w["kind"]})
		if err != nil || res == nil {
			return err
		}
		return c.Print(res)
	})
	a.Handle("widget rotate-key", func(c *Ctx) error {
		reason, err := c.ReadSecret("reason:", "reason-stdin")
		if err != nil {
			return err
		}
		var out json.RawMessage
		if err := c.Query("mutation($id: ID!, $r: String) { rotateKey(id: $id, reason: $r) { id apiKey } }", map[string]any{"id": c.Args[0], "r": reason}, &out); err != nil {
			return err
		}
		if c.DryRun() {
			return nil
		}
		return c.Print(out)
	})
	a.Handle("widget report", func(c *Ctx) error {
		res, err := c.CallAll("widget list", nil)
		if err != nil || res == nil {
			return err
		}
		var ws []map[string]any
		if err := res.Decode(&ws); err != nil {
			return err
		}
		n := 0
		for _, w := range ws {
			if w["kind"] == c.Flags.String("kind") {
				n++
			}
		}
		return c.Print(map[string]any{"kind": c.Flags.String("kind"), "count": n})
	})
}

func round4AgentResolve(c *scenCall) any {
	var ws []obj
	for i := 1; i <= 120; i++ {
		ws = append(ws, obj{"id": fmt.Sprintf("w%d", i), "name": fmt.Sprintf("Widget %d", i), "kind": []string{"BOLT", "NUT", "GEAR"}[i%3],
			"price": float64(i) + 0.5, "apiKey": fmt.Sprintf("wkey-sentinel-w%d", i), "chain": nil})
	}
	ws[1]["chain"] = ws[0]
	switch c.Field {
	case "widgets":
		p := scenRelayPage(ws, argInt(c.Args, "first", 10), argStr(c.Args, "after"))
		p["totalCount"] = len(ws)
		return p
	case "widget":
		for _, w := range ws {
			if w["id"] == argStr(c.Args, "id") {
				return w
			}
		}
		return nil
	case "widgetsByColor":
		return anys(ws[:2])
	case "check":
		return argInt(c.Args, "big", 0)
	case "createWidget":
		w := maps.Clone(ws[0])
		w["id"], w["name"], w["kind"] = "w999", argStr(c.Args, "name"), argStr(c.Args, "kind")
		return w
	case "deleteWidget":
		return true
	case "rotateKey":
		w := maps.Clone(ws[0])
		w["id"] = argStr(c.Args, "id")
		return w
	}
	return nil
}

func round4AgentSteps() []step {
	ty := "in,out,err"
	return []step{
		ln("E1: a handler's c.Query redacts a secret variable in a dry run", "widget rotate-key w1 --reason-stdin --dry-run").input("«reason»\n"),
		ln("E1: and sends it", "widget rotate-key w1 --reason-stdin --yes").input("«reason»\n"),
		ln("E4: --limit without --all is the server's page", "widget list --limit 3 --jq 'map(.name)'"),
		ln("E4: --all --limit gives items", "widget list --all --limit 3 --jq 'map(.name)'"),
		ln("E4: llms.txt says so", "describe --llms"),
		ln("E4: describe too", "describe --json widget list"),
		ln("E5: --all stops at MaxItems", "widget list --all --jq length"),
		ln("E5: --limit above the cap", "widget list --all --limit 100 --jq length"),
		ln("E6: the default selection keeps totalCount", "widget list --dry-run"),
		ln("E6", "widget list --limit 2"),
		ln("E15: a 600-value enum in help", "widget by-color --help"),
		ln("E15: an added command's positional in llms.txt", "describe --json widget clone"),
		ln("E15: an Int argument out of range", "check --big 99999999999999999999 --dry-run"),
		ln("E15: a 32-bit Int", "check --big 3000000000 --dry-run"),

		ln("ok: create with an enum", "widget create --name W --kind bolt"),
		ln("ok: delete without a terminal", "widget delete w1"),
		ln("ok: delete with --yes", "widget delete w1 --yes"),
		ln("ok: --yes everywhere", "widget get w1 --yes"),
		ln("ok: --yes on describe", "describe --yes --json widget get"),
		ln("ok: all names", "widget list --all --limit 5 --jq 'map(.name)'"),
		ln("ok: one field", "widget get w1 --jq .name"),
		ln("ok: Ctx.Call", "widget clone w2"),
		ln("ok: a custom command's required flag", "widget report"),
		ln("ok: and its choices", "widget report --kind nut"),
		ln("ok: CallAll", "widget report --kind NUT"),
		ln("ok: secret prompt on a terminal", "widget rotate-key w1 --yes").input("«reason»\n").term(ty),
		ln("ok: the generated secret argument", "widget rotate-key-raw --id w1 --reason-stdin --dry-run").input("«reason»\n"),
		ln("ok: the mask mode in json", "widget get w1 --show-secrets").with("AGENT"),
		ln("ok: the mask mode in a table", "widget list --limit 2 -o table --show-secrets").with("AGENT"),
		ln("ok: the mask mode with --select aliases", "widget get w1 --select 'id k: apiKey' --show-secrets").with("AGENT"),
		ln("ok: the mask mode in api graphql fragments", "api graphql --query '{ widget(id:\"w1\") { ...F } } fragment F on Widget { apiKey }' --show-secrets").with("AGENT"),
		ln("ok: the mask mode in c.Print", "widget rotate-key w1 --reason-stdin --yes --show-secrets").input("«reason»\n").with("AGENT"),
		ln("ok: --show-secrets", "widget get w1 --show-secrets").reveal(),
		ln("ok: describe --llms in the mask mode", "describe --llms").with("AGENT"),
		ln("ok: an alias path", "describe --json widget ls"),
	}
}
