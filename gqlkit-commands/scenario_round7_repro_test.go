package commands

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// A secret an account holds, and one a handler puts into a request.
const (
	round7Account = "linden-creek"
	round7Pin     = "juniper-lane"
)

// round7ReproScenarios are repro: the small schemas of tester A's repro
// program, put together in one app. A command is named after what its
// finding is about.
func round7ReproScenarios() []*scenario {
	return []*scenario{{
		name: "round7-repro", app: "repro",
		cfg:  commandgen.Config{Scalars: map[string]string{"JSON": commandspec.ArgJSON, "Dt": commandspec.ArgTime, "Big": commandspec.ArgInt}},
		opts: []commandgen.Option{commandgen.Hook(round7ReproHook)},
		root: func(root *cobra.Command) {
			login := &cobra.Command{Use: "sign-in", Short: "Sign in", Run: func(*cobra.Command, []string) {}}
			login.Flags().String("team", "", "team")
			login.Flags().Bool("web", false, "in the browser")
			login.Flags().Bool("code", false, "with a code")
			_ = login.MarkFlagRequired("team")
			login.MarkFlagsMutuallyExclusive("web", "code")
			root.AddCommand(login)
		},
		setup:     round7ReproSetup,
		resolve:   round7ReproResolve(),
		inSecrets: map[string]string{"pin": round7Pin}, outSecrets: map[string]string{"account": round7Account},
		token:  "tok-sentinel-r7p",
		probes: round7ReproProbes(),
		steps:  slices.Concat(round7ReproSteps(), round7ReproInputs()),
	}}
}

func round7ReproHook(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "repro", Summary: "One command per finding"}
	m.Values = map[string]*commandspec.Value{
		"project": {Doc: "project slug", Default: commandspec.Ptr("web")},
		"mine":    {Doc: "your own project", Fallback: &commandspec.Fallback{Query: "{ me }", Pick: ".me"}},
	}
	m.Output.Formats = map[string]*commandspec.Format{
		"line": {Kind: commandspec.FormatTemplate, Text: "{{range .}}{{.id}} {{printf \"%.2f\" .cpu}}{{if gt .cpu 1.0}} busy{{end}}\n{{end}}"},
	}
	m.Field("settings").Output.Define = map[string]*commandspec.Format{"env": {Kind: commandspec.FormatKeyValue, Key: `"P_" + .key`, Value: ".env"}}
	c := m.Field("label")
	c.Arg("labels").Default, c.Arg("m").Default, c.Arg("h").Default = `{"by":"cli"}`, `[1,2]`, "OK,DOWN"
	m.Field("save").Arg("input.size").Default = 5
	m.Field("deploy").Confirm = &commandspec.Confirm{Message: "Deploy to {env}?", When: `.env == "PROD"`, Match: "env"}
	m.Field("release").Confirm = &commandspec.Confirm{Match: "env"}
	m.Hooks.Before = []commandspec.HookRef{{Hook: "noforce", Commands: []string{"drop"}}, {Hook: "trace", Commands: []string{"scale", "lookup"}}, {Hook: "audit", Commands: []string{"keep-pin", "store"}}}
	m.Secrets.Fields = []string{"Account.token"}
	c = m.Field("store")
	c.Arg("in.pin").Secret, c.Arg("pin").Secret, c.Arg("creds").Secret = true, true, true
	flags := map[string]*commandspec.CustomFlag{
		"reason": {Type: commandspec.CustomFlagString, Required: true}, "keep": {Type: commandspec.CustomFlagInt}, "age": {Type: commandspec.CustomFlagDuration},
		"scope": {Type: commandspec.CustomFlagString, Choices: []string{"cache", "all"}},
	}
	m.Field("sweep").Custom = &commandspec.CustomSpec{Mode: commandspec.ModeWrap, Flags: flags}
	m.Field("clear").Custom = &commandspec.CustomSpec{Mode: commandspec.ModeReplace, Flags: flags}
	for name, words := range map[string][]string{"report": {"key"}, "late": nil, "uses": nil, "tidy": nil, "go-types": {"way"}, "keep-pin": {"way"}} {
		m.Add(&commandspec.Command{Name: name, Kind: commandspec.KindCustom, Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Positional: words}})
	}
	return errors.Join(
		m.Positional(m.Field("by"), "ids"), m.Positional(m.Field("matrix"), "rows"), m.Positional(m.Field("docs"), "items"),
		m.Rename("serviceList", "service list"), m.Rename("widget", "widget get"), m.Rename("widgets", "widget list"),
		m.Fill(m.Field("serviceList"), "projectId", "project"), m.Fill(m.Field("services"), "projectId", "project"), m.Fill(m.Field("scale"), "projectId", "mine"),
		m.Page(m.Field("orders"), commandspec.PagingSpec{
			Style: commandspec.PagingRelay, Limit: "first", Cursor: "after", Next: ".pageInfo.endCursor", HasNext: ".pageInfo.hasNextPage", Items: "[.edges[].node]",
		}),
		m.Page(m.Field("usage"), commandspec.PagingSpec{Style: commandspec.PagingPage, Page: "page", Limit: "perPage", TotalPages: ".pages", Items: ".rows"}),
		m.Page(m.Field("rows"), commandspec.PagingSpec{Style: commandspec.PagingOffset}),
		m.Page(m.Field("lines"), commandspec.PagingSpec{Style: commandspec.PagingCursor}),
	)
}

