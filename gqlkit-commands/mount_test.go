package commands

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestMountUnderTheAppsRoot: the generated commands sit beside the app's
// own commands and flags; Send sees the app's flags; the app's own
// commands keep working and their errors use the same JSON line.
func TestMountUnderTheAppsRoot(t *testing.T) {
	t.Parallel()
	e := shopEnv(t)
	e.fake.on("variables", `[]`)
	if r := e.run("", "var", "list", "--host", "https://api.example.com"); r.code != 0 || e.sendHost != "https://api.example.com" {
		t.Fatalf("Send did not see the app's --host: exit %d, host %q, %s", r.code, e.sendHost, r.stderr)
	}
	sent := e.sent
	if r := e.run("", "login"); r.code != 0 || e.sent != sent {
		t.Fatalf("the app's own command: exit %d, %s", r.code, r.stderr)
	}
	// The app's commands get no translation flags.
	if r := e.run("", "login", "-o", "json"); r.code != commandspec.ExitUsage {
		t.Fatalf("login -o: exit %d", r.code)
	}
	// Help lists both.
	r := e.run("", "--help")
	for _, want := range []string{"login", "var", "order", "describe", "--host", "--profile"} {
		if !strings.Contains(r.stdout, want) {
			t.Fatalf("--help lacks %q:\n%s", want, r.stdout)
		}
	}
}

// TestOwnPreRunKeepsTheCommandsError: an app command with a persistent
// pre-run of its own (cobra then skips the root's) that fails prints its
// own error with exit 1, not "invalid arguments" with exit 2; a wrong
// argument count on it is still a usage error that echoes nothing.
func TestOwnPreRunKeepsTheCommandsError(t *testing.T) {
	t.Parallel()
	root := &cobra.Command{Use: "acme"}
	ran := false
	login := &cobra.Command{
		Use:               "login",
		Args:              cobra.NoArgs,
		PersistentPreRunE: func(*cobra.Command, []string) error { ran = true; return nil },
		RunE:              func(*cobra.Command, []string) error { return errors.New("connection refused") },
	}
	root.AddCommand(login)
	var out, errOut bytes.Buffer
	send := func(context.Context, *cobra.Command, Request) (*Response, error) { return nil, errors.New("unused") }
	app := MustMount(root, &commandspec.List{}, Options{Send: send, Stdout: &out, Stderr: &errOut})
	if code := app.Run([]string{"login"}); code != commandspec.ExitAPIError || !ran || !strings.Contains(errOut.String(), "connection refused") {
		t.Fatalf("login: exit %d, pre-run ran %v, stderr %s", code, ran, errOut.String())
	}
	errOut.Reset()
	if code := app.Run([]string{"login", "hunter2"}); code != commandspec.ExitUsage || strings.Contains(errOut.String(), "hunter2") {
		t.Fatalf("login with an argument: exit %d, stderr %s", code, errOut.String())
	}
}

// TestTranslationFlagsRenamedAndOff: Options.Flags renames, shortens and
// turns off translation flags; describe and llms.txt follow.
func TestTranslationFlagsRenamedAndOff(t *testing.T) {
	t.Parallel()
	e := shopEnv(t)
	e.fake.on("variables", `[{"id":"v_1","key":"A","secret":false,"value":"x","note":null,"updatedAt":null}]`)
	e.flags = map[string]FlagName{
		commandspec.FlagOutput: {Name: "as", Short: "f"},
		commandspec.FlagJQ:     {Off: true},
		commandspec.FlagDryRun: {Name: "plan"},
	}
	if r := e.run("", "var", "list", "-f", "table"); r.code != 0 || !strings.HasPrefix(r.stdout, "ID") {
		t.Fatalf("-f table: exit %d %q %s", r.code, r.stdout, r.stderr)
	}
	if r := e.run("", "var", "list", "--as", "yaml"); r.code != 0 || !strings.Contains(r.stdout, "key: A") {
		t.Fatalf("--as yaml: exit %d %q", r.code, r.stdout)
	}
	for _, args := range [][]string{{"var", "list", "-o", "json"}, {"var", "list", "--jq", "."}, {"var", "list", "--dry-run"}} {
		if r := e.run("", args...); r.code != commandspec.ExitUsage {
			t.Fatalf("%v: exit %d", args, r.code)
		}
	}
	before := len(e.fake.requests())
	if r := e.run("", "var", "list", "--plan"); r.code != 0 || !strings.Contains(r.stdout, `"document":`) || len(e.fake.requests()) != before {
		t.Fatalf("--plan: exit %d %q", r.code, r.stdout)
	}
	r := e.run("", "describe", "--llms")
	if !strings.Contains(r.stdout, "`-f, --as`") || strings.Contains(r.stdout, "--jq") || !strings.Contains(r.stdout, "`--plan`") {
		t.Fatalf("llms.txt does not follow the names:\n%s", r.stdout)
	}
}

