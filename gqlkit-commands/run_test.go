package commands_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/sample/cmdlist"
)

type (
	contextOf    = context.Context
	cobraCommand = *cobra.Command
)

// Exit codes and error lines, by what the server says.
func TestExitCodes(t *testing.T) {
	t.Parallel()
	failed := func(code string) string {
		return `{"data":null,"errors":[{"message":"no","path":["widget",0],"extensions":{"code":"` + code + `"}},{"message":"two"}]}`
	}
	for name, c := range map[string]struct {
		body   string
		status int
		exit   int
		code   string
		says   string
	}{
		"the app's code":       {body: failed("WIDGET_LOCKED"), exit: 70, code: "WIDGET_LOCKED"},
		"a prefix":             {body: failed("AUTH_EXPIRED"), exit: 3, code: "AUTH_EXPIRED"},
		"a segment":            {body: failed("widget.NOT_FOUND"), exit: 5, code: "widget.NOT_FOUND"},
		"another schema":       {body: failed("GRAPHQL_VALIDATION_FAILED"), exit: 9, code: "GRAPHQL_VALIDATION_FAILED"},
		"no code":              {body: `{"errors":[{"message":"no"}]}`, exit: 1, code: "api_error"},
		"null":                 {body: data("widget", "null"), exit: 5, code: "not_found"},
		"a proxy":              {body: "<html>", status: 502, exit: 8, code: "unavailable"},
		"no sign-in":           {body: `{"message":"who?"}`, status: 401, exit: 3, code: "unauthenticated"},
		"an empty 200":         {body: "ok", exit: 1, code: "api_error"},
		"data as a list":       {body: `{"data":[{"widget":null}]}`, exit: 1, code: "api_error"},
		"a text for an object": {body: data("widget", `"w1"`), exit: 1, code: "api_error"},
		"a hole":               {body: data("widget", `{"id":"w1","name":null,"createdAt":"x","tags":[]}`), exit: 1, code: "api_error"},
		"a missing field":      {body: data("widget", `{"id":"w1","createdAt":"x","tags":[]}`), exit: 1, code: "api_error"},
		"a number for a text":  {body: data("widget", `{"id":"w1","name":5,"createdAt":"x","tags":[]}`), exit: 1, code: "api_error"},
		"another field":        {body: data("gadget", `{}`), exit: 1, code: "api_error"},
		"partial":              {body: `{"data":{"widget":` + widgetJSON + `},"errors":[{"message":"no owner"}]}`, exit: 11, code: "partial"},
		"partial, HTTP 500":    {body: `{"data":{"widget":` + widgetJSON + `},"errors":[{"message":"no owner"}]}`, status: 500, exit: 11, code: "partial"},
		"no message":           {body: `{"errors":[{"message":""}]}`, exit: 1, code: "api_error", says: "the server gave an error without a message"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := &session{t: t, status: c.status, answer: func(asked) string { return c.body }}
			code := s.run("widget", "get", "w1", "--workspace", "w")
			if e := s.failure(); code != c.exit || e.Code != c.code || !strings.Contains(e.Message, c.says) {
				t.Errorf("exit %d: %s; want %d %s", code, s.stderr.String(), c.exit, c.code)
			}
			if printed := s.stdout.Len() > 0; printed != (c.exit == 11) {
				t.Errorf("printed %q", s.stdout.String())
			}
		})
	}
}

// A field nobody asked for is dropped, and the server's digits stay.
func TestAnswerIsWhatWasAsked(t *testing.T) {
	t.Parallel()
	const page = `"page":{"total":1,"limit":1,"offset":0}}`
	s := &session{t: t, answer: func(asked) string {
		return data("jobs", `{"rows":[{"id":"1","state":"NEW_ONE","progress":98765432109876543210.10,"apiToken":"x"}],`+page)
	}}
	if s.run("job", "list", "--workspace", "w"); s.stdout.String() != `{"rows":[{"id":"1","state":"NEW_ONE","progress":98765432109876543210.10}],`+page+"\n" {
		t.Errorf("printed %s%s", s.stdout.String(), s.stderr.String())
	}
}

