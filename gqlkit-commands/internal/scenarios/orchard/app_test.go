package orchard_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"testing"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/orchard"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/orchard/cmdlist"
	renamed "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/orchard/cmdlist_renamed"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

const (
	typed  = "silver-birch"
	marked = "plain-marked-value"
)

func TestScenario(t *testing.T) {
	scenario := func(name string, steps []h.Step) *h.Scenario {
		return &h.Scenario{
			Unswept: unswept, Allowed: sweepAllows, Name: "round7-orchard" + name, App: "orchard", List: orchard.Lists()[0], Mount: mount, Resolve: Resolve,
			InSecrets: map[string]string{"typed": typed, "marked": marked},
			OutSecrets: map[string]string{
				"pin": TreePin, "key": SensorKey, "setting": Setting, "token": KeyToken, "vault": Vault, "part": Part, "serial": Serial, "price": Price, "clause": Clause, "code": Code,
			},
			Token: "tok-sentinel-r7o", Steps: steps,
		}
	}
	h.Play(t, scenario("", slices.Concat(orchardFindings(), orchardChanges(), orchardRuns())), scenario("-secrets", orchardSecrets()),
		&h.Scenario{Name: "round7-orchard-renamed", App: "orchard", List: orchard.Lists()[1], Mount: mountRenamed, Resolve: Resolve, OutSecrets: map[string]string{"token": KeyToken}, Token: "tok-sentinel-r7o", Steps: renamedSteps()})
}

// mount steers the app's Go by the run's environment: SEND and STDIN break
// what it gives the runner.
func mount(root *cobra.Command, o commands.Options, r *h.Run) (h.Executor, error) {
	root.PersistentFlags().String("target", "north", "target orchard slug")
	switch name := r.Env("SEND"); name {
	case "blank", "blank-200":
		o.Send = func(context.Context, *cobra.Command, commands.Request) (*commands.Response, error) {
			answer := &commands.Response{Errors: []commands.GraphQLError{{}}}
			if name == "blank-200" {
				answer.Status = 200
			}
			return answer, nil
		}
	case "blank-error":
		o.Send = func(context.Context, *cobra.Command, commands.Request) (*commands.Response, error) {
			return nil, errors.New("")
		}
	}
	if r.Env("STDIN") == "panic" {
		o.Stdin = panicReader{}
	}
	return cmdlist.Mount(root, code(r), o)
}

func mountRenamed(root *cobra.Command, o commands.Options, _ *h.Run) (h.Executor, error) {
	return renamed.Mount(root, renamed.Code{}, o)
}

type panicReader struct{}

func (panicReader) Read([]byte) (int, error) { panic("a reader of the app's own") }

func code(r *h.Run) cmdlist.Code {
	return cmdlist.Code{
		OrchardID: func(c *commands.Ctx) (commands.ID, error) { return orchardID(c, r.Env("VALUE")) },
		TargetID: func(c *commands.Ctx) (commands.ID, error) {
			slug := c.RootFlag("target")
			found, err := commands.Lookup(c, cmdlist.OrchardBySlugOp, cmdlist.OrchardBySlugVars{Orchard: slug})
			if err == nil && found.OrchardBySlug == nil {
				return "", commands.Exit(commandspec.ExitNotFound, commandspec.CodeNotFound, "no orchard "+slug)
			}
			if err != nil {
				return "", err
			}
			return found.OrchardBySlug.ID, nil
		},
		Young:     func(a cmdlist.TreePruneArgs) bool { return *a.OlderThanDays < 10 },
		Lock:      func(row cmdlist.TreeGetResult) string { return fmt.Sprintf("%v/%v", row.Pin, row.Sensor.Key) },
		Tags:      func(row cmdlist.TreeGetResult) string { return fmt.Sprint(row.Tags) },
		DumpTrees: dump[cmdlist.TreeListRow](r), DumpSensors: dump[cmdlist.SensorListRow](r), DumpHarvests: dump[cmdlist.HarvestListRow](r),
		DumpReadings: dump[cmdlist.ReadingListRow](r), DumpTree: dump[cmdlist.TreePlantResult](r),
		VaultKeyList: func(_ *commands.Ctx, _ cmdlist.VaultKeyListArgs, next func() error) error { return next() },
		HarvestDelete: func(_ *commands.Ctx, _ cmdlist.HarvestDeleteArgs, next func() error) error {
			switch r.Env("WRAP") {
			case "exit":
				return errors.Join(next(), commands.Exit(77, "frozen", "after all"))
			case "silent":
				return commands.SilentExit(5)
			}
			return next()
		},
		TreeCard: func(c *commands.Ctx, a cmdlist.TreeCardArgs, _ func() error) error {
			id, err := orchardID(c, "") // the arguments a wrapper gets hold no value of a fill
			if err != nil {
				return err
			}
			card, err := commands.Do(c, cmdlist.TreeCardOp, cmdlist.TreeCardVars{OrchardID: id, ID: a.ID})
			if err != nil {
				return err
			}
			return commands.Print(c, struct {
				cmdlist.TreeCardResult
				URL string `json:"url"`
			}{card, "https://orchard.example.com/" + string(a.ID)})
		},
		WhereamiCommand: whereami, ReportCommand: report, ProbeCommand: probe,
		ExecCommand: func(c *commands.Ctx, in cmdlist.ExecInput) error {
			id, err := orchardID(c, "")
			if err != nil {
				return err
			}
			return commands.Print(c, struct {
				Orchard commands.ID `json:"orchard"`
				Run     []string    `json:"run"`
			}{id, in.Passthrough})
		},
	}
}

