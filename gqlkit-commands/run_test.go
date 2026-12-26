package commands_test

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/ubgo/gqlkit/gqlkit-commands/contrib/confirm/confirmrun"
	"github.com/ubgo/gqlkit/gqlkit-commands/contrib/paging/pagingrun"
	"github.com/ubgo/gqlkit/gqlkit-commands/contrib/secret"
	"github.com/ubgo/gqlkit/gqlkit-commands/contrib/secret/secretrun"
	"github.com/ubgo/gqlkit/gqlkit-commands/contrib/table/tablerun"
	"github.com/ubgo/gqlkit/gqlkit/pkg/cligen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/graphqlclient"
)

// How a command behaves for the person who types it, whatever the server is.

// program runs one command with flags against a server that is not there.
func program(flags func(cmd *cobra.Command), run func(app *commands.App, cmd *cobra.Command) error, args ...string) (code int, out, errOut string) {
	var o, e strings.Builder
	app := &commands.App{Stdout: &o, Stderr: &e, Client: func(*cobra.Command) (*graphqlclient.Client, error) {
		return graphqlclient.NewClient("http://127.0.0.1:1"), nil
	}}
	root, cmd := &cobra.Command{Use: "x"}, &cobra.Command{Use: "a"}
	flags(cmd)
	cmd.RunE = func(cmd *cobra.Command, _ []string) error { return run(app, cmd) }
	commands.Add(root, "g a", cmd)
	code = app.Run(root, args)
	return code, o.String(), e.String()
}

func nothing(*cobra.Command) {}

func words(use ...string) *cobra.Command {
	root := &cobra.Command{Use: "x"}
	for _, u := range use {
		root.AddCommand(&cobra.Command{Use: u, RunE: func(*cobra.Command, []string) error { return nil }})
	}
	return root
}

func panics(f func()) (yes bool) {
	defer func() { yes = recover() != nil }()
	f()
	return false
}

// TestRootFlag: a flag that the root gives every command is never one
// of a command's own.
func TestRootFlag(t *testing.T) {
	program := func(before func(root *cobra.Command)) func() {
		return func() {
			root := &cobra.Command{Use: "x"}
			before(root)
			cmd := &cobra.Command{Use: "sink", RunE: func(*cobra.Command, []string) error { return nil }}
			cmd.Flags().String("user", "", "")
			commands.Add(root, "boats sink", cmd)
			app := &commands.App{}
			app.Run(root, []string{"boats", "sink"})
		}
	}
	if !panics(program(func(root *cobra.Command) { root.PersistentFlags().String("user", "", "") })) {
		t.Error("the two flags are confused")
	}
	if panics(program(func(root *cobra.Command) { root.PersistentFlags().String("host", "", "") })) {
		t.Error("a flag of another name is refused")
	}
}

// TestEmptyMessage: only Exit is silent.
func TestEmptyMessage(t *testing.T) {
	var errOut strings.Builder
	root := &cobra.Command{Use: "x", RunE: func(*cobra.Command, []string) error { return errors.New("") }}
	code := (&commands.App{Stderr: &errOut}).Run(root, []string{})
	var line commands.Error
	if err := json.Unmarshal([]byte(errOut.String()), &line); err != nil || code != 1 || line.Message == "" {
		t.Errorf("exit %d %q", code, errOut.String())
	}
}

// TestJSONFlagTwice: two packages with the table extension share one
// --json; the program's own is a mistake that is named.
func TestJSONFlagTwice(t *testing.T) {
	root := &cobra.Command{Use: "x"}
	if panics(func() { tablerun.JSONFlag(root); tablerun.JSONFlag(root) }) {
		t.Error("two packages")
	}
	own := &cobra.Command{Use: "x"}
	own.PersistentFlags().Bool("json", false, "mine")
	func() {
		defer func() {
			if r := fmt.Sprint(recover()); !strings.Contains(r, "table extension") {
				t.Error(r)
			}
		}()
		tablerun.JSONFlag(own)
	}()
}

// TestWrongWordBelowGroup: exit 2 below every group, whoever made it.
func TestWrongWordBelowGroup(t *testing.T) {
	for _, line := range []string{"nope", "api nope", "api deep nope", "gen nope", "completion nope", "help nope", "help api nope"} {
		root := words("a")
		api, deep := &cobra.Command{Use: "api"}, words("b")
		deep.Use = "deep"
		api.AddCommand(deep)
		root.AddCommand(api)
		commands.Add(root, "gen c", &cobra.Command{Use: "c", RunE: func(*cobra.Command, []string) error { return nil }})
		var out, errOut strings.Builder
		if code := (&commands.App{Stdout: &out, Stderr: &errOut}).Run(root, strings.Fields(line)); code != 2 || strings.Contains(errOut.String(), "nope") {
			t.Errorf("%s: exit %d %s", line, code, errOut.String())
		}
	}
	root := &cobra.Command{Use: "x"}
	api := words("b")
	api.Use = "api"
	root.AddCommand(api)
	var out strings.Builder
	if code := (&commands.App{Stdout: &out}).Run(root, []string{"api"}); code != 0 || !strings.Contains(out.String(), "Usage:") {
		t.Errorf("the group alone: exit %d %s", code, out.String())
	}
}

// TestNumbers: the error says how to write it, and nothing is
// rounded away.
func TestNumbers(t *testing.T) {
	try := func(add func(cmd *cobra.Command) func() any, value string) (int, string, any) {
		root := &cobra.Command{Use: "x"}
		var got any
		cmd := &cobra.Command{Use: "a"}
		read := add(cmd)
		cmd.RunE = func(*cobra.Command, []string) error { got = read(); return nil }
		root.AddCommand(cmd)
		var errOut strings.Builder
		code := (&commands.App{Stderr: &errOut}).Run(root, []string{"a", "--n=" + value})
		return code, errOut.String(), got
	}
	float := func(cmd *cobra.Command) func() any {
		v := commands.Value[float64](cmd.Flags(), "n", "")
		return func() any { return *v }
	}
	whole := func(cmd *cobra.Command) func() any {
		v := commands.Value[int32](cmd.Flags(), "n", "")
		return func() any { return *v }
	}
	flags := func(cmd *cobra.Command) func() any {
		v := commands.Values[bool](cmd.Flags(), "n", "")
		return func() any { return fmt.Sprint(*v) }
	}
	for _, c := range []struct {
		add   func(cmd *cobra.Command) func() any
		value string
		want  any    // the value, or
		says  string // a part of the error
	}{
		{float, "0", 0.0, ""}, {float, "0e-400", 0.0, ""}, {float, "-0.5", -0.5, ""}, {float, "1e-300", 1e-300, ""},
		{float, "1e-400", nil, "too small"}, {float, "-0.001e-400", nil, "too small"}, {float, "1e400", nil, "too large"},
		{float, ".5", nil, "0.5"}, {float, "5.", nil, "0.5"}, {float, "+5", nil, "0.5"}, {float, "x", nil, "0.5"},
		{whole, "-3", int32(-3), ""}, {whole, "1.5", nil, "whole"}, {whole, "3000000000", nil, "whole"}, {whole, "010", nil, "whole"},
		{flags, "true,false", "[true false]", ""}, {flags, "T", nil, "true or false"}, {flags, "1", nil, "true or false"},
	} {
		code, says, got := try(c.add, c.value)
		if c.want != nil && (code != 0 || got != c.want) || c.want == nil && (code != 2 || !strings.Contains(says, c.says)) {
			t.Errorf("%s: exit %d, %v, %s", c.value, code, got, says)
		}
	}
}