// After a change was sent a failure says what became of it.
func TestFailuresAfterAChange(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		send func() (*commands.Response, error)
		says string
	}{
		"no answer": {func() (*commands.Response, error) { return nil, errors.New("reset") }, "may have run"},
		"refused": {func() (*commands.Response, error) {
			return &commands.Response{Errors: []commands.GraphQLError{{Message: "no"}}}, nil
		}, ""},
		"in part": {func() (*commands.Response, error) {
			return &commands.Response{Data: []byte(`{"deleteWidget":true,"x":1}`), Errors: []commands.GraphQLError{{Message: "no"}}}, nil
		}, "the change had run"},
		"a proxy's 502":     {func() (*commands.Response, error) { return &commands.Response{Status: 502}, nil }, "may have run"},
		"an empty 200":      {func() (*commands.Response, error) { return &commands.Response{Status: 200}, nil }, "may have run"},
		"a proxy's 401":     {func() (*commands.Response, error) { return &commands.Response{Status: 401}, nil }, ""},
		"not signed in":     {func() (*commands.Response, error) { return nil, commands.Exit(3, "unauthenticated", "no") }, ""},
		"the app's timeout": {func() (*commands.Response, error) { return nil, commands.Exit(8, "unavailable", "no") }, "may have run"},
	} {
		s := &session{t: t, send: func(contextOf, cobraCommand, commands.Request) (*commands.Response, error) { return c.send() }}
		if code := s.run("widget", "delete", "draft-1", "--workspace", "w"); code == 0 {
			t.Errorf("%s: exit 0", name)
		}
		if e := s.failure(); c.says == "" && strings.Contains(e.Message, "change") || !strings.Contains(e.Message, c.says) {
			t.Errorf("%s: %q, want %q in it", name, e.Message, c.says)
		}
	}
}

// pflag reads a text in backquotes as the name of the flag's value.
func TestHelpKeepsItsWords(t *testing.T) {
	t.Parallel()
	cmd := &cobra.Command{Use: "x"}
	commands.StringFlag(cmd, "id", "The id, from `acme widget list`")
	if text := cmd.Flags().FlagUsages(); !strings.Contains(text, "--id string   The id, from 'acme widget list'") {
		t.Errorf("help is %q", text)
	}
}

// --yes on every command is there as soon as the commands are, for a test or a
// page that walks them, and on what the app adds later once it runs.
func TestYesIsThereAtOnce(t *testing.T) {
	t.Parallel()
	root := &cobra.Command{Use: "acme"}
	root.PersistentFlags().String("project", "", "")
	root.PersistentFlags().String("workspace", "", "")
	cmdlist.MustMount(root, appCode(), commands.Options{Send: func(contextOf, cobraCommand, commands.Request) (*commands.Response, error) { return nil, nil }})
	for _, line := range []string{"widget get", "init", "describe"} {
		cmd, _, err := root.Find(strings.Fields(line))
		if err != nil || cmd.Flags().Lookup("yes") == nil {
			t.Errorf("%s has no --yes (%v)", line, err)
		}
	}
}

