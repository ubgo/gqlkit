package commands_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
)

// oneCommand mounts one command made by hand and runs it against answers, one
// per request, the last one again after that.
func oneCommand(t *testing.T, build func(app *commands.App) *cobra.Command, line string, answers ...string) (code int, stdout, stderr string, sent []string) {
	t.Helper()
	var out, errs strings.Builder
	app, err := commands.New(&cobra.Command{Use: "acme"}, commands.Settings{Name: "acme"}, commands.Options{
		Stdout: &out, Stderr: &errs, Terminal: &commands.Terminal{},
		Send: func(_ context.Context, _ *cobra.Command, req commands.Request) (*commands.Response, error) {
			sent = append(sent, string(req.Variables))
			return &commands.Response{Status: 200, Data: json.RawMessage(answers[min(len(sent), len(answers))-1])}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := app.Add(build(app)); err != nil {
		t.Fatal(err)
	}
	code = app.Execute(strings.Fields(line))
	return code, out.String(), errs.String(), sent
}

type noVars struct{}

// plain is a command without arguments that prints an operation's answer.
func plain[R any](op *commands.Operation[noVars, R]) func(app *commands.App) *cobra.Command {
	op.Command, op.Field, op.Kind, op.Document = "x", "x", commands.KindQuery, "{ x }"
	return func(app *commands.App) *cobra.Command {
		cmd := &cobra.Command{Use: "x", Args: commands.Words(0)}
		out := app.Output(cmd, commands.OutputSpec{Formats: []commands.Format{commands.JSON}})
		app.Run(cmd, func(c *commands.Ctx, _ []string) error {
			if _, err := commands.Do(c, op, noVars{}); err != nil {
				return err
			}
			return commands.Run(c, out, op, noVars{})
		})
		return cmd
	}
}

// Null means "no such thing" for one object, and is an answer where the schema
// allows it for a list or a plain value.
func TestNullAnswers(t *testing.T) {
	t.Parallel()
	type item struct {
		ID string `json:"id"`
	}
	type odd struct {
		J json.RawMessage `json:"j"`
	}
	const null = `{"x":null}`
	if code, _, errs, _ := oneCommand(t, plain(&commands.Operation[noVars, odd]{}), "x", `{"x":{"j":null}}`); code != commands.ExitAPIError || !strings.Contains(errs, "data.j is null") {
		t.Errorf("a needed field of any JSON: exit %d: %s", code, errs)
	}
	for name, c := range map[string]struct {
		build func(app *commands.App) *cobra.Command
		code  int
		out   string
	}{
		"an object":        {plain(&commands.Operation[noVars, item]{Nullable: true}), commands.ExitNotFound, ""},
		"a list":           {plain(&commands.Operation[noVars, []item]{NullAnswer: true}), 0, "null\n"},
		"any JSON":         {plain(&commands.Operation[noVars, json.RawMessage]{NullAnswer: true}), 0, "null\n"},
		"any JSON, needed": {plain(&commands.Operation[noVars, json.RawMessage]{}), commands.ExitAPIError, ""},
		"a text":           {plain(&commands.Operation[noVars, *string]{}), 0, "null\n"},
		"a list, needed":   {plain(&commands.Operation[noVars, []item]{}), commands.ExitAPIError, ""},
		"a text, needed":   {plain(&commands.Operation[noVars, string]{}), commands.ExitAPIError, ""},
		"an object, that":  {plain(&commands.Operation[noVars, item]{}), commands.ExitAPIError, ""},
	} {
		if code, out, errs, _ := oneCommand(t, c.build, "x", null); code != c.code || out != c.out {
			t.Errorf("%s: exit %d, printed %q, want %d and %q: %s", name, code, out, c.code, c.out, errs)
		}
	}
}

// A page that is null after others is a list cut short, not "no such thing".
func TestALaterPageThatIsNull(t *testing.T) {
	t.Parallel()
	type page struct {
		Items []int   `json:"items"`
		Next  *string `json:"next,omitzero"`
	}
	type vars struct {
		After *string `json:"after,omitzero"`
	}
	style := commands.CursorPages{CursorVar: "after", Next: "next", Items: "items", MaxItems: 10}
	op := &commands.Operation[vars, page]{Command: "x", Field: "x", Kind: commands.KindQuery, Document: "query($after: String) { x(after: $after) { items next } }", Nullable: true}
	build := func(app *commands.App) *cobra.Command {
		cmd := &cobra.Command{Use: "x", Args: commands.Words(0)}
		limit, all := commands.LimitFlag(cmd, app, ""), commands.AllFlag(cmd, app)
		out := app.Output(cmd, commands.OutputSpec{Formats: []commands.Format{commands.JSON}})
		app.Run(cmd, func(c *commands.Ctx, _ []string) error {
			return commands.Pages(c, out, op, vars{}, style, commands.PageRequest{Limit: limit, All: all})
		})
		return cmd
	}
	code, out, errs, _ := oneCommand(t, build, "x --all", `{"x":{"items":[1,2],"next":"b"}}`, `{"x":null}`)
	if code != commands.ExitPartial || out != "1\n2\n" || !strings.Contains(errs, "paging_cut") {
		t.Errorf("exit %d, printed %q: %s", code, out, errs)
	}
	if code, _, errs, _ = oneCommand(t, build, "x --all", `{"x":null}`); code != commands.ExitNotFound {
		t.Errorf("the first page: exit %d: %s", code, errs)
	}
}

// Null for JSON the API needs is refused before it is sent.
func TestNullForNeededJSON(t *testing.T) {
	t.Parallel()
	type vars struct {
		J json.RawMessage `json:"j"`
	}
	op := &commands.Operation[vars, bool]{Command: "x", Field: "x", Kind: commands.KindQuery, Document: "query($j: Any!) { x(j: $j) }"}
	build := func(app *commands.App) *cobra.Command {
		cmd := &cobra.Command{Use: "x", Args: commands.Words(0)}
		j := commands.JSONFlag(cmd, "the-j", "").NotNull()
		app.Run(cmd, func(c *commands.Ctx, _ []string) error {
			raw, err := j.Raw()
			if err != nil {
				return err
			}
			return commands.Run(c, nil, op, vars{raw})
		})
		return cmd
	}
	if code, _, errs, sent := oneCommand(t, build, "x --the-j null", `{"x":true}`); code != 2 || len(sent) > 0 || !strings.Contains(errs, "--the-j is null") {
		t.Errorf("exit %d, %d requests: %s", code, len(sent), errs)
	}
}

// --select has no type to check, but a list that must be there must be there.
func TestNullUnderSelect(t *testing.T) {
	t.Parallel()
	for null, want := range map[bool]int{false: commands.ExitAPIError, true: 0} {
		op := &commands.Operation[noVars, []int]{Command: "x", Field: "x", Kind: commands.KindQuery, Document: "{ x { a } }", Selection: "a", NullAnswer: null}
		build := func(app *commands.App) *cobra.Command {
			cmd := &cobra.Command{Use: "x", Args: commands.Words(0)}
			out := app.Output(cmd, commands.OutputSpec{Select: true, Formats: []commands.Format{commands.JSON}})
			app.Run(cmd, func(c *commands.Ctx, _ []string) error { return commands.Run(c, out, op, noVars{}) })
			return cmd
		}
		if code, _, errs, _ := oneCommand(t, build, "x --select b", `{"x":null}`); code != want {
			t.Errorf("may be null %v: exit %d, want %d: %s", null, code, want, errs)
		}
	}
}

// A row the server could not give is null beside an error. The pairs of the
// others print, and the error says what is missing.
func TestPairsOfAPartialAnswer(t *testing.T) {
	t.Parallel()
	type pair struct {
		Key   string `json:"key"`
		Value string `json:"value"`
	}
	for style, want := range map[string]string{commands.Dotenv: "A=1\n", commands.JSONObject: `{"A":"1"}` + "\n"} {
		var out, errs strings.Builder
		app, err := commands.New(&cobra.Command{Use: "acme"}, commands.Settings{}, commands.Options{
			Stdout: &out, Stderr: &errs, Terminal: &commands.Terminal{},
			Send: func(context.Context, *cobra.Command, commands.Request) (*commands.Response, error) {
				return &commands.Response{Status: 200, Data: json.RawMessage(`{"x":[{"key":"A","value":"1"},null]}`), Errors: []commands.GraphQLError{{Message: "no access"}}}, nil
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		op := &commands.Operation[noVars, []pair]{Command: "x", Field: "x", Kind: commands.KindQuery, Document: "{ x { key value } }"}
		cmd := &cobra.Command{Use: "x", Args: commands.Words(0)}
		format := app.Output(cmd, commands.OutputSpec{Formats: []commands.Format{commands.KeyValue("env", style, "key", "value")}, Default: "env"})
		app.Run(cmd, func(c *commands.Ctx, _ []string) error { return commands.Run(c, format, op, noVars{}) })
		if err := app.Add(cmd); err != nil {
			t.Fatal(err)
		}
		if code := app.Execute([]string{"x"}); code != commands.ExitPartial || out.String() != want || !strings.Contains(errs.String(), "no access") {
			t.Errorf("%s: exit %d, printed %q: %s", style, code, out.String(), errs.String())
		}
	}
}

// A sender that keeps its answer gives the whole of it the next time.
func TestAnswerASenderKeeps(t *testing.T) {
	t.Parallel()
	kept := &commands.Response{Status: 200, Data: json.RawMessage(`{"x":{"id":"1","name":"n"}}`)}
	for _, want := range []string{`{"id":"1"}`, `{"id":"1","name":"n"}`} {
		var out strings.Builder
		app, err := commands.New(&cobra.Command{Use: "acme"}, commands.Settings{RawAPI: true}, commands.Options{
			Stdout: &out, Terminal: &commands.Terminal{}, Send: func(context.Context, *cobra.Command, commands.Request) (*commands.Response, error) { return kept, nil },
		})
		if err == nil {
			err = app.Add()
		}
		if err != nil {
			t.Fatal(err)
		}
		doc := "{ x { id } }"
		if strings.Contains(want, "name") {
			doc = "{ x { id name } }"
		}
		if code := app.Execute([]string{"api", "graphql", "--query", doc}); code != 0 || out.String() != `{"x":`+want+"}\n" {
			t.Errorf("%s: exit %d, printed %s", doc, code, out.String())
		}
	}
}
