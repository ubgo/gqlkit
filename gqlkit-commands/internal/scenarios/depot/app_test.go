package depot_test

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/depot"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/depot/cmdlist"
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
)

// The environment variable behind --workspace.
const envWorkspace = "DEPOT_WORKSPACE"

func TestScenario(t *testing.T) {
	h.Play(t, &h.Scenario{
		Name: "depot", App: "depot", List: depot.Lists()[0], Mount: mount, Resolve: resolve, Complete: true, Token: "tok-sentinel-depot",
		Allowed: map[string]string{"stock count --every": "how often it looks cannot be seen in what it prints"},
		Steps:   slices.Concat(lists(), singles(), changes(), outputs(), faults(), counting(), scopes()),
	})
}

func TestSameEachTime(t *testing.T) { depot.Lists()[0].Same(t, 8) }

func mount(root *cobra.Command, o commands.Options, r *h.Run) (h.Executor, error) {
	root.PersistentFlags().StringP("workspace", "w", "", "the workspace (also "+envWorkspace+")")
	a := app{r}
	return cmdlist.Mount(root, cmdlist.Code{
		WorkspaceID: a.workspaceID, WorkspaceName: a.workspaceName, StockCountCommand: a.count, Whoami: whoami,
		TidiesFresh: func(in cmdlist.BinTidyArgs) bool { return *in.OlderThanDays < 7 },
	}, o)
}

type app struct{ r *h.Run }

// workspaceID is what the person says, else the only workspace of the key.
func (a app) workspaceID(c *commands.Ctx) (commands.ID, error) {
	if id := cmp.Or(c.RootFlag("workspace"), a.r.Env(envWorkspace)); id != "" {
		return commands.ID(id), nil
	}
	found, err := commands.Lookup(c, cmdlist.KeyWorkspaceOp, cmdlist.KeyWorkspaceVars{})
	if err != nil {
		return "", err
	}
	if len(found.Workspaces) != 1 {
		return "", commands.Missing("--workspace: the key has several")
	}
	return found.Workspaces[0].ID, nil
}

func (a app) workspaceName(c *commands.Ctx) (string, error) {
	id, err := a.workspaceID(c)
	if err != nil {
		return "", err
	}
	found, err := commands.Lookup(c, cmdlist.KeyWorkspaceOp, cmdlist.KeyWorkspaceVars{})
	if err != nil {
		return "", err
	}
	for _, w := range found.Workspaces {
		if w.ID == id {
			return w.Name, nil
		}
	}
	return string(id), nil
}

// whoami says in the app's own words that a key belongs to nobody.
func whoami(_ *commands.Ctx, _ cmdlist.WhoamiArgs, next func() error) error {
	err := next()
	var e *commands.Error
	if errors.As(err, &e) && e.Exit == commands.ExitNotFound {
		return commands.Exit(depot.ExitNoOperator, "no_operator", "this key belongs to no operator")
	}
	return err
}

// counted is what `stock count` prints.
type counted struct {
	Counted int      `json:"counted"`
	Missing []string `json:"missing"`
	Looks   int      `json:"looks"`
}

// count starts a count, waits for its end and prints what it found. A dry run
// shows all three requests, with a made-up id in the later ones.
func (a app) count(c *commands.Ctx, in cmdlist.StockCountInput) error {
	workspace, err := a.workspaceID(c)
	if err != nil {
		return err
	}
	vars := cmdlist.StartCountVars{WorkspaceID: workspace}
	if in.Bin != "" {
		vars.BinID = commands.Ptr(commands.ID(in.Bin))
	}
	started, err := commands.Do(c, cmdlist.StartCountOp, vars)
	if errors.Is(err, commands.ErrDryRun) {
		const id = "<id of the count>"
		_, status := commands.Do(c, cmdlist.CountStatusOp, cmdlist.CountStatusVars{ID: id})
		_, result := commands.Do(c, cmdlist.CountResultOp, cmdlist.CountResultVars{ID: id})
		return errors.Join(status, result)
	}
	if err != nil {
		return err
	}
	id, looks := started.StartCount.ID, 0
	for state := started.StartCount.State; state != cmdlist.CountStateDone; looks++ {
		if state == cmdlist.CountStateFailed {
			return commands.Exit(depot.ExitStock, "stock.count", "the count failed")
		}
		if err := pause(c.Context, in.Every); err != nil {
			return err
		}
		now, err := commands.Do(c, cmdlist.CountStatusOp, cmdlist.CountStatusVars{ID: id})
		if err != nil {
			return err
		}
		state = now.CountStatus.State
	}
	found, err := commands.Do(c, cmdlist.CountResultOp, cmdlist.CountResultVars{ID: id})
	if err != nil {
		return err
	}
	return commands.Print(c, counted{found.CountResult.Counted, found.CountResult.Missing, looks})
}

// pause waits a millisecond here, whatever is asked: no test waits longer.
func pause(ctx context.Context, every time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(min(cmp.Or(every, time.Second), time.Millisecond)):
		return nil
	}
}
