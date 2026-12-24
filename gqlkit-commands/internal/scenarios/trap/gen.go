// Package trap is blind test 8's app of what goes wrong: every error code, and
// commands in Go that end badly or handle a secret.
package trap

import (
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/hooks"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Lists are the one command list of the app.
func Lists() []harness.List {
	return []harness.List{{
		Config: commandgen.Config{Scalars: map[string]string{"Json": commandspec.ArgJSON}}, Opts: []commandgen.Option{commandgen.Hook(hook)},
	}}
}

func hook(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "trap", Summary: "What goes wrong"}
	m.Errors = commandspec.Errors{
		Exact: map[string]int{"todo.gone": 5, "todo.LIMIT.now": 70}, Segment: map[string]int{"LIMIT": 7}, Prefix: map[string]int{"auth.": 3, "auth.scope": 4, "todo.": 6},
		Exits: map[string]string{"70": "over"},
	}
	m.Secrets.Fields = []string{"Sess.token", "Sess.speed"}
	m.Secrets.Public = []string{"Badge.token"}
	word := m.Field("keep").Arg("word")
	word.Secret, word.Short = true, "w"
	for name, spec := range map[string]commandspec.CustomSpec{
		"ask":  {Asks: true, Flags: map[string]*commandspec.CustomFlag{"key-stdin": {Type: commandspec.CustomFlagBool, Doc: "key from stdin"}}},
		"pass": {}, "show": {}, "quit": {Positional: []string{"WAY"}},
		"take": {Positional: []string{"[WORDS...]"}, Flags: map[string]*commandspec.CustomFlag{
			"user": {Type: commandspec.CustomFlagString, Doc: "who", Short: "u"}, "mode": {Type: commandspec.CustomFlagString, Doc: "how", Choices: []string{"Red", "blue"}},
			"n": {Type: commandspec.CustomFlagInt, Doc: "how many"}, "since": {Type: commandspec.CustomFlagDuration, Doc: "how long"}, "tag": {Type: commandspec.CustomFlagList, Doc: "tags"},
		}},
	} {
		hooks.Add(m, name, "Run "+name, spec)
	}
	m.Command("show").Output = &commandspec.CommandOutput{}
	return nil
}
