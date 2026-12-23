package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"syscall"
	"testing"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// H57: a failure of stdin or stdout before anything was sent was exit 1,
// api_error, though no API was asked. These two tests walk every way a run
// reads stdin and every way it writes stdout, with a stream that fails.

const streamSDL = `
input NewItem { name: String! }
type Item { id: ID! name: String! }
type ItemPage { items: [Item!]! next: String }
type Query { item(id: ID!): Item page(cursor: String): ItemPage! }
type Mutation { create(input: NewItem!): Item! signIn(phrase: String!): Boolean! load(text: String!): Int! drop(id: ID!): Boolean! }
`

func streamList(t *testing.T) []byte {
	t.Helper()
	return genListWith(t, streamSDL, commandgen.Config{}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Field("signIn").Arg("phrase").Secret = true
		m.Field("load").Arg("text").File = true
		m.Field("drop").Confirm = &commandspec.Confirm{Message: "Drop {id}?"}
		m.Add(&commandspec.Command{Name: "run", Kind: commandspec.KindCustom, Summary: "Run a case", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Positional: []string{"case"}, Flags: map[string]*commandspec.CustomFlag{
			"pw-stdin": {Type: commandspec.CustomFlagBool, Doc: "read the secret from stdin"},
		}}})
		return m.Page(m.Field("page"), commandspec.PagingSpec{Style: commandspec.PagingCursor, Cursor: "cursor", Next: ".next", Items: ".items"})
	}))
}

// streamRun runs args with the streams given and reports the requests sent.
func streamRun(t *testing.T, list []byte, in io.Reader, out io.Writer, term Terminal, args []string) (r result, sent int) {
	t.Helper()
	var errOut bytes.Buffer
	a, err := Mount(appRoot(), decodeList(t, list), Options{
		Send: func(_ context.Context, _ *cobra.Command, req Request) (*Response, error) {
			sent++
			switch {
			case strings.Contains(req.Document, "drop"):
				return &Response{Data: json.RawMessage(`{"drop":true}`)}, nil
			case strings.Contains(req.Document, "page"):
				return &Response{Data: json.RawMessage(`{"page":{"items":[{"id":"i1","name":"n"}],"next":null}}`)}, nil
			}
			return &Response{Data: json.RawMessage(`{"item":{"id":"i1","name":"n"}}`)}, nil
		},
		Stdin: in, Stdout: out, Stderr: &errOut, Terminal: &term,
	})
	if err != nil {
		t.Fatal(err)
	}
	a.Handle("run", func(c *Ctx) error {
		switch c.Args[0] {
		case "call":
			_, err := c.Call("drop", map[string]any{"id": "i1"})
			return err
		case "query":
			return c.Query("{ item(id: 1) { id } }", nil, nil)
		case "print":
			return c.Print(map[string]any{"a": 1})
		case "write":
			_, err := fmt.Fprintln(c.Stdout, "text")
			return err
		case "wrap":
			_, err := fmt.Fprintln(c.Stdout, "text")
			return fmt.Errorf("saying so: %w", err)
		case "secret":
			_, err := c.ReadSecret("Phrase:", "pw-stdin")
			return err
		case "confirm":
			return c.Confirm("Sure?")
		}
		return nil
	})
	r.code = a.Run(args)
	r.stderr = errOut.String()
	return r, sent
}

// brokenIn fails as a directory given as stdin does; after some text.
type brokenIn struct{ text io.Reader }

func (b brokenIn) Read(p []byte) (int, error) {
	if n, err := b.text.Read(p); err == nil {
		return n, nil
	}
	return 0, &os.PathError{Op: "read", Path: "/dev/stdin", Err: syscall.EISDIR}
}

