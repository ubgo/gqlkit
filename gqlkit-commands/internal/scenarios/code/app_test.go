package code_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"slices"
	"testing"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/code"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/code/cmdlist"
	force "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/code/cmdlist_force"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/fake"
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// stream is a secret of an answer.
const stream = "cedar-lantern"

func TestScenario(t *testing.T) {
	lists := code.Lists()
	h.Play(t, &h.Scenario{
		Unswept: unswept, Name: "round9-code", App: "code", List: lists[0], Mount: mount, Resolve: fake.Answer(nil), OutSecrets: map[string]string{"stream": stream}, Token: "tok-sentinel-r9c",
		Steps: slices.Concat(codePartial(), codeNumbers(), codeFields(), codeCalls(), codeEnds(), codeAnswers()),
	}, &h.Scenario{
		Name: "round9-code-force", App: "code", List: lists[1], Resolve: fake.Answer(nil), Token: "tok-sentinel-r9c",
		Mount: func(root *cobra.Command, o commands.Options, _ *h.Run) (h.Executor, error) {
			return force.Mount(root, force.Code{}, o)
		},
		Steps: []h.Step{h.Ln("ok: --yes by another name", "wipe --org x").Each(
			h.V("").Exits(10).Sends().Says("--force").Never("--yes"), h.V("--force").Exits(0).Sends(`{"org":"x"}`), h.V("--yes").Exits(2).Sends())},
	})
}

// kept is one answer a sender gives again and again.
var kept = &commands.Response{Status: 200, Data: json.RawMessage(`{"one":{"id":"1","name":"n","color":"red","paintedBy":null}}`)}

func mount(root *cobra.Command, o commands.Options, r *h.Run) (h.Executor, error) {
	if r.Env("KEPT") == "1" {
		o.Send = func(context.Context, *cobra.Command, commands.Request) (*commands.Response, error) { return kept, nil }
	}
	return cmdlist.Mount(root, appCode(r), o)
}

func appCode(r *h.Run) cmdlist.Code {
	return cmdlist.Code{
		OrgID:    orgID,
		FreeRows: func(w io.Writer, rows []cmdlist.RowListRow) error { return json.NewEncoder(w).Encode(rows) },
		Wipe: func(_ *commands.Ctx, _ cmdlist.WipeArgs, next func() error) error {
			if err := next(); err != nil {
				return err
			}
			return next()
		},
		StatsCommand: func(c *commands.Ctx, in cmdlist.StatsInput) error {
			ids, err := parts(c, in.Org)
			if ids == nil {
				return err
			}
			if r.Env("BEST_EFFORT") == "1" {
				err = nil
			}
			return errors.Join(commands.Print(c, map[string]int{"parts": len(ids)}), err)
		},
		SweepCommand: func(c *commands.Ctx, in cmdlist.SweepInput) error {
			ids, err := parts(c, in.Org)
			if err != nil {
				return err
			}
			org, err := orgOf(c, in.Org)
			if err != nil {
				return err
			}
			n, err := commands.Do(c, cmdlist.WipeOp, cmdlist.WipeVars{Org: org, Ids: ids})
			if err != nil {
				return err
			}
			return commands.Print(c, n)
		},
		DiscardCommand: func(c *commands.Ctx, _ cmdlist.DiscardInput) error {
			if _, err := commands.Do(c, cmdlist.DropOp, cmdlist.DropVars{ID: "w1"}); err != nil {
				return err
			}
			return commands.Print(c, map[string]string{"dropped": "w1"})
		},
		AgainCommand: again,
		FileAsCommand: func(c *commands.Ctx, in cmdlist.FileAsInput) error {
			vars, known := values()[in.Value]
			if !known {
				return commands.Exit(commandspec.ExitUsage, commandspec.CodeUsage, "no such value")
			}
			vars.Org = commands.ID(in.Org)
			_, err := commands.Do(c, cmdlist.FileOp, vars)
			return err
		},
		FailCommand: func(_ *commands.Ctx, in cmdlist.FailInput) error { return ends()[in.Error] },
	}
}

func orgID(c *commands.Ctx) (commands.ID, error) {
	me, err := commands.Lookup(c, cmdlist.MyselfOp, cmdlist.MyselfVars{})
	if err != nil {
		return "", err
	}
	return me.Me.ID, nil
}

// orgOf is the org typed, or the signed-in one.
func orgOf(c *commands.Ctx, typed string) (commands.ID, error) {
	if typed != "" {
		return commands.ID(typed), nil
	}
	return orgID(c)
}

// parts are the ids of every page. What came before an error is given with it.
func parts(c *commands.Ctx, typed string) ([]commands.ID, error) {
	org, err := orgOf(c, typed)
	if err != nil {
		return nil, err
	}
	var ids []commands.ID
	vars := cmdlist.PartListVars{Org: org}
	for {
		page, err := commands.Do(c, cmdlist.PartListOp, vars)
		for _, x := range page.Nodes {
			ids = append(ids, x.ID)
		}
		if vars.After = page.PageInfo.EndCursor; err != nil || !page.PageInfo.HasNextPage {
			return ids, err
		}
	}
}

// again reads the rows twice, with a document of its own and with the
// command's, and deletes the first.
func again(c *commands.Ctx, _ cmdlist.AgainInput) error {
	own, err := commands.Do(c, cmdlist.RowIDsOp, cmdlist.RowIDsVars{})
	if err != nil {
		return err
	}
	if err := commands.Print(c, own); err != nil {
		return err
	}
	rows, err := commands.Do(c, cmdlist.RowListOp, cmdlist.RowListVars{})
	if err != nil {
		return err
	}
	_, err = commands.Do(c, cmdlist.DelOp, cmdlist.DelVars{ID: rows[0].ID})
	return err
}

// values are Go values as variables of the command file.
func values() map[string]cmdlist.FileVars {
	return map[string]cmdlist.FileVars{
		"nothing": {}, "struct": {D: &cmdlist.Draft{X: commands.Some("ps"), Y: commands.Some(0)}}, "null-field": {D: &cmdlist.Draft{X: commands.Null[string]()}},
		"time": {T: commands.Ptr(commands.Time("2026-01-02T03:04:05Z"))}, "state": {E: commands.Ptr(cmdlist.StateOn)}, "empty-list": {Ids: []commands.ID{}}, "ids": {Ids: []commands.ID{"1", "2"}},
		"number": {N: commands.Ptr(3)}, "large": {N: commands.Ptr(1 << 40)},
	}
}

// ends are errors a handler returns.
func ends() map[string]error {
	child := exec.Command("sh", "-c", "exit 7").Run()
	gone := commands.Exit(commandspec.ExitNotFound, commandspec.CodeNotFound, "gone")
	return map[string]error{
		"nil": nil, "plain": errors.New("boom"), "empty": errors.New(""), "missing": gone, "wrapped": fmt.Errorf("while looking: %w", gone), "own": commands.Exit(70, "quota", "no more today"),
		"zero": commands.Exit(0, "ok", "q"), "far": commands.Exit(300, "x", "q"), "silent": commands.SilentExit(3), "silent-far": commands.SilentExit(300),
		"child": commands.PassExit(child), "no-child": commands.PassExit(nil), "canceled": context.Canceled, "offline": commands.ErrDryRun,
	}
}
