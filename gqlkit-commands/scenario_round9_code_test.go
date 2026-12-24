package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"slices"
	"time"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// round9CodeScenarios are code: what an app's own Go code (a handler, a
// wrapper, a hook, a format, a sender) gets, and what a run makes of what
// it does. It joins tester A's k8, k16, k36 to k39, k44, k46, k56 and k69
// with B's p10 and t23.
func round9CodeScenarios() []*scenario {
	// The answer a sender keeps, and gives to more than one run (K15).
	kept := &Response{Data: json.RawMessage(`{"one":{"id":"1","name":"n","color":"red","paintedBy":null}}`), Status: 200}
	return []*scenario{{
		name: "round9-code", app: "code",
		cfg:  round7Config(1, map[string]string{"BigInt": commandspec.ArgInt, "DateTime": commandspec.ArgTime, "JSON": commandspec.ArgJSON}),
		opts: []commandgen.Option{commandgen.Hook(round9CodeHook)},
		options: func(o *Options, r *scenRun) {
			if r.getenv("KEPT") == "1" {
				o.Send = func(context.Context, *cobra.Command, Request) (*Response, error) { return kept, nil }
			}
			if r.getenv("FORCE") == "1" {
				o.Flags = map[string]FlagName{commandspec.FlagYes: {Name: "force"}}
			}
		},
		setup:      round9CodeSetup,
		resolve:    round7Fake("round9-code", nil),
		outSecrets: map[string]string{"stream": round9Stream},
		token:      "tok-sentinel-r9c",
		steps:      slices.Concat(round9CodePartial(), round9CodeNumbers(), round9CodeFields(), round9CodeCalls(), round9CodeEnds(), round9CodeAnswers()),
	}}
}

func round9CodeHook(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "code", Summary: "What the app's own code gets"}
	m.Secrets.Fields = []string{"User.token"}
	m.Groups = map[string][]string{"part": {"p"}}
	m.Values = map[string]*commandspec.Value{"org": {Fallback: &commandspec.Fallback{Query: "{ me { id } }", Pick: ".me.id"}}}
	m.Output.Formats = map[string]*commandspec.Format{
		"mark": {Kind: commandspec.FormatGo, Columns: commandspec.Columns("id", "name")},
		"free": {Kind: commandspec.FormatGo},
		"kv":   {Kind: commandspec.FormatKeyValue, Key: "id", Value: "name", Style: "json"},
	}
	m.Hooks.After = []commandspec.HookRef{{Hook: "refused", Commands: []string{"product create"}}, {Hook: "spelling", Commands: []string{"row list"}}}
	names := map[string]string{"me": "me", "widget": "widget show", "gadget": "gadget show", "gadgets": "gadget list", "one": "one", "rows": "row list", "parts": "part list", "users": "user list", "drop": "drop", "del": "del", "wipe": "wipe", "createProduct": "product create", "deleteProduct": "product delete", "file": "file"}
	errs := append(round7Renames(m, names), m.FillAll("org", "org"), m.Fill(m.Field("file"), "d.org", "org"),
		m.Page(m.Field("parts"), commandspec.PagingSpec{Style: commandspec.PagingRelay}), m.Page(m.Field("users"), commandspec.PagingSpec{Style: commandspec.PagingOffset}))

	m.Field("widget").Custom = &commandspec.CustomSpec{Mode: commandspec.ModeReplace}
	m.Field("gadget").Custom = &commandspec.CustomSpec{Mode: commandspec.ModeReplace, Select: true}
	m.Field("parts").Custom = &commandspec.CustomSpec{Mode: commandspec.ModeReplace}
	m.Field("wipe").Custom = &commandspec.CustomSpec{Mode: commandspec.ModeWrap}
	m.Field("wipe").Confirm = &commandspec.Confirm{Message: "Wipe {org}?"}
	m.Field("createProduct").Output = &commandspec.CommandOutput{Columns: commandspec.Columns(".product.id")}
	round8Adds(m, "stats", "Count the parts", commandspec.CustomSpec{}).Values = []string{"org"}
	round8Adds(m, "sweep", "Wipe every part", commandspec.CustomSpec{}).Values = []string{"org"}
	round8Adds(m, "discard", "Drop one, and say so", commandspec.CustomSpec{})
	round8Adds(m, "again", "Read the first row and delete it", commandspec.CustomSpec{})
	round8Adds(m, "file-as", "File with a Go value", commandspec.CustomSpec{Positional: []string{"value"}}).Values = []string{"org"}
	round8Adds(m, "fail", "End with an error", commandspec.CustomSpec{Positional: []string{"error"}})
	return errors.Join(errs...)
}

func round9CodeSetup(a *App, r *scenRun) {
	round9CodeHandlers(a, r)
	a.Wrap("wipe", func(_ *Ctx, next func() (*Result, error)) (*Result, error) {
		if _, err := next(); err != nil {
			return nil, err
		}
		return next()
	})
	a.Hook("refused", round9Refused)
	a.Hook("spelling", round9Spelling)
	a.Format("mark", func(w io.Writer, data any) error {
		var rows []struct{ ID, Name string }
		b, err := json.Marshal(data)
		if err == nil {
			err = json.Unmarshal(b, &rows)
		}
		for _, row := range rows {
			_, _ = fmt.Fprintf(w, "| %s | %s |\n", row.ID, row.Name)
		}
		return err
	})
	a.Format("free", func(w io.Writer, data any) error { return json.NewEncoder(w).Encode(data) })
}

