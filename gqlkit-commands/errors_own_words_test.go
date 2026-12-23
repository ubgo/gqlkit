package commands

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// ownWordsSpec is an error line the runner writes itself: a run that ends
// with it, with v standing wherever a run takes or gets a value.
type ownWordsSpec struct {
	name string
	args []string
	// stdin is what the run reads there, of v.
	stdin func(v string) string
	// setup prepares the server and the app's Send, of v.
	setup func(e *env, v string)
	// foreign are the words of the plain message that are not the
	// runner's: the server's text, a name the app's code passed.
	foreign []string
	// text must stand in the message of the plain run, so the case
	// reaches the error it is named after.
	text string
}

// ownWordsEnv is the shop with formats that fail in every output way, a
// message of the list for a server's code, and a command whose secret is
// a whole JSON object. Every text of every answer is v, one of them under
// a secret field.
func ownWordsEnv(t *testing.T, list []byte, v string) *env {
	t.Helper()
	e := newEnv(t, list)
	e.appValues = map[string]string{"workspaceId": v, "project": v}
	order := orderOf(v)
	e.fake.on("order", order)
	e.fake.on("orders", `{"edges":[{"node":`+order+`,"cursor":"c1"}],"pageInfo":{"hasNextPage":false,"endCursor":null}}`)
	e.fake.on("project", `{"slug":"`+v+`","environments":[{"id":"`+v+`","slug":"other"}]}`)
	e.fake.on("variables", `[{"id":"v1","key":"a b","secret":true,"value":"`+v+`","note":"`+v+`","updatedAt":null}]`)
	e.setup = func(a *App) {
		a.Format("gobad", func(_ io.Writer, data any) error { return fmt.Errorf("cannot render %v", data) })
		a.Handle("probe", func(c *Ctx) error { _, err := c.Call("nope", nil); return err })
	}
	return e
}

func ownWordsList(t *testing.T) []byte {
	t.Helper()
	return genList(t, shopSDL, with(func(m *commandgen.Model) error {
		m.Errors.Exact["LIST_TEXT"] = commandspec.ExitConflict
		m.Errors.Messages = map[string]string{"LIST_TEXT": "The order is locked, ask the shop: {message}"}
		m.Output.Formats["gobad"] = &commandspec.Format{Kind: commandspec.FormatGo}
		m.Output.Formats["kvbad"] = &commandspec.Format{Kind: commandspec.FormatKeyValue, Key: "key", Value: "value"}
		m.Output.Formats["tplbad"] = &commandspec.Format{Kind: commandspec.FormatTemplate, Text: "{{range .number}}{{.}}{{end}}"}
		m.Output.Formats["colbad"] = &commandspec.Format{Kind: commandspec.FormatTable, Columns: []commandspec.Column{{Title: "X", Path: ".number.y"}}}
		m.Add(&commandspec.Command{Name: "probe", Kind: commandspec.KindCustom, Summary: "Probe", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}})
		return nil
	})...)
}

// serverSays makes the server answer a field with a GraphQL error.
func serverSays(field, code, msg string) func(e *env, v string) {
	return func(e *env, _ string) {
		e.fake.handlers[field] = func(gqlReq) (int, string, map[string]string) {
			return 200, `{"errors":[{"message":"` + msg + `","extensions":{"code":"` + code + `"}}]}`, nil
		}
	}
}

// answersRaw makes the server answer a field with a status and a body.
func answersRaw(field string, status int, body string) func(e *env, v string) {
	return func(e *env, _ string) {
		e.fake.handlers[field] = func(gqlReq) (int, string, map[string]string) { return status, body, nil }
	}
}

// sendFails makes HTTPSender's own transport fail with err.
func sendFails(err error) func(e *env, v string) {
	return func(e *env, _ string) {
		client := &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) { return nil, err })}
		e.sendErrFor = func(req Request) error {
			_, serr := HTTPSenderWith(client, "http://api.example.com/query", nil)(context.Background(), &cobra.Command{}, req)
			return serr
		}
	}
}

// roundTrip is a function as an http.RoundTripper.
type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