// TestAnswers: what is wrong with an answer is said as it is,
// and the address never shows what it carries.
func TestAnswers(t *testing.T) {
	ask := func(url string) commands.Error {
		app := &commands.App{Client: func(*cobra.Command) (*graphqlclient.Client, error) { return graphqlclient.NewClient(url), nil }}
		_, err := app.Send(&cobra.Command{}, commands.Request{Document: "{ ping }", Answer: "ping"})
		var e *commands.Error
		if b, _ := json.Marshal(err); err == nil || json.Unmarshal(b, &e) != nil {
			t.Fatalf("%v", err)
		}
		return *e
	}
	for _, c := range []struct{ body, says, not string }{
		{`{"errors":"boom"}`, "no GraphQL", "not JSON"},
		{`{"errors":{"message":"m"}}`, "no GraphQL", "not JSON"},
		{`[1]`, "no GraphQL", "not JSON"},
		{`{}`, "neither data nor errors", "end of JSON"},
		{`{"data":null}`, "neither data nor errors", "end of JSON"},
		{`<html>`, "not JSON", ""},
		{`{"data":{"ping"`, "not JSON", ""},
		{`{"data":{}}`, "ping", ""},
		{`{"data":[1]}`, "another shape", ""},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(c.body)) }))
		if e := ask(srv.URL); e.Code != commands.CodeError || !strings.Contains(e.Message, c.says) || c.not != "" && strings.Contains(e.Message, c.not) {
			t.Errorf("%s: %+v", c.body, e)
		}
		srv.Close()
	}
	full := url.URL{Scheme: "http", User: url.UserPassword("user", "SECRET"), Host: "127.0.0.1:1", Path: "/SECRET", RawQuery: "token=SECRET", Fragment: "SECRET"}
	broken := full
	broken.Host = "h\x7f"
	for _, url := range []string{full.String(), "http://127.0.0.1:1/?a=SECRET", "ftp://SECRET@h/SECRET", broken.String(), "://SECRET"} {
		if e := ask(url); e.Code != commands.CodeUnavailable || strings.Contains(e.Message, "SECRET") {
			t.Errorf("%s: %+v", url, e)
		}
	}
	for _, status := range []int{301, 302, 303, 307, 308} {
		got := ""
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/new" {
				http.Redirect(w, r, "/new", status)
				return
			}
			got = r.Method
			_, _ = w.Write([]byte(`{"data":{"pong":1}}`))
		}))
		e := ask(srv.URL)
		if lost := status < 307; lost != strings.Contains(e.Message, "redirect") || !lost && got != "POST" {
			t.Errorf("%d: %s %+v", status, got, e)
		}
		srv.Close()
	}
}

// TestEnumCase: a value that fits two in other cases is refused.
func TestEnumCase(t *testing.T) {
	for given, want := range map[string]string{"ab": "ab", "AB": "AB", "aB": "", "c": "C", "d": ""} {
		if got, err := commands.Enum("kind", given, "ab", "AB", "C"); got != want || (err != nil) != (want == "") {
			t.Errorf("%s: %q %v", given, got, err)
		}
	}
}

// TestTextAtAnyDepth: other bytes than UTF-8 are refused wherever they stand,
// and what is text passes.
func TestTextAtAnyDepth(t *testing.T) {
	app := &commands.App{Client: func(*cobra.Command) (*graphqlclient.Client, error) { return nil, commands.Exit(9, "asked", "asked") }}
	const bad = "\xe4"
	for i, v := range []any{bad, []string{"a", bad}, map[string]any{"a": []any{1, bad}}, map[string]any{bad: 1}, json.RawMessage(`{"a":"` + bad + `"}`), map[string]any{"a": json.RawMessage(`"` + bad + `"`)}} {
		if err := app.Query(&cobra.Command{}, "", map[string]any{"v": v}, nil); err == nil || !strings.Contains(err.Error(), "UTF-8") {
			t.Errorf("%d: %v", i, err)
		}
	}
	for i, v := range []any{"\ufffd\u00e4%s", 1, 1.5, true, nil, []int{1}, json.RawMessage(`"\\ufffd"`), map[string]any{"a": nil}} {
		if err := app.Query(&cobra.Command{}, "", map[string]any{"v": v}, nil); err == nil || err.Error() != "asked" {
			t.Errorf("text %d: %v", i, err)
		}
	}
}

// TestDigits: a number is sent as typed, or refused.
func TestDigits(t *testing.T) {
	for text, ok := range map[string]bool{"0.1": true, "1.10": true, "1e3": true, "123456789.125": true, "9007199254740992": true, "1.7976931348623157e308": true, "0e999999999": true, "-0.3": true,
		"9007199254740993": false, "12345678901234567890": false, "0.1000000000000000055": false, "3.14159265358979323846": false} {
		code, _, errOut := program(func(cmd *cobra.Command) { commands.Value[float64](cmd.Flags(), "n", "") }, func(*commands.App, *cobra.Command) error { return nil }, "g", "a", "--n="+text)
		if (code == 0) != ok || !ok && code != 2 {
			t.Errorf("%s: exit %d %s", text, code, errOut)
		}
	}
	code, _, _ := program(func(cmd *cobra.Command) { commands.Value[float32](cmd.Flags(), "n", "") }, func(*commands.App, *cobra.Command) error { return nil }, "g", "a", "--n=16777217")
	if code != 2 {
		t.Errorf("float32: exit %d", code)
	}
}

// TestJSONErrors: the error of a JSON flag says where, and never
// what.
func TestJSONErrors(t *testing.T) {
	bom := filepath.Join(t.TempDir(), "bom.json")
	if err := os.WriteFile(bom, []byte("\ufeff{\"a\":1}"), 0o600); err != nil {
		t.Fatal(err)
	}
	app := &commands.App{}
	for _, value := range []string{`@{"p":"SECRET"}`, `@SECRET`, "@SECRET\n", `@["SECRET"]`, `{"p":"SECRET"`, `{"p":SECRET}`, `SECRET`} {
		if _, err := app.ReadJSON("in-json", value); err == nil || strings.Contains(err.Error(), "SECRET") || !strings.Contains(err.Error(), "--in-json") {
			t.Errorf("%s: %v", value, err)
		}
	}
	if _, err := app.ReadJSON("in-json", `{"a": 1, b}`); err == nil || !strings.Contains(err.Error(), "character 10") {
		t.Errorf("%v", err)
	}
	if got, err := app.ReadJSON("in-json", "@"+bom); err != nil || string(got) != `{"a":1}` {
		t.Errorf("a byte order mark: %q %v", got, err)
	}
}

// TestEmptyInList: an empty value is never dropped.
func TestEmptyInList(t *testing.T) {
	for line, want := range map[string]string{`--n=a --n= --n=b`: "", `--n=`: "", `--n=a,,b`: `["a","","b"]`, `--n=""`: `[""]`, `--n=a --n="" --n=b`: `["a","","b"]`} {
		var v *[]string
		got := ""
		code, _, errOut := program(func(cmd *cobra.Command) { v = commands.Values[string](cmd.Flags(), "n", "") }, func(*commands.App, *cobra.Command) error {
			b, _ := json.Marshal(*v)
			got = string(b)
			return nil
		}, append([]string{"g", "a"}, strings.Fields(line)...)...)
		if got != want || (code == 2) != (want == "") {
			t.Errorf("%s: exit %d %s %s", line, code, got, errOut)
		}
	}
}

// TestAddress: an address that is empty is called that.
func TestAddress(t *testing.T) {
	for _, url := range []string{"", " ", "host/graphql", "http://"} {
		app := &commands.App{Client: func(*cobra.Command) (*graphqlclient.Client, error) { return graphqlclient.NewClient(url), nil }}
		if _, err := app.Send(&cobra.Command{}, commands.Request{Document: "{ a }", Answer: "a"}); err == nil || len(err.Error()) > 160 || strings.Count(err.Error(), "the address") > 1 {
			t.Errorf("%q: %v", url, err)
		}
	}
}

