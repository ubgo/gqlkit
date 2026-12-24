package probe_test

import (
	"encoding/json"
	"fmt"
	"io"
	"testing"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/probe"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/probe/cmdlist"
	comma "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/probe/cmdlist_comma"
	flat0 "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/probe/cmdlist_flat0"
	flat2 "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/probe/cmdlist_flat2"
)

func TestScenario(t *testing.T) {
	lists := probe.Lists()
	part := func(name string, list h.List, mount h.Mount, steps []h.Step) *h.Scenario {
		return &h.Scenario{
			Name: "round5-probe" + name, App: "probe", List: list, Mount: mount, Resolve: Resolve,
			InSecrets: map[string]string{"phrase": "p4ss-secret"}, Token: "tok-sentinel-r5p", Steps: steps,
		}
	}
	base := func(root *cobra.Command, o commands.Options, _ *h.Run) (h.Executor, error) {
		return cmdlist.Mount(root, cmdlist.Code{EchoPrintCommand: echoPrint, OffDump: dump, TypedCommand: typed}, o)
	}
	h.Play(t,
		part("", lists[0], base, append(probeFindings(), probeOutput()...)), part("-input", lists[0], base, probeInput()), part("-paging", lists[0], base, probePaging()),
		part("-flat2", lists[1], func(root *cobra.Command, o commands.Options, _ *h.Run) (h.Executor, error) {
			return flat2.Mount(root, flat2.Code{}, o)
		}, probeFlat2()),
		part("-flat0", lists[2], func(root *cobra.Command, o commands.Options, _ *h.Run) (h.Executor, error) {
			return flat0.Mount(root, flat0.Code{}, o)
		}, probeFlat0()),
		part("-comma", lists[3], func(root *cobra.Command, o commands.Options, _ *h.Run) (h.Executor, error) {
			return comma.Mount(root, comma.Code{}, o)
		}, probeComma()),
	)
}

type echoed struct {
	Str  string   `json:"str"`
	Num  int      `json:"num"`
	Strs []string `json:"strs"`
	Dur  string   `json:"dur"`
	Bo   bool     `json:"bo"`
}

func echoPrint(c *commands.Ctx, in cmdlist.EchoPrintInput) error {
	if in.JSON != "" {
		return commands.Print(c, json.RawMessage(in.JSON))
	}
	return commands.Print(c, echoed{in.Str, in.Num, in.Strs, in.Dur.String(), in.Bo})
}

func dump(w io.Writer, rows []cmdlist.OffRow) error {
	b, err := json.Marshal(rows)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "GO %s\n", b)
	return err
}

// typed sends the values of an app's Go, by the case's name.
func typed(c *commands.Ctx, in cmdlist.TypedInput) error {
	vars := map[string]cmdlist.OptVars{
		"nil": {}, "int": {I: commands.Ptr(5)}, "strs": {Ss: []string{"a", "b"}}, "ints": {Ii: []int{1, 2}}, "grid": {Grid: [][]int{{1}, {2}}},
		"time": {T: commands.Ptr(commands.Time("2026-01-02T03:04:05.000006+05:30"))}, "raw": {J: json.RawMessage(`{"a":1.10}`)}, "rawbad": {J: json.RawMessage(`{`)},
		"num": {Big: commands.Ptr(json.Number("123456789012345678901"))}, "nan": {F: commands.Ptr(json.Number("NaN"))}, "id": {Ident: commands.Ptr(commands.ID("7"))},
	}[in.Case]
	_, err := commands.Do(c, cmdlist.OptOp, vars)
	return err
}