// round9Refused is the guide's hook over an API that refuses a change in
// its answer.
func round9Refused(h *HookCtx) error {
	var answer map[string]struct{ UserErrors []struct{ Message string } }
	if err := json.Unmarshal(h.Data, &answer); err != nil {
		return err
	}
	for _, payload := range answer {
		if len(payload.UserErrors) > 0 {
			return Exit(commandspec.ExitConflict, commandspec.CodeConflict, "the API refused the change: "+payload.UserErrors[0].Message)
		}
	}
	return nil
}

// round9Spelling is the guide's hook that rewrites one field of every row.
func round9Spelling(h *HookCtx) error {
	var data map[string][]map[string]any
	d := json.NewDecoder(bytes.NewReader(h.Data))
	d.UseNumber()
	if err := d.Decode(&data); err != nil {
		return err
	}
	for _, rows := range data {
		for _, row := range rows {
			if row["color"] == "grey" {
				row["color"] = "gray"
			}
		}
	}
	b, err := json.Marshal(data)
	h.Data = b
	return err
}

func round9CodeHandlers(a *App, r *scenRun) {
	for command, vars := range map[string]map[string]any{"widget show": nil, "part list": {"q": "from-go"}} {
		a.Handle(command, func(c *Ctx) error {
			res, err := c.Call(command, vars)
			if err != nil || res == nil {
				return err
			}
			if command == "part list" {
				return c.Print(res)
			}
			// The guide's: the answer in a type of its own.
			var w struct{ ID, Name, Color string }
			if err := res.Decode(&w); err != nil {
				return err
			}
			return c.Print(map[string]any{"id": w.ID, "name": w.Name, "color": w.Color})
		})
	}
	a.Handle("gadget show", func(c *Ctx) error {
		res, err := c.Call("gadget show", nil)
		if err != nil || res == nil {
			return err
		}
		return c.Print(res)
	})
	a.Handle("stats", func(c *Ctx) error {
		ids, res, err := round9Parts(c)
		if err != nil || res == nil {
			return err
		}
		if r.getenv("BEST_EFFORT") == "1" {
			_ = res.Partial()
		}
		return c.Print(map[string]any{"parts": len(ids)})
	})
	a.Handle("sweep", func(c *Ctx) error {
		ids, res, err := round9Parts(c)
		if err != nil || res == nil {
			return err
		}
		if res, err = c.Call("wipe", map[string]any{"ids": ids}); err != nil || res == nil {
			return err
		}
		return c.Print(res)
	})
	a.Handle("discard", func(c *Ctx) error {
		if _, err := c.Call("drop", map[string]any{"id": "w1"}); err != nil {
			return err
		}
		return c.Print(map[string]any{"dropped": "w1"})
	})
	a.Handle("again", round9Again)
	a.Handle("file-as", func(c *Ctx) error {
		_, err := c.Call("file", round9Vars()[c.Args[0]])
		return err
	})
	a.Handle("fail", func(c *Ctx) error { return round9Ends()[c.Args[0]] })
}

func round9Parts(c *Ctx) ([]string, *Result, error) {
	res, err := c.CallAll("part list", nil)
	if err != nil || res == nil {
		return nil, nil, err
	}
	var parts []struct{ ID string }
	if err := res.Decode(&parts); err != nil {
		return nil, nil, err
	}
	ids := make([]string, len(parts))
	for i, p := range parts {
		ids[i] = p.ID
	}
	return ids, res, nil
}

// round9Again reads the rows into maps, by both ways, and acts on the first.
func round9Again(c *Ctx) error {
	var data map[string]any
	if err := c.Query("{ rows { id } }", nil, &data); err != nil {
		return err
	}
	if err := c.Print(data); err != nil {
		return err
	}
	res, err := c.Call("row list", nil)
	if err != nil {
		return err
	}
	var rows []map[string]any
	if err := res.Decode(&rows); err != nil {
		return err
	}
	_, err = c.Call("del", map[string]any{"id": rows[0]["id"]})
	return err
}

// round9Vars are Go values as variables of the command file.
func round9Vars() map[string]map[string]any {
	type draft struct {
		X   *string `json:"x,omitempty"`
		Y   int     `json:"y"`
		Org string  `json:"org,omitempty"`
	}
	type state string
	text := "ps"
	return map[string]map[string]any{
		"nothing": nil, "org": {"org": "G"}, "empty-org": {"org": ""}, "struct": {"d": draft{X: &text}}, "pointer": {"d": &draft{Org: "in"}}, "nil-pointer": {"d": (*draft)(nil)},
		"dotted": {"d.x": "b", "d.y": 3}, "both": {"d": map[string]any{"x": "a"}, "d.x": "b"},
		"time": {"t": time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}, "age": {"t": "7d"}, "state": {"e": state("on")}, "no-state": {"e": "x"},
		"nil-slice": {"ids": []string(nil)}, "numbers": {"ids": []int{1, 2}}, "null-item": {"ids": []any{nil}},
		"whole": {"n": 3.0}, "part": {"n": 3.5}, "digits": {"n": json.Number("4")}, "large": {"n": int64(1) << 40}, "unknown": {"nope": 1},
	}
}

// round9Ends are errors a handler returns.
func round9Ends() map[string]error {
	child := exec.Command("sh", "-c", "exit 7").Run()
	gone := Exit(commandspec.ExitNotFound, commandspec.CodeNotFound, "gone")
	return map[string]error{
		"nil": nil, "plain": errors.New("boom"), "empty": errors.New(""), "missing": gone, "wrapped": fmt.Errorf("while looking: %w", gone), "own": Exit(70, "quota", "no more today"),
		"zero": Exit(0, "ok", "q"), "far": Exit(300, "x", "q"), "silent": SilentExit(3), "silent-far": SilentExit(300),
		"child": PassExit(child), "no-child": PassExit(nil), "canceled": context.Canceled, "offline": ErrDryRun,
	}
}
