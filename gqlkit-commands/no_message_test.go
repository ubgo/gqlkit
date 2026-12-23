package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// TestAnErrorWithoutAMessageSaysSo (class guard, I76 of blind test 7):
// every place that takes an error of the API's or the app's × one with no
// text, one of blanks, and an *Error with none: the line says that there was
// no message, never "", a colon with nothing after it, or an HTTP status
// that is none or a success.
func TestAnErrorWithoutAMessageSaysSo(t *testing.T) {
	t.Parallel()
	list := saidList(t, false)
	const none = "an error without a message"
	run := func(send Sender, stage string, err error, args ...string) (int, Error, string) {
		var out, errOut bytes.Buffer
		at := func(s string) error {
			if s == stage {
				return err
			}
			return nil
		}
		a := MustMount(appRoot(), decodeList(t, list), Options{Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errOut, Send: send})
		a.Hook("before", func(*HookCtx) error { return at("before") })
		a.Hook("after", func(*HookCtx) error { return at("after") })
		a.Format("card", func(io.Writer, any) error { return nil })
		a.Handle("call", func(*Ctx) error { return at("handler") })
		a.Handle("query", func(*Ctx) error { return nil })
		code := a.Run(args)
		var line Error
		_ = json.Unmarshal(errOut.Bytes(), &line)
		return code, line, errOut.String()
	}
	answers := func(r *Response, err error) Sender {
		return func(context.Context, *cobra.Command, Request) (*Response, error) { return r, err }
	}
	row := answers(&Response{Data: []byte(`{"box":{"id":"1"}}`)}, nil)
	for name, err := range map[string]error{"no text": errors.New(""), "blanks": errors.New(" \n"), "an exit": Exit(70, "odd", ""), "wrapped": fmt.Errorf("%w", errors.New(""))} {
		for _, stage := range []string{"send", "before", "after", "handler"} {
			send, args := row, []string{"box", "--id", "1"}
			switch stage {
			case "send":
				send = answers(nil, err)
			case "handler":
				args = []string{"call"}
			}
			if code, line, all := run(send, stage, err, args...); code == 0 || !strings.HasSuffix(line.Message, none) {
				t.Errorf("%s from %s: exit %d %q", name, stage, code, all)
			}
		}
	}
	for status, want := range map[int]string{0: "the server gave " + none, 200: "the server gave " + none, 204: "the server gave " + none, 401: "the server answered HTTP 401", 500: "the server answered HTTP 500"} {
		for _, said := range []string{"", " "} {
			_, line, all := run(answers(&Response{Status: status, Errors: []GraphQLError{{Message: said}}}, nil), "", nil, "box", "--id", "1")
			if line.Message != want {
				t.Errorf("status %d, message %q: %s", status, said, all)
			}
		}
	}
}
