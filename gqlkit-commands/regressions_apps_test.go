package commands_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/sample/cmdlist"
)

type emptySecrets struct {
	Pointer *commands.Secret              `json:"pointer,omitzero"`
	Absent  *commands.Secret              `json:"absent,omitzero"`
	Opt     commands.Opt[commands.Secret] `json:"opt,omitzero"`
	NoOpt   commands.Opt[commands.Secret] `json:"noOpt,omitzero"`
	Plain   commands.Secret               `json:"plain"`
	List    []commands.Secret             `json:"list,omitzero"`
	ID      *commands.ID                  `json:"id,omitzero"`
	Time    *commands.Time                `json:"time,omitzero"`
	Date    *commands.Date                `json:"date,omitzero"`
	Text    *string                       `json:"text,omitzero"`
}

// A value that is there is sent and printed, however empty.
func TestRegressionEmptyValuesAreThere(t *testing.T) {
	t.Parallel()
	var none commands.Secret
	v := emptySecrets{Pointer: &none, Opt: commands.OptOf(&none), List: []commands.Secret{none}, ID: new(commands.ID), Time: new(commands.Time), Date: new(commands.Date), Text: new(string)}
	op := &commands.Operation[emptySecrets, bool]{Command: "x", Field: "x", Kind: commands.KindMutation, Document: "mutation { x }"}
	code, stdout, stderr, sent := oneCommand(t, func(app *commands.App) *cobra.Command {
		cmd := &cobra.Command{Use: "x", Args: commands.Words(0)}
		app.Output(cmd, commands.OutputSpec{Formats: []commands.Format{commands.JSON}})
		app.Run(cmd, func(c *commands.Ctx, _ []string) error {
			if _, err := commands.Do(c, op, v); err != nil {
				return err
			}
			return commands.Print(c, v)
		})
		return cmd
	}, "x", `{"x":true}`)
	const others = `"id":"","time":"","date":"","text":""}`
	if want := `{"pointer":"","opt":"","plain":"","list":[""],` + others; code != 0 || len(sent) != 1 || !sameJSON(t, sent[0], want) {
		t.Errorf("exit %d %s, sent %q, want %s", code, stderr, sent, want)
	}
	b, err := json.Marshal(v)
	for what, text := range map[string]string{"Print": stdout, "encoding/json": string(b)} {
		var got map[string]json.RawMessage
		if json.Unmarshal([]byte(text), &got) != nil || err != nil {
			t.Fatalf("%s: %q %v", what, text, err)
		}
		if len(got) != 8 || got["pointer"] == nil || got["opt"] == nil || got["absent"] != nil || got["noOpt"] != nil {
			t.Errorf("%s: %s", what, text)
		}
	}
}

func sameJSON(t *testing.T, a, b string) bool {
	t.Helper()
	return jsonText(jsonOf(t, a)) == jsonText(jsonOf(t, b))
}

func deleteOne(c *commands.Ctx) error {
	_, err := commands.Do(c, cmdlist.WidgetDeleteOp, cmdlist.WidgetDeleteVars{WorkspaceID: "ws1", ID: "w1"})
	return err
}

func getOne(c *commands.Ctx) error {
	_, err := commands.Do(c, cmdlist.WidgetGetOp, cmdlist.WidgetGetVars{WorkspaceID: "ws1", ID: "w1"})
	return err
}

func handling(f func(c *commands.Ctx) error) func(*cmdlist.Code) {
	return func(code *cmdlist.Code) {
		code.InitCommand = func(c *commands.Ctx, _ cmdlist.InitInput) error { return f(c) }
		code.StatusCommand = func(c *commands.Ctx, _ cmdlist.StatusInput) error { return f(c) }
	}
}

// failing answers a root field with an error.
func failing(field, code string) func(asked) string {
	return func(a asked) string {
		if a.field() == field {
			return `{"data":null,"errors":[{"message":"the server says no","extensions":{"code":"` + code + `"}}]}`
		}
		return ""
	}
}