// What the app's Go says itself with Exit stands as it is; another failure of
// it gets the note, and so does a later request's.
func TestHandlerFailuresAfterAChange(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		then func(c *commands.Ctx) error
		want string
	}{
		"its own exit":  {func(*commands.Ctx) error { return commands.Exit(5, "not_found", "no KEY") }, "no KEY"},
		"a plain error": {func(*commands.Ctx) error { return errors.New("disk full") }, "disk full (the change had run)"},
		"a later request": {func(c *commands.Ctx) error {
			_, err := commands.Do(c, cmdlist.WhoamiOp, cmdlist.WhoamiVars{})
			return err
		}, "signed out (the change had run)"},
	} {
		s := &session{t: t}
		s.send = func(_ contextOf, _ cobraCommand, req commands.Request) (*commands.Response, error) {
			if req.Kind == commands.KindQuery {
				return nil, commands.Exit(3, "unauthenticated", "signed out")
			}
			return &commands.Response{Data: []byte(`{"deleteWidget":true}`)}, nil
		}
		s.code = func(code *cmdlist.Code) {
			code.RunCommand = func(ctx *commands.Ctx, _ cmdlist.RunInput) error {
				if _, err := commands.Do(ctx, cmdlist.WidgetDeleteOp, cmdlist.WidgetDeleteVars{WorkspaceID: "w", ID: "w1"}); err != nil {
					return err
				}
				return c.then(ctx)
			}
		}
		if code := s.run("run", "--", "x"); code == 0 || s.failure().Message != c.want {
			t.Errorf("%s: exit %d %q, want %q", name, code, s.failure().Message, c.want)
		}
	}
}

// On a dry run the app's Go stops at its first lookup, so it may not have read
// every root flag it uses; a real run reads them.
func TestDryRunBeforeARootFlagIsRead(t *testing.T) {
	t.Parallel()
	for _, dry := range []bool{true, false} {
		s := &session{t: t}
		s.code = func(code *cmdlist.Code) {
			code.WorkspaceID = func(c *commands.Ctx) (commands.ID, error) {
				info, err := commands.Lookup(c, cmdlist.WorkspaceInfoOp, cmdlist.WorkspaceInfoVars{})
				if err != nil {
					return "", err
				}
				return info.Workspace.ID + commands.ID(c.RootFlag("project")), nil
			}
		}
		args := []string{"widget", "get", "w1", "--project", "p"}
		if dry {
			args = append(args, "--dry-run")
		}
		if code := s.run(args...); code != 0 || dry && !strings.Contains(s.stdout.String(), "$lookup:workspaceId") {
			t.Errorf("dry run %t: exit %d %s%s", dry, code, s.stdout.String(), s.stderr.String())
		}
	}
}

func TestDryRun(t *testing.T) {
	t.Parallel()
	for line, want := range map[string]string{
		"widget delete w1 --force --dry-run":                                       `{"lookups":[{"document":"query { workspace { id name } }","variables":{}}],"operation":"deleteWidget","kind":"mutation","document":"mutation($workspaceId: ID!, $id: ID!, $force: Boolean) { deleteWidget(workspaceId: $workspaceId, id: $id, force: $force) }","variables":{"force":true,"id":"w1","workspaceId":"$lookup:workspaceId"},"confirm":"Delete w1 from $lookup:workspace?","confirmUnsure":true}`,
		"widget delete w1 --workspace w --dry-run":                                 `{"operation":"deleteWidget","kind":"mutation","document":"mutation($workspaceId: ID!, $id: ID!, $force: Boolean) { deleteWidget(workspaceId: $workspaceId, id: $id, force: $force) }","variables":{"id":"w1","workspaceId":"w"},"confirm":"Delete w1 from w?"}`,
		"widget delete draft-1 --workspace w --dry-run":                            `{"operation":"deleteWidget","kind":"mutation","document":"mutation($workspaceId: ID!, $id: ID!, $force: Boolean) { deleteWidget(workspaceId: $workspaceId, id: $id, force: $force) }","variables":{"id":"draft-1","workspaceId":"w"}}`,
		"variable set DB --value-stdin --dry-run":                                  `{"operation":"setVariable","kind":"mutation","document":"mutation($projectId: ID!, $key: String!, $value: String!) { setVariable(projectId: $projectId, key: $key, value: $value) { key value secret } }","variables":{"key":"DB","projectId":"p-main","value":"[redacted]"}}`,
		"report render r1 --output x --dry-run":                                    `{"operation":"renderReport","kind":"query","document":"query($id: ID!, $output: String!) { renderReport(id: $id, output: $output) }","variables":{"id":"r1","output":"x"}}`,
		"api graphql --query {a} --dry-run":                                        `{"kind":"query","document":"{a}","variables":{}}`,
		"init x -n A --dry-run --yes":                                              "init {Dir:x Force:false Name:A} dry=true",
		"widget get w1 --workspace w --select id --dry-run":                        `{"operation":"widget","kind":"query","document":"query($workspaceId: ID!, $id: ID!) { widget(workspaceId: $workspaceId, id: $id) { id } }","variables":{"id":"w1","workspaceId":"w"}}`,
		"event list --workspace w --select kind --limit 3 --dry-run --after zebra": `{"operation":"events","kind":"query","document":"query($filter: EventFilter, $page: PageInput) { events(filter: $filter, page: $page) { items { kind } next } }","variables":{"filter":{"workspaceId":"w"},"page":{"after":"zebra","limit":3}}}`,
	} {
		s := &session{t: t, stdin: strings.NewReader(sentinel)}
		if code := s.run(strings.Fields(line)...); code != 0 || s.stdout.String() != want+"\n" || len(s.requests) > 0 {
			t.Errorf("%s: exit %d, %d requests %s\ngot  %swant %s", line, code, len(s.requests), s.stderr.String(), s.stdout.String(), want)
		}
	}
}

