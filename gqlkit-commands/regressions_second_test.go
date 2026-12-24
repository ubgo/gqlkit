package commands_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/sample/cmdlist"
)

// Findings of the second blind test of the rewrite, P7 to P14, each through
// whole command lines.

// P14: the status of a failed lookup was dropped where its answer had data, and
// a script saw 1 for a login that ran out.
func TestRegressionTheStatusOfALookup(t *testing.T) {
	t.Parallel()
	for status, want := range map[int]int{200: 1, 400: 1, 401: 3, 403: 4, 404: 5, 409: 6, 429: 7, 500: 8, 503: 8} {
		var exits [2]int
		for i, found := range []string{`null`, `{"workspace":{"id":"ws1","name":"W"}}`} {
			s := &session{t: t, status: status, answer: func(asked) string {
				return `{"data":` + found + `,"errors":[{"message":"no"}]}`
			}}
			exits[i] = s.run("widget", "delete", "draft-1", "-y")
			if len(s.sent()) > 0 {
				t.Errorf("%d: the change was sent", status)
			}
		}
		if exits != [2]int{want, want} {
			t.Errorf("a lookup with status %d: exit %d without data and %d with it, want %d", status, exits[0], exits[1], want)
		}
	}
}

// P7: a wrapper that drops the error of next and calls it again was told of the
// second call, and the reason why the request failed was lost.
func TestRegressionNextAfterAFailure(t *testing.T) {
	t.Parallel()
	var first, second error
	s := &session{t: t, status: 503, code: func(c *cmdlist.Code) {
		c.Whoami = func(_ *commands.Ctx, _ cmdlist.WhoamiArgs, next func() error) error {
			first, second = next(), next()
			return second
		}
	}, answer: func(asked) string { return `{"errors":[{"message":"busy"}]}` }}
	if code := s.run("whoami"); code != 8 || len(s.requests) != 1 || first == nil || !errors.Is(second, first) || s.failure().Message != "busy" {
		t.Errorf("exit %d, %d requests, %v and %v: %s", code, len(s.requests), first, second, s.stderr.String())
	}
}

// L: a file saved with a byte order mark gave a secret that starts with it, and
// a sign-in that fails for no reason one can see. A text is sent as it is.
func TestRegressionASecretWithAByteOrderMark(t *testing.T) {
	t.Parallel()
	const mark = "\ufeff"
	for stdin, want := range map[string]string{
		mark + sentinel: sentinel, mark + sentinel + "\r\n": sentinel, mark + mark + sentinel: mark + sentinel, sentinel + mark: sentinel + mark, mark + "\n": "", mark: "",
	} {
		for _, line := range []string{
			"widget create --name A --signing-key-stdin", "api graphql --query mutation($v:String){createWidget(input:{signingKey:$v}){id}} --var-stdin v",
		} {
			s := &session{t: t, stdin: strings.NewReader(stdin)}
			code, sent := s.run(append(strings.Fields(line), "--jq=1")...), ""
			for _, a := range s.sent() {
				sent += jsonText(a.Variables)
			}
			if want == "" && (code != 2 || sent != "" || !strings.Contains(s.failure().Message, "stdin is empty")) || want != "" && (code != 0 || !strings.Contains(sent, `:`+jsonText(want))) {
				t.Errorf("%s with %q: exit %d, sent %q: %s", line, stdin, code, sent, s.stderr.String())
			}
		}
	}
	s := &session{t: t}
	if code := s.run("widget", "create", "--name="+mark+"A"); code != 0 || !strings.Contains(jsonText(s.sent()[0].Variables), jsonText(mark+"A")) {
		t.Errorf("a text: exit %d, %s", code, s.stderr.String())
	}
}

