package commands

import (
	"fmt"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Blind test 7, I53: a run refused by its confirmation said "nothing was
// sent" after its lookup had been. Every way a question ends a run, with a
// lookup before it and without, in every mode: what the line says is what
// the server got, and the command itself is not sent.
func TestARefusalSaysWhatWasSent(t *testing.T) {
	t.Parallel()
	const sdl = `type Me { id: ID! } type Query { me: Me ping: Int } type Mutation { drop(ws: ID!, id: ID!): Boolean }`
	tty := [3]bool{true, true, true}
	for _, lookup := range []bool{false, true} {
		for _, mode := range []string{"", commandspec.ModeReplace, commandspec.ModeWrap} {
			for what, tc := range map[string]struct {
				match string
				tty   [3]bool
				stdin string
				args  []string
				claim bool // the line says what was sent
			}{
				"--confirm, another value":     {match: "id", args: []string{"--confirm=x"}, claim: true},
				"no --confirm":                 {match: "id"},
				"no --yes":                     {},
				"answered no":                  {tty: tty, stdin: "n\n", claim: true},
				"another value typed":          {match: "id", tty: tty, stdin: "x\n", claim: true},
				"a value no line can hold":     {match: "id", tty: tty, args: []string{"--id=a\nb"}, claim: true},
				"--confirm, with --dry-run on": {match: "id", args: []string{"--confirm=x", "--dry-run"}, claim: true},
			} {
				e := newEnv(t, genListWith(t, sdl, commandgen.Config{}, hook(func(m *commandgen.Model) error {
					m.App.Name = "acme"
					m.Values = map[string]*commandspec.Value{"ws": {Flag: commandspec.Ptr("ws"), Fallback: &commandspec.Fallback{Query: "{ me { id } }", Pick: ".me.id"}}}
					c := m.Field("drop")
					c.Confirm = &commandspec.Confirm{Match: tc.match}
					if mode != "" {
						c.Custom = &commandspec.CustomSpec{Mode: mode}
					}
					return m.Fill(c, "ws", "ws")
				})))
				e.setup = asGenerated(mode, "drop")
				e.tty = tc.tty
				e.fake.on("me", `{"id":"m1"}`)
				args := append([]string{"drop", "--id=d1"}, tc.args...)
				if strings.HasPrefix(strings.Join(tc.args, " "), "--id=") {
					args = append([]string{"drop"}, tc.args...)
				}
				if !lookup {
					args = append(args, "--ws=w1")
				}
				r := e.run(tc.stdin, args...)
				sent := len(e.fake.requests())
				at := fmt.Sprintf("%s, a lookup %v, mode %q", what, lookup, mode)
				if r.code != commandspec.ExitConfirmationRequired || sent > 1 || sent == 1 && !lookup {
					t.Errorf("%s: exit %d, %d sent: %s", at, r.code, sent, r.stderr)
				}
				want := map[bool]string{false: "nothing was sent", true: "only lookups were sent"}[sent > 0]
				if got := strings.Contains(r.stderr, want); got != tc.claim || strings.Contains(r.stderr, " sent") != tc.claim {
					t.Errorf("%s: %d sent, and the line says %s", at, sent, r.stderr)
				}
			}
		}
	}
	// A handler that asks after it sent something.
	for _, before := range []bool{false, true} {
		e := newEnv(t, genList(t, sdl))
		e.edit = func(l *commandspec.List) {
			l.Commands = append(l.Commands, &commandspec.Command{Name: "tidy", Kind: commandspec.KindCustom, Summary: "Tidy", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}})
		}
		e.setup = func(a *App) {
			a.Handle("tidy", func(c *Ctx) error {
				if before {
					if err := c.Query("{ ping }", nil, nil); err != nil {
						return err
					}
				}
				return c.Confirm("Tidy?")
			})
		}
		e.tty = tty
		e.fake.on("ping", `1`)
		want := map[bool]string{false: "not confirmed; nothing was sent", true: "not confirmed; nothing more was sent"}[before]
		if r := e.run("n\n", "tidy"); r.code != commandspec.ExitConfirmationRequired || !strings.Contains(r.stderr, want) {
			t.Errorf("a handler that sent something first %v: exit %d %s; want %q", before, r.code, r.stderr, want)
		}
	}
}

// The same finding's other half: what the request alone decides is refused
// before a lookup, also when that lookup would fail.
func TestAFormatIsRefusedBeforeALookup(t *testing.T) {
	t.Parallel()
	const sdl = `type Me { id: ID! } type Cell { row: Me } type Query { me: Me grid(ws: ID!): [Cell!] } type Mutation { put(ws: ID!, key: String!): Boolean }`
	for _, fails := range []bool{false, true} {
		for _, tc := range [][]string{{"grid", "-o", "table"}, {"grid", "-o", "names"}, {"put", "--key-stdin"}, {"grid", "--jq", "length | keys"}} {
			e := newEnv(t, genListWith(t, sdl, commandgen.Config{}, hook(func(m *commandgen.Model) error {
				m.App.Name = "acme"
				m.Values = map[string]*commandspec.Value{"ws": {Flag: commandspec.Ptr("ws"), Fallback: &commandspec.Fallback{Query: "{ me { id } }", Pick: ".me.id"}}}
				m.Field("put").Name = "put"
				m.Field("grid").Name = "grid"
				m.Field("put").Arg("key").Secret = true
				return do(m.Fill(m.Field("grid"), "ws", "ws"), m.Fill(m.Field("put"), "ws", "ws"))
			})))
			if !fails {
				e.fake.on("me", `{"id":"m1"}`)
			}
			if r := e.run("", tc...); r.code != commandspec.ExitUsage || len(e.fake.requests()) != 0 {
				t.Errorf("%q, the lookup fails %v: exit %d, %d sent: %s", tc, fails, r.code, len(e.fake.requests()), r.stderr)
			}
		}
	}
}

// asGenerated registers Go code for a replaced or wrapped command that does
// what the generated one does.
func asGenerated(mode, name string) func(a *App) {
	return func(a *App) {
		switch mode {
		case commandspec.ModeReplace:
			a.Handle(name, func(c *Ctx) error { _, err := c.Call(name, nil); return err })
		case commandspec.ModeWrap:
			a.Wrap(name, func(_ *Ctx, next func() (*Result, error)) (*Result, error) { return next() })
		}
	}
}