// An app that drops an error does no harm with what it made of it; one that
// deals with it on purpose goes on.
func TestRegressionDroppedErrors(t *testing.T) {
	t.Parallel()
	drop := func(error) {}
	unread := func(fromStdin bool) func(c *commands.Ctx) error {
		return func(c *commands.Ctx) error {
			s, err := c.ReadSecret("Value:", fromStdin)
			drop(err)
			_, err = commands.Do(c, cmdlist.VariableSetOp, cmdlist.VariableSetVars{Key: "DB", Value: s})
			return err
		}
	}
	for _, tc := range []struct {
		name   string
		args   string
		in     bool // a terminal, which answers stdin
		stdin  string
		answer func(asked) string
		do     func(c *commands.Ctx) error
		code   int
		sent   string // the root fields, in order
	}{
		// 1: a question without a yes, then the change.
		{name: "an unanswered question, then a change", args: "init --name x", do: func(c *commands.Ctx) error {
			drop(c.Confirm("Delete it?"))
			return deleteOne(c)
		}, code: commands.ExitConfirmationRequired},
		{name: "a no, then a change", args: "init --name x", in: true, stdin: "n\n", do: func(c *commands.Ctx) error {
			drop(c.Confirm("Delete it?"))
			return deleteOne(c)
		}, code: commands.ExitConfirmationRequired},
		{name: "both dropped", args: "init --name x", do: func(c *commands.Ctx) error {
			drop(c.Confirm("Delete it?"))
			drop(deleteOne(c))
			return nil
		}, code: commands.ExitConfirmationRequired},
		{name: "a yes", args: "init --name x --yes", do: func(c *commands.Ctx) error {
			drop(c.Confirm("Delete it?"))
			return deleteOne(c)
		}, sent: "deleteWidget"},
		{name: "a no, then a query", args: "init --name x", do: func(c *commands.Ctx) error {
			drop(c.Confirm("Delete it?"))
			return getOne(c)
		}, sent: "widget"},
		{name: "a no, then a yes", args: "init --name x", in: true, stdin: "n\ny\n", do: func(c *commands.Ctx) error {
			if c.Confirm("Delete them all?") == nil {
				return errors.New("yes")
			}
			if err := c.Confirm("Delete this one?"); err != nil {
				return err
			}
			return deleteOne(c)
		}, sent: "deleteWidget"},
		// 2: a secret that could not be read.
		{name: "an unread secret", args: "init --name x", do: unread(false), code: commands.ExitUsage},
		{name: "an unread secret on a dry run", args: "init --name x --dry-run", do: unread(true), code: commands.ExitUsage},
		// 4: a change that failed.
		{name: "a dropped change", args: "status", answer: failing("deleteWidget", "NOPE"), do: func(c *commands.Ctx) error {
			drop(deleteOne(c))
			return nil
		}, code: commands.ExitAPIError, sent: "deleteWidget"},
		{name: "a dropped change, then a query", args: "status", answer: failing("deleteWidget", "NOPE"), do: func(c *commands.Ctx) error {
			drop(deleteOne(c))
			return getOne(c)
		}, code: commands.ExitAPIError, sent: "deleteWidget widget"},
		{name: "a dropped query", args: "status", answer: failing("widget", "NOPE"), do: func(c *commands.Ctx) error {
			drop(getOne(c))
			return nil
		}, sent: "widget"},
		{name: "not found is fine", args: "status", answer: failing("deleteWidget", "NOT_FOUND"), do: func(c *commands.Ctx) error {
			var e *commands.Error
			if err := deleteOne(c); err != nil && (!errors.As(err, &e) || e.Exit != commands.ExitNotFound) {
				return err
			}
			return nil
		}, sent: "deleteWidget"},
		{name: "create, else update", args: "status", answer: failing("deleteWidget", "NOPE"), do: func(c *commands.Ctx) error {
			if deleteOne(c) == nil {
				return nil
			}
			_, err := commands.Do(c, cmdlist.VariableSetOp, cmdlist.VariableSetVars{Key: "DB"})
			return err
		}, sent: "deleteWidget setVariable"},
		{name: "a lookup that fails is of no matter to a handler", args: "init --name x --yes", answer: failing("workspace", "NOPE"), do: func(c *commands.Ctx) error {
			_, err := commands.Lookup(c, cmdlist.WorkspaceInfoOp, cmdlist.WorkspaceInfoVars{})
			if err == nil {
				return errors.New("it did not fail")
			}
			return deleteOne(c)
		}, sent: "workspace deleteWidget"},
	} {
		s := &session{t: t, in: tc.in, err: tc.in, stdin: strings.NewReader(tc.stdin), answer: tc.answer, code: handling(tc.do)}
		code := s.run(strings.Fields(tc.args)...)
		var sent []string
		for _, a := range s.requests {
			sent = append(sent, a.field())
		}
		if got := strings.Join(sent, " "); code != tc.code || got != tc.sent {
			t.Errorf("%s: exit %d, sent %q, want %d, %q: %s", tc.name, code, got, tc.code, tc.sent, s.stderr.String())
		}
	}
}