// TestMountRefusesClashes: a translation flag that clashes with the app's
// persistent flag, a generated command that clashes with the app's own,
// and an unknown Options.Flags key fail at Mount, naming the clash.
func TestMountRefusesClashes(t *testing.T) {
	t.Parallel()
	list := genList(t, shopSDL, shop...)
	send := func(context.Context, *cobra.Command, Request) (*Response, error) { return nil, errors.New("no") }
	cases := []struct {
		name string
		root func() *cobra.Command
		opts Options
		want string
	}{
		{"persistent flag", func() *cobra.Command {
			r := appRoot()
			r.PersistentFlags().StringP("out", "o", "", "the app's own -o")
			return r
		}, Options{Send: send}, `translation flag -o clashes`},
		{"persistent flag name", func() *cobra.Command {
			r := appRoot()
			r.PersistentFlags().Bool("json", false, "the app's own --json")
			return r
		}, Options{Send: send}, `translation flag --json clashes`},
		{"own command", func() *cobra.Command {
			return withCommand("export")
		}, Options{Send: send}, `command "export" of the list clashes with the app's own command`},
		{"own group", func() *cobra.Command {
			return withCommand("var")
		}, Options{Send: send}, `group "var" of the list clashes`},
		{"unknown flag key", appRoot, Options{Send: send, Flags: map[string]FlagName{"host": {Off: true}}}, `not a translation flag`},
		{"rename onto another flag", appRoot, Options{Send: send, Flags: map[string]FlagName{commandspec.FlagJSON: {Name: "dry-run"}}}, `both take the flag --dry-run`},
		{"one short twice", appRoot, Options{Send: send, Flags: map[string]FlagName{commandspec.FlagJQ: {Short: "y"}}}, `both take the short flag -y`},
		{"long short", appRoot, Options{Send: send, Flags: map[string]FlagName{commandspec.FlagJQ: {Short: "qq"}}}, `must be one ASCII letter or digit`},
		{"dashed name", appRoot, Options{Send: send, Flags: map[string]FlagName{commandspec.FlagJQ: {Name: "--q"}}}, `is not a flag name`},
		{"no sender", appRoot, Options{}, `Options.Send is required`},
		{"bad clash prefix", appRoot, Options{Send: send, ClashPrefix: "--X "}, `Options.ClashPrefix "--X " must start with a letter`},
	}
	for _, c := range cases {
		_, err := Mount(c.root(), decodeList(t, list), c.opts)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", c.name, err, c.want)
		}
	}
	// api graphql alone: a list with no commands still mounts its flags.
	bare := appRoot()
	bare.PersistentFlags().StringP("out", "o", "", "the app's own -o")
	if _, err := Mount(bare, &commandspec.List{}, Options{Send: send}); err == nil || !strings.Contains(err.Error(), "api graphql: translation flag -o clashes") {
		t.Errorf("api graphql's clash: %v", err)
	}
	// A flag of the command's own.
	for _, edit := range []func(c *commandspec.Command){
		func(c *commandspec.Command) { c.Args[0].Flag, c.Args[0].Positional = "host", 0 },
		func(c *commandspec.Command) { c.Args[0].Flag, c.Args[0].Short, c.Args[0].Positional = "id", "H", 0 },
	} {
		l := decodeList(t, list)
		edit(l.Command("order get"))
		r := appRoot()
		r.PersistentFlags().BoolP("human", "H", false, "the app's own -H")
		if _, err := Mount(r, l, Options{Send: send}); err == nil || !strings.Contains(err.Error(), "clashes with a flag of the app; rename one") {
			t.Errorf("own flag: %v", err)
		}
	}
	// Renaming the clashing flag fixes it.
	r := appRoot()
	r.PersistentFlags().StringP("out", "o", "", "the app's own -o")
	if _, err := Mount(r, decodeList(t, list), Options{Send: send, Flags: map[string]FlagName{commandspec.FlagOutput: {Short: "O"}}}); err != nil {
		t.Fatalf("renamed: %v", err)
	}
}

