package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// failedLookupArgs are the ways a run looks something up: the argument, the
// schema's type for it, and the name an error gives the lookup. "team" uses
// the value ws, whose fallback fails first.
var failedLookupArgs = map[string]struct{ arg, name string }{
	"a fallback":                  {"ws: ID!", "ws"},
	"an optional one":             {"ws: ID", "ws"},
	"a list lookup":               {"team: ID!", "team"},
	"an optional list lookup":     {"team: ID", "team"},
	"a fallback of a list lookup": {"inner: ID!", "ws"},
	"the app's Query":             {"me: ID!", "me"},
}

// failedLookups are the ways a lookup fails, with what the run ends with.
var failedLookups = map[string]struct {
	resp *Response
	err  error
	hook error
	exit int
	code string
}{
	"data and an error":                {resp: withErrors(`{"found":{"id":"st_9"}}`, ""), exit: 1, code: commandspec.CodeAPIError},
	"data and an error with a code":    {resp: withErrors(`{"found":{"id":"st_9"}}`, "SLOW"), exit: 1, code: "SLOW"},
	"data and an error with an exit":   {resp: withErrors(`{"found":{"id":"st_9"}}`, "NOT_YOURS"), exit: 4, code: "NOT_YOURS"},
	"data and an error mapped to 11":   {resp: withErrors(`{"found":{"id":"st_9"}}`, "HALF"), exit: 1, code: "HALF"},
	"an error":                         {resp: withErrors(`null`, "NOT_YOURS"), exit: 4, code: "NOT_YOURS"},
	"a lost answer":                    {err: errors.New("lost"), exit: 8, code: commandspec.CodeUnavailable},
	"a sender's partial error":         {err: Exit(commandspec.ExitPartial, commandspec.CodePartial, "half"), exit: 1, code: commandspec.CodeAPIError},
	"a hook of the lookup fails":       {hook: errors.New("no"), exit: 1, code: commandspec.CodeHook},
	"a hook wraps an exit of the app":  {hook: fmt.Errorf("look: %w", Exit(70, "mine", "mine")), exit: 70, code: "mine"},
	"no answer":                        {resp: &Response{}, exit: 1, code: commandspec.CodeAPIError},
	"an HTTP failure with a data part": {resp: &Response{Status: 503, Data: json.RawMessage(`{"found":{"id":"st_9"}}`)}, exit: 8, code: commandspec.CodeUnavailable},
}

func failedLookupList(t *testing.T, arg, mode string) []byte {
	return genListWith(t, `type Ws { id: ID! } type Query { found: Ws read(`+arg+`): Ws } type Mutation { change(`+arg+`): Ws first: Ws }`, commandgen.Config{}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Errors.Exact = map[string]int{"NOT_YOURS": 4, "HALF": commandspec.ExitPartial}
		m.Values = map[string]*commandspec.Value{"ws": {Fallback: &commandspec.Fallback{Query: "{ found { id } }", Pick: ".found.id"}}, "me": {}}
		m.Arguments["team"] = &commandspec.ListBinding{Resolve: &commandspec.Resolve{Query: "{ found { id } }", Pick: ".found.id"}}
		m.Arguments["inner"] = &commandspec.ListBinding{Resolve: &commandspec.Resolve{Uses: []string{"ws"}, Query: "{ found { id } }", Pick: ".found | select($ws != null) | .id"}}
		m.Hooks.Before = []commandspec.HookRef{{Hook: "look", Commands: []string{commandspec.LookupCommand, commandspec.ResolveCommand + "*"}}}
		for _, f := range []string{"read", "change"} {
			c := m.Field(f)
			a := c.Args[0]
			a.Flag = ""
			if a.Name == "team" || a.Name == "inner" {
				a.Source = &commandspec.ArgSource{Resolve: a.Name}
			} else {
				a.Source = &commandspec.ArgSource{Value: a.Name}
			}
			if mode == commandspec.ModeReplace || mode == commandspec.ModeWrap {
				c.Custom = &commandspec.CustomSpec{Mode: mode}
			}
		}
		run := runCommand(nil)
		run.Values = []string{"ws", "me"}
		run.Custom.Positional = []string{"what"}
		m.Add(run)
		return nil
	}))
}

