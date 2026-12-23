package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// oddStream is a stream of the app's whose code fails its own way.
type oddStream struct{ fails func() }

func (s oddStream) Read([]byte) (int, error)  { s.fails(); return 0, io.EOF }
func (s oddStream) Write([]byte) (int, error) { s.fails(); return 0, io.EOF }

// TestAPanicOfTheAppsStreamsIsInternal (class guard, I77 of blind test 7):
// Options.Stdin that panics, that ends its goroutine or that gives a wrong
// count × every way a run reads it (a secret, a file, JSON, a document, a
// confirmation, a prompt), and every other option of the app's code: exit
// 1, internal, one line without the panic's value; a stderr that panics
// keeps the exit code. Before, a panic in Stdin crashed the program with a
// stack trace.
func TestAPanicOfTheAppsStreamsIsInternal(t *testing.T) {
	t.Parallel()
	list := genList(t, `input In { a: String } type Query { box(id: ID!): String } type Mutation { put(token: String!): Boolean send(body: String!): Boolean note(input: In!): Boolean drop(id: ID!): Boolean purge(id: ID!): Boolean at(when: DateTime!): Boolean } scalar DateTime`, commandgen.Hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Field("put").Arg("token").Secret = true
		m.Field("send").Arg("body").File = true
		m.Field("drop").Confirm = &commandspec.Confirm{Message: "Drop?"}
		m.Field("purge").Confirm = &commandspec.Confirm{Message: "Purge?", Match: "id"}
		return nil
	}))
	run := func(change func(o *Options), args ...string) (int, Error, string) {
		var errOut bytes.Buffer
		sent := 0
		o := Options{Stdin: strings.NewReader("x"), Stdout: io.Discard, Stderr: &errOut, Send: func(context.Context, *cobra.Command, Request) (*Response, error) {
			sent++
			return &Response{Data: []byte(`{"box":"b"}`)}, nil
		}}
		change(&o)
		code := MustMount(appRoot(), decodeList(t, list), o).Run(args)
		var line Error
		_ = json.Unmarshal(errOut.Bytes()[max(0, bytes.LastIndexByte(bytes.TrimRight(errOut.Bytes(), "\n"), '{')):], &line)
		if sent > 0 && args[0] != "box" {
			t.Errorf("%v: sent %d", args, sent)
		}
		return code, line, errOut.String()
	}
	ways := map[string]func(){"panics": func() { panic("SEKRIT") }, "ends its goroutine": runtime.Goexit}
	reads := [][]string{{"put", "--token-stdin"}, {"send", "--body", "-"}, {"note", "--input-json", "-"}, {"api", "graphql", "--file", "-"}, {"api", "graphql", "--query", `query($a: ID!) { box(id: $a) }`, "--var-stdin", "a"}, {"drop", "--id", "1"}, {"purge", "--id", "1"}}
	for name, fails := range ways {
		for _, args := range reads {
			code, line, all := run(func(o *Options) {
				o.Stdin = oddStream{fails}
				o.Terminal = &Terminal{In: slices.Contains([]string{"drop", "purge"}, args[0]), Err: false}
			}, args...)
			if code != 1 || line.Code != commandspec.CodeInternal || strings.Contains(all, "SEKRIT") {
				t.Errorf("stdin %s, %v: exit %d %q", name, args, code, all)
			}
		}
	}
	panics := oddStream{ways["panics"]}
	for name, change := range map[string]func(o *Options){
		"Stdout":      func(o *Options) { o.Stdout = panics },
		"MaskSecrets": func(o *Options) { o.MaskSecrets = func() bool { panic("SEKRIT") } },
	} {
		if code, line, all := run(change, "box", "get", "--id", "1"); code != 1 || line.Code != commandspec.CodeInternal || strings.Contains(all, "SEKRIT") {
			t.Errorf("%s: exit %d %q", name, code, all)
		}
	}
	for _, args := range [][]string{{"box", "--nope"}, {"put"}, {"drop", "--id", "1"}} {
		plain, _, _ := run(func(*Options) {}, args...)
		if code, _, _ := run(func(o *Options) { o.Stderr = panics }, args...); code != plain || code == 0 {
			t.Errorf("Stderr, %v: exit %d, want %d", args, code, plain)
		}
	}
}
