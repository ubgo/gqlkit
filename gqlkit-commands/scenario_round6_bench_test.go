package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// round6BenchHook gives harbor-bench one setting per finding: a condition
// (H1), defaults (H2), choices (H3), columns (H4), whole-answer secrets
// (H5), a value that fills a list (H9), a question of an added command
// (H12) and a value nothing gives (H28).
func round6BenchHook(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "harbor", Summary: "Harbor desk"}
	m.Flags.Lists.Comma = commandspec.CommaAll
	m.Secrets.Fields = []string{"Person.pin", "BoardingPass.phrase", "Setting.value", "Vessel.bridgeCode", "Mutation.scrapVessels", "Query.boardingPasses"}
	m.Secrets.When = map[string]string{"Setting.value": "secret"}
	m.Errors.Exits = map[string]string{"70": "tide", "77": "blocked"}
	m.Output.Formats = map[string]*commandspec.Format{"ids": {Kind: commandspec.FormatLines, Path: ".id"}, "g": {Kind: commandspec.FormatGo}}
	m.Values["harbor"] = &commandspec.Value{Flag: commandspec.Ptr("harbor"), Fallback: &commandspec.Fallback{Query: "{ me { id } }", Pick: ".me.id"}}
	m.Values["ids"] = &commandspec.Value{Flag: commandspec.Ptr("ids")}
	m.Values["bare"] = &commandspec.Value{Flag: commandspec.Ptr("")}
	every := []commandspec.HookRef{{Hook: "k", Commands: []string{"*"}}, {Hook: "full", Commands: []string{"*"}}}
	m.Hooks.Before, m.Hooks.After = every, every
	m.Add(&commandspec.Command{
		Name: "nuke", Kind: commandspec.KindCustom, Summary: "Nuke", Confirm: &commandspec.Confirm{Message: "sure?"}, Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd},
	})
	m.Add(&commandspec.Command{
		Name: "x", Kind: commandspec.KindCustom, Summary: "One handler, by its word", Values: []string{"harbor"},
		Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, MoreArgs: true, Flags: map[string]*commandspec.CustomFlag{"pw-stdin": {Type: commandspec.CustomFlagBool, Doc: "read it from stdin"}}},
	})
	return errors.Join(
		m.FillAll("harborId", "harbor"), round6HarborPages(m, "manifest list"),
		m.Fill(m.Field("scrapVessels"), "ids", "ids"), m.Fill(m.Field("asset"), "id", "bare"),
		round5Edit(m, "deleteVessel", func(c *commandspec.Command) { c.Confirm = &commandspec.Confirm{When: ".force"} }),
		round5Edit(m, "moveVessel", func(c *commandspec.Command) { c.Arg("at").Default = "7d" }),
		round5Edit(m, "vessels", func(c *commandspec.Command) {
			c.Arg("state").Default = "moored"
			c.Output = &commandspec.CommandOutput{Columns: commandspec.Columns("id", "label")}
		}),
		round5Edit(m, "func", func(c *commandspec.Command) { c.Arg("range").Choices = []string{"1", "2"} }),
		round5Edit(m, "weather", func(c *commandspec.Command) { c.Arg("at").Choices = []string{"2026-01-01"} }),
		round5Edit(m, "setPin", func(c *commandspec.Command) { c.Arg("pin").Secret = true }),
		round5Edit(m, "vessel", func(c *commandspec.Command) { c.Custom = &commandspec.CustomSpec{Mode: commandspec.ModeWrap} }),
	)
}

// round6BenchSetup registers what the bench declares; NIL names a
// registration that gives nil instead.
func round6BenchSetup(a *App, r *scenRun) {
	shout := func(w io.Writer, d any) error { _, err := fmt.Fprintf(w, "G %T\n", d); return err }
	x := round6Handler
	switch r.getenv("NIL") {
	case "handler":
		x = nil
	case "format":
		shout = nil
	}
	a.Format("g", shout)
	a.Handle("x", x)
	a.Handle("nuke", func(c *Ctx) error { _, err := fmt.Fprintln(c.Stdout, "handler ran"); return err })
	a.Hook("k", func(h *HookCtx) error { return round6Hooked(r.getenv("HOOK"), h) })
	a.Hook("full", func(h *HookCtx) error { return round6Hooked(r.getenv("FULL"), h) }, NeedsSecrets)
	a.Wrap("vessel get", func(_ *Ctx, next func() (*Result, error)) (*Result, error) {
		mine := json.RawMessage(`{"id":"mine","pin":"` + round6Pin + `"}`)
		switch r.getenv("WRAP") {
		case "own":
			return &Result{Raw: mine}, nil
		case "changed":
			res, err := next()
			if res != nil {
				res.Raw = mine
			}
			return res, err
		case "empty":
			return &Result{}, nil
		}
		return next()
	})
}

// round6Hooked is a hook that does one thing, by its name; the names that
// start with "after" do it to the answer.
func round6Hooked(name string, h *HookCtx) error {
	if strings.HasPrefix(name, "after") != (h.Phase == PhaseAfter) {
		return nil
	}
	switch name {
	case "error", "after error":
		return errors.New("the hook says no")
	case "exit":
		return Exit(77, "blocked", "not today")
	case "panic":
		panic("boom")
	case "pin":
		h.Variables["pin"] = "new-pin"
	case "after broken":
		h.Data = json.RawMessage(`{bad`)
	case "after pin":
		h.Data = json.RawMessage(`{"me":{"id":"m1","pin":"` + round6Pin + `"}}`)
	}
	return nil
}

