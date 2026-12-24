package library_test

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/hooks"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/library"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/library/cmdlist"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// branch is a whole valid branch input without the token.
const branch = `{"shelves":[{"label":"A","sections":[{"code":"A1","genre":"FICTION","capacity":40}]}]}`

func TestScenario(t *testing.T) {
	h.Play(t, &h.Scenario{
		Allowed: sweepAllows, Name: "round2-library", App: "lib", List: library.Lists()[0],
		Mount: func(root *cobra.Command, o commands.Options, _ *h.Run) (h.Executor, error) {
			return cmdlist.Mount(root, cmdlist.Code{
				BookAge:          func(b cmdlist.BookListRow) string { return fmt.Sprintf("%dy", 2026-b.Year) },
				BookCardCommand:  card,
				LoanStatsCommand: stats,
			}, o)
		},
		Resolve:    Resolve,
		InSecrets:  map[string]string{"pw": "correcthorsebattery", "admintoken": "Admin.Token_r2-9"},
		OutSecrets: map[string]string{"apikey": "key-sentinel-m"},
		Token:      "tok-sentinel-r2",
		Probes: []h.Probe{
			hooks.PositionalProbe("a secret positional", "registerMember", "phrase", "Secret"),
			hooks.Probe("an app exit outside 64 to 113", "200", func(m *commandgen.Model) error { m.Errors.Exits["200"] = "too_high"; return nil }),
			hooks.Probe("an alias equal to a command", "list", func(m *commandgen.Model) error { m.Field("book").Aliases = []string{"list"}; return nil }),
			hooks.Probe("a summary of a group that has no command", "shelf", func(m *commandgen.Model) error { m.GroupSummaries["shelf"] = "Shelves"; return nil }),
		},
		Steps: steps(),
	})
}

type count struct {
	Key   string `json:"key"`
	Count int    `json:"count"`
}

// stats counts every loan by its status or member.
func stats(c *commands.Ctx, in cmdlist.LoanStatsInput) error {
	const size = 100
	vars := cmdlist.LoanListVars{Limit: commandspec.Ptr(size), Offset: commandspec.Ptr(0)}
	if in.Status != "" { // the handler reads it as the enum flags do
		status := cmdlist.LoanStatus(strings.ToUpper(in.Status))
		vars.Status = &status
	}
	page, err := commands.Do(c, cmdlist.LoanListOp, vars)
	if err != nil {
		return err
	}
	var rows []count
	for _, l := range page.Items {
		key := string(l.Status)
		if in.By == "member" {
			key = string(l.MemberID)
		}
		i := slices.IndexFunc(rows, func(r count) bool { return r.Key == key })
		if i < 0 {
			i, rows = len(rows), append(rows, count{Key: key})
		}
		rows[i].Count++
	}
	slices.SortFunc(rows, func(a, b count) int { return cmp.Compare(a.Key, b.Key) })
	return commands.Print(c, rows)
}

type bookCard struct {
	Card  string        `json:"card"`
	Genre cmdlist.Genre `json:"genre"`
}

func card(c *commands.Ctx, in cmdlist.BookCardInput) error {
	b, err := commands.Do(c, cmdlist.BookGetOp, cmdlist.BookGetVars{ID: commands.ID(in.ID)})
	if err != nil {
		return err
	}
	return commands.Print(c, bookCard{fmt.Sprintf("%s (%d)", b.Title, b.Year), b.Genre})
}
