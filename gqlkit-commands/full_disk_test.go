package commands

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"syscall"
	"testing"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestEverythingThatPrintsSaysWhenItCannot (class guard, I61 of blind test
// 7): every command line that writes to stdout: help in each way it is
// asked for, the version, describe, completion, a dry run, an answer in
// each format, api graphql, a handler's c.Print, a handler and an app's own
// cobra command that ignore what the write said × a disk full from the
// first byte, after some and just before the last × a reader that went
// away. A full disk is exit 12 with one error line; a reader that left is
// exit 0 with none.
func TestEverythingThatPrintsSaysWhenItCannot(t *testing.T) {
	t.Parallel()
	const sdl = `type Item { id: ID! name: String } type Query { item: Item items: [Item!]! }`
	list := genListWith(t, sdl, commandgen.Config{Naming: commandgen.Naming{Command: commandgen.GroupVerb()}}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		for _, name := range []string{"report", "careless"} {
			m.Add(&commandspec.Command{Name: name, Kind: commandspec.KindCustom, Summary: "Print rows", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}})
		}
		return nil
	}))
	run := func(left int, fails syscall.Errno, args []string) result {
		var out, errOut bytes.Buffer
		s := &modelServer{schema: modelSchema(t, sdl)}
		s.fail = func(int, Request, *Response) (*Response, error) {
			return &Response{Data: json.RawMessage(`{"item":{"id":"1","name":"n"},"items":[{"id":"1","name":"n"}]}`)}, nil
		}
		root := &cobra.Command{Use: "acme", Version: "1.2.3"}
		own := &cobra.Command{Use: "own", Run: func(c *cobra.Command, _ []string) {
			c.Println("a line")
			_, _ = fmt.Fprintln(c.OutOrStdout(), "of its own")
		}}
		root.AddCommand(own)
		a, err := Mount(root, decodeList(t, list), Options{Send: s.send, Stdin: strings.NewReader(""), Stdout: &closedPipe{w: &out, left: left, fails: fails}, Stderr: &errOut, Terminal: &Terminal{}})
		if err != nil {
			t.Fatal(err)
		}
		a.Handle("report", func(c *Ctx) error { return c.Print([]int{1}) })
		a.Handle("careless", func(c *Ctx) error { _, _ = fmt.Fprintln(c.Stdout, "a line"); return nil })
		return result{code: a.Run(args), stdout: out.String(), stderr: errOut.String()}
	}
	for _, line := range []string{
		"", "--help", "-h", "help", "help item", "help item list", "item", "item --help", "item list --help", "item list -h", "describe --help", "completion --help", "completion bash --help", "own --help", "help own", "report --help", "api --help",
		"--version", "describe --json", "describe --llms", "describe item list --json", "completion bash", "completion zsh", "completion fish", "completion powershell",
		"item list", "item list -o json", "item list -o table", "item list -o yaml", "item list --jq .[].id", "item list --dry-run", "item get", "api graphql --query {item{id}}", "report", "careless", "own",
	} {
		args := strings.Fields(line)
		whole := run(1<<30, syscall.ENOSPC, args)
		size := len(whole.stdout)
		if whole.code != 0 || size == 0 {
			t.Errorf("%q: exit %d and %d bytes with room for them: %s", line, whole.code, size, whole.stderr)
			continue
		}
		for _, left := range []int{0, size / 2, size - 1} {
			r := run(left, syscall.ENOSPC, args)
			var e Error
			if err := json.Unmarshal([]byte(r.stderr), &e); r.code != commandspec.ExitOutputFailed || err != nil || e.Code != commandspec.CodeOutputFailed {
				t.Errorf("%q, a disk with room for %d of %d bytes: exit %d, stderr %q", line, left, size, r.code, r.stderr)
			}
			if r := run(left, syscall.EPIPE, args); r.code != 0 || r.stderr != "" {
				t.Errorf("%q, a reader gone after %d of %d bytes: exit %d, stderr %q", line, left, size, r.code, r.stderr)
			}
		}
	}
}