// TestHTTPSenderKeepsTheRequestID: the id is in the error line also when the
// body is no GraphQL answer at all, where it helps most.
func TestHTTPSenderKeepsTheRequestID(t *testing.T) {
	t.Parallel()
	for body, message := range map[string]string{
		`<h1>Welcome</h1>`: "the answer is not a GraphQL response",
		`{}`:               "the answer is not a GraphQL response",
		`{"errors":[{"message":"boom","extensions":{"code":"x"}}]}`: "boom",
	} {
		e := shopEnv(t)
		e.fake.handlers["order"] = func(gqlReq) (int, string, map[string]string) {
			return 200, body, map[string]string{"X-Request-Id": "req_7"}
		}
		r := e.run("", "order", "get", "o_1")
		if got := r.errLine(t); r.code != commandspec.ExitAPIError || got.Message != message || got.RequestID != "req_7" {
			t.Errorf("%s: exit %d %+v", body, r.code, got)
		}
	}
}

// TestSendErrors: a Sender's *Error keeps its exit; any other error is
// exit 8 with its message; a non-GraphQL error body sent through
// HTTPSender keeps its code and message.
func TestSendErrors(t *testing.T) {
	t.Parallel()
	list := genList(t, shopSDL, shop...)
	run := func(send Sender) (int, Error) {
		var out, errOut strings.Builder
		a := MustMount(appRoot(), decodeList(t, list), Options{Send: send, Stdout: &out, Stderr: &errOut, Terminal: &Terminal{}, Value: func(context.Context, *cobra.Command, string) (string, bool, error) { return "x", true, nil }})
		code := a.Run([]string{"order", "get", "o_1"})
		return code, result{stderr: errOut.String()}.errLine(t)
	}
	if code, e := run(func(context.Context, *cobra.Command, Request) (*Response, error) {
		return nil, Exit(commandspec.ExitUnauthenticated, "no_token", "run acme login first")
	}); code != 3 || e.Code != "no_token" || e.Message != "run acme login first" {
		t.Fatalf("app error: %d %+v", code, e)
	}
	if code, e := run(func(context.Context, *cobra.Command, Request) (*Response, error) {
		return nil, errors.New("dial tcp: connection refused")
	}); code != commandspec.ExitUnavailable || e.Code != commandspec.CodeUnavailable || !strings.Contains(e.Message, "connection refused") {
		t.Fatalf("plain error: %d %+v", code, e)
	}
	// HTTPSender's prepare refusing with a *Error keeps its exit.
	refuse := HTTPSender("http://127.0.0.1:1/graphql", func(*http.Request) error {
		return Exit(commandspec.ExitUnauthenticated, "no_token", "run acme login first")
	})
	if code, e := run(refuse); code != commandspec.ExitUnauthenticated || e.Code != "no_token" {
		t.Fatalf("prepare's refusal: %d %+v", code, e)
	}
	e := shopEnv(t)
	rows := []struct {
		status        int
		body          string
		exit          int
		code, message string
	}{
		{401, `{"error":{"code":"auth.key_expired","message":"This key expired."}}`, 3, "auth.key_expired", "This key expired."},
		{403, `{"error":"no access to this workspace"}`, 4, "forbidden", "no access to this workspace"},
		{404, `{"code":"record.not_found","message":"gone"}`, 5, "record.not_found", "gone"},
		{502, `<html>bad gateway</html>`, 8, "unavailable", "the server answered HTTP 502"},
	}
	for _, row := range rows {
		e.fake.handlers["order"] = func(gqlReq) (int, string, map[string]string) { return row.status, row.body, nil }
		r := e.run("", "order", "get", "o_1")
		got := r.errLine(t)
		if r.code != row.exit || got.Code != row.code || got.Message != row.message {
			t.Fatalf("%d %s: exit %d %+v", row.status, row.body, r.code, got)
		}
	}
}