// P32: an empty word as the command (an unset "$CMD") printed the help, exit 0.
func TestRegressionAnEmptyCommand(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		args []string
		exit int
		says string
	}{
		{[]string{""}, 2, "unknown command for acme;"},
		{[]string{"", ""}, 2, "unknown command for acme;"},
		{[]string{"--workspace", "x", ""}, 2, "unknown command for acme;"},
		{[]string{"", "--help"}, 2, "unknown command for acme;"},
		{[]string{"", "widget", "list"}, 2, "unknown command for acme;"},
		{[]string{"", "widget"}, 2, "unknown command for acme;"},
		{[]string{"", "version"}, 2, "unknown command for acme;"},
		{[]string{"", "describe"}, 2, "unknown command for acme;"},
		{[]string{"", "nope"}, 2, ""},
		{[]string{"--", ""}, 2, "unknown command for acme;"},
		{[]string{"--", "nope"}, 2, `unknown command \"nope\" for acme;`},
		{[]string{"--", "widget", "list"}, 2, `unknown command \"widget\" for acme;`},
		{[]string{"--workspace", "x", "--", "widget"}, 2, "for acme;"},
		{[]string{"widget", "--", ""}, 2, "unknown command for acme widget;"},
		{[]string{"widget", "--", "x"}, 2, `unknown command \"x\" for acme widget;`},
		{[]string{"widget", "--", "list"}, 2, "for acme widget;"},
		{[]string{"help", "--", "nope"}, 2, "for acme;"},
		{[]string{"completion", "--", "x"}, 2, "for acme completion;"},
		{[]string{"--"}, 0, ""},
		{[]string{"widget", "--"}, 0, ""},
		{[]string{"help", "--", "widget"}, 0, ""},
		{[]string{"widget", "get", "--", "--w1"}, 0, ""},
		{[]string{"--workspace", "x", "run", "--", "tool", "--", "x"}, 0, ""},
		{[]string{"widget", ""}, 2, "unknown command for acme widget;"},
		{[]string{"widget", "", "list"}, 2, "unknown command for acme widget;"},
		{[]string{"widget", "", "get", "w1"}, 2, "unknown command for acme widget;"},
		{[]string{"api", "", "graphql", "--query", "{x}"}, 2, "unknown command for acme api;"},
		{[]string{"completion", ""}, 2, "unknown command for acme completion;"},
		{[]string{"help", ""}, 2, "unknown command for acme;"},
		{[]string{"help", "", "widget"}, 2, ""},
		{[]string{"help", "widget", ""}, 2, "unknown command for acme widget;"},
		{[]string{"widget", "get", ""}, 2, ""},
		{[]string{"widget", "list", ""}, 2, ""},
		{[]string{}, 0, ""},
		{[]string{"help"}, 0, ""},
		{[]string{"widget"}, 0, ""},
		{[]string{"widget", "list", "--after", ""}, 0, ""},
		{[]string{"widget", "create", "--name", ""}, 0, ""},
		{[]string{"__complete", "widget", ""}, 0, ""},
		{[]string{"__complete", ""}, 0, ""},
		{[]string{"run", "--", "tool", ""}, 0, ""},
	} {
		s := &session{t: t}
		code := s.run(c.args...)
		if code != c.exit || !strings.Contains(s.stderr.String(), c.says) || code == 2 && (s.stdout.Len() > 0 || len(s.requests) > 0) {
			t.Errorf("%q: exit %d, want %d and %q; printed %q: %s", c.args, code, c.exit, c.says, s.stdout.String(), s.stderr.String())
		}
	}
}

