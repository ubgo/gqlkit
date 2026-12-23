package commands

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Blind test 7, I63: the dry run of an added command that asks had no
// "confirm", and the one of a handler that calls a command which asks had
// that command's question, though the run asks its own only. Every kind of
// command × what its handler sends × whether it, and the command it calls,
// has a question: each request a dry run prints holds the question the real
// run asks, and none when it asks none.
func TestADryRunShowsTheRunsOwnQuestion(t *testing.T) {
	t.Parallel()
	const sdl = `type Row { id: ID! } type Page { rows: [Row!]! next: String }
type Query { ping: Int rows(size: Int, after: String): Page! }
type Mutation { put(id: ID!): Boolean other(id: ID!): Boolean }`
	const asks = "Make the report?"
	sends := map[string]func(c *Ctx) error{
		"Call":    func(c *Ctx) error { _, err := c.Call("other", map[string]any{"id": "o1"}); return err },
		"CallAll": func(c *Ctx) error { _, err := c.CallAll("rows", nil); return err },
		"Query":   func(c *Ctx) error { return c.Query("{ ping }", nil, nil) },
		"two calls": func(c *Ctx) error {
			if err := c.Query("{ ping }", nil, nil); err != nil {
				return err
			}
			_, err := c.Call("other", map[string]any{"id": "o1"})
			return err
		},
		"its own": nil,
	}
	for mode, name := range map[string]string{"": "put", commandspec.ModeReplace: "put", commandspec.ModeWrap: "put", commandspec.ModeAdd: "report"} {
		for how, send := range sends {
			if (mode == "" || mode == commandspec.ModeWrap) != (send == nil) && mode != commandspec.ModeReplace {
				continue
			}
			for _, question := range []string{"always", "never", "when true", "when false"} {
				if mode == commandspec.ModeAdd && strings.HasPrefix(question, "when") {
					continue // an added command has no variables to judge
				}
				for _, otherAsks := range []bool{false, true} {
					e := newEnv(t, genListWith(t, sdl, commandgen.Config{}, hook(func(m *commandgen.Model) error {
						m.App.Name = "acme"
						m.Add(&commandspec.Command{Name: "report", Kind: commandspec.KindCustom, Summary: "Report", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}})
						c := m.Command("report")
						if name == "put" {
							c = m.Field("put")
							if mode != "" {
								c.Custom = &commandspec.CustomSpec{Mode: mode}
							}
						}
						switch question {
						case "always":
							c.Confirm = &commandspec.Confirm{Message: asks}
						case "when true":
							c.Confirm = &commandspec.Confirm{Message: asks, When: `.id == "p1"`}
						case "when false":
							c.Confirm = &commandspec.Confirm{Message: asks, When: `.id == "p2"`}
						}
						if otherAsks {
							m.Field("other").Confirm = &commandspec.Confirm{Message: "Other?"}
						}
						return pageBy(m, "rows", commandspec.PagingSpec{Style: commandspec.PagingCursor, Items: ".rows", Limit: "size", Cursor: "after", Next: ".next"})
					})))
					e.setup = func(a *App) {
						a.Handle("report", func(c *Ctx) error {
							if send == nil {
								return nil
							}
							return send(c)
						})
						switch mode {
						case commandspec.ModeReplace:
							a.Handle("put", func(c *Ctx) error {
								if send == nil {
									_, err := c.Call("put", nil)
									return err
								}
								return send(c)
							})
						case commandspec.ModeWrap:
							a.Wrap("put", func(_ *Ctx, next func() (*Result, error)) (*Result, error) { return next() })
						}
					}
					for f, v := range map[string]string{"ping": `1`, "put": `true`, "other": `true`, "rows": `{"rows":[],"next":null}`} {
						e.fake.on(f, v)
					}
					args := []string{name}
					if name == "put" {
						args = append(args, "--id=p1")
					}
					at := fmt.Sprintf("mode %q, sends %s, asks %s, the other asks %v", mode, how, question, otherAsks)
					want := ""
					if e.run("", args...).code == commandspec.ExitConfirmationRequired {
						want = asks
					}
					if (want != "") != (question == "always" || question == "when true") {
						t.Fatalf("%s: the real run asks %q", at, want)
					}
					r := e.run("", append(args, "--dry-run")...)
					lines := strings.Split(strings.TrimSpace(r.stdout), "\n")
					if r.code != 0 || len(lines) != map[bool]int{true: 2, false: 1}[how == "two calls"] {
						t.Errorf("%s: exit %d %s%s", at, r.code, r.stdout, r.stderr)
						continue
					}
					for _, line := range lines {
						var out struct{ Confirm, Document string }
						if err := json.Unmarshal([]byte(line), &out); err != nil || out.Document == "" || out.Confirm != want {
							t.Errorf("%s: the dry run says %q, the real run asks %q: %s %v", at, out.Confirm, want, line, err)
						}
					}
				}
			}
		}
	}
}