var ownWordsSpecs = []ownWordsSpec{
	{name: "refused connection", args: []string{"order", "get", "o_1"}, setup: sendFails(refusedError()), text: "connection refused"},
	{name: "no such host", args: []string{"order", "get", "o_1"}, setup: sendFails(&net.OpError{Op: "dial", Net: "tcp", Err: &net.DNSError{Err: "no such host", Name: "api.example.com", IsNotFound: true}}), text: "no such host"},
	{name: "hang-up", args: []string{"order", "get", "o_1"}, setup: sendFails(io.EOF), text: "EOF"},
	{name: "not GraphQL", args: []string{"order", "get", "o_1"}, setup: answersRaw("order", 200, "oops"), text: "not a GraphQL response"},
	{name: "HTTP status only", args: []string{"order", "get", "o_1"}, setup: answersRaw("order", 502, "<html></html>"), text: "HTTP 502"},
	{name: "list message", args: []string{"order", "get", "o_1"}, setup: serverSays("order", "LIST_TEXT", "zq9 locked"), text: "ask the shop", foreign: []string{"zq9", "locked"}},
	{name: "found nothing", args: []string{"order", "get", "o_1"}, setup: func(e *env, _ string) { e.fake.on("order", "null") }, text: "found nothing"},
	{name: "resolver not found", args: []string{"var", "list"}, text: "has no environment"},
	{name: "Go format", args: []string{"order", "get", "o_1", "-o", "gobad"}, text: "could not write"},
	{name: "key-value key", args: []string{"order", "list", "--jq", `.edges | map({key: "a b", value: "x"})`, "-o", "kvbad"}, text: "is not a name"},
	{name: "template", args: []string{"order", "get", "o_1", "-o", "tplbad"}, text: "template format"},
	{name: "column", args: []string{"order", "get", "o_1", "--select", "number", "-o", "colbad"}, text: "does not fit"},
	{name: "jq over the answer", args: []string{"order", "get", "o_1", "--select", "number", "--jq", ".number | keys"}, text: "cannot be applied"},
	{name: "jq syntax", args: []string{"order", "get", "o_1", "--jq", ".["}, text: "not a jq expression"},
	{name: "unknown field of JSON", args: []string{"product", "create", "--input-json", "-"}, stdin: func(v string) string { return `{"title":"` + v + `","nope":1}` }, text: "takes title"},
	{name: "secret stdin then usage", args: []string{"var", "set", "K", "--value-stdin", "-o", "nope"}, stdin: func(v string) string { return v }, text: "format"},
	{name: "confirmation", args: []string{"order", "cancel", "o_1"}, text: "changes data"},
	{name: "missing flag value", args: []string{"order", "list", "--status"}, text: "needs a value"},
	{name: "enum", args: []string{"order", "list", "--status", "nope"}, text: "SHIPPED"},
	{name: "app code mistake", args: []string{"probe"}, foreign: []string{"nope"}, text: "not a generated command"},
}

// F17: a message the runner writes was cleaned as if the server had
// written it, so a run whose id was "the" or "connection" lost those
// words of the runner's own text, the field names a person needs too.
// Each error line of the runner is run once plain; then again for every
// word of that line, with the word as the value of an app flag, of the
// app's values, of stdin and of every text of the answer, a secret field
// included. The line may not change: what the runner says never depends
// on what the run's values are.
func TestOwnWordsAreNeverBlanked(t *testing.T) {
	t.Parallel()
	list := ownWordsList(t)
	run := func(c ownWordsSpec, v string) (string, result) {
		e := ownWordsEnv(t, list, v)
		if c.setup != nil {
			c.setup(e, v)
		}
		stdin := ""
		if c.stdin != nil {
			stdin = c.stdin(v)
		}
		r := e.run(stdin, append([]string{"--profile", v}, c.args...)...)
		if r.code == 0 {
			return "", r
		}
		return r.errLine(t).Message, r
	}
	for _, c := range ownWordsSpecs {
		plain, r := run(c, "zq9value")
		if !strings.Contains(plain, c.text) || strings.Contains(plain, "zq9value") {
			t.Errorf("%s: the plain run says %q (exit %d), want %q in it", c.name, plain, r.code, c.text)
			continue
		}
		words := map[string]bool{}
		for _, w := range strings.FieldsFunc(plain, func(r rune) bool { return strings.ContainsRune(" :;,.()<>\"'`|/={}", r) }) {
			words[strings.Trim(w, "-")] = true
			words[w] = true
		}
		for w := range words {
			if w == "" || slices.Contains(c.foreign, w) || strings.HasPrefix(w, "-") || strings.Contains(notShown, w) {
				continue
			}
			if got, _ := run(c, w); got != plain {
				t.Errorf("%s: with the value %q the runner's message is %q, want %q", c.name, w, got, plain)
			}
		}
	}
}

// refusedError is what a refused connection gives, as net does.
func refusedError() error {
	addr := &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 1}
	return &net.OpError{Op: "dial", Net: "tcp", Addr: addr, Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)}
}