// A wrapper that drops the error of next, and one that looks at it.
func TestRegressionWrapperDropsAnError(t *testing.T) {
	t.Parallel()
	for _, looks := range []bool{false, true} {
		s := &session{t: t, answer: failing("viewer", "NOPE"), code: func(c *cmdlist.Code) {
			c.Whoami = func(c *commands.Ctx, _ cmdlist.WhoamiArgs, next func() error) error {
				_ = next() // a query: nothing changed
				err := deleteOne(c)
				var e *commands.Error
				if looks && errors.As(err, &e) && e.Exit == commands.ExitAPIError {
					return nil
				}
				return nil
			}
		}}
		s.answer = failing("deleteWidget", "NOPE")
		if code := s.run("whoami"); (code == 0) != looks {
			t.Errorf("looked at: %t, exit %d: %s", looks, code, s.stderr.String())
		}
	}
}

// A wrapper that drops the error of next ends with it, whatever failed; one that
// deals with it goes on.
func TestRegressionWrapperDropsNext(t *testing.T) {
	t.Parallel()
	type thing struct {
		ID string `json:"id"`
	}
	op := func(field, kind string) *commands.Operation[noVars, thing] {
		return &commands.Operation[noVars, thing]{Command: field, Field: field, Kind: kind, Document: kind + " { " + field + " { id } }", Selection: "id", Samples: []string{`{"id":"x"}`}}
	}
	do := func(field, kind string) func(*commands.Ctx) error {
		return func(c *commands.Ctx) error {
			_, err := commands.Do(c, op(field, kind), noVars{})
			return err
		}
	}
	const query, change = commands.KindQuery, commands.KindMutation
	otherQuery, otherChange := do("asks", query), do("changes", change)
	drop := func(_ *commands.Ctx, next func() error) error {
		_ = next()
		return nil
	}
	after := func(f func(*commands.Ctx) error) func(*commands.Ctx, func() error) error {
		return func(c *commands.Ctx, next func() error) error {
			if next() != nil {
				return f(c)
			}
			return nil
		}
	}
	for _, tc := range []struct {
		name, kind, args string
		down             bool
		wrapper          func(c *commands.Ctx, next func() error) error
		code             int
	}{
		{"a change", change, "", true, drop, commands.ExitUnavailable},
		{"a query", query, "", true, drop, commands.ExitUnavailable},
		{"a filter refused before a change", change, "--jq .nope", false, drop, commands.ExitUsage},
		{"a filter refused before a query", query, "--jq .nope", false, drop, commands.ExitUsage},
		{"a filter refused, and work after", change, "--jq .nope", false, after(otherQuery), commands.ExitUsage},
		{"a filter that fits no answer", change, "--jq .id.x", false, drop, commands.ExitUsage},
		{"a filter that fails on the answer", query, "--jq .id|error", false, drop, commands.ExitUsage},
		{"a dry run", change, "--dry-run", false, drop, 0},
		{"a good change", change, "", false, drop, 0},
		{"a good query", query, "", false, drop, 0},
		{"another error on purpose", change, "", true, after(func(*commands.Ctx) error { return &commands.Error{Code: "mine", Message: "mine", Exit: 70} }), 70},
		{"looked at", change, "", true, func(_ *commands.Ctx, next func() error) error {
			if e := (*commands.Error)(nil); errors.As(next(), &e) {
				return nil
			}
			return errors.New("no error")
		}, 0},
		{"looked at, a filter", change, "--jq .nope", false, func(_ *commands.Ctx, next func() error) error {
			if e := (*commands.Error)(nil); errors.As(next(), &e) && e.Exit == commands.ExitUsage {
				return nil
			}
			return errors.New("no error")
		}, 0},
		{"a query for a failed query", query, "", true, after(otherQuery), 0},
		{"a change for a failed query", query, "", true, after(otherChange), 0},
		{"a query after a failed change", change, "", true, after(otherQuery), commands.ExitUnavailable},
		{"a change for a failed change", change, "", true, after(otherChange), 0},
		{"next for a failed change", change, "", false, func(c *commands.Ctx, next func() error) error {
			_ = do("broken", change)(c)
			return next()
		}, 0},
		{"a good query after a failed change", query, "", false, func(c *commands.Ctx, next func() error) error {
			_ = do("broken", change)(c)
			return next()
		}, commands.ExitUnavailable},
	} {
		var out, errs strings.Builder
		app, err := commands.New(&cobra.Command{Use: "acme"}, commands.Settings{Name: "acme"}, commands.Options{
			Stdout: &out, Stderr: &errs, Terminal: &commands.Terminal{},
			Send: func(_ context.Context, _ *cobra.Command, req commands.Request) (*commands.Response, error) {
				if tc.down && req.Operation == "x" || req.Operation == "broken" {
					return nil, errors.New("the server is down")
				}
				return &commands.Response{Status: 200, Data: json.RawMessage(`{"` + req.Operation + `":{"id":"1"}}`)}, nil
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		cmd := &cobra.Command{Use: "x", Args: commands.Words(0)}
		out1 := app.Output(cmd, commands.OutputSpec{Formats: []commands.Format{commands.JSON}})
		app.DryRun(cmd)
		x := op("x", tc.kind)
		app.Run(cmd, func(c *commands.Ctx, _ []string) error {
			return commands.Wrap(c, 0, func(c *commands.Ctx, _ int, next func() error) error { return tc.wrapper(c, next) }, func() error {
				if err := commands.Fits(c, x); err != nil {
					return err
				}
				return commands.Run(c, out1, x, noVars{})
			})
		})
		if err := app.Add(cmd); err != nil {
			t.Fatal(err)
		}
		if code := app.Execute(append([]string{"x"}, strings.Fields(tc.args)...)); code != tc.code || code != 0 && errs.Len() == 0 {
			t.Errorf("%s: exit %d, want %d: %s%s", tc.name, code, tc.code, out.String(), errs.String())
		}
	}
}

// "No value" from a function whose own lookup failed is no answer.
func TestRegressionFillAfterAFailedLookup(t *testing.T) {
	t.Parallel()
	fill := func(c *commands.Ctx) (commands.ID, error) {
		info, _ := commands.Lookup(c, cmdlist.WorkspaceInfoOp, cmdlist.WorkspaceInfoVars{})
		if info.Workspace.ID == "" {
			return "", commands.ErrNotSet
		}
		return info.Workspace.ID, nil
	}
	for _, tc := range []struct {
		name   string
		answer func(asked) string
		fill   func(c *commands.Ctx) (commands.ID, error)
		code   int
		sent   int
	}{
		{"it fails", failing("workspace", "NOPE"), fill, commands.ExitAPIError, 0},
		{"it finds nothing", failing("workspace", "NOT_FOUND"), fill, 0, 1},
		{"it finds something", nil, fill, 0, 1},
		{"it fails, and the app has a value", failing("workspace", "NOPE"), func(c *commands.Ctx) (commands.ID, error) {
			_, _ = fill(c)
			return "e1", nil
		}, 0, 1},
		{"no lookup", nil, func(*commands.Ctx) (commands.ID, error) { return "", commands.ErrNotSet }, 0, 1},
	} {
		s := &session{t: t, answer: tc.answer, code: func(c *cmdlist.Code) { c.EnvironmentID = tc.fill }}
		if code := s.run("variable", "list"); code != tc.code || len(s.sent()) != tc.sent {
			t.Errorf("%s: exit %d, sent %v: %s", tc.name, code, s.sent(), s.stderr.String())
		}
	}
}

// An App runs once: its flags would hold what was typed before.
func TestRegressionSecondExecute(t *testing.T) {
	t.Parallel()
	sent := 0
	s := &session{t: t, send: func(context.Context, *cobra.Command, commands.Request) (*commands.Response, error) {
		sent++
		return &commands.Response{Status: 200, Data: json.RawMessage(`{"deleteWidget":true}`)}, nil
	}}
	app := s.app("")
	if code := app.Execute([]string{"widget", "delete", "w1", "--workspace", "w", "--yes"}); code != 0 || sent != 1 {
		t.Fatalf("exit %d, %d sent: %s", code, sent, s.stderr.String())
	}
	s.stdout.Reset()
	code := app.Execute([]string{"widget", "delete", "w2", "--workspace", "w"})
	if f := s.failure(); code != 1 || sent != 1 || f.Code != "internal" || !strings.Contains(f.Message, "mount a new one") || s.stdout.Len() > 0 || strings.Contains(f.Message, "change") {
		t.Errorf("exit %d, %d sent: %s", code, sent, s.stderr.String())
	}
}

// Request.Sensitive is for whoever logs answers: it is true wherever a secret
// may stand in one, also where the command hides it.
func TestRegressionSensitive(t *testing.T) {
	t.Parallel()
	for args, want := range map[string]bool{
		"variable list":                                   true,
		"variable list --jq length":                       true,
		"variable list --select value":                    true,
		"variable list --select key":                      false,
		"variable list --dry-run":                         false, // nothing is sent
		"whoami --select apiToken":                        true,
		"whoami":                                          true,
		"widget get w1 --workspace w":                     false,
		"api graphql --query {viewer{apiToken}}":          true,
		"api graphql --query {viewer{t:apiToken}}":        true,
		"api graphql --query {viewer{id}}":                false,
		"api graphql --query {variables{key}}":            false,
		"api graphql --query {variables{value}} --jq .id": true,
	} {
		got := false
		s := &session{t: t, send: func(_ context.Context, _ *cobra.Command, req commands.Request) (*commands.Response, error) {
			got = got || req.Sensitive
			return nil, errors.New("not today")
		}}
		if s.run(strings.Fields(args)...); got != want {
			t.Errorf("%s: Sensitive %t: %s", args, got, s.stderr.String())
		}
	}
}