// round6BenchOptions gives a run another sender (SEND), a source of values
// (VALUE), or a mistake in the options (MOUNT).
func round6BenchOptions(o *Options, r *scenRun) {
	if name := r.getenv("SEND"); name != "" {
		o.Send = func(context.Context, *cobra.Command, Request) (*Response, error) { return round6Sent(name) }
	}
	if name := r.getenv("VALUE"); name != "" {
		o.Value = func(ctx context.Context, _ *cobra.Command, _ string) (string, bool, error) {
			return round6Valued(ctx, name)
		}
	}
	flags := func(name string, s commandspec.FlagSetting) { o.Flags = map[string]FlagName{name: s} }
	switch r.getenv("MOUNT") {
	case "no sender":
		o.Send = nil
	case "unknown flag":
		flags("zz", commandspec.FlagSetting{})
	case "bad flag name":
		flags(commandspec.FlagJQ, commandspec.FlagSetting{Name: "j q"})
	case "one name twice":
		flags(commandspec.FlagJQ, commandspec.FlagSetting{Name: commandspec.FlagOutput})
	case "bad prefix":
		o.ClashPrefix = "c li"
	}
}

func round6Sent(name string) (*Response, error) {
	switch name {
	case "nothing":
		return nil, nil
	case "empty":
		return &Response{}, nil
	case "null":
		return &Response{Data: json.RawMessage("null")}, nil
	case "null field":
		return &Response{Data: json.RawMessage(`{"deleteVessel":null}`)}, nil
	case "401":
		return &Response{Status: 401, RequestID: "req-7"}, nil
	case "500":
		return &Response{Status: 500}, nil
	case "timeout":
		return nil, context.DeadlineExceeded
	case "partial":
		return &Response{Data: json.RawMessage(`{"deleteVessel":true}`), Errors: []GraphQLError{{Message: "half", Path: []any{"deleteVessel"}}}}, nil
	case "another field":
		return &Response{Data: json.RawMessage(`{"zz":1}`)}, nil
	}
	panic("boom")
}

func round6Valued(ctx context.Context, name string) (string, bool, error) {
	switch name {
	case "error":
		return "", false, errors.New("the config is broken")
	case "exit":
		return "", false, Exit(4, "auth", "log in")
	case "empty":
		return "", true, nil
	case "spaces":
		return "  ", true, nil
	case "query":
		_, err := Query(ctx, "{ me { id } }", nil)
		if errors.Is(err, ErrDryRun) {
			return "a-dry-run", true, nil
		}
		return "from-a-query", err == nil, err
	}
	panic("boom")
}

// round6Handler does what its first word says.
func round6Handler(c *Ctx) error {
	one := func() (*Result, error) { return c.Call("me get", nil) }
	switch c.Args[0] {
	case "call":
		vars := map[string]any{}
		d := json.NewDecoder(strings.NewReader(c.Args[2]))
		d.UseNumber()
		if err := d.Decode(&vars); err != nil {
			return err
		}
		return round6Called(c, c.Args[1], vars)
	case "float":
		return round6Called(c, "func get", map[string]any{"range": 1.0})
	case "times":
		return round6Called(c, "weather get", map[string]any{"at": time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), "days": []time.Time{time.Date(2026, 1, 2, 3, 0, 0, 0, time.UTC)}})
	case "own result":
		return c.Print(&Result{Raw: json.RawMessage(`{"pin":"` + round6Pin + `","a":1}`)})
	case "nil error":
		var none *Error
		return none
	case "nil error after a print":
		var none *Error
		return errors.Join(c.Print("printed"), none)
	case "panic":
		panic(round6Pin)
	case "own words":
		res, err := one()
		if err != nil {
			return err
		}
		var who struct{ Pin string }
		if err := res.Decode(&who); err != nil {
			return err
		}
		return errors.New("bad pin " + who.Pin)
	case "ask":
		s, err := c.ReadSecret("PIN", "pw-stdin")
		if err == nil {
			_, err = c.Call("pin set", map[string]any{"personId": 1, "pin": s})
		}
		if err != nil {
			return err
		}
		return errors.New("could not use " + s)
	}
	return round6AtOnce(c)
}

func round6Called(c *Ctx, name string, vars map[string]any) error {
	res, err := c.Call(name, vars)
	if err != nil || res == nil {
		return err
	}
	return c.Print(res)
}

// round6AtOnce uses the Ctx from 40 goroutines, each way of using it by its
// word. Every request it sends is the same, so the log has one order.
func round6AtOnce(c *Ctx) error {
	var wg sync.WaitGroup
	errs := make([]error, 40)
	for i := range errs {
		wg.Go(func() {
			switch c.Args[0] {
			case "at once call":
				_, errs[i] = c.Call("setting list", nil)
			case "at once value":
				_, _, errs[i] = c.Value("harbor")
			case "at once query":
				var out map[string]any
				errs[i] = c.Query("{ me { id } }", nil, &out)
			default:
				errs[i] = c.Print("line")
			}
		})
	}
	wg.Wait()
	return errors.Join(errs...)
}