// A person is asked on a terminal and nowhere else, and only a yes is one.
func TestQuestions(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		stdin string
		args  []string
		mask  bool
		exit  int
	}{
		"yes":                 {stdin: "y\n"},
		"YES":                 {stdin: "Yes\r\n"},
		"no":                  {stdin: "n\n", exit: 10},
		"nothing":             {stdin: "", exit: 10},
		"for a program":       {stdin: "y\n", args: []string{"--json"}, exit: 10},
		"-o json":             {stdin: "y\n", args: []string{"-o", "json"}, exit: 10},
		"in the mask mode":    {stdin: "y\n", mask: true, exit: 10},
		"--yes=false and yes": {stdin: "y\n", args: []string{"--yes=false"}},
	} {
		s := &session{t: t, stdin: strings.NewReader(c.stdin), in: true, err: true, mask: c.mask}
		code := s.run(append([]string{"widget", "delete", "w\x1b[2J1"}, c.args...)...)
		if code != c.exit || (len(s.sent()) == 1) != (c.exit == 0) {
			t.Errorf("%s: exit %d, %d requests; want %d\n%s", name, code, len(s.sent()), c.exit, s.stderr.String())
		}
		if strings.Contains(s.stderr.String(), "\x1b") {
			t.Errorf("%s: the question acts on the terminal: %q", name, s.stderr.String())
		}
	}
	s := &session{t: t, stdin: strings.NewReader("hush-hush\n"), in: true}
	if code := s.run("variable", "set", "DB"); code != 0 || s.sent()[0].Variables["value"] != "hush-hush" || !strings.Contains(s.stderr.String(), "value: ") {
		t.Errorf("a typed secret: exit %d %s", code, s.stderr.String())
	}
}