// TestWrongWords: a wrong word is exit 2 and called that, with
// flags beside it, --help too, at every level.
func TestWrongWords(t *testing.T) {
	for _, line := range []string{"nope", "nope --n 5", "g nope", "g nope --n 5", "g nope --help", "g --help nope", "nope --help", "own nope", "own nope --help", "own deep nope --x", "g a nope", "completion nope --help"} {
		var errOut, out strings.Builder
		root := &cobra.Command{Use: "x"}
		commands.Add(root, "g a", &cobra.Command{Use: "a", Args: cobra.NoArgs, RunE: func(*cobra.Command, []string) error { return nil }})
		own := &cobra.Command{Use: "own", Run: func(*cobra.Command, []string) {}}
		deep := &cobra.Command{Use: "deep"}
		deep.AddCommand(&cobra.Command{Use: "b", Run: func(*cobra.Command, []string) {}})
		own.AddCommand(deep)
		root.AddCommand(own)
		if code := (&commands.App{Stdout: &out, Stderr: &errOut}).Run(root, strings.Fields(line)); code != 2 || !strings.Contains(errOut.String(), "no such command") || strings.Contains(errOut.String(), "nope") {
			t.Errorf("%s: exit %d %s", line, code, errOut.String())
		}
	}
	for _, args := range [][]string{{""}, {"-"}, {"g", ""}, {"g", "-"}} {
		root := &cobra.Command{Use: "x"}
		commands.Add(root, "g a", &cobra.Command{Use: "a", RunE: func(*cobra.Command, []string) error { return nil }})
		if code := (&commands.App{Stdout: &strings.Builder{}, Stderr: &strings.Builder{}}).Run(root, args); code != 2 {
			t.Errorf("%q: exit %d", args, code)
		}
	}
	for _, line := range []string{"", "--help", "g", "g --help", "g a", "g a --help", "help", "help g", "help g a", "own"} {
		root := &cobra.Command{Use: "x"}
		commands.Add(root, "g a", &cobra.Command{Use: "a", RunE: func(*cobra.Command, []string) error { return nil }})
		own := &cobra.Command{Use: "own", Run: func(*cobra.Command, []string) {}}
		own.AddCommand(&cobra.Command{Use: "b", Run: func(*cobra.Command, []string) {}})
		root.AddCommand(own)
		if code := (&commands.App{Stdout: &strings.Builder{}, Stderr: &strings.Builder{}}).Run(root, strings.Fields(line)); code != 0 {
			t.Errorf("%q: exit %d", line, code)
		}
	}
}

// TestWording: messages as meant.
func TestWording(t *testing.T) {
	usage := commands.Usage // by a variable, since vet warns of the first line
	if err := usage("100% of it"); err.Error() != "100% of it" {
		t.Error(err)
	}
	if err := commands.Usage("%d of %s", 1, "x"); err.Error() != "1 of x" {
		t.Error(err)
	}
	if _, _, errOut := program(func(cmd *cobra.Command) { cmd.Flags().Bool("b", false, "") }, func(*commands.App, *cobra.Command) error { return nil }, "g", "a", "--b=maybe"); !strings.Contains(errOut, "--b: write true or false") {
		t.Error(errOut)
	}
	_, _, errOut := program(nothing, func(app *commands.App, cmd *cobra.Command) error {
		_, err := app.Send(cmd, commands.Request{Document: "{ a }", Variables: map[string]any{"f": func() {}}})
		return err
	}, "g", "a")
	if !strings.Contains(errOut, `"code":"error"`) {
		t.Error(errOut)
	}
}

// TestPagedArgument: a value that is no object is refused.
func TestPagedArgument(t *testing.T) {
	for _, all := range []bool{false, true} {
		for _, v := range []any{"text", 7, []string{"a"}, json.RawMessage(`[1]`)} {
			err := pagingrun.Check(commands.Request{Variables: map[string]any{"list": v}}, all, "list", "list-json", false)
			if err == nil || !strings.HasPrefix(err.Error(), "--list-json must be") {
				t.Errorf("%v: %v", v, err)
			}
		}
	}
}

// TestAddressSecrets: no part of a password shows, whatever is in it.
func TestAddressSecrets(t *testing.T) {
	for _, password := range []string{"SECRET/x", "SECRET#x", "SECRET?x", "7071/x", "SECRET%zz", "SECRET x", "SECRET\\x", "SEC@RET", "SECRET:x", "[SECRET"} {
		for _, host := range []string{"127.0.0.1:1", "nowhere.invalid"} {
			app := &commands.App{Client: func(*cobra.Command) (*graphqlclient.Client, error) {
				return graphqlclient.NewClient("http://ann" + ":" + password + "@" + host + "/graphql"), nil
			}}
			_, err := app.Send(&cobra.Command{}, commands.Request{Document: "{ a }", Answer: "a"})
			var e *commands.Error
			if !errors.As(err, &e) || strings.Contains(e.Message, "SEC") || strings.Contains(e.Message, "RET") || strings.Contains(e.Message, "7071") {
				t.Errorf("%s: %v", password, err)
			}
		}
	}
}

// TestNoValueInErrors: of every kind of flag a program can have.
func TestNoValueInErrors(t *testing.T) {
	kinds := map[string]func(cmd *cobra.Command){
		"string to string": func(c *cobra.Command) { c.Flags().StringToString("n", nil, "") }, "string to int": func(c *cobra.Command) { c.Flags().StringToInt("n", nil, "") },
		"ints": func(c *cobra.Command) { c.Flags().IntSlice("n", nil, "") }, "bools": func(c *cobra.Command) { c.Flags().BoolSlice("n", nil, "") }, "duration": func(c *cobra.Command) { c.Flags().Duration("n", 0, "") },
		"durations": func(c *cobra.Command) { c.Flags().DurationSlice("n", nil, "") }, "ip": func(c *cobra.Command) { c.Flags().IP("n", net.IP{}, "") }, "net": func(c *cobra.Command) { c.Flags().IPNet("n", net.IPNet{}, "") },
		"hex": func(c *cobra.Command) { c.Flags().BytesHex("n", nil, "") }, "base64": func(c *cobra.Command) { c.Flags().BytesBase64("n", nil, "") }, "count": func(c *cobra.Command) { c.Flags().Count("n", "") },
		"float": func(c *cobra.Command) { c.Flags().Float64("n", 0, "") }, "time": func(c *cobra.Command) { c.Flags().Time("n", time.Time{}, []string{time.RFC3339}, "") }, "strings": func(c *cobra.Command) { c.Flags().StringSlice("n", nil, "") },
		"ours": func(c *cobra.Command) { commands.Value[int](c.Flags(), "n", "") }, "ours, a list": func(c *cobra.Command) { commands.Values[float64](c.Flags(), "n", "") }, "ours, yes or no": func(c *cobra.Command) { commands.Value[bool](c.Flags(), "n", "") },
	}
	for kind, add := range kinds {
		for _, value := range []string{"TOPSECRET", "1,TOPSECRET", "a b=TOPSECRET\"", "Bearer TOPSECRET"} {
			code, _, errOut := program(add, func(*commands.App, *cobra.Command) error { return nil }, "g", "a", "--n="+value)
			if strings.Contains(errOut, "SECRET") || code == 2 && !strings.Contains(errOut, "--n") {
				t.Errorf("%s: exit %d %s", kind, code, errOut)
			}
		}
	}
}

// TestExitCodeOf: the map holds for every code of the library but
// declined, and an exit code given in the program's Go wins.
func TestExitCodeOf(t *testing.T) {
	for _, code := range []string{"interrupted", commands.CodeError, commands.CodeUnavailable, commands.CodeUsage, commands.CodeConfirm, "own"} {
		run := func(exits map[string]int, exit int) int {
			root := &cobra.Command{Use: "x", RunE: func(*cobra.Command, []string) error { return commands.Exit(exit, code, "m") }}
			return (&commands.App{Stderr: &strings.Builder{}, ExitCodes: exits}).Run(root, []string{})
		}
		if got := run(map[string]int{code: 7}, 0); got != 7 {
			t.Errorf("%s: %d", code, got)
		}
		if got := run(map[string]int{code: 7}, 4); got != 4 {
			t.Errorf("%s with an exit code of its own: %d", code, got)
		}
	}
	root := &cobra.Command{Use: "x", RunE: func(*cobra.Command, []string) error { return commands.Exit(0, "interrupted", "m") }}
	if got := (&commands.App{Stderr: &strings.Builder{}}).Run(root, []string{}); got != 130 {
		t.Errorf("interrupted: %d", got)
	}
}

