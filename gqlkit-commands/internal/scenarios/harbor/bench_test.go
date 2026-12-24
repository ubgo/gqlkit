package harbor_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	bench "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harbor/cmdlist_bench"
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
)

// mountBench mounts the bench; NIL names a piece of the app's Go that is nil,
// SEND another sender, and MOUNT a mistake in the options.
func mountBench(root *cobra.Command, o commands.Options, r *h.Run) (h.Executor, error) {
	code := benchCode(r)
	switch r.Env("NIL") {
	case "handler":
		code.XCommand = nil
	case "format":
		code.G = nil
	}
	if name := r.Env("SEND"); name != "" {
		o.Send = func(context.Context, *cobra.Command, commands.Request) (*commands.Response, error) { return sent(name) }
	}
	if r.Env("MOUNT") == "no sender" {
		o.Send = nil
	}
	return bench.Mount(root, code, o)
}

// rooted is mountBench on a root command the app changed first.
func rooted(change func(root *cobra.Command)) h.Mount {
	return func(root *cobra.Command, o commands.Options, r *h.Run) (h.Executor, error) {
		change(root)
		return mountBench(root, o, r)
	}
}

func benchCode(r *h.Run) bench.Code {
	return bench.Code{
		Forced:     func(a bench.VesselDeleteArgs) bool { return *a.Force },
		LongReason: func(a bench.ScrapVesselsArgs) bool { return a.Reason != nil && len(*a.Reason) > 3 },
		HarborID:   func(c *commands.Ctx) (commands.ID, error) { return valued(c, r.Env("VALUE")) },
		WeekAgo: func(c *commands.Ctx) (commands.Time, error) {
			return commands.Time(c.Now().AddDate(0, 0, -7).Format(time.RFC3339)), nil
		},
		AssetID: func(*commands.Ctx) (commands.ID, error) { return "", commands.Missing("the asset") },
		G: func(w io.Writer, rows []bench.VesselListRow) error {
			_, err := fmt.Fprintf(w, "G %d\n", len(rows))
			return err
		},
		NukeCommand: func(c *commands.Ctx, _ bench.NukeInput) error {
			if err := c.Confirm("sure?"); err != nil {
				return err
			}
			_, err := fmt.Fprintln(c.Stdout, "handler ran")
			return err
		},
		VesselGet: func(c *commands.Ctx, _ bench.VesselGetArgs, next func() error) error {
			switch r.Env("WRAP") {
			case "own":
				return commands.Print(c, own{ID: "mine", Pin: c.MarkSecret(Pin)})
			case "both":
				if err := next(); err != nil {
					return err
				}
				return commands.Print(c, own{ID: "mine", Pin: c.MarkSecret(Pin)})
			}
			return next()
		},
		XCommand: handler,
	}
}

type own struct {
	ID  string          `json:"id"`
	Pin commands.Secret `json:"pin"`
}

// handler does what its first word says.
func handler(c *commands.Ctx, in bench.XInput) error {
	switch in.Words[0] {
	case "own result":
		return commands.Print(c, own{ID: "1", Pin: c.MarkSecret(Pin)})
	case "nil error":
		var none *commands.Error
		return none
	case "nil error after a print":
		var none *commands.Error
		return errors.Join(commands.Print(c, "printed"), none)
	case "panic":
		c.MarkSecret(Pin)
		panic(Pin)
	case "own words":
		me, err := commands.Do(c, bench.MeGetOp, bench.MeGetVars{})
		if err != nil {
			return err
		}
		return errors.New("bad pin " + me.Pin.Reveal())
	case "ask":
		pin, err := c.ReadSecret("PIN", in.PwStdin)
		if err == nil {
			_, err = commands.Do(c, bench.PinSetOp, bench.PinSetVars{PersonID: "1", Pin: pin})
		}
		if err != nil {
			return err
		}
		return errors.New("could not use " + pin.Reveal())
	}
	return atOnce(c, in.Words[0])
}

// atOnce uses the Ctx from 40 goroutines, each way of using it by its word.
// Every request it sends is the same, so the log has one order.
func atOnce(c *commands.Ctx, way string) error {
	var wg sync.WaitGroup
	errs := make([]error, 40)
	for i := range errs {
		wg.Go(func() {
			switch way {
			case "at once call":
				id, err := valued(c, "")
				if err == nil {
					_, err = commands.Do(c, bench.SettingListOp, bench.SettingListVars{HarborID: id})
				}
				errs[i] = err
			case "at once value":
				_, errs[i] = valued(c, "")
			case "at once query":
				_, errs[i] = commands.Do(c, bench.MeOp, bench.MeVars{})
			default:
				errs[i] = commands.Print(c, "line")
			}
		})
	}
	wg.Wait()
	return errors.Join(errs...)
}

// valued is the harbor's id, or what name says instead.
func valued(c *commands.Ctx, name string) (commands.ID, error) {
	switch name {
	case "error":
		return "", errors.New("the config is broken")
	case "exit":
		return "", commands.Exit(4, "auth", "log in")
	case "spaces":
		return "  ", nil
	case "panic":
		panic("boom")
	}
	me, err := commands.Lookup(c, bench.MeOp, bench.MeVars{})
	return me.Me.ID, err
}

func sent(name string) (*commands.Response, error) {
	switch name {
	case "nothing":
		return nil, nil
	case "empty":
		return &commands.Response{}, nil
	case "null":
		return &commands.Response{Data: json.RawMessage("null")}, nil
	case "null field":
		return &commands.Response{Data: json.RawMessage(`{"deleteVessel":null}`)}, nil
	case "401":
		return &commands.Response{Status: 401, RequestID: "req-7"}, nil
	case "500":
		return &commands.Response{Status: 500}, nil
	case "timeout":
		return nil, context.DeadlineExceeded
	case "partial":
		return &commands.Response{Data: json.RawMessage(`{"deleteVessel":true}`), Errors: []commands.GraphQLError{{Message: "half", Path: json.RawMessage(`["deleteVessel"]`)}}}, nil
	case "another field":
		return &commands.Response{Data: json.RawMessage(`{"zz":1}`)}, nil
	}
	panic("boom")
}