func TestHandlers(t *testing.T) {
	t.Parallel()
	for line, want := range map[string]string{
		"init":                               `missing --name`,
		"init d --force -n A -y":             "init {Dir:d Force:true Name:A} dry=false\n",
		"run --keep-env -- ls --yes -x":      "run {KeepEnv:true Passthrough:[ls --yes -x]}\n",
		"status --project p -y":              `{"project":"p","workspace":"ws1"}` + "\n",
		"status -o table":                    "PROJECT  WORKSPACE\nmain     ws1\n",
		"status --jq .workspace":             "\"ws1\"\n",
		"version --yes":                      "1.0\n",
		"fails":                              "plain failure",
		"version x":                          "acme version takes no words",
		"--retries x version":                "the value of --retries does not fit",
		"describe --json --llms":             "takes no COMMAND",
		"describe nope":                      `unknown command "nope"`,
		"describe Zq7_Pasted":                "unknown command for acme",
		"help nope":                          `unknown command "nope"`,
		"help widget nope":                   `unknown command "nope" for acme widget`,
		"Zq7_Pasted":                         "unknown command for acme",
		"widget Zq7_Pasted":                  "unknown command for acme widget",
		"api graphql --query {viewer{id}}":   `{"viewer":{"id":"u1"}}` + "\n",
		"api graphql --query {a} --project=": "does not use --project",
	} {
		s := &session{t: t}
		code := s.run(strings.Fields(line)...)
		if strings.HasSuffix(want, "\n") {
			if code != 0 || s.stdout.String() != want {
				t.Errorf("%s: exit %d %q %s", line, code, s.stdout.String(), s.stderr.String())
			}
			continue
		}
		if code == 0 || !strings.Contains(s.failure().Message, want) {
			t.Errorf("%s: exit %d %s", line, code, s.stderr.String())
		}
	}
}

// A wrapper that calls next twice does not send a change twice.
func TestWrapperSendsOnce(t *testing.T) {
	t.Parallel()
	s := &session{t: t, code: func(c *cmdlist.Code) {
		c.Whoami = func(_ *commands.Ctx, _ cmdlist.WhoamiArgs, next func() error) error {
			if err := next(); err != nil {
				return err
			}
			return next()
		}
	}}
	if code := s.run("whoami"); code != 1 || len(s.requests) != 1 || s.failure().Code != "internal" {
		t.Errorf("exit %d, %d requests: %s", code, len(s.requests), s.stderr.String())
	}
}

// A handler's own requests: a dry run prints what it knows and sends nothing,
// and a partial answer is the result and its error.
func TestDo(t *testing.T) {
	t.Parallel()
	handler := func(got *cmdlist.WidgetGetResult, failed *error) func(*cmdlist.Code) {
		return func(code *cmdlist.Code) {
			code.RunCommand = func(c *commands.Ctx, _ cmdlist.RunInput) error {
				info, err := commands.Lookup(c, cmdlist.WorkspaceInfoOp, cmdlist.WorkspaceInfoVars{})
				if err != nil {
					return err
				}
				*got, *failed = commands.Do(c, cmdlist.WidgetGetOp, cmdlist.WidgetGetVars{WorkspaceID: info.Workspace.ID, ID: "w1"})
				return *failed
			}
			code.StatusCommand = func(c *commands.Ctx, _ cmdlist.StatusInput) error {
				return commands.ErrDryRun
			}
		}
	}
	var got cmdlist.WidgetGetResult
	var failed error
	s := &session{t: t, code: handler(&got, &failed)}
	if code := s.run("run", "--", "x"); code != 0 || got.Owner.Name != "Bo" || *got.Color != cmdlist.ColorRed {
		t.Errorf("exit %d %s: %+v", code, s.stderr.String(), got)
	}
	s = &session{t: t, code: handler(&got, &failed), answer: func(a asked) string {
		if a.field() == "widget" {
			return `{"data":{"widget":` + widgetJSON + `},"errors":[{"message":"no owner"}]}`
		}
		return ""
	}}
	got = cmdlist.WidgetGetResult{}
	if code := s.run("run", "--", "x"); code != 11 || got.Name != "Gear" {
		t.Errorf("a partial answer: exit %d %+v", code, got)
	}
	s = &session{t: t, code: handler(&got, &failed), answer: func(a asked) string {
		if a.field() == "widget" {
			return data("widget", `{"id":"w1","name":null,"createdAt":"x","tags":[]}`)
		}
		return ""
	}}
	if code := s.run("run", "--", "x"); code != 1 || !strings.Contains(s.failure().Message, "data.name is null") {
		t.Errorf("an answer with a hole: exit %d %s", code, s.stderr.String())
	}
	s = &session{t: t, code: handler(&got, &failed)}
	if code := s.run("status"); code != 1 || s.failure().Code != "internal" {
		t.Errorf("ErrDryRun without a dry run: exit %d %s", code, s.stderr.String())
	}
}