// TestRedirects: the redirect is what the error names, whatever is at
// the new address.
func TestRedirects(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/down":
			http.Redirect(w, r, "http://127.0.0.1:1/login?token=SECRET", http.StatusFound)
		case "/self":
			http.Redirect(w, r, "/self", http.StatusSeeOther)
		case "/chain":
			http.Redirect(w, r, "/first", http.StatusMovedPermanently)
		case "/first":
			http.Redirect(w, r, "/second", http.StatusFound)
		case "/kept":
			http.Redirect(w, r, "/down", http.StatusTemporaryRedirect)
		case "/loop":
			http.Redirect(w, r, "/loop", http.StatusPermanentRedirect)
		}
	}))
	defer srv.Close()
	for path, want := range map[string]string{"/down": "127.0.0.1:1/login", "/self": "/self", "/chain": "/first", "/kept": "127.0.0.1:1/login"} {
		for _, client := range []*http.Client{nil, {Timeout: time.Second}} {
			app := &commands.App{Client: func(*cobra.Command) (*graphqlclient.Client, error) {
				if client != nil {
					return graphqlclient.NewClient(srv.URL+path, graphqlclient.WithHTTPClient(client)), nil
				}
				return graphqlclient.NewClient(srv.URL + path), nil
			}}
			if _, err := app.Send(&cobra.Command{}, commands.Request{Document: "{ a }", Answer: "a"}); err == nil || !strings.Contains(err.Error(), "redirect") || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "SECRET") {
				t.Errorf("%s: %v", path, err)
			}
		}
	}
	app := &commands.App{Client: func(*cobra.Command) (*graphqlclient.Client, error) {
		return graphqlclient.NewClient(srv.URL + "/loop"), nil
	}}
	if _, err := app.Send(&cobra.Command{}, commands.Request{Document: "{ a }", Answer: "a"}); err == nil || !strings.Contains(err.Error(), "redirect") {
		t.Errorf("/loop: %v", err)
	}
}

// TestFlagBeforeWord: a flag before the command is not a wrong word.
func TestFlagBeforeWord(t *testing.T) {
	for line, want := range map[string]string{
		"--help g a": "", "g --help a": "", "-h g a": "", "g --n 5 a": "", "g -n 5 a": "",
		"g --dry-run a": "--dry-run", "g --nope": "--nope", "g --nope a": "--nope", "g nope --help": "x g has no such command", "g deep nope --help": "x g deep has no such command", "nope --help": "no such command",
	} {
		root := &cobra.Command{Use: "x"}
		a := &cobra.Command{Use: "a", RunE: func(*cobra.Command, []string) error { return nil }}
		a.Flags().IntP("n", "n", 0, "")
		commands.Add(root, "g a", a)
		commands.Add(root, "g deep b", &cobra.Command{Use: "b", RunE: a.RunE})
		var out, errOut strings.Builder
		code := (&commands.App{Stdout: &out, Stderr: &errOut}).Run(root, strings.Fields(line))
		if (code == 0) != (want == "") || !strings.Contains(errOut.String(), want) {
			t.Errorf("%s: exit %d %s", line, code, errOut.String())
		}
	}
}

// TestMessages: messages and output as meant.
func TestMessages(t *testing.T) {
	app := &commands.App{}
	empty, latin := filepath.Join(t.TempDir(), "empty.json"), filepath.Join(t.TempDir(), "latin.json")
	if err := errors.Join(os.WriteFile(empty, nil, 0o600), os.WriteFile(latin, []byte("{\"a\":\"\xe4\"}"), 0o600)); err != nil {
		t.Fatal(err)
	}
	for value, want := range map[string]string{"@" + empty: "--data-json is empty", "": "--data-json is empty", " ": "--data-json is empty", "@" + latin: "--data-json is not UTF-8"} {
		if _, err := app.ReadJSON("data-json", value); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", value, err)
		}
	}
	files, err := renderSDL(t, portSDL, allExtensions, edit(func(g *cligen.Graph) { g.Op("sink").Arg("key").Annotate(secret.Stdin()) }))
	if err != nil || !strings.Contains(string(files["mutation_sink_gen.go"]), `"(read from stdin`) {
		t.Errorf("%v %s", err, files["mutation_sink_gen.go"])
	}
	ran := false
	(&commands.App{Stdout: &strings.Builder{}, Stderr: &strings.Builder{}}).Run(&cobra.Command{Use: "x", Args: cobra.NoArgs, RunE: func(*cobra.Command, []string) error { ran = true; return nil }}, nil)
	if !ran {
		t.Error("Run(root, nil) read the arguments of the test")
	}
	code, _, errOut := program(func(cmd *cobra.Command) { cmd.Args = cobra.NoArgs; cmd.Flags().Bool("force", false, "") }, func(*commands.App, *cobra.Command) error { return nil }, "g", "a", "--force", "false")
	if code != 2 || !strings.Contains(errOut, "=false") {
		t.Errorf("exit %d %s", code, errOut)
	}
}

// TestSpaceBesideNumber: JSON allows a space beside a number, so every kind of
// number does, alone and in a list.
func TestSpaceBesideNumber(t *testing.T) {
	for _, line := range []string{"1.5, 2.5", " 1.5,2.5 ", "1.5,\t2.5"} {
		var list *[]float64
		var small *[]float32
		code, _, errOut := program(func(cmd *cobra.Command) {
			list, small = commands.Values[float64](cmd.Flags(), "n", ""), commands.Values[float32](cmd.Flags(), "m", "")
		}, func(*commands.App, *cobra.Command) error { return nil }, "g", "a", "--n="+line, "--m="+line)
		if want := "[1.5 2.5]"; code != 0 || fmt.Sprint(*list) != want || fmt.Sprint(*small) != want {
			t.Errorf("%q: exit %d %v %v %s", line, code, *list, *small, errOut)
		}
	}
	for _, one := range []string{" 5", "5 ", "\t5", "5\n"} {
		var v *float64
		if code, _, errOut := program(func(cmd *cobra.Command) { v = commands.Value[float64](cmd.Flags(), "n", "") }, func(*commands.App, *cobra.Command) error { return nil }, "g", "a", "--n="+one); code != 0 || *v != 5 {
			t.Errorf("%q: exit %d %v %s", one, code, *v, errOut)
		}
	}
}

// TestServerRepeatsSecret: a server that quotes a hidden variable in its error
// does not put it on the screen, however it writes it.
func TestServerRepeatsSecret(t *testing.T) {
	for _, key := range []string{"hunter2", `hun"ter\2`, "hunter<2>\nline", ""} {
		plain, _ := json.Marshal(key)
		loose, _ := commands.JSON(key)
		for _, quoted := range []string{key, string(plain), string(loose), fmt.Sprintf("%q", key)} {
			body, _ := json.Marshal(map[string]any{"errors": []any{map[string]any{"message": "$key got invalid value " + quoted + "; it is too short, " + quoted}}})
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(body) }))
			app := &commands.App{Client: func(*cobra.Command) (*graphqlclient.Client, error) { return graphqlclient.NewClient(srv.URL), nil }}
			_, err := app.Send(&cobra.Command{}, commands.Request{Document: "{ a }", Answer: "a", Hidden: []string{"key", "other"}, Variables: map[string]any{"key": key, "id": "too short"}})
			srv.Close()
			if err == nil || strings.Contains(err.Error(), "hun") || !strings.Contains(err.Error(), "too short") || (key == "") == strings.Contains(err.Error(), commands.Mask) {
				t.Errorf("%s: %v", quoted, err)
			}
		}
	}
}

// TestShortSecret: a secret of a few letters is hidden where it stands alone,
// and the words of the server that have it in them stay readable.
func TestShortSecret(t *testing.T) {
	for _, c := range []struct{ key, message, want string }{
		{"v", `this key only reads this environment: "v" (v)`, `this key only reads this environment: "****" (****)`},
		{"12", "12 is no pin, 512 is", "**** is no pin, 512 is"},
		{"!a", "got !a, or x!a", "got ****, or x****"},
		{"hunt", "xhunty", "x****y"},
	} {
		body, _ := commands.JSON(map[string]any{"errors": []any{map[string]any{"message": c.message}}})
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(body) }))
		app := &commands.App{Client: func(*cobra.Command) (*graphqlclient.Client, error) { return graphqlclient.NewClient(srv.URL), nil }}
		_, err := app.Send(&cobra.Command{}, commands.Request{Document: "{ a }", Answer: "a", Hidden: []string{"key"}, Variables: map[string]any{"key": c.key}})
		srv.Close()
		if err == nil || err.Error() != c.want {
			t.Errorf("%s: %v", c.key, err)
		}
	}
}

