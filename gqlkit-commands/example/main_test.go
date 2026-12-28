package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/ubgo/gqlkit/gqlkit-commands/example/fake"
)

func TestCore(t *testing.T) {
	answer := func(body string) func(map[string]any) string { return func(map[string]any) string { return body } }
	s := fake.New(t, map[string]func(map[string]any) string{
		"projects":      fake.Data(`{"projects":[{"size":12345678901234567890.50,"name":"<b>","id":"1"}]}`),
		"project":       fake.Data(`{"project":null}`),
		"createProject": fake.Data(`{"createProject":{"id":"1"}}`),
		"setSettings":   fake.Data(`{"setSettings":{"a":1}}`),
		"deleteProject": answer(`{"data":null,"errors":[{"message":"No such project.","extensions":{"code":"not_found"}},{"message":"more"}]}`),
		"report":        answer(`{"errors":[{"message":"line\u001b[2K"}]}`),
		"ping":          answer(`{}`),
	})
	file := filepath.Join(t.TempDir(), "in.json")
	if err := os.WriteFile(file, []byte(`{"name":"from a file"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		args string
		code int
		out  string // all of stdout
		err  string // part of stderr
		sent string // the variables; "-": nothing was sent
	}{
		{"projects list", 0, `{"data":{"projects":[{"size":12345678901234567890.50,"name":"<b>","id":"1"}]}}`, "", "map[]"},
		{"projects list --kind app --ids a,b --ids c --order created,name --limit 0", 0, `{"data":{"projects":[{"size":12345678901234567890.50,"name":"<b>","id":"1"}]}}`, "", "map[ids:[a b c] kind:app limit:0 order:[created name]]"},
		{"projects list --kind other", 0, `{"data":{"projects":[{"size":12345678901234567890.50,"name":"<b>","id":"1"}]}}`, "", "map[kind:other]"},
		{"projects list --limit many", 2, "", `"code":"usage"`, "-"},
		{"projects list more", 2, "", `"code":"usage","message":"unknown command \"more\" for \"acme projects list\""`, "-"},
		{"projects list --other", 2, "", `"message":"unknown flag: --other"`, "-"},
		{"other", 2, "", `"message":"unknown command \"other\" for \"acme\""`, "-"},
		{"projects get", 0, `{"data":{"project":null}}`, "", "map[]"},
		{"projects get --id 1", 0, `{"data":{"project":null}}`, "", "map[id:1]"},
		{"projects create --input-json @" + file + " --dry-up=false", 0, `{"data":{"createProject":{"id":"1"}}}`, "", "map[dryUp:false input:map[name:from a file]]"},
		{"projects create --input-json {other", 2, "", `"--input-json is not valid JSON: invalid character 'o'`, "-"},
		{"projects create --input-json @/no/file", 2, "", `"code":"usage"`, "-"},
		{"settings set --project-id p --settings-json [1] --matrix-json [[1,2]] --ratio 0.5", 0, `{"data":{"setSettings":{"a":1}}}`, "", "map[matrix:[[1 2]] projectId:p ratio:0.5 settings:[1]]"},
		{"projects delete --id 1", 5, `{"data":null,"errors":[{"message":"No such project.","extensions":{"code":"not_found"}},{"message":"more"}]}`, `{"code":"not_found","message":"the server answered with errors","exit":5}` + "\n", "map[id:1]"},
		{"report", 1, `{"errors":[{"message":"line\u001b[2K"}]}`, `{"code":"error","message":"the server answered with errors","exit":1}`, "map[]"},
		{"ping", 0, `{}`, "", "map[]"},
		{"searches list --text x", 2, "", "", "-"},
		{"search list --text x", 1, "<html>nothing here</html>\n", `"code":"http_502","message":"the server answered with HTTP 502`, "map[text:x]"},
	} {
		s.Requests = nil
		r := s.Run(run, false, "", strings.Fields(c.args)...)
		sent := "-"
		if len(s.Requests) > 0 && s.Requests[0].Variables == nil {
			sent = "map[]"
		} else if len(s.Requests) > 0 {
			sent = fmt.Sprint(s.Requests[0].Variables)
		}
		if r.Code != c.code || r.Out != c.out || !strings.Contains(r.Err, c.err) || sent != c.sent {
			t.Errorf("%s: exit %d, sent %s\nstdout %q\nstderr %q", c.args, r.Code, sent, r.Out, r.Err)
		}
	}
}

// TestValues: a value is sent as it was typed, or refused with exit 2.
func TestValues(t *testing.T) {
	s := fake.New(t, map[string]func(map[string]any) string{"projects": fake.Data(`{"projects":[]}`), "setSettings": fake.Data(`{"setSettings":{}}`), "createProject": fake.Data(`{"createProject":{"id":"1"}}`)})
	set := []string{"settings", "set", "--project-id", "p", "--settings-json", "{}", "--ratio"}
	list := []string{"projects", "list"}
	for _, c := range []struct {
		args  []string
		stdin string
		code  int
		sent  string
	}{
		{append(list, "--ids", "a\nb,c"), "", 0, "map[ids:[a\nb c]]"},
		{append(list, "--ids", "a\n"), "", 0, "map[ids:[a\n]]"},
		{append(list, "--ids", "\"a,b\",c"), "", 0, "map[ids:[a,b c]]"},
		{append(list, "--ids", "\"a\r\nb\""), "", 0, "map[ids:[a\r\nb]]"},
		{append(list, "--ids", "a\r"), "", 0, "map[ids:[a\r]]"},
		{append(list, "--ids", "\"a\nb\""), "", 0, "map[ids:[a\nb]]"},
		{append(list, "--ids", "a\xe4"), "", 2, ""},
		{append(list, "--since", "\xe4"), "", 2, ""},
		{append(list, "--since", "\ufffd"), "", 0, "map[since:\ufffd]"},
		{append(list, "--limit", "010"), "", 2, ""},
		{append(list, "--limit", "0x10"), "", 2, ""},
		{append(list, "--limit", "1_0"), "", 2, ""},
		{append(list, "--limit", "null"), "", 2, ""},
		{append(list, "--limit", "-3"), "", 0, "map[limit:-3]"},
		{append(set, "NaN"), "", 2, ""},
		{append(set, "inf"), "", 2, ""},
		{append(set, "1e2"), "", 0, "map[projectId:p ratio:100 settings:map[]]"},
		{[]string{"projects", "create", "--input-json", "@/dev/stdin"}, `{"name":"x"}`, 0, "map[input:map[name:x]]"},
		{[]string{"settings", "set", "--project-id", "p", "--settings-json", "@/dev/stdin", "--matrix-json", "@/dev/stdin"}, `[]`, 2, ""},
		{[]string{"help", "projects", "list"}, "", 0, ""},
	} {
		s.Requests = nil
		r := s.Run(run, false, c.stdin, c.args...)
		sent := ""
		if len(s.Requests) > 0 {
			sent = fmt.Sprint(s.Requests[0].Variables)
		}
		if r.Code != c.code || sent != c.sent {
			t.Errorf("%q: exit %d, sent %s\n%s", c.args, r.Code, sent, r.Err)
		}
	}
}

// TestHelpShowsNoEmptyDefault: a list flag has no "(default [])".
func TestHelpShowsNoEmptyDefault(t *testing.T) {
	s := fake.New(t, nil)
	if r := s.Run(run, false, "", "projects", "list", "--help"); r.Code != 0 || strings.Contains(r.Out, "(default") {
		t.Errorf("exit %d\n%s", r.Code, r.Out)
	}
}

// TestServerCodes: App.ExitCodes counts for every code of the server. One not
// in it is exit 1, never the 2 of wrong use, and an error always has a line.
func TestServerCodes(t *testing.T) {
	for _, c := range []struct {
		err, code string
		exit      int
	}{
		{`{"message":"m","extensions":{"code":"usage"}}`, "usage", 64},
		{`{"message":"m","extensions":{"code":"confirmation_required"}}`, "confirmation_required", 1},
		{`{"message":"m","extensions":{"code":"declined"}}`, "declined", 9},
		{`{"message":"m","extensions":{"code":"unavailable"}}`, "unavailable", 8},
		{`{"message":"","extensions":{"code":"FORBIDDEN"}}`, "FORBIDDEN", 1},
		{`{}`, "error", 1},
	} {
		s := fake.New(t, map[string]func(map[string]any) string{"ping": func(map[string]any) string { return `{"errors":[` + c.err + `]}` }})
		mapped := func(app *commands.App, args []string) int {
			app.ExitCodes = map[string]int{"usage": 64, "declined": 9, "unavailable": 8}
			return run(app, args)
		}
		r := s.Run(mapped, false, "", "ping")
		var line commands.Error
		if err := json.Unmarshal([]byte(r.Err), &line); err != nil || r.Code != c.exit || line.Exit != c.exit || line.Code != c.code || line.Message == "" {
			t.Errorf("%s: exit %d %q", c.err, r.Code, r.Err)
		}
	}
}

// TestSearchText: the search text is the flag, a file (@path) or stdin (-).
func TestSearchText(t *testing.T) {
	s := fake.New(t, map[string]func(map[string]any) string{"search": fake.Data(`{"search":[]}`)})
	file := filepath.Join(t.TempDir(), "query.txt")
	if err := os.WriteFile(file, []byte("shop\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		stdin string
		text  string
		code  int
		sent  any
	}{
		{"", "shop", 0, "shop"},
		{"", "@" + file, 0, "shop\n"},
		{"from stdin", "-", 0, "from stdin"},
		{"", "@@shop", 0, "@shop"},
		{"", "@" + file + ".missing", 2, nil},
	} {
		s.Requests = nil
		r := s.Run(run, false, c.stdin, "search", "list", "--text", c.text)
		var sent any
		if len(s.Requests) > 0 {
			sent = s.Requests[0].Variables["text"]
		}
		if r.Code != c.code || sent != c.sent {
			t.Errorf("--text %s: exit %d, sent %q: %s", c.text, r.Code, sent, r.Err)
		}
	}
}

// TestDescribe: every command is described, with what it sends.
func TestDescribe(t *testing.T) {
	r := fake.New(t, nil).Run(run, false, "", "describe")
	var d struct {
		Commands []struct {
			Path, Operation string
			Flags           []struct{ Name, Stdin string }
		}
	}
	if err := json.Unmarshal([]byte(r.Out), &d); err != nil || r.Code != 0 {
		t.Fatalf("exit %d %v: %s", r.Code, err, r.Out)
	}
	var got []string
	for _, c := range d.Commands {
		got = append(got, c.Path+"="+c.Operation)
	}
	want := "ping=ping ping-write=ping projects create=createProject projects delete=deleteProject projects get=project projects list=projects report=report search list=search settings set=setSettings"
	if strings.Join(got, " ") != want {
		t.Errorf("%s", strings.Join(got, " "))
	}
}