// A lookup is sent once a run, whatever becomes of its answer.
func TestLookupIsShared(t *testing.T) {
	t.Parallel()
	s := &session{t: t}
	if s.run("widget", "delete", "w1", "-y"); len(s.requests) != 2 {
		t.Errorf("%d requests, want one lookup and the change: %s", len(s.requests), s.stderr.String())
	}
}

func TestSilentExits(t *testing.T) {
	t.Parallel()
	for want, fail := range map[int]func() error{
		7:   func() error { return commands.SilentExit(7) },
		3:   func() error { return commands.PassExit(exec.Command("sh", "-c", "exit 3").Run()) },
		143: func() error { return commands.PassExit(exec.Command("sh", "-c", "kill -TERM $$").Run()) },
	} {
		s := &session{t: t, code: func(c *cmdlist.Code) {
			c.RunCommand = func(*commands.Ctx, cmdlist.RunInput) error { return fail() }
		}}
		if code := s.run("run", "--", "x"); code != want || s.stderr.Len() > 0 {
			t.Errorf("exit %d %q, want a silent %d", code, s.stderr.String(), want)
		}
	}
}

// failingWriter fails each write with an error.
type failingWriter struct{ err error }

func (w failingWriter) Write([]byte) (int, error) { return 0, w.err }

func TestStdoutThatFails(t *testing.T) {
	t.Parallel()
	for err, want := range map[error]int{syscall.EPIPE: 0, syscall.ENOSPC: 12} {
		s := &session{t: t, stdoutTo: failingWriter{err}}
		if code := s.run("widget", "get", "w1"); code != want || (s.stderr.Len() == 0) != (want == 0) {
			t.Errorf("%v: exit %d %s", err, code, s.stderr.String())
		}
		// A handler that drops the error of its write.
		s = &session{t: t, stdoutTo: failingWriter{err}, code: func(c *cmdlist.Code) {
			c.RunCommand = func(c *commands.Ctx, _ cmdlist.RunInput) error {
				_, _ = c.Stdout.Write([]byte("x"))
				return nil
			}
		}}
		if code := s.run("run", "--", "x"); code != want {
			t.Errorf("%v, dropped: exit %d %s", err, code, s.stderr.String())
		}
		s = &session{t: t, stdoutTo: failingWriter{err}, answer: func(asked) string {
			return `{"data":{"widget":` + widgetJSON + `},"errors":[{"message":"no owner"}]}`
		}}
		if code := s.run("widget", "get", "w1", "--workspace", "w"); code != want || want != 0 && !strings.Contains(s.stderr.String(), "the answer was not whole: no owner") {
			t.Errorf("%v, a partial answer: exit %d %s", err, code, s.stderr.String())
		}
		s = &session{t: t, stdoutTo: failingWriter{err}}
		if code := s.run("widget", "get", "w1", "--dry-run"); code != want || want != 0 && !strings.Contains(s.stderr.String(), "no request was sent") {
			t.Errorf("%v, dry run: exit %d %s", err, code, s.stderr.String())
		}
	}
}