// TestSentWithoutAnswer: a request that left is never called one that did not
// reach the server: a mutation may have been carried out.
func TestSentWithoutAnswer(t *testing.T) {
	var got atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		got.Add(1)
		if r.URL.Path == "/slow" {
			time.Sleep(300 * time.Millisecond)
		}
		c, _, _ := w.(http.Hijacker).Hijack()
		_ = c.Close()
	}))
	defer srv.Close()
	for _, c := range []struct {
		url  string
		sent bool
	}{{srv.URL + "/close", true}, {srv.URL + "/slow", true}, {"http://127.0.0.1:1", false}, {"http://nowhere.invalid", false}} {
		got.Store(0)
		app := &commands.App{Client: func(*cobra.Command) (*graphqlclient.Client, error) {
			return graphqlclient.NewClient(c.url, graphqlclient.WithHTTPClient(&http.Client{Timeout: 100 * time.Millisecond})), nil
		}}
		_, err := app.Send(&cobra.Command{}, commands.Request{Document: "{ a }", Answer: "a"})
		var e *commands.Error
		if !errors.As(err, &e) || e.Code != commands.CodeUnavailable || (got.Load() > 0) != c.sent || strings.Contains(e.Message, "was not reached") == c.sent || strings.Contains(e.Message, "may have been carried out") != c.sent {
			t.Errorf("%s: %d sent, %v", c.url, got.Load(), err)
		}
	}
}

// TestNoGoTypes: an error about an answer says nothing of Go's own types.
func TestNoGoTypes(t *testing.T) {
	for _, body := range []string{`[]`, `7`, `{"data":[]}`, `{"data":7}`, `{"errors":["x"]}`, `{"errors":{}}`, `{"data":{"a":"text"}}`} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, body) }))
		app := &commands.App{Client: func(*cobra.Command) (*graphqlclient.Client, error) { return graphqlclient.NewClient(srv.URL), nil }}
		var out struct{ A struct{ B int } }
		err := app.Query(&cobra.Command{}, "{ a }", nil, &out)
		srv.Close()
		if err == nil || strings.Contains(err.Error(), "Go ") || strings.Contains(err.Error(), "json") || strings.Contains(err.Error(), "interface") {
			t.Errorf("%s: %v", body, err)
		}
	}
}

// TestShortFlagTwice: a short flag of the root's and one of a command's end
// the program when it starts, and both are named.
func TestShortFlagTwice(t *testing.T) {
	for _, short := range []string{"o", "y"} {
		func() {
			defer func() {
				if r := fmt.Sprint(recover()); !strings.Contains(r, "--org") || !strings.Contains(r, "-"+short) || !strings.Contains(r, "--mine") || !strings.Contains(r, "boats sink") {
					t.Errorf("-%s: %s", short, r)
				}
			}()
			root, cmd := &cobra.Command{Use: "x"}, &cobra.Command{Use: "sink"}
			root.PersistentFlags().StringP("org", short, "", "")
			cmd.Flags().BoolP("mine", short, false, "")
			commands.Add(root, "boats sink", cmd)
		}()
	}
}

// TestJSONCharacter: characters count from 1.
func TestJSONCharacter(t *testing.T) {
	if _, err := (&commands.App{}).ReadJSON("in-json", "-"); err == nil || !strings.Contains(err.Error(), "character 1 of 1") {
		t.Error(err)
	}
}

// TestAskedUnseen: a question and a hidden prompt are written to stderr; when
// that goes to a file nobody sees them, so nobody is asked.
func TestAskedUnseen(t *testing.T) {
	var errOut strings.Builder
	in := strings.NewReader("y\n")
	app := &commands.App{Stdin: in, Stderr: &errOut, IsTerminal: func(stream any) bool { return stream == any(in) }}
	var e *commands.Error
	if err := confirmrun.Ask(app, &cobra.Command{Use: "x"}, "Sink it?", nil); !errors.As(err, &e) || e.Code != commands.CodeConfirm {
		t.Error(err)
	}
	for _, given := range []bool{true, false} {
		if _, err := secretrun.Read(app, "key", given); !errors.As(err, &e) || e.Code != commands.CodeUsage || !strings.Contains(e.Message, "stderr") || !strings.Contains(e.Message, "pipe") {
			t.Error(err)
		}
	}
	if errOut.Len() > 0 || in.Len() != 2 {
		t.Errorf("asked: %q", errOut.String())
	}
}

// TestQuestionValues: the question shows a value as it is sent.
func TestQuestionValues(t *testing.T) {
	for _, c := range []struct {
		v    any
		want string
	}{
		{"p1", "p1"}, {"two words", "two words"}, {"", `""`}, {" ", `" "`}, {"p1 ", `"p1 "`}, {7, "7"}, {true, "true"}, {nil, "null"},
		{[]string{"b1 b2"}, `["b1 b2"]`}, {[]string{"b1", "b2"}, `["b1","b2"]`}, {[]string{""}, `[""]`}, {[]int{1, 2}, "[1,2]"},
		{json.RawMessage("{\"limit\": 1}\n"), `{"limit":1}`}, {json.RawMessage("[\"a\u202eb\"]"), `["a\u202eb"]`}, {map[string]any{"a": "<\r>"}, `{"a":"<\r>"}`},
	} {
		if got := confirmrun.Fill("{v}", map[string]any{"v": c.v}); got != c.want {
			t.Errorf("%#v: %s, want %s", c.v, got, c.want)
		}
	}
}

// TestTableWidth: columns line up on the screen: a wide letter takes two
// places, an accent of its own none.
func TestTableWidth(t *testing.T) {
	var out strings.Builder
	rows := `[{"a":"한글","b":"1"},{"a":"abcd","b":"2"},{"a":"e\u0301e\u0301","b":"3"},{"a":"\ud83d\udc68\u200d\ud83d\udcbb","b":"4"},{"a":null,"b":"5"}]`
	if err := tablerun.Print(&commands.App{Stdout: &out}, "table", []byte(rows), "", "A=a", "B=b"); err != nil {
		t.Fatal(err)
	}
	if want := "A     B\n한글  1\nabcd  2\néé    3\n👨‍💻    4\n      5\n"; out.String() != want {
		t.Errorf("%s\nwant\n%s", out.String(), want)
	}
}

// said is what the program shows of a server's error that has this message,
// after a request with these hidden variables.
func said(t *testing.T, message string, secrets ...string) string {
	t.Helper()
	body, _ := commands.JSON(map[string]any{"errors": []any{map[string]any{"message": message}}})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(body) }))
	defer srv.Close()
	r := commands.Request{Document: "{ a }", Answer: "a", Variables: map[string]any{}}
	for i, secret := range secrets {
		name := fmt.Sprint("key", i)
		r.Variables[name], r.Hidden = secret, append(r.Hidden, name)
	}
	_, err := (&commands.App{Client: func(*cobra.Command) (*graphqlclient.Client, error) { return graphqlclient.NewClient(srv.URL), nil }}).Send(&cobra.Command{}, r)
	if err == nil {
		t.Fatal("no error")
	}
	return err.Error()
}

// TestSecretsOverlap: secrets that have a part in common are hidden whole, in
// whatever order they were read.
func TestSecretsOverlap(t *testing.T) {
	for _, c := range []struct{ a, b, message, want string }{
		{"winter", "winter2024", `"winter" is too close to "winter2024"`, `"****" is too close to "****"`},
		{"2024", "winter2024", "winter2024, 2024", "****, ****"},
		{"wxabcd", "abcdyz", "got wxabcdyz.", "got ****."},
		{"aaaa", "aaaa", "got aaaaaa.", "got ****."},
		{"ab", "abcdef", "ab abcdef absent", "**** **** absent"},
		{"same", "", "the same", "the ****"},
	} {
		if got := said(t, c.message, c.a, c.b); got != c.want {
			t.Errorf("%s %s: %s", c.a, c.b, got)
		}
		if got := said(t, c.message, c.b, c.a); got != c.want {
			t.Errorf("%s %s: %s", c.b, c.a, got)
		}
	}
}