// P10: "0d" was the day of London: in New York it was tomorrow from 19:00 on.
func TestRegressionTheDayOfTheClock(t *testing.T) {
	t.Parallel()
	zone := func(name string) *time.Location {
		z, err := time.LoadLocation(name)
		if err != nil {
			t.Skip(err)
		}
		return z
	}
	newYork, berlin := zone("America/New_York"), zone("Europe/Berlin")
	for _, c := range []struct {
		now       time.Time
		age, want string
	}{
		{time.Date(2026, 1, 10, 22, 30, 0, 0, newYork), "0d", "2026-01-10"},
		{time.Date(2026, 1, 10, 22, 30, 0, 0, newYork), "1d", "2026-01-09"},
		{time.Date(2026, 1, 10, 22, 30, 0, 0, newYork), "+1d", "2026-01-11"},
		{time.Date(2026, 1, 10, 22, 30, 0, 0, newYork), "+2h", "2026-01-11"},
		{time.Date(2026, 1, 11, 0, 30, 0, 0, berlin), "0d", "2026-01-11"},
		{time.Date(2026, 1, 11, 0, 30, 0, 0, berlin), "1w", "2026-01-04"},
		{time.Date(2026, 1, 11, 0, 30, 0, 0, berlin), "1h", "2026-01-10"},
		{time.Date(2026, 1, 10, 22, 30, 0, 0, time.UTC), "0d", "2026-01-10"},
		// The clocks changed on March 8 and March 29: a day of 23 hours.
		{time.Date(2026, 3, 9, 0, 30, 0, 0, newYork), "1d", "2026-03-08"},
		{time.Date(2026, 3, 30, 0, 30, 0, 0, berlin), "1d", "2026-03-29"},
		{time.Date(2026, 11, 1, 23, 30, 0, 0, newYork), "1d", "2026-10-31"},
		{time.Date(2026, 10, 31, 23, 30, 0, 0, newYork), "+1d", "2026-11-01"},
		// A full time names its day.
		{time.Date(2026, 1, 10, 22, 30, 0, 0, newYork), "2026-01-31T23:30:00-05:00", "2026-01-31"},
		{time.Date(2026, 1, 10, 22, 30, 0, 0, newYork), "2026-01-31T00:30:00+09:00", "2026-01-31"},
		{time.Date(2026, 1, 10, 22, 30, 0, 0, newYork), "2026-01-31", "2026-01-31"},
	} {
		var errs strings.Builder
		app, err := commands.New(&cobra.Command{Use: "acme"}, commands.Settings{Name: "acme"}, commands.Options{
			Stdin: strings.NewReader(""), Stdout: &errs, Stderr: &errs, Now: func() time.Time { return c.now },
			Send: func(context.Context, *cobra.Command, commands.Request) (*commands.Response, error) {
				return nil, errors.New("no request here")
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		cmd, day, at := &cobra.Command{Use: "do"}, "", ""
		on, since := commands.DateFlag(cmd, "on", ""), commands.TimeFlag(cmd, "since", "")
		app.Run(cmd, func(*commands.Ctx, []string) error {
			d, _, wrong := on.Get()
			s, _, failed := since.Get()
			day, at = string(d), string(s)
			return errors.Join(wrong, failed)
		})
		if err := app.Add(cmd); err != nil {
			t.Fatal(err)
		}
		if code := app.Execute([]string{"do", "--on=" + c.age, "--since=" + c.age}); code != 0 || day != c.want {
			t.Errorf("--on %s at %s is %q, want %s (%s)", c.age, c.now, day, c.want, errs.String())
		}
		if len(c.age) < 5 && !strings.HasSuffix(at, "Z") {
			t.Errorf("--since %s at %s is %q, not in UTC", c.age, c.now, at)
		}
	}
}

// P11: with NAME unset, --name $NAME --dry-run named a widget "--dry-run" and
// ran for real. A flag is no value of the flag before it.
func TestRegressionAFlagAsAValue(t *testing.T) {
	t.Parallel()
	for line, want := range map[string]struct {
		exit int
		says string
	}{
		"widget create --name --dry-run":           {2, "write --name=--dry-run"},
		"widget create --name --workspace=x":       {2, "write --name=--workspace=x"},
		"widget create --name --nmae":              {2, "--name has no value"},
		"widget create --name -h":                  {2, "write --name=-h"},
		"widget share w1 --tags -y":                {2, "write --tags=-y"},
		"widget list -o --all":                     {2, "write --output=--all"},
		"widget list --jq --all":                   {2, "write --jq=--all"},
		"widget get w1 --workspace --dry-run":      {2, "write --workspace=--dry-run"},
		"--workspace --dry-run widget get w1":      {2, ""},
		"widget create --name":                     {2, "flag needs an argument"},
		"widget create --name=--dry-run":           {0, `"name":"--dry-run"`},
		"widget create --name -x":                  {0, `"name":"-x"`},
		"widget create --name -":                   {0, `"name":"-"`},
		"widget create --name -5":                  {0, `"name":"-5"`},
		"widget get -- --dry-run":                  {0, `"--dry-run"`},
		"widget list --created-after -7d":          {0, `"createdAfter":"2026-01-03T12:00:00Z"`},
		"run --project a -- tool --name --dry-run": {0, ""},
	} {
		s := &session{t: t}
		code := s.run(strings.Fields(line)...)
		sent := ""
		for _, a := range s.sent() {
			b, _ := json.Marshal(a.Variables)
			sent += string(b)
		}
		if code != want.exit || code == 2 && (sent != "" || !strings.Contains(s.stderr.String(), want.says)) || code == 0 && !strings.Contains(sent, want.says) {
			t.Errorf("%s: exit %d, want %d and %q: %s%s", line, code, want.exit, want.says, sent, s.stderr.String())
		}
	}
}
