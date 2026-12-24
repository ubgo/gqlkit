package trap_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/fake"
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/trap"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/trap/cmdlist"
)

const (
	typed  = "saffron-kettle"
	marked = "elm-crossing"
	token  = "rowan-bridge-7731"
)

func TestScenario(t *testing.T) {
	h.Play(t, &h.Scenario{
		Unswept: unswept, Allowed: sweepAllows, Name: "round8-trap", App: "trap", List: trap.Lists()[0],
		Mount: func(root *cobra.Command, o commands.Options, _ *h.Run) (h.Executor, error) {
			return cmdlist.Mount(root, code(), o)
		},
		Resolve: fake.Answer(map[string]string{"Sess.token": token}), InSecrets: map[string]string{"typed": typed, "marked": marked},
		OutSecrets: map[string]string{"answer": token}, Token: "tok-sentinel-r8p", Steps: append(trapErrors(), trapHandlers()...),
	})
}

func code() cmdlist.Code {
	// session is the answer that holds the secrets.
	session := func(c *commands.Ctx) (cmdlist.SessResult, error) {
		return commands.Do(c, cmdlist.SessOp, cmdlist.SessVars{ID: "s1"})
	}
	return cmdlist.Code{
		AskCommand: func(c *commands.Ctx, in cmdlist.AskInput) error {
			s, err := session(c)
			if err != nil {
				return err
			}
			key, err := c.ReadSecret("Key:", in.KeyStdin)
			if err != nil {
				return err
			}
			c.MarkSecret(marked)
			return c.Confirm(fmt.Sprintf("Replace %s of s1 with %s and %s?", s.Token.Reveal(), key.Reveal(), marked))
		},
		PassCommand: func(c *commands.Ctx, _ cmdlist.PassInput) error {
			s, err := session(c)
			if err != nil {
				return err
			}
			word := s.Token.Reveal()
			_, err = commands.Do(c, cmdlist.PutOp, cmdlist.PutVars{Obj: json.RawMessage(`{"a":"Bearer ` + word + `"}`), List: []string{"x " + word + " y", "plain"}})
			return err
		},
		ShowCommand: func(c *commands.Ctx, _ cmdlist.ShowInput) error {
			s, err := session(c)
			if err != nil {
				return err
			}
			return commands.Print(c, struct {
				Keyed map[commands.Secret]int `json:"keyed"`
				Other commands.Secret         `json:"other"`
				Rate  commands.Secret         `json:"rate"`
			}{map[commands.Secret]int{s.Token: 3}, s.Token, s.Speed})
		},
		QuitCommand: quit,
		TakeCommand: func(c *commands.Ctx, in cmdlist.TakeInput) error {
			return json.NewEncoder(c.Stdout).Encode([]any{append([]string{}, in.Words...), in.User, in.Mode, in.N, in.Since.String(), append([]string{}, in.Tag...)})
		},
	}
}

// quit ends a run in the way its word names.
func quit(_ *commands.Ctx, in cmdlist.QuitInput) error {
	switch in.Way {
	case "zero":
		return commands.Exit(0, "odd", "it failed")
	case "none":
		return &commands.Error{Code: "odd", Message: "it failed"}
	case "silent":
		return commands.SilentExit(0)
	case "own":
		return commands.Exit(70, "odd", "too many")
	case "big":
		return commands.Exit(256, "odd", "too much")
	case "panic":
		panic("oh no")
	}
	return errors.New("a plain error")
}