func round7ReproSetup(a *App, r *scenRun) {
	// noforce takes force out, wherever it stands, and trace tells what it
	// runs for.
	a.Hook("noforce", func(h *HookCtx) error {
		delete(h.Variables, "force")
		if in, ok := h.Variables["input"].(map[string]any); ok {
			delete(in, "force")
		}
		return nil
	})
	a.Hook("trace", func(h *HookCtx) error { _, err := fmt.Fprintln(r.stderr, "trace:", h.Command); return err })
	seen := func(c *Ctx) {
		_, _ = fmt.Fprintf(c.Stderr, "reason=%q keep=%d age=%v scope=%q\n", c.Flags.String("reason"), c.Flags.Int("keep"), c.Flags.Duration("age"), c.Flags.String("scope"))
	}
	a.Wrap("sweep", func(c *Ctx, next func() (*Result, error)) (*Result, error) { seen(c); return next() })
	a.Handle("clear", func(c *Ctx) error {
		seen(c)
		res, err := c.Call("clear", nil)
		if err != nil {
			return err
		}
		return c.Print(res)
	})
	a.Handle("report", func(c *Ctx) error { return c.Print([]map[string]any{{c.Args[0]: 7, "ok": 2}}) })
	// audit logs what it sees; with COPY it also gives a login's pin twice.
	a.Hook("audit", func(h *HookCtx) error {
		if in, ok := h.Variables["in"].(map[string]any); ok && r.getenv("COPY") == "1" {
			in["title"] = in["pin"]
		}
		b, err := json.Marshal(h.Variables)
		_, printed := fmt.Fprintf(r.stderr, "audit: %s\n", b)
		return errors.Join(err, printed)
	})
	a.Handle("uses", round7Uses)
	a.Handle("keep-pin", round7KeepPin)
	a.Handle("tidy", round7Tidy)
	a.Handle("go-types", round7GoTypes)
	a.Handle("late", func(c *Ctx) error {
		var none []string
		return errors.Join(c.Print(none), c.Print(map[string]any{"late": none}), c.Print([]string{}))
	})
}

// round7ReproResolve is the made-up server, whose list of rows has seven, or
// as many as the mode "rows N" says, the second of them hidden.
func round7ReproResolve() func(c *scenCall) any {
	fake := round7Fake("round7-repro", nil)
	return func(c *scenCall) any {
		total, small := 7, strings.HasPrefix(c.Mode, "rows ")
		if small {
			_, _ = fmt.Sscanf(c.Mode, "rows %d", &total)
		}
		if c.Mode == "quote" {
			b, _ := json.Marshal(c.Args)
			return scenErr("refused: "+string(b), "REFUSED")
		}
		if c.Field != "rows" || c.Mode != "" && !small {
			return fake(c)
		}
		all := make([]any, total)
		for i := range all {
			all[i] = obj{"id": i, "hidden": i == 1}
		}
		return window(all, argInt(c.Args, "offset", 0), argInt(c.Args, "limit", 2))
	}
}

