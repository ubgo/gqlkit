package commands

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// B21: Ctrl-C at a prompt left the cursor after the question (the
// terminal's ^C there), so the error line was printed on the same line:
// "Delete w1? [y/N] ^Cacme: interrupted". Every prompt ends its line when
// it is interrupted, before the error is written.
func TestInterruptAtAPromptEndsTheLine(t *testing.T) {
	t.Parallel()
	for name, ask := range map[string]func(inv *invocation) error{
		"yes or no": func(inv *invocation) error { _, err := inv.promptLine("Delete w1? [y/N]"); return err },
		"typed back": func(inv *invocation) error {
			_, err := inv.promptLine("Delete w1?\nType w1 to confirm:")
			return err
		},
		"secret": func(inv *invocation) error {
			_, err := inv.readSecretPrompt(specText("token"), "token:", specText("token-stdin"))
			return err
		},
	} {
		var errOut bytes.Buffer
		a, err := Mount(appRoot(), decodeList(t, genList(t, helpTreeSDL)), Options{
			Send:     func(context.Context, *cobra.Command, Request) (*Response, error) { return nil, nil },
			Stdin:    blockingReader{},
			Stdout:   io.Discard,
			Stderr:   &errOut,
			Terminal: &Terminal{In: true, Out: true, Err: true},
		})
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if err := ask(newInvocation(a, ctx)); err == nil {
			t.Fatalf("%s: an interrupted prompt returned no error", name)
		}
		if got := errOut.String(); !strings.HasSuffix(got, " \n") {
			t.Errorf("%s: stderr %q does not end the prompt's line", name, got)
		}
	}
}
