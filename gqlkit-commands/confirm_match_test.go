package commands

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// matchSDL has a delete that asks for its id typed back, and one whose own
// API argument is named confirm.
const matchSDL = `
type Query { widget(id: ID!): Widget }
type Mutation {
  "Delete a widget"
  deleteWidget(id: ID!): Boolean
  "Purge a widget"
  purgeWidget(id: ID!, confirm: Boolean): Boolean
}
type Widget { id: ID! }`

// matchList generates matchSDL with both mutations confirming by Match id.
func matchList(t *testing.T) *commandspec.List {
	t.Helper()
	cfg := commandgen.Config{Naming: commandgen.Naming{Command: commandgen.GroupVerb()}}
	return decodeList(t, genListWith(t, matchSDL, cfg, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		for _, f := range []string{"deleteWidget", "purgeWidget"} {
			m.Field(f).Confirm = &commandspec.Confirm{Message: "Delete widget {id}?", Match: "id"}
		}
		return nil
	})))
}

// TestConfirmMatch (G53): a confirmation with Match asks for the argument's
// value typed back. -y does not skip it; without a terminal only
// --confirm with the same value runs the command. --confirm is a
// translation flag: renamed, turned off and moved aside by a clash as the
// others. Help, describe and llms.txt say so.
func TestConfirmMatch(t *testing.T) {
	t.Parallel()
	tty := func(in string) func(*Options) {
		return func(o *Options) { o.Stdin, o.Terminal = strings.NewReader(in), &Terminal{In: true, Err: true} }
	}
	with := func(flags map[string]FlagName) func(*Options) {
		return func(o *Options) { o.Flags = flags }
	}
	cases := []struct {
		name   string
		change func(*Options)
		args   []string
		exit   int
		says   string
	}{
		{"no terminal", nil, []string{"widget", "delete", "--id", "w1"}, commandspec.ExitConfirmationRequired, "pass --confirm with that value"},
		{"yes does not skip", nil, []string{"widget", "delete", "--id", "w1", "-y"}, commandspec.ExitConfirmationRequired, "--yes does not skip"},
		{"wrong value", nil, []string{"widget", "delete", "--id", "w1", "--confirm", "w2"}, commandspec.ExitConfirmationRequired, "does not match --id"},
		{"right value", nil, []string{"widget", "delete", "--id", "w1", "--confirm", "w1"}, 0, ""},
		{"right value and yes", nil, []string{"widget", "delete", "--id", "w1", "--confirm=w1", "--yes"}, 0, ""},
		{"typed", tty("w1\n"), []string{"widget", "delete", "--id", "w1"}, 0, "Type w1 to confirm"},
		{"typed with spaces around", tty("  w1 \n"), []string{"widget", "delete", "--id", " w1"}, 0, "Type w1 to confirm"},
		{"a value of two lines cannot be typed", tty("w1\n"), []string{"widget", "delete", "--id", "w1\nw2"}, commandspec.ExitConfirmationRequired, "cannot be typed (it holds a line break or a control character); pass --confirm"},
		{"typed y", tty("y\n"), []string{"widget", "delete", "--id", "w1"}, commandspec.ExitConfirmationRequired, "not confirmed"},
		{"yes on a terminal still asks", tty("w2\n"), []string{"widget", "delete", "--id", "w1", "-y"}, commandspec.ExitConfirmationRequired, "not confirmed"},
		{"renamed", with(map[string]FlagName{commandspec.FlagConfirm: {Name: "really"}}), []string{"widget", "delete", "--id", "w1"}, commandspec.ExitConfirmationRequired, "pass --really with that value"},
		{"renamed runs", with(map[string]FlagName{commandspec.FlagConfirm: {Name: "really"}}), []string{"widget", "delete", "--id", "w1", "--really", "w1"}, 0, ""},
		{"off", with(map[string]FlagName{commandspec.FlagConfirm: {Off: true}}), []string{"widget", "delete", "--id", "w1"}, commandspec.ExitConfirmationRequired, "run it on a terminal"},
		{"off has no flag", with(map[string]FlagName{commandspec.FlagConfirm: {Off: true}}), []string{"widget", "delete", "--id", "w1", "--confirm", "w1"}, commandspec.ExitUsage, "unknown flag"},
		{"clash", nil, []string{"purge-widget", "--id", "w1", "--confirm", "--cli-confirm", "w1"}, 0, ""},
		{"clash names the moved flag", nil, []string{"purge-widget", "--id", "w1", "--confirm"}, commandspec.ExitConfirmationRequired, "pass --cli-confirm with that value"},
	}
	for _, tc := range cases {
		s := &modelServer{schema: modelSchema(t, matchSDL)}
		r := runModelApp(t, matchList(t), s, nil, tc.change, tc.args...)
		if r.code != tc.exit || !strings.Contains(r.stderr, tc.says) {
			t.Errorf("%s: exit %d %q, want %d and %q", tc.name, r.code, r.stderr, tc.exit, tc.says)
		}
		if sent := len(s.requests) > 0; sent != (tc.exit == 0) {
			t.Errorf("%s: sent %v with exit %d", tc.name, sent, r.code)
		}
	}

	s := &modelServer{schema: modelSchema(t, matchSDL)}
	help := runModelApp(t, matchList(t), s, nil, nil, "widget", "delete", "--help").stdout
	for _, w := range []string{"--confirm string", "the value of --id, typed back to confirm (--yes does not skip it)"} {
		if !strings.Contains(help, w) {
			t.Errorf("help lacks %q:\n%s", w, help)
		}
	}
	var d struct {
		Command struct {
			Name    string `json:"name"`
			Confirm struct {
				Match string `json:"match"`
			} `json:"confirm"`
			RunnerFlags []struct {
				Key string `json:"key"`
			} `json:"runnerFlags"`
		} `json:"command"`
	}
	out := runModelApp(t, matchList(t), s, nil, nil, "describe", "--json", "widget", "delete").stdout
	if err := json.Unmarshal([]byte(out), &d); err != nil {
		t.Fatalf("describe: %v %s", err, out)
	}
	keys := ""
	for _, f := range d.Command.RunnerFlags {
		keys += f.Key + " "
	}
	if d.Command.Confirm.Match != "id" || !strings.Contains(keys, "confirm ") {
		t.Errorf("describe lacks confirm.match or the confirm runner flag: %s", out)
	}
	llms := runModelApp(t, matchList(t), s, nil, nil, "describe", "--llms").stdout
	if !strings.Contains(llms, "Asks before running: type the value of --id back to confirm; without a terminal pass --confirm with that value (else exit 10). --yes does not skip it.") {
		t.Errorf("llms.txt lacks the Match line:\n%s", llms)
	}
}
