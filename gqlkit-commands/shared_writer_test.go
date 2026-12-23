package commands

import (
	"bytes"
	"context"
	"testing"

	"github.com/spf13/cobra"
)

// Blind test 4, E13 follow-up: stdout now goes through closedOut, so an
// app given one writer for Stdout and Stderr (a test harness capturing
// both, `cmd.Stdout = cmd.Stderr = &buf`) handed its handlers two
// different writers. os/exec shares one pipe only when Stdout and
// Stderr are the same writer; given two, it copies each in its own
// goroutine into the one buffer, and a child's output was lost at
// random (`widgets exec -- sh -c ...` printed nothing). A handler sees
// the same writer twice when the app was given the same one, and two
// when it was given two.
func TestHandlerSeesOneWriterWhenGivenOne(t *testing.T) {
	t.Parallel()
	list := decodeList(t, genList(t, shopSDL, custom...))
	noSend := func(context.Context, *cobra.Command, Request) (*Response, error) { return nil, nil }
	var both, other bytes.Buffer
	for _, tc := range []struct {
		name string
		errW *bytes.Buffer
		same bool
	}{
		{"one writer", &both, true},
		{"two writers", &other, false},
	} {
		a := MustMount(appRoot(), list, Options{Send: noSend, Stdout: &both, Stderr: tc.errW})
		register(a)
		var same bool
		a.Handle("order summary", func(c *Ctx) error {
			same = c.Stdout == c.Stderr
			return nil
		})
		if code := a.Run([]string{"order", "summary"}); code != 0 {
			t.Fatalf("%s: exit %d: %s", tc.name, code, both.String()+other.String())
		}
		if same != tc.same {
			t.Errorf("%s: Ctx.Stdout == Ctx.Stderr is %v, want %v", tc.name, same, tc.same)
		}
	}
}