// dump prints the rows as JSON, unless the run wants it to panic.
func dump[T any](r *h.Run) func(w io.Writer, rows []T) error {
	return func(w io.Writer, rows []T) error {
		if r.Env("FORMAT") == "panic" {
			panic(fmt.Sprint(rows))
		}
		return json.NewEncoder(w).Encode(rows)
	}
}

// orchardID is the signed-in orchard, or what the run's VALUE wants.
func orchardID(c *commands.Ctx, value string) (commands.ID, error) {
	switch value {
	case "vault":
		vault, err := commands.Lookup(c, cmdlist.VaultKeyGetOp, cmdlist.VaultKeyGetVars{ID: "v1"})
		return commands.ID(vault.Token.Reveal()), err
	case "marked":
		c.MarkSecret(marked)
		return marked, nil
	case "exit":
		return "", commands.Exit(77, "frozen", "cold settings")
	case "panic":
		panic("tok-sentinel-r7o in a panic")
	}
	found, err := commands.Lookup(c, cmdlist.CurrentOrchardOp, cmdlist.CurrentOrchardVars{})
	if err == nil && found.CurrentOrchard == nil {
		return "", commands.Missing("--orchard-id")
	}
	if err != nil {
		return "", err
	}
	return found.CurrentOrchard.ID, nil
}

func whereami(c *commands.Ctx, in cmdlist.WhereamiInput) error {
	id, source := commands.ID(in.OrchardID), "flag"
	if id == "" {
		var err error
		if id, err = orchardID(c, ""); err != nil {
			return err
		}
		source = "lookup"
	}
	me, err := commands.Lookup(c, cmdlist.MeOp, cmdlist.MeVars{})
	if err != nil {
		return err
	}
	return commands.Print(c, struct {
		ID     commands.ID `json:"id"`
		Source string      `json:"source"`
		Me     commands.ID `json:"me"`
	}{id, source, me.Me.ID})
}

// report counts the trees of every page.
func report(c *commands.Ctx, _ cmdlist.ReportInput) error {
	if err := c.Confirm("Make the report?"); err != nil {
		return err
	}
	id, err := orchardID(c, "")
	if err != nil {
		return err
	}
	counts := map[string]int{}
	vars := cmdlist.TreeListVars{OrchardID: id}
	for {
		page, err := commands.Do(c, cmdlist.TreeListOp, vars)
		if err != nil {
			return err
		}
		for _, e := range page.Edges {
			counts[string(e.Node.Species)]++
		}
		if vars.After = page.PageInfo.EndCursor; !page.PageInfo.HasNextPage {
			break
		}
	}
	return commands.Print(c, struct {
		Counts map[string]int `json:"counts"`
		ID     string         `json:"id"`
	}{counts, "report"})
}