// round7ReproFlags are the runs of a command with a handler's flags: what
// they break ends before the handler and before anything is sent.
func round7ReproFlags(note, name string) step {
	return ln(note, name+" --id 1").each(
		v("").exits(2).sends().never("reason="), v("--reason r --scope nope").exits(2).sends().never("reason="), v("--reason r --keep abc").exits(2).sends(), v("--reason r --age 5x").exits(2).sends(),
		v("--reason r --scope CACHE --keep 3 --age 5m").exits(0).sends(`{"id":"1"}`).says(`reason="r" keep=3 age=5m0s scope="cache"`))
}

func round7ReproOrg(root *cobra.Command) {
	root.PersistentFlags().String("org", "", "organisation")
	_ = root.MarkPersistentFlagRequired("org")
}

// round7Visible drops a row a person may not see, and round7Small asks for
// smaller pages than the runner does.
func round7Visible(a *App, _ *scenRun) {
	a.Hook("visible", func(h *HookCtx) error {
		h.Data = json.RawMessage(strings.Replace(string(h.Data), `,{"id":1,"hidden":true}`, "", 1))
		return nil
	})
}

func round7Small(a *App, _ *scenRun) {
	a.Hook("small", func(h *HookCtx) error { h.Variables["limit"] = 3; return nil })
}

// round7Uses counts by an account's secret: as a value, and as keys.
func round7Uses(c *Ctx) error {
	res, err := c.Call("account", nil)
	if err != nil {
		return err
	}
	var x struct{ Token string }
	if err := res.Decode(&x); err != nil {
		return err
	}
	return errors.Join(c.Print(map[string]any{"last": x.Token}), c.Print(map[string]int{x.Token: 3, "other": 1}))
}

// round7KeepPin sends the same secret in the Go types a handler builds a
// request from.
func round7KeepPin(c *Ctx) error {
	type creds struct {
		Title string `json:"title"`
		Pin   string `json:"pin"`
	}
	type word string
	pin := round7Pin
	const in, one = "mutation($in: Creds) { store(in: $in) }", "mutation($p: String) { store(pin: $p) }"
	ways := map[string]func() error{
		"map":         func() error { return c.Query(in, map[string]any{"in": map[string]any{"title": "t", "pin": pin}}, nil) },
		"struct":      func() error { return c.Query(in, map[string]any{"in": creds{"t", pin}}, nil) },
		"pointer":     func() error { return c.Query(in, map[string]any{"in": &creds{"t", pin}}, nil) },
		"map-of-text": func() error { return c.Query(in, map[string]any{"in": map[string]string{"pin": pin}}, nil) },
		"raw":         func() error { return c.Query(in, map[string]any{"in": json.RawMessage(`{"pin":"` + pin + `"}`)}, nil) },
		"text":        func() error { return c.Query(one, map[string]any{"p": pin}, nil) },
		"text-ptr":    func() error { return c.Query(one, map[string]any{"p": &pin}, nil) },
		"named":       func() error { return c.Query(one, map[string]any{"p": word(pin)}, nil) },
		"call-struct": func() error { _, err := c.Call("store", map[string]any{"creds": creds{"t", pin}}); return err },
	}
	return ways[c.Args[0]]()
}

// round7Tidy hands the bytes of one answer to the next calls.
func round7Tidy(c *Ctx) error {
	old, err := c.Call("old", nil)
	if err != nil {
		return err
	}
	for _, name := range []string{"archive", "tag"} {
		if _, err := c.Call(name, map[string]any{"ids": old.Raw}); err != nil {
			return err
		}
	}
	return nil
}

// round7GoTypes calls a command with the types a Go SDK of the same API has.
func round7GoTypes(c *Ctx) error {
	type role string
	type draft struct {
		Title string `json:"title"`
	}
	five := 5
	calls := map[string]struct {
		command string
		vars    map[string]any
	}{
		"named":       {"invite", map[string]any{"role": role("ADMIN")}},
		"wrong":       {"invite", map[string]any{"role": role("OWNER")}},
		"pointer":     {"size", map[string]any{"n": &five}},
		"struct":      {"keep", map[string]any{"in": draft{"a"}}},
		"map-of-text": {"keep", map[string]any{"in": map[string]string{"title": "a"}}},
		"named-text":  {"note", map[string]any{"text": role("ADMIN")}},
		"bytes":       {"archive", map[string]any{"ids": []byte{1, 2}}},
	}
	call := calls[c.Args[0]]
	_, err := c.Call(call.command, call.vars)
	return err
}
