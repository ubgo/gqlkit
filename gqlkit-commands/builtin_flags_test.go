package commands

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestBuiltinsTakeOnlyFlagsTheyHonour (B12): the runner's built-ins take
// only the translation flags they act on. `api graphql` asks nothing, so
// it has no --yes (unless the app sets it Everywhere, where it is
// accepted and does nothing); describe, api, completion and help have no
// translation flag at all. Help, describe --json and the generated
// llms.txt agree. The blind test saw `-y, --yes  answer yes to
// confirmations` on api graphql, which ran a delete without asking.
func TestBuiltinsTakeOnlyFlagsTheyHonour(t *testing.T) {
	t.Parallel()
	e := shopEnv(t)
	e.fake.on("cancelOrder", `{"id":"1"}`)
	help := e.run("", "api", "graphql", "--help").stdout
	if strings.Contains(help, "--yes") {
		t.Errorf("api graphql offers --yes:\n%s", help)
	}
	r := e.run("", "api", "graphql", "--query", `mutation { cancelOrder(id: "1") { id } }`, "--yes")
	if r.code != commandspec.ExitUsage || len(e.fake.requests()) != 0 {
		t.Errorf("api graphql --yes: exit %d, sent %d: %s", r.code, len(e.fake.requests()), r.stderr)
	}
	// Each flag it shows is one it honours.
	var d struct {
		Command struct {
			RunnerFlags []struct {
				Key string `json:"key"`
			} `json:"runnerFlags"`
		} `json:"command"`
	}
	if err := json.Unmarshal([]byte(e.run("", "describe", "--json", "api", "graphql").stdout), &d); err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, f := range d.Command.RunnerFlags {
		keys = append(keys, f.Key)
	}
	honoured := []string{commandspec.FlagOutput, commandspec.FlagJSON, commandspec.FlagJQ, commandspec.FlagDryRun, commandspec.FlagNoHeaders, commandspec.FlagShowSecrets}
	slices.Sort(keys)
	slices.Sort(honoured)
	if !slices.Equal(keys, honoured) {
		t.Errorf("api graphql runnerFlags %v, want %v", keys, honoured)
	}
	// The other built-ins have no translation flag.
	for _, path := range [][]string{{"describe"}, {"api"}, {"completion"}, {"completion", "bash"}, {"help"}} {
		h := e.run("", append(path, "--help")...).stdout
		for _, key := range commandspec.GlobalFlagValues {
			if key == commandspec.FlagJSON && path[0] == "describe" {
				continue // describe's own --json
			}
			if strings.Contains(h, "--"+key+" ") {
				t.Errorf("%v offers --%s:\n%s", path, key, h)
			}
		}
	}
	// The generated page and describe --llms name no gap for --yes on
	// api graphql: it is not a command that confirms.
	if gaps := commandspec.ListFlagGaps(decodeList(t, e.list), nil, "")[commandspec.FlagYes]; slices.ContainsFunc(gaps, func(g commandspec.FlagGap) bool { return strings.HasSuffix(g.Command, "api graphql") }) {
		t.Errorf("ListFlagGaps lists api graphql under --yes: %v", gaps)
	}

	// Set Everywhere, every command takes it, api graphql too.
	e.flags = map[string]FlagName{commandspec.FlagYes: {Everywhere: true}}
	if h := e.run("", "api", "graphql", "--help").stdout; !strings.Contains(h, "--yes") {
		t.Errorf("api graphql under Everywhere has no --yes:\n%s", h)
	}
}