// Every flag of a command, alone and with each other one, is sent, changes the
// output or is refused: none is dropped.
func TestEveryPairOfFlags(t *testing.T) {
	t.Parallel()
	const nothing = "does nothing"
	for command, c := range map[string]struct {
		args  []string
		flags map[string]string // flag to what it must leave: a piece of the request, or of the output's side
	}{
		"widget list": {flags: map[string]string{
			"--color=RED": `"color":"RED"`, "--tags=x": `"tags":["x"]`, "--created-after=1h": `"createdAfter":"2026-01-10T11:00:00Z"`, "--first=2": `"first":2`,
			"--after=c": `"after":"c"`, "--limit=1": `"first":1`, "--all": `"first":100`, "--filter-json={\"color\":\"BLUE\"}": `"color":"BLUE"`, "--workspace=w": `"workspaceId":"w"`, "--select=id": `{ id }`, "--dry-run": "",
		}},
		"widget share": {args: []string{"w1", "-y"}, flags: map[string]string{
			"--public": `"visibility":"PUBLIC"`, "--notify=false": `"silent":true`, "--days=1": `"days":1`, "--tags=q": `"tags":["q"]`, "--id=w2": "refused", "--select=id": `{ id }`, "--dry-run": "",
		}},
		"variable import": {args: []string{"--items", "@FILE", "-y"}, flags: map[string]string{"--mode=REPLACE": `"mode":"REPLACE"`, "--project=x": `"projectId":"p-x"`, "--select=key": `{ key }`, "--workspace=w": "refused"}},
		"report list":     {flags: map[string]string{"--page-no=3": `"pageNo":3`, "--page-size=4": `"pageSize":4`, "--all": nothing, "--limit=2": nothing}},
	} {
		file := tempFile(t, `[{"key":"A","value":"b"}]`)
		for a, wantA := range c.flags {
			for b, wantB := range c.flags {
				args := append(strings.Fields(command), c.args...)
				args = append(args, a)
				if a != b {
					args = append(args, b)
				}
				for i := range args {
					args[i] = strings.Replace(args[i], "@FILE", "@"+file, 1)
				}
				s := &session{t: t}
				code := s.run(args...)
				if code == 2 {
					continue // refused
				}
				seen := s.stdout.String()
				for _, r := range s.sent() {
					seen += r.Query + " " + jsonText(r.Variables)
				}
				for flag, want := range map[string]string{a: wantA, b: wantB} {
					switch {
					case want == "refused":
						t.Errorf("%v runs, and %s does nothing there", args, flag)
					case want == nothing || flag == "--first=2" && strings.Contains(a+b, "--limit=1") || flag == "--all" && strings.Contains(a+b, "=") || flag == "--limit=1" && strings.Contains(a+b, "--all"):
					case code != 0 || !strings.Contains(seen, want):
						t.Errorf("%v: exit %d, %s left no %s: %s%s", args, code, flag, want, seen, s.stderr.String())
					}
				}
				if strings.Contains(a+b, "--dry-run") && len(s.requests) > 0 {
					t.Errorf("%v sent a request", args)
				}
			}
		}
	}
}

