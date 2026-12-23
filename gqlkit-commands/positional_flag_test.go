package commands

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
)

// A positional argument keeps its flag as a second way in: `run-job abc`
// and `run-job --id abc` send the same; giving both is exit 2 naming the
// argument. A variadic list keeps its list flag. v0.1.2's m.Positional
// dropped the flag, so `--id abc` was an unknown flag.
func TestPositionalKeepsItsFlag(t *testing.T) {
	t.Parallel()
	list := genList(t, `type Job { id: ID! } type Query { job(id: ID!): Job } type Mutation { runJob(id: ID!): Job! stopJobs(ids: [ID!]!): [Job!]! }`,
		commandgen.Hook(func(m *commandgen.Model) error {
			m.App.Name = "acme"
			if err := m.Positional(m.Field("runJob"), "id"); err != nil {
				return err
			}
			return m.Positional(m.Field("stopJobs"), "ids...")
		}))
	e := newEnv(t, list)
	for _, args := range [][]string{{"run-job", "abc"}, {"run-job", "--id", "abc"}, {"run-job", "--id=abc"}} {
		r := e.run("", append(args, "--dry-run")...)
		if r.code != 0 || dryVar(t, r, "id") != "abc" {
			t.Errorf("%q: exit %d %s %s", args, r.code, r.stdout, r.stderr)
		}
	}
	r := e.run("", "run-job", "abc", "--id", "xyz", "--dry-run")
	if el := r.errLine(t); r.code != 2 || !strings.Contains(el.Message, "ID") || !strings.Contains(el.Message, "--id") || strings.Contains(r.stderr, "xyz") {
		t.Errorf("word and flag: exit %d %s", r.code, r.stderr)
	}
	r = e.run("", "run-job", "--dry-run")
	if el := r.errLine(t); r.code != 2 || !strings.Contains(el.Message, "ID (or --id) is required") {
		t.Errorf("neither: exit %d %s", r.code, r.stderr)
	}
	for _, args := range [][]string{{"job", "stop", "a", "b"}, {"job", "stop", "--ids", "a", "--ids", "b"}} {
		r := e.run("", append(args, "--dry-run")...)
		got, _ := json.Marshal(dryVar(t, r, "ids"))
		if r.code != 0 || string(got) != `["a","b"]` {
			t.Errorf("%q: exit %d sent %s %s", args, r.code, got, r.stderr)
		}
	}
	if r := e.run("", "job", "stop", "a", "--ids", "b", "--dry-run"); r.code != 2 {
		t.Errorf("variadic word and flag: exit %d", r.code)
	}

	help := e.run("", "run-job", "--help").stdout
	if !strings.Contains(help, "run-job ID") || !strings.Contains(help, "(required: the word ID or this flag)") {
		t.Errorf("help does not show both forms:\n%s", help)
	}
	var d struct {
		Command struct {
			Positional []string `json:"positional"`
			Flags      []struct {
				Flag       string `json:"flag"`
				Positional int    `json:"positional"`
			} `json:"flags"`
		} `json:"command"`
	}
	if err := json.Unmarshal([]byte(e.run("", "describe", "--json", "run-job").stdout), &d); err != nil {
		t.Fatal(err)
	}
	if len(d.Command.Positional) != 1 || len(d.Command.Flags) != 1 || d.Command.Flags[0].Flag != "id" || d.Command.Flags[0].Positional != 1 {
		t.Errorf("describe --json: %+v", d.Command)
	}
	if llms := e.run("", "describe", "--llms").stdout; !strings.Contains(llms, "`ID` (position 1, or `--id`)") {
		t.Errorf("llms.txt does not give both forms:\n%s", llms)
	}
}
