package commands_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/ubgo/gqlkit/gqlkit/pkg/graphqlclient"
)

// ask runs a command that sends { a } to handler and prints the answer, as a
// generated command does.
func ask(t *testing.T, handler http.HandlerFunc, terminal bool, exits map[string]int) (int, string, string) {
	t.Helper()
	srv := httptest.NewServer(handler)
	defer srv.Close()
	var out, errOut strings.Builder
	app := &commands.App{Stdout: &out, Stderr: &errOut, ExitCodes: exits, IsTerminal: func(any) bool { return terminal },
		Client: func(*cobra.Command) (*graphqlclient.Client, error) { return graphqlclient.NewClient(srv.URL), nil }}
	exit := app.Run(&cobra.Command{Use: "x", RunE: func(cmd *cobra.Command, _ []string) error {
		body, err := app.Send(cmd, commands.Request{Document: "{ a }"})
		if err != nil {
			return err
		}
		return app.PrintBody(body)
	}}, nil)
	return exit, out.String(), errOut.String()
}

// TestBodyAsSent: stdout is the whole body, byte for byte, whatever it is; the
// error line is the program's own words; the exit code says if it worked.
func TestBodyAsSent(t *testing.T) {
	const errs = `{ "errors" : [ {"message":"no <b>&\u0041\u202e","path":["a",0],"locations":[{"line":1,"column":2}],"extensions":{"code":"GONE","n":1.50,"f":{"x":[1]}},"other":1}, {"message":"two"} ],` + "\n" + ` "data":{"a":null,"b":1e400}, "extensions":{"cost":7}, "more":[]}` + "\r\n"
	for _, c := range []struct {
		status int
		body   string
		exit   int
		code   string // of the error line; empty: there is none
	}{
		{200, `{ "data" : {"a": 12345678901234567890.10, "z":"\u003c<"}, "extensions":{"cost":7} }` + "\n\n", 0, ""},
		{201, `{"data":{"a":1}}`, 0, ""},
		{200, `{"data":{"a":1},"errors":[]}`, 0, ""},
		{200, `{"data":{"a":1},"errors":null}`, 0, ""},
		{200, errs, 5, "GONE"},
		{422, errs, 5, "GONE"},
		{200, `{"errors":"boom"}`, 1, "error"},
		{200, `{"errors":[7]}`, 1, "error"},
		{500, `{"data":{"a":1}}`, 1, "http_500"},
		{401, `{"errors":[{"message":"m"}]}`, 3, "http_401"},
		{502, "<h1>Bad \x00\xff\x1b[31m gateway</h1>\n", 1, "http_502"},
		{404, "", 1, "http_404"},
		{300, "Bad choice", 1, "http_300"},
		{200, "<html>login</html>", 0, ""},
		{200, `{"data":{"a"`, 0, ""},
		{200, "", 0, ""},
		{200, "\xef\xbb\xbf" + `{"errors":[{"message":"m"}]}`, 1, "error"},
		{200, "\xef\xbb\xbf" + `{"errors":[{"extensions":{"code":"GONE"}}]}`, 5, "GONE"},
		{401, `{"errors":[{"extensions":{"code":"GONE"}}]}` + "\x00", 5, "GONE"},
		{200, `{"data":1} {"errors":[{"extensions":{"code":"GONE"}}, {"extensions":{"code":"two!"}}]} bye`, 5, "GONE"},
		{200, `{"errors":[{"message":"m"}]} bye`, 1, "error"},
		{200, `{"data":{"a":1}}` + "\n" + `{"errors":[{"message":"m"}]}`, 1, "error"},
		{200, "\xef\xbb\xbf" + `{"data":{"a":1}} bye`, 0, ""},
		{200, `[1, 2]`, 0, ""},
	} {
		exit, out, errOut := ask(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(c.status)
			_, _ = w.Write([]byte(c.body))
		}, false, map[string]int{"GONE": 5, "http_401": 3})
		var line commands.Error
		_ = json.Unmarshal([]byte(errOut), &line)
		if exit != c.exit || out != c.body || line.Code != c.code || strings.Count(errOut, "\n") != min(c.exit, 1) {
			t.Errorf("%d %q: exit %d\nstdout %q\nstderr %q", c.status, c.body, exit, out, errOut)
		}
		for _, text := range []string{"no <b>", "two", "boom", "Bad"} {
			if strings.Contains(errOut, text) {
				t.Errorf("the error line repeats the server: %s", errOut)
			}
		}
	}
}

// TestBodyOnTerminal: JSON is indented there and nothing else changes; what is
// no JSON is as it came.
func TestBodyOnTerminal(t *testing.T) {
	for body, want := range map[string]string{
		`{"b":1.50,"a":["\u003c<",1e400],"errors":[]}`: "{\n  \"b\": 1.50,\n  \"a\": [\n    \"\\u003c<\",\n    1e400\n  ],\n  \"errors\": []\n}\n",
		"{\"a\":1}[2]": "{\n  \"a\": 1\n}\n[\n  2\n]\n", "{\"a\":1}x": "{\"a\":1}x",
		"<html>\n": "<html>\n", `{"a":`: `{"a":`, "": "",
	} {
		_, out, _ := ask(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(body)) }, true, nil)
		if out != want {
			t.Errorf("%q, want %q", out, want)
		}
	}
}

// TestWhatWasReceived: a cut answer and a refused redirect show what came.
func TestWhatWasReceived(t *testing.T) {
	cut := func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "100")
		_, _ = fmt.Fprint(w, `{"data":{"a":"ha`)
	}
	if exit, out, errOut := ask(t, cut, false, nil); exit != 1 || out != `{"data":{"a":"ha` || !strings.Contains(errOut, `"unavailable"`) {
		t.Errorf("cut: exit %d %q %q", exit, out, errOut)
	}
	moved := func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", "/new")
		w.WriteHeader(302)
		_, _ = fmt.Fprint(w, "moved, look there")
	}
	if exit, out, errOut := ask(t, moved, false, nil); exit != 1 || out != "moved, look there" || !strings.Contains(errOut, "redirect") {
		t.Errorf("moved: exit %d %q %q", exit, out, errOut)
	}
}

// TestLookupShowsBody: a lookup before the request fails with its body too.
func TestLookupShowsBody(t *testing.T) {
	const body = `{"errors":[{"message":"m"}]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(body)) }))
	defer srv.Close()
	var out strings.Builder
	app := &commands.App{Stdout: &out, Stderr: &strings.Builder{}, Client: func(*cobra.Command) (*graphqlclient.Client, error) { return graphqlclient.NewClient(srv.URL), nil }}
	exit := app.Run(&cobra.Command{Use: "x", RunE: func(cmd *cobra.Command, _ []string) error {
		_, err := app.Send(cmd, commands.Request{Document: "{ a }"})
		return fmt.Errorf("wrapped: %w", err)
	}}, nil)
	if exit != 1 || out.String() != body {
		t.Errorf("exit %d %q", exit, out.String())
	}
}