// K7: a change whose lookup came back with data and an error ended with exit
// 11, partial, which says that the data is printed and the change ran;
// nothing had been printed or changed. Every kind of lookup x every way it
// fails x each way a command asks for it: a failure's exit, the lookup named,
// and nothing sent after it.
func TestAFailedLookupIsNoPartialAnswer(t *testing.T) {
	t.Parallel()
	for how, l := range failedLookupArgs {
		for _, mode := range []string{"", commandspec.ModeReplace, commandspec.ModeWrap, "call", "after a change", "Value", "RequireValue"} {
			value := mode == "Value" || mode == "RequireValue"
			argName, _, _ := strings.Cut(l.arg, ":")
			if value && argName != "ws" && argName != "me" {
				continue // no value: only an argument asks for it
			}
			list := failedLookupList(t, l.arg, mode)
			t.Run(how+"/"+mode, func(t *testing.T) {
				t.Parallel()
				for fails, f := range failedLookups {
					for _, field := range []string{"read", "change"} {
						label := fmt.Sprintf("%s, %s", fails, field)
						e := newEnv(t, list)
						var sent []string
						lookups := 0
						e.value = func(ctx context.Context, _ *cobra.Command, name string) (string, bool, error) {
							if name != "me" {
								return "", false, nil
							}
							_, err := Query(ctx, "{ found { id } }", nil)
							return "x", true, err
						}
						e.setup = func(a *App) {
							answersWith(a, func(_ context.Context, _ *cobra.Command, req Request) (*Response, error) {
								if req.Command != commandspec.LookupCommand && !strings.HasPrefix(req.Command, commandspec.ResolveCommand) {
									sent = append(sent, req.Command)
									return &Response{Data: json.RawMessage(`{"first":{"id":"1"}}`)}, nil
								}
								lookups++
								if f.resp == nil {
									return nil, f.err
								}
								resp := *f.resp
								return &resp, nil
							})
							a.Hook("look", func(*HookCtx) error { return f.hook })
							a.Handle("run", func(c *Ctx) error {
								var err error
								switch c.Args[0] {
								case "Value":
									_, _, err = c.Value(argName)
								case "RequireValue":
									_, err = c.RequireValue(argName)
								case "after a change":
									if _, err = c.Call("first", nil); err != nil {
										return err
									}
									_, err = c.Call(field, nil)
								default:
									_, err = c.Call(field, nil)
								}
								return err
							})
							for _, name := range []string{"read", "change"} {
								asGenerated(mode, name)(a)
							}
						}
						args := []string{field}
						if value || mode == "call" || mode == "after a change" {
							args = []string{"run", mode}
						}
						r := e.run("", args...)
						line := r.errLine(t)
						want := " (the lookup of " + l.name + " failed; only lookups were sent)"
						if f.hook != nil {
							want = strings.Replace(want, "only lookups were sent", "nothing was sent", 1)
						}
						if mode == "after a change" {
							want = " (the lookup of " + l.name + " failed)" + saidRan
						}
						if r.code != f.exit || line.Code != f.code || r.stdout != "" || !strings.HasSuffix(line.Message, want) {
							t.Errorf("%s: exit %d, stdout %q, %s\nwant exit %d, code %s, %q at the end", label, r.code, r.stdout, r.stderr, f.exit, f.code, want)
						}
						if after := mode == "after a change"; len(sent) != 0 != after || len(sent) > 1 || lookups > 1 {
							t.Errorf("%s: sent %q and %d lookups", label, sent, lookups)
						}
					}
				}
			})
		}
	}
}

// The data of a partial answer is not given by c.Query, so for a query its
// error is a failure's; a change has run, which exit 11 says.
func TestAPartialAnswerOfCtxQuery(t *testing.T) {
	t.Parallel()
	list := failedLookupList(t, "ws: ID", "")
	for doc, want := range map[string]int{"{ found { id } }": 4, "mutation { first { id } }": commandspec.ExitPartial} {
		e := newEnv(t, list)
		e.setup = func(a *App) {
			answersWith(a, func(context.Context, *cobra.Command, Request) (*Response, error) {
				return withErrors(`{"found":{"id":"1"},"first":{"id":"1"}}`, "NOT_YOURS"), nil
			})
			a.Hook("look", func(*HookCtx) error { return nil })
			a.Handle("run", func(c *Ctx) error { return c.Query(doc, nil, nil) })
		}
		if r := e.run("", "run", "x"); r.code != want || r.errLine(t).Code != "NOT_YOURS" || r.stdout != "" {
			t.Errorf("%s: exit %d %q %s, want %d", doc, r.code, r.stdout, r.stderr, want)
		}
	}
}