// The generated page and the description come with the app's own facts.
func TestDescribe(t *testing.T) {
	t.Parallel()
	page, err := os.ReadFile("internal/sample/cmdlist/llms.txt")
	if err != nil {
		t.Fatal(err)
	}
	s := &session{t: t}
	if s.run("describe", "--llms"); s.stdout.String() != string(page) {
		t.Error("describe --llms is not llms.txt")
	}
	ends := `"exitCodes":{"0":"ok","1":"api_error","2":"usage","3":"unauthenticated","4":"forbidden","5":"not_found","6":"conflict","7":"rate_limited","8":"unavailable","9":"schema_mismatch","10":"confirmation_required","11":"partial","12":"output_failed","70":"locked","130":"interrupted"},"subCodes":{"11":["paging_loop","paging_cut","paging_capped"]}`
	list := `"flags":[{"flag":"environment","short":"e","arg":"environmentId","type":"ID","kind":"string","doc":"(from the app when left out)"}],"filled":["projectId","environmentId"],"runnerFlags":[{"key":"output","flag":"output","short":"o"}`
	for line, says := range map[string][]string{
		"": {`"version":"1.2.3"`, `"widget get"`, `"flags":[{"flag":"-o, --output","doc":"output format"}`},
		// One command, by any of its names, with the types it takes alone.
		"var list":        {`{"app":"acme","version":"1.2.3","command":{"name":"variable list","kind":"query","operation":"variables",`, list, `"confirm":null`, `"secretPaths":[".[].value"],"secrets":"mask"}`},
		"variable":        {`"command":{"name":"variable","aliases":["variables","var"],"kind":"group","summary":"Variables of a project","commands":["export","import","list","set"],"runs":"variable list",` + list},
		"variable import": {`"inputs":{"VariableInput":{`, `"enums":{"ImportMode":["MERGE","REPLACE"]}`, `"confirm":{"message":"Replace every variable?","asks":"sometimes","if":"ReplacesAll"}`},
		"variable set":    {`"positional":["key"]`, `{"flag":"value-stdin","arg":"value","type":"String","kind":"bool","valueKind":"string","requiredWithoutTerminal":true,"secret":true,`},
		"widget list":     {`"paging":{"style":"relay","limit":"first","cursor":"after","items":".nodes","max":250,"pageSize":100,"maxItems":10000}`, `"columns":[{"title":"ID","path":".id"}`, `{"title":"TAGS"}`},
		"run":             {`"kind":"custom","custom":{"mode":"add","passthrough":true}`},
		// What the generator does not know is read from the program.
		"api graphql": {`"command":{"name":"api graphql","kind":"builtin","summary":"Send a GraphQL document; prints the data object","doc":"Sends any`, `{"flag":"query","type":"string","doc":"the document"}`, `"runnerFlags":[{"key":"output","flag":"output","short":"o"},{"key":"json","flag":"json"},{"key":"jq","flag":"jq"},{"key":"yes","flag":"yes","short":"y"},{"key":"dry-run","flag":"dry-run"}`, `"output":{"formats":["json","table","yaml"]}`},
		"api":         {`"kind":"builtin"`, `"commands":["graphql"]`},
		"describe":    {`"kind":"builtin"`, `{"flag":"llms","type":"bool","doc":"the llms.txt page"}`},
		"version":     {`"command":{"name":"version","kind":"app",`},
	} {
		s := &session{t: t}
		if code := s.run(append([]string{"describe", "--json"}, strings.Fields(line)...)...); code != 0 {
			t.Errorf("describe %s: exit %d: %s", line, code, s.stderr.String())
		}
		for _, text := range append(says, ends, `"appFlags":[{"flag":"project","kind":"string","doc":"the project"}`) {
			if !strings.Contains(s.stdout.String(), text) {
				t.Errorf("describe %s does not say %s:\n%s", line, text, s.stdout.String())
			}
		}
		if line != "" && strings.Contains(s.stdout.String(), `"commands":[{`) {
			t.Errorf("describe %s has more than one command: %s", line, s.stdout.String())
		}
	}
}

// A flag nobody has is named without what was typed after it in one word: that
// may be a secret.
func TestUnknownFlagHidesItsValue(t *testing.T) {
	t.Parallel()
	s := &session{t: t}
	if code := s.run("widget", "get", "--pin zz7"); code != 2 || strings.Contains(s.stderr.String(), "zz7") || !strings.Contains(s.stderr.String(), "--pin") {
		t.Errorf("exit %d: %s", code, s.stderr.String())
	}
}

// panicking is a stream of the app's own with a bug.
type panicking struct{}

func (panicking) Read([]byte) (int, error)  { panic("a bug in the reader") }
func (panicking) Write([]byte) (int, error) { panic("a bug in the writer") }

// A panic of the app's stream ends the run with an error line: it happens on
// another goroutine, where nothing else would catch it.
func TestStreamsThatPanic(t *testing.T) {
	t.Parallel()
	s := &session{t: t, stdin: panicking{}}
	if code := s.run("api", "graphql", "--file", "-"); code != 1 || s.failure().Code != "internal" || !strings.Contains(s.stderr.String(), "Go code panicked") {
		t.Errorf("stdin: exit %d %s", code, s.stderr.String())
	}
	s = &session{t: t, stdoutTo: panicking{}}
	if code := s.run("widget", "get", "w1"); code != 12 || !strings.Contains(s.stderr.String(), "Go code panicked") {
		t.Errorf("stdout: exit %d %s", code, s.stderr.String())
	}
}