func TestUnreadableStdinIsAUsageError(t *testing.T) {
	t.Parallel()
	list := streamList(t)
	for _, way := range []struct {
		args  []string
		tty   bool
		named string
	}{
		{args: []string{"create", "--input-json", "-"}, named: "--input-json"},
		{args: []string{"sign-in", "--phrase-stdin"}, named: "--phrase"},
		{args: []string{"sign-in"}, tty: true, named: "cannot read the answer"},
		{args: []string{"load", "--text", "-"}, named: "--text"},
		{args: []string{"api", "graphql", "--file", "-"}, named: "--file"},
		{args: []string{"api", "graphql", "--query", "mutation($p: String!) { signIn(phrase: $p) }", "--var-stdin", "p"}, named: "--var-stdin"},
		{args: []string{"run", "secret", "--pw-stdin"}, named: "--pw-stdin"},
		{args: []string{"run", "secret"}, tty: true, named: "cannot read the answer"},
		{args: []string{"drop", "--id", "i1"}, tty: true},
		{args: []string{"run", "confirm"}, tty: true},
	} {
		for _, text := range []string{"", "Zq9Kx7mPw"} {
			for _, dry := range []bool{false, true} {
				args := way.args
				if dry {
					if way.tty {
						continue // a dry run asks nothing
					}
					args = append(args[:len(args):len(args)], "--dry-run")
				}
				r, sent := streamRun(t, list, brokenIn{strings.NewReader(text)}, io.Discard, Terminal{In: way.tty}, args)
				if r.stderr == "" {
					t.Errorf("%v: exit %d and no error", args, r.code)
					continue
				}
				line := r.errLine(t)
				if r.code != commandspec.ExitUsage || line.Code != commandspec.CodeUsage || !strings.Contains(line.Message, way.named) || strings.Contains(r.stderr, "Zq9Kx7mPw") || sent != 0 {
					t.Errorf("%v (after %q): exit %d, sent %d, %s", args, text, r.code, sent, r.stderr)
				}
			}
		}
	}
}

// fullDisk takes some bytes and then fails as a full disk does.
type fullDisk struct{ left int }

func (f *fullDisk) Write(p []byte) (int, error) {
	n := min(len(p), f.left)
	if f.left -= n; n == len(p) {
		return n, nil
	}
	return n, &os.PathError{Op: "write", Path: "/dev/stdout", Err: syscall.ENOSPC}
}

func TestUnwritableStdoutSaysWhetherARequestRan(t *testing.T) {
	t.Parallel()
	list := streamList(t)
	for _, way := range []struct {
		args []string
		sent int
		tty  bool
	}{
		{args: []string{"drop", "--id", "i1", "--yes", "--dry-run"}},
		{args: []string{"page", "--dry-run"}},
		{args: []string{"page", "--all", "--dry-run"}},
		{args: []string{"api", "graphql", "--query", "{ item(id: 1) { id } }", "--dry-run"}},
		{args: []string{"run", "call", "--dry-run"}},
		{args: []string{"run", "query", "--dry-run"}},
		{args: []string{"run", "print"}},
		{args: []string{"run", "write"}},
		{args: []string{"run", "wrap"}},
		{args: []string{"describe"}},
		{args: []string{"describe"}, tty: true},
		{args: []string{"describe", "--json"}},
		{args: []string{"describe", "--json", "drop"}},
		{args: []string{"describe", "--llms"}},
		{args: []string{"completion", "bash"}},
		{args: []string{"completion", "zsh"}},
		{args: []string{"completion", "fish"}},
		{args: []string{"completion", "powershell"}},
		{args: []string{"item", "--id", "i1"}, sent: 1},
		{args: []string{"item", "--id", "i1", "-o", "table"}, sent: 1},
		{args: []string{"item", "--id", "i1", "--jq", ".id"}, sent: 1},
		{args: []string{"drop", "--id", "i1", "--yes"}, sent: 1},
		{args: []string{"page", "--all"}, sent: 1},
		{args: []string{"api", "graphql", "--query", "{ item(id: 1) { id } }"}, sent: 1},
	} {
		for _, room := range []int{0, 1} {
			r, sent := streamRun(t, list, strings.NewReader(""), &fullDisk{left: room}, Terminal{Out: way.tty}, way.args)
			label := fmt.Sprintf("%v with room for %d bytes", way.args, room)
			if r.stderr == "" {
				t.Errorf("%s: exit %d and no error", label, r.code)
				continue
			}
			line := r.errLine(t)
			want := "no request was sent"
			if way.sent > 0 {
				want = "the request was answered"
			}
			if r.code != commandspec.ExitOutputFailed || line.Code != commandspec.CodeOutputFailed || !strings.Contains(line.Message, want) || !strings.Contains(line.Message, "no space left") || sent != way.sent {
				t.Errorf("%s: exit %d, sent %d, %s", label, r.code, sent, r.stderr)
			}
		}
	}
}