// TestSecretSpellings: a secret is hidden as any language, page or address
// writes it.
func TestSecretSpellings(t *testing.T) {
	for _, c := range []struct {
		secret string
		quoted []string
	}{
		{"ab/cd/ef99", []string{`ab\/cd\/ef99`, `ab\\/cd\\/ef99`, "ab%2Fcd%2fef99", `ab\u002fcd\u002Fef99`, "ab&#47;cd&#x2F;ef99"}},
		{"Z\u00fcrich-2026", []string{`Z\u00fcrich-2026`, `Z\u00FCrich-2026`, `Z\xfcrich-2026`, `Z\u{fc}rich-2026`, "Z%C3%BCrich-2026", "Z&#252;rich-2026", "Z\\\\u00fcrich-2026"}},
		{"a<b>c&d-99", []string{`a\u003Cb\u003Ec\u0026d-99`, `a\u003cb\u003ec\u0026d-99`, "a&lt;b&gt;c&amp;d-99"}},
		{"o'neil \"x\"", []string{`o\'neil \"x\"`, "o&apos;neil &quot;x&quot;", "o&#39;neil+%22x%22", "o%27neil%20%22x%22"}},
		{"pw\U0001f600end", []string{`pw\ud83d\ude00end`, `pw\uD83D\uDE00end`, `pw\U0001f600end`, `pw\\ud83d\\ude00end`}},
		{"one\ntwo\tthree", []string{`one\ntwo\tthree`, "one\r\ntwo\tthree", `one\r\ntwo\tthree`, `one\\ntwo\\tthree`, "one%0Atwo%09three"}},
		{`c:\new\\x`, []string{`c:\\new\\\\x`, `c:\u005cnew\u005c\u005cx`}},
		{"it'sok99", []string{"it&#039;sok99", "it&#x0027;sok99", `it\047sok99`, "it''sok99", `it'\''sok99`, `it\x27sok99`, "it&amp;#039;sok99"}},
		{"K\u00e4se\u20ac99", []string{"K&auml;se&euro;99", `K\xc3\xa4se\xe2\x82\xac99`, `K\303\244se\342\202\25499`, "K%u00E4se%u20AC99", `K\x{e4}se\x{20ac}99`, "K%25C3%25A4se%25E2%2582%25AC99", "K%26auml%3Bse%26euro%3B99"}},
		{"a#b+c=d~e-f", []string{"a&num;b&plus;c&equals;d&#126;e-f", "a%23b%2Bc%3Dd%7Ee%2Df", "%61%23b%2Bc%3Dd%7Ee-f"}},
		{"esc\x1bape\x07 it", []string{`esc\eape\a it`, `esc\033ape\007 it`, `esc\u001bape\u0007 it`}},
		{`50%41 "x" &amp; a\tb`, []string{`50%41 \"x\" &amp; a\\tb`, "50%2541 &quot;x&quot; &amp;amp; a\\tb"}},
		{"no\u00a0break", []string{"no&nbsp;break", `no\xa0break`}},
		{" padded word ", []string{"padded word", " padded word "}},
	} {
		for _, q := range append(c.quoted, c.secret, fmt.Sprintf("%q", c.secret)) {
			got := said(t, "got ["+q+"] twice ["+q+"]", c.secret)
			if left := strings.ReplaceAll(got, commands.Mask, ""); strings.Count(got, commands.Mask) != 2 || len(strings.NewReplacer(" ", "", `"`, "", `\`, "").Replace(left)) != len("got[]twice[]") {
				t.Errorf("%q: %s", q, got)
			}
		}
	}
	if got := said(t, "a text of spaces is no pin", "   "); got != "a text of spaces is no pin" {
		t.Error(got)
	}
	var key strings.Builder // as long as a big private key
	for i := range uint32(2000) {
		fmt.Fprintf(&key, "%08x/", i*2654435761)
	}
	for _, long := range []string{key.String(), strings.Repeat("0123456789abcdef/", 100)} {
		if got := said(t, strings.Repeat("some words ", 5000)+strings.ReplaceAll(long, "/", `\/`)+" end", long); got != strings.Repeat("some words ", 5000)+commands.Mask+" end" {
			t.Errorf("a long one: %d bytes left", len(got))
		}
	}
}

// TestHalfAnswer: what the error says of the request is true wherever the
// connection ends, and it names the host.
func TestHalfAnswer(t *testing.T) {
	for _, c := range []struct {
		name, answer string
		read         int // bytes, before the answer
		slow         bool
		says         string
	}{
		{"cut", "HTTP/1.1 200 OK\r\nContent-Length: 500\r\n\r\n{\"da", 1 << 20, false, "may have been carried out"},
		{"cut 502", "HTTP/1.1 502 Bad\r\nContent-Length: 500\r\n\r\n<ht", 1 << 20, false, "may have been carried out"},
		{"chunk", "HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\n5\r\n{\"d", 1 << 20, false, "may have been carried out"},
		{"slow body", "HTTP/1.1 200 OK\r\nContent-Length: 500\r\n\r\n{\"da", 1 << 20, true, "may have been carried out"},
		{"slow", "", 1 << 20, true, "may have been carried out"},
		{"no HTTP", "SSH-2.0 this is no web server\r\n", 1 << 20, false, "not HTTP, or was cut off"},
		{"cut in a header", "HTTP/1.1 200 OK\r\nContent-Le", 1 << 20, false, "or was cut off"},
		{"part of the request", "", 4096, false, "before it had the whole request"},
	} {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		go func() {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			defer func() { _ = conn.Close() }()
			b := make([]byte, 4096)
			for n := 0; n < c.read; {
				_ = conn.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
				m, err := conn.Read(b)
				if n += m; err != nil {
					break
				}
			}
			_, _ = io.WriteString(conn, c.answer)
			if c.slow {
				time.Sleep(500 * time.Millisecond)
			}
		}()
		note := "x"
		if c.read == 4096 {
			note = strings.Repeat("x", 20<<20)
		}
		app := &commands.App{Client: func(*cobra.Command) (*graphqlclient.Client, error) {
			return graphqlclient.NewClient("http://"+l.Addr().String(), graphqlclient.WithHTTPClient(&http.Client{Timeout: 400 * time.Millisecond})), nil
		}}
		_, err = app.Send(&cobra.Command{}, commands.Request{Document: "{ a }", Answer: "a", Variables: map[string]any{"note": note}})
		_ = l.Close()
		var e *commands.Error
		if !errors.As(err, &e) || e.Code != commands.CodeUnavailable || !strings.Contains(e.Message, c.says) || !strings.Contains(e.Message, l.Addr().String()) || strings.Contains(e.Message, "not reached") {
			t.Errorf("%s: %v", c.name, err)
		}
		for _, word := range []string{"context", "Client.", "net/http", "EOF", "tcp", "transport", "MIME"} {
			if err != nil && strings.Contains(err.Error(), word) {
				t.Errorf("%s: %q in %v", c.name, word, err)
			}
		}
		if c.slow && !strings.Contains(err.Error(), "timeout") {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}

// TestJSONPlace: the place of a fault counts characters as a person does, and
// in a text of several lines it names the line.
func TestJSONPlace(t *testing.T) {
	for text, want := range map[string]string{
		`{"a":"o",x}`: "character 10 of 11", `{"ä":"ö",x}`: "character 10 of 11", `{"é":"😀",x}`: "character 10 of 11", `{"a":ö}`: "character 6 of 7",
		"\ufeff[1,]": "character 4 of 4", "{\n  \"ä\": 1,\n  x\n}\n": "line 3, character 3", "{\r\n  x\r\n}": "line 2, character 3", "[1,\n": "line 2, character 1", "[x]\n": "character 2 of 4",
	} {
		file := filepath.Join(t.TempDir(), "a.json")
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		for _, value := range []string{text, "@" + file} {
			if _, err := (&commands.App{}).ReadJSON("in-json", value); err == nil || !strings.HasSuffix(err.Error(), want) {
				t.Errorf("%q: %v, want %s", text, err, want)
			}
		}
	}
}

// TestListErrors: what is wrong with a list is what the error says, for every
// kind of list; a space beside an enum is no fault.
func TestListErrors(t *testing.T) {
	for given, want := range map[string]string{"LOW, HIGH": "[LOW HIGH]", " low ,HIGH ": "[LOW HIGH]"} {
		one, _ := commands.Enums("n", strings.Split(given, ","), "LOW", "HIGH")
		if fmt.Sprint(one) != want {
			t.Errorf("%q: %v", given, one)
		}
	}
	if one, err := commands.Enum("n", " radio\t", "RADIO", "TV"); one != "RADIO" {
		t.Error(err)
	}
	lists := map[string]func(c *cobra.Command){
		"texts": func(c *cobra.Command) { commands.Values[string](c.Flags(), "n", "") }, "whole": func(c *cobra.Command) { commands.Values[int](c.Flags(), "n", "") },
		"numbers": func(c *cobra.Command) { commands.Values[float64](c.Flags(), "n", "") }, "yes": func(c *cobra.Command) { commands.Values[bool](c.Flags(), "n", "") },
	}
	for kind, add := range lists {
		for value, c := range map[string]struct{ says, not string }{
			"1,\n2": {"several lines", "quote"}, "1\n2": {"several lines", "quote"}, "1,\n2,3\n4": {"several lines", "quote"}, "\"a\"b,c": {"quote", "lines"},
			"\"a\r\nb\"": {"carriage return", "value ends in"}, "a\r": {"carriage return", "quote"}, "": {"list of texts", "for an empty text"},
		} {
			code, _, errOut := program(add, func(*commands.App, *cobra.Command) error { return nil }, "g", "a", "--n="+value)
			if code != 2 || !strings.Contains(errOut, c.says) || strings.Contains(errOut, c.not) {
				t.Errorf("%s %q: exit %d %s", kind, value, code, errOut)
			}
		}
	}
}

// TestNoGoWords: a person who knows no Go reads the help and the errors.
func TestNoGoWords(t *testing.T) {
	add := func(c *cobra.Command) {
		commands.Values[float64](c.Flags(), "floats", "")
		commands.Values[int](c.Flags(), "ints", "")
		commands.Value[int32](c.Flags(), "small", "")
		commands.Value[int](c.Flags(), "whole", "")
	}
	if _, out, _ := program(add, nil, "g", "a", "--help"); strings.Contains(out, "64") || strings.Contains(out, "Slice") {
		t.Error(out)
	}
	for flag, want := range map[string]string{"--small=3000000000": "-2147483648 to 2147483647", "--whole=1.5": "-9223372036854775808 to 9223372036854775807", "--ints=x": "whole number"} {
		if code, _, errOut := program(add, nil, "g", "a", flag); code != 2 || !strings.Contains(errOut, want) || strings.Contains(errOut, "int can") || strings.Contains(errOut, "int32 can") {
			t.Errorf("%s: exit %d %s", flag, code, errOut)
		}
	}
}

// TestRootFlagAdvice: what the panic advises can be done for an extension's
// flag too.
func TestRootFlagAdvice(t *testing.T) {
	defer func() {
		if r := fmt.Sprint(recover()); !strings.Contains(r, "the root's") || !strings.Contains(r, "--yes") {
			t.Error(r)
		}
	}()
	root, cmd := &cobra.Command{Use: "x"}, &cobra.Command{Use: "sink"}
	root.PersistentFlags().Bool("yes", false, "")
	cmd.Flags().Bool("yes", false, "")
	commands.Add(root, "boats sink", cmd)
}

// TestOddErrorFields: the server's message is shown whatever stands beside it;
// PHP writes an empty map as [].
func TestOddErrorFields(t *testing.T) {
	for body, want := range map[string]string{
		`{"errors":[{"message":"m","extensions":[]}]}`: "error m", `{"errors":[{"message":"m","extensions":"x"}]}`: "error m", `{"errors":[{"message":"m","locations":"x","path":7,"extensions":{"code":"own"}}]}`: "own m",
		`{"errors":[{"message":"m","extensions":{"code":"own"}}],"extensions":[]}`: "own m", `{"data":{"b":1},"extensions":[]}`: "error the server's answer has no a",
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, body) }))
		app := &commands.App{Client: func(*cobra.Command) (*graphqlclient.Client, error) { return graphqlclient.NewClient(srv.URL), nil }}
		_, err := app.Send(&cobra.Command{}, commands.Request{Document: "{ a }", Answer: "a"})
		srv.Close()
		var e *commands.Error
		if !errors.As(err, &e) || e.Code+" "+e.Message != want {
			t.Errorf("%s: %+v", body, err)
		}
	}
}

// TestHideIsFast: text made to be slow is not: the client's timeout does not
// end the work after the answer.
func TestHideIsFast(t *testing.T) {
	done := make(chan bool)
	go func() {
		defer close(done)
		if got := said(t, strings.Repeat(`\`, 200_000), `a\b`); len(got) != 200_000 {
			t.Error(len(got))
		}
		for secret, message := range map[string]string{strings.Repeat(`\`, 100): strings.Repeat(`\`, 4000), strings.Repeat("a", 20_000): strings.Repeat("a", 100_000)} {
			if got := said(t, message, secret); got != commands.Mask {
				t.Errorf("%d left", len(got))
			}
		}
		said(t, strings.Repeat("%25", 60_000), "geheim99")
	}()
	select {
	case <-done:
	case <-time.After(20 * time.Second): // it took minutes
		t.Fatal("still at it")
	}
}

// TestSecretInCode: the code is the server's word too; the exit code stays
// that of the code it sent.
func TestSecretInCode(t *testing.T) {
	for _, c := range []struct{ code, secret, want string }{{"geheim99", "geheim99", "**** 1"}, {"BAD_geheim99_X", "geheim99", "BAD_****_X 1"}, {"auth.refused", "auth", "****.refused 7"}, {"auth.refused", "other", "auth.refused 7"}} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = fmt.Fprintf(w, `{"errors":[{"message":"no","extensions":{"code":%q}}]}`, c.code)
		}))
		var errOut strings.Builder
		app := &commands.App{Stderr: &errOut, ExitCodes: map[string]int{"auth.refused": 7}, Client: func(*cobra.Command) (*graphqlclient.Client, error) { return graphqlclient.NewClient(srv.URL), nil }}
		code := app.Run(&cobra.Command{Use: "x", RunE: func(cmd *cobra.Command, _ []string) error {
			_, err := app.Send(cmd, commands.Request{Document: "{ a }", Answer: "a", Hidden: []string{"k"}, Variables: map[string]any{"k": c.secret}})
			return err
		}}, nil)
		srv.Close()
		var e commands.Error
		if _ = json.Unmarshal([]byte(errOut.String()), &e); fmt.Sprint(e.Code, " ", code) != c.want || e.Exit != code {
			t.Errorf("%s: %d %s", c.code, code, errOut.String())
		}
	}
}

// TestMoreThanAnnounced: what a server sends behind its answer is not written
// to the terminal by Go's HTTP package.
func TestMoreThanAnnounced(t *testing.T) {
	var logged lockedBuffer
	log.SetOutput(&logged)
	defer log.SetOutput(os.Stderr)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = conn.Close() }()
				_, _ = conn.Read(make([]byte, 4096))
				_, _ = io.WriteString(conn, "HTTP/1.1 200 OK\r\nContent-Length: 16\r\n\r\n{\"data\":{\"a\":1}}")
				time.Sleep(5 * time.Millisecond)
				_, _ = io.WriteString(conn, "TOPSECRET\r\n")
				time.Sleep(20 * time.Millisecond)
			}()
		}
	}()
	client := graphqlclient.NewClient("http://" + l.Addr().String())
	app := &commands.App{Client: func(*cobra.Command) (*graphqlclient.Client, error) { return client, nil }}
	for range 5 {
		if data, err := app.Send(&cobra.Command{}, commands.Request{Document: "{ a }", Answer: "a"}); err != nil || string(data) != "1" {
			t.Errorf("%s %v", data, err)
		}
	}
	time.Sleep(100 * time.Millisecond)
	if logged.String() != "" {
		t.Error(logged.String())
	}
}

type lockedBuffer struct {
	sync.Mutex
	b strings.Builder
}

func (l *lockedBuffer) Write(p []byte) (int, error) { l.Lock(); defer l.Unlock(); return l.b.Write(p) }
func (l *lockedBuffer) String() string              { l.Lock(); defer l.Unlock(); return l.b.String() }

// TestNotUTF8First: text of other bytes is wrong use, refused as the flag is
// read, before a question or a prompt, and by the flag's name.
func TestNotUTF8First(t *testing.T) {
	for _, add := range []func(c *cobra.Command){func(c *cobra.Command) { commands.Value[string](c.Flags(), "bed", "") }, func(c *cobra.Command) { commands.Values[string](c.Flags(), "bed", "") }} {
		code, _, errOut := program(add, func(*commands.App, *cobra.Command) error { t.Error("it ran"); return nil }, "g", "a", "--bed=a\xff")
		if code != 2 || !strings.Contains(errOut, "--bed") || !strings.Contains(errOut, "UTF-8") {
			t.Errorf("exit %d %s", code, errOut)
		}
	}
	in := strings.NewReader("p\xe4ss")
	if _, err := secretrun.Read(&commands.App{Stdin: in, IsTerminal: func(any) bool { return false }}, "pin", true); err == nil || !strings.Contains(err.Error(), "UTF-8") || strings.Contains(err.Error(), "ss ") {
		t.Error(err)
	}
}

// TestUnsignedLimits: the limits in the error are those of the number.
func TestUnsignedLimits(t *testing.T) {
	small := func(c *cobra.Command) { commands.Value[uint8](c.Flags(), "n", "") }
	large := func(c *cobra.Command) { commands.Values[uint64](c.Flags(), "n", "") }
	for _, c := range []struct {
		add         func(*cobra.Command)
		value, says string
	}{{small, "256", "from 0 to 255"}, {small, "-1", "from 0 to 255"}, {large, "-1", "from 0 to 18446744073709551615"}} {
		if code, _, errOut := program(c.add, nil, "g", "a", "--n="+c.value); code != 2 || !strings.Contains(errOut, c.says) || strings.Contains(errOut, "-3") {
			t.Errorf("%s: exit %d %s", c.value, code, errOut)
		}
	}
}

// TestJSONLineEnd: a fault that is the end of a line is in that line.
func TestJSONLineEnd(t *testing.T) {
	for text, want := range map[string]string{
		"{\n \"a\": \"Shop\n \"b\": 1\n}": "line 2, character 12", "{\r\n \"a\": \"Shop\r\n}": "line 2, character 12", "{\n\"a\": tru\n}": "line 2, character 9",
		"{\n\"é\": -\n}": "line 2, character 7", "[\n1 2\n]": "line 2, character 3", "{\"a\": tru\n}": "character 10 of 11",
	} {
		if _, err := (&commands.App{}).ReadJSON("in-json", text); err == nil || !strings.HasSuffix(err.Error(), want) {
			t.Errorf("%q: %v, want %s", text, err, want)
		}
	}
}

// TestUpgrade: a 101 is no answer, and nobody waits for more of it.
func TestUpgrade(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	go func() {
		if conn, err := l.Accept(); err == nil {
			_, _ = conn.Read(make([]byte, 4096))
			_, _ = io.WriteString(conn, "HTTP/1.1 101 Switching\r\nUpgrade: x\r\nConnection: Upgrade\r\n\r\n")
			time.Sleep(3 * time.Second)
			_ = conn.Close()
		}
	}()
	app := &commands.App{Client: func(*cobra.Command) (*graphqlclient.Client, error) {
		return graphqlclient.NewClient("http://"+l.Addr().String(), graphqlclient.WithHTTPClient(&http.Client{Timeout: 200 * time.Millisecond})), nil
	}}
	start := time.Now()
	_, err = app.Send(&cobra.Command{}, commands.Request{Document: "{ a }", Answer: "a"})
	var e *commands.Error
	if !errors.As(err, &e) || e.Code != "http_101" || time.Since(start) > 2*time.Second {
		t.Errorf("%v after %s", err, time.Since(start))
	}
}

// TestKindsInHelp: the help says that a flag takes several values, and calls
// every whole number by one word.
func TestKindsInHelp(t *testing.T) {
	_, out, _ := program(func(c *cobra.Command) {
		commands.Values[string](c.Flags(), "texts", "")
		commands.Values[int](c.Flags(), "counts", "")
		commands.Values[float64](c.Flags(), "depths", "")
		commands.Values[bool](c.Flags(), "marks", "")
		commands.Value[uint8](c.Flags(), "small", "")
		commands.Value[int64](c.Flags(), "large", "")
	}, nil, "g", "a", "--help")
	for _, want := range []string{"--texts string,...", "--counts int,...", "--depths float,...", "--marks bool,...", "--small int ", "--large int "} {
		if !strings.Contains(out, want) {
			t.Errorf("%s in\n%s", want, out)
		}
	}
}

// TestOddErrors: one odd entry does not hide the others, and an error that is
// no object is shown as it came.
func TestOddErrors(t *testing.T) {
	for errs, want := range map[string]string{
		`{"message":"m1","extensions":{"code":"not_found"}},7`: "not_found m1", `"boom"`: "error boom", `7`: "error 7", `{"message":7}`: "error 7",
		`{"message":{"en":"m"}}`: `error {"en":"m"}`, `null`: "error the server answered with an error and no message", `{}`: "error the server answered with an error and no message",
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, `{"errors":[`+errs+`]}`) }))
		app := &commands.App{Client: func(*cobra.Command) (*graphqlclient.Client, error) { return graphqlclient.NewClient(srv.URL), nil }}
		_, err := app.Send(&cobra.Command{}, commands.Request{Document: "{ a }", Answer: "a"})
		srv.Close()
		var e *commands.Error
		if !errors.As(err, &e) || e.Code+" "+e.Message != want {
			t.Errorf("%s: %+v", errs, err)
		}
	}
}

// TestControlCharacters: what moves the cursor or turns the line goes to the
// terminal escaped, in the answer and in an error; it is the same JSON.
func TestControlCharacters(t *testing.T) {
	const odd = "a\u009b31m\u007f\u202eb\u0085\u2066 \u00e9\u200d"
	var out, errOut strings.Builder
	app := &commands.App{Stdout: &out, Stderr: &errOut, IsTerminal: func(any) bool { return true }}
	app.Run(&cobra.Command{Use: "x", RunE: func(*cobra.Command, []string) error {
		return cmp.Or(app.Print(map[string]any{"a": odd}), commands.Exit(1, "error", odd))
	}}, nil)
	var a, e map[string]any
	if err := errors.Join(json.Unmarshal([]byte(out.String()), &a), json.Unmarshal([]byte(errOut.String()), &e)); err != nil || a["a"] != odd || e["message"] != odd {
		t.Errorf("%v %q %q", err, out.String(), errOut.String())
	}
	if text := out.String() + errOut.String(); strings.ContainsAny(text, "\u009b\u007f\u202e\u0085\u2066") || !strings.Contains(text, "\u00e9\u200d") || !strings.Contains(text, "{\n  ") {
		t.Errorf("%q", text)
	}
}

// TestTwoStdin: the advice helps for two secrets too.
func TestTwoStdin(t *testing.T) {
	app := &commands.App{Stdin: strings.NewReader("x")}
	_, _ = app.ReadStdin("pin-stdin")
	if _, err := app.ReadStdin("old-stdin"); err == nil || !strings.Contains(err.Error(), "terminal") {
		t.Error(err)
	}
}
