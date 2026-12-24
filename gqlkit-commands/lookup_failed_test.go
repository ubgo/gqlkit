package commands

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestThoseWhoWaitShareAFailure (K31 of blind test 9): many calls of one
// handler that wait for one lookup get its failure with it: it is not sent
// again by each in turn. A later call asks anew. A value's fallback, a list
// lookup and the app's own Query, which fail in Send, by the server's error
// and by an answer that holds nothing.
func TestThoseWhoWaitShareAFailure(t *testing.T) {
	t.Parallel()
	const callers = 12
	list := genListWith(t, `type P { id: ID } type Query { me: P } type Mutation { byFallback(a: ID!): Boolean byLookup(b: ID!): Boolean byApp(c: ID!): Boolean }`, commandgen.Config{}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Values = map[string]*commandspec.Value{"team": {Fallback: &commandspec.Fallback{Query: "{ me { id } }", Pick: ".me.id"}}, "org": {}}
		m.Arguments = map[string]*commandspec.ListBinding{"find": {Resolve: &commandspec.Resolve{Query: "{ me { id } }", Pick: ".me.id"}}}
		for f, s := range map[string]*commandspec.ArgSource{"byFallback": {Value: "team"}, "byLookup": {Resolve: "find"}, "byApp": {Value: "org"}} {
			c := m.Field(f)
			c.Args[0].Source, c.Args[0].Flag = s, ""
			if err := m.Rename(f, strings.ToLower(f)); err != nil {
				return err
			}
		}
		m.Add(&commandspec.Command{Name: "run", Kind: commandspec.KindCustom, Summary: "Run", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}})
		return nil
	}))
	for _, command := range []string{"byfallback", "bylookup", "byapp"} {
		for _, fails := range []string{"Send", "server", "nothing"} {
			t.Run(command+" "+fails, func(t *testing.T) {
				t.Parallel()
				var lookups, sent atomic.Int32
				var down atomic.Bool
				down.Store(true)
				waiting := func() bool { return true } // set by the handler
				e := newEnv(t, list)
				e.setup = func(a *App) {
					a.opts.Value = func(ctx context.Context, _ *cobra.Command, name string) (string, bool, error) {
						if name != "org" {
							return "", false, nil
						}
						data, err := Query(ctx, "{ me { id } }", nil)
						return "o1", err == nil && strings.Contains(string(data), "p1"), err
					}
					a.opts.Send = func(_ context.Context, _ *cobra.Command, req Request) (*Response, error) {
						if !strings.Contains(req.Document, "me {") {
							sent.Add(1)
							return &Response{Data: []byte(`{"` + req.Operation + `":true}`)}, nil
						}
						lookups.Add(1)
						for i := 0; i < 2000 && !waiting(); i++ {
							time.Sleep(time.Millisecond)
						}
						switch {
						case !down.Load():
							return &Response{Data: []byte(`{"me":{"id":"p1"}}`)}, nil
						case fails == "Send":
							return nil, errors.New("down")
						case fails == "server":
							return &Response{Errors: []GraphQLError{{Message: "down"}}}, nil
						}
						return &Response{Data: []byte(`{"me":null}`)}, nil
					}
					a.Handle("run", func(c *Ctx) error {
						waiting = func() bool {
							c.inv.busy.mu.Lock()
							defer c.inv.busy.mu.Unlock()
							return len(c.inv.busy.waits) == callers-1
						}
						var all sync.WaitGroup
						var failed atomic.Int32
						for range callers {
							all.Go(func() {
								if _, err := c.Call(command, nil); err != nil {
									failed.Add(1)
								}
							})
						}
						all.Wait()
						if n := lookups.Load(); failed.Load() != callers || n != 1 || sent.Load() != 0 {
							t.Errorf("%d of %d failed after %d lookups, %d changes sent", failed.Load(), callers, n, sent.Load())
						}
						before := lookups.Load()
						waiting = func() bool { return true }
						down.Store(false)
						if _, err := c.Call(command, nil); fails != "nothing" && (err != nil || lookups.Load() != before+1) {
							t.Errorf("a later call: %v after %d more lookups", err, lookups.Load()-before)
						}
						return nil
					})
				}
				if r := e.run("", "run"); r.code != 0 {
					t.Errorf("exit %d: %s", r.code, r.stderr)
				}
			})
		}
	}
}
