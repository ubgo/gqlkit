package commands

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// errLineExit is the app's own exit code of the error-line sweep.
const errLineExit = 70

// errLineEnv is the shop with an app exit code (70, card_expired) and a
// custom command, probe, with int, bool and string flags whose handler
// the run chooses: it fails as handler says.
func errLineEnv(t *testing.T, handler func(c *Ctx) error) *env {
	t.Helper()
	e := newEnv(t, genList(t, shopSDL, with(func(m *commandgen.Model) error {
		m.Errors.Exact["card_expired"] = errLineExit
		m.Errors.Exits = map[string]string{fmt.Sprint(errLineExit): "card_expired"}
		m.Add(&commandspec.Command{Name: "probe", Kind: commandspec.KindCustom, Summary: "Probe the error line", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, MoreArgs: true, Flags: map[string]*commandspec.CustomFlag{
			"n": {Type: commandspec.CustomFlagInt, Doc: "a count"},
			"b": {Type: commandspec.CustomFlagBool, Doc: "a switch"},
			"s": {Type: commandspec.CustomFlagString, Doc: "a text"},
		}}})
		return nil
	})...))
	e.token = "tok_123"
	e.appValues = map[string]string{"workspaceId": "ws_7", "project": "shop-api"}
	e.setup = func(a *App) {
		a.Handle("probe", func(c *Ctx) error {
			if handler == nil {
				return nil
			}
			return handler(c)
		})
	}
	return e
}

// echoedAs answers a field with an error whose message repeats the whole
// request (its variables), as servers do in validation errors, and the
// sentinel s, and data when data is set.
func echoedAs(e *env, s, field string, status int, code, data string) {
	e.fake.handlers[field] = func(r gqlReq) (int, string, map[string]string) {
		vars := strings.ReplaceAll(r.Raw, `"`, `'`)
		body := `{"errors":[{"message":"bad request ` + vars + ` for ` + s + `","extensions":{"code":"` + code + `"},"path":["` + field + `"]}]`
		if data != "" {
			body += `,"data":{"` + field + `":` + data + `}`
		}
		return status, body + "}", nil
	}
}

// orderOf is an order whose every text is s.
func orderOf(s string) string {
	return `{"id":"` + s + `","number":"` + s + `","status":"PAID","total":1,"customer":{"id":"` + s + `","email":"` + s + `","name":"` + s + `"},"createdAt":"2026-12-19T09:00:00Z"}`
}

// The error stage's behaviour guard: the sentinel stands in every argv
// word a run takes (a whole word, glued `--flag=VALUE`, `"--flag VALUE"`,
// a short cluster), in stdin, in what the app's code and the server say
// back, and in every text of the answers; at least one run ends with each
// exit code (0 to 12, an app code, 130), through each kind of error line:
// the runner's own, a library's (pflag, cobra, gojq, strconv), the
// server's (GraphQL and HTTP errors that repeat the request), the app's
// (Exit, a plain error, a Sender's), and a printing failure. No stderr may
// hold the sentinel; stdout only where printing it is the command's job.
//
// D1 (blind test 3): the sweep runs again with a sentinel shaped like a
// command name, which the scrub used to keep; only "usage: command" may
// name it then (an unknown command word that is no other value).
func TestErrorLinesNeverRepeatAValue(t *testing.T) {
	matrix(t)
	t.Parallel()
	errorLineSweep(t, echoSentinel)
	errorLineSweep(t, "zq9-sentinel-x")
}

// errorLineSweep is TestErrorLinesNeverRepeatAValue's sweep with the
// sentinel s.
func errorLineSweep(t *testing.T, s string) {
	sentinelOrder := orderOf(s)
	echoed := func(e *env, field string, status int, code, data string) { echoedAs(e, s, field, status, code, data) }
	type sweep struct {
		name  string
		exit  int
		stdin string
		setup func(e *env)
		// handler is probe's.
		handler func(c *Ctx) error
		args    []string
	}
	runs := []sweep{
		{name: "success", exit: commandspec.ExitOK, setup: func(e *env) { e.fake.on("order", sentinelOrder) }, args: []string{"order", "get", s}},
		{name: "server error", exit: commandspec.ExitAPIError, setup: func(e *env) { echoed(e, "order", 200, "MOCK_FAILURE", "") }, args: []string{"order", "get", s}},
		{name: "handler plain error", exit: commandspec.ExitAPIError, handler: func(c *Ctx) error { return fmt.Errorf("boom on %s", c.Flags.String("s")) }, args: []string{"probe", "--s=" + s}},
		{name: "handler library error", exit: commandspec.ExitAPIError, handler: func(c *Ctx) error {
			var n int
			_, err := fmt.Sscanf(c.Args[0], "%d", &n)
			return err
		}, args: []string{"probe", s}},
		{name: "usage: enum", exit: commandspec.ExitUsage, args: []string{"order", "list", "--status", s}},
		{name: "usage: glued", exit: commandspec.ExitUsage, args: []string{"order", "list", "--first=" + s}},
		{name: "usage: one word", exit: commandspec.ExitUsage, args: []string{"order", "list", "--first " + s}},
		{name: "usage: cluster", exit: commandspec.ExitUsage, args: []string{"order", "list", "-Q" + s}},
		{name: "usage: custom int", exit: commandspec.ExitUsage, args: []string{"probe", "--n", s}},
		{name: "usage: custom bool", exit: commandspec.ExitUsage, args: []string{"probe", "--b=" + s}},
		{name: "usage: api var", exit: commandspec.ExitUsage, args: []string{"api", "graphql", "--query", "{ me { id } }", "--var", s}},
		{name: "usage: api var name", exit: commandspec.ExitUsage, args: []string{"api", "graphql", "--query", "{ me { id } }", "--var", s + "-x=1"}},
		{name: "usage: stdin JSON", exit: commandspec.ExitUsage, stdin: `{"title":` + s + `}`, args: []string{"product", "create", "--input-json", "-"}},
		{name: "usage: format", exit: commandspec.ExitUsage, args: []string{"order", "get", "o_1", "-o", s}},
		{name: "usage: file", exit: commandspec.ExitUsage, args: []string{"api", "graphql", "--file", "/nonexistent/" + s}},
		{name: "usage: jq", exit: commandspec.ExitUsage, args: []string{"order", "get", "o_1", "--jq", ".[" + s}},
		{name: "usage: command", exit: commandspec.ExitUsage, args: []string{"order", s}},
		{name: "usage: count", exit: commandspec.ExitUsage, args: []string{"order", "get", "o_1", s}},
		{name: "unauthenticated", exit: commandspec.ExitUnauthenticated, setup: func(e *env) { echoed(e, "order", 401, "", "") }, args: []string{"order", "get", s}},
		{name: "forbidden", exit: commandspec.ExitForbidden, setup: func(e *env) { echoed(e, "order", 403, "", "") }, args: []string{"order", "get", s}},
		{name: "not found mapped", exit: commandspec.ExitNotFound, setup: func(e *env) { echoed(e, "order", 200, "record.not_found", "") }, args: []string{"order", "get", s}},
		{name: "resolver not found", exit: commandspec.ExitNotFound, setup: func(e *env) {
			e.fake.on("project", `{"slug":"shop-api","environments":[{"id":"env_11","slug":"dev"}]}`)
		}, args: []string{"var", "list", "-e", s}},
		{name: "conflict", exit: commandspec.ExitConflict, setup: func(e *env) { echoed(e, "cancelOrder", 200, "ORDER_ALREADY_SHIPPED", "") }, args: []string{"order", "cancel", s, "--yes"}},
		{name: "rate limited", exit: commandspec.ExitRateLimited, setup: func(e *env) { echoed(e, "order", 429, "", "") }, args: []string{"order", "get", s}},
		{name: "unavailable", exit: commandspec.ExitUnavailable, setup: func(e *env) { e.sendErr = fmt.Errorf("dial tcp %s: connection refused", s) }, args: []string{"order", "get", s}},
		{name: "schema mismatch", exit: commandspec.ExitSchemaMismatch, setup: func(e *env) { echoed(e, "order", 200, "GRAPHQL_VALIDATION_FAILED", "") }, args: []string{"order", "get", s}},
		{name: "confirmation", exit: commandspec.ExitConfirmationRequired, args: []string{"order", "cancel", s}},
		{name: "partial", exit: commandspec.ExitPartial, setup: func(e *env) { echoed(e, "order", 200, "MOCK_FAILURE", sentinelOrder) }, args: []string{"order", "get", s}},
		{name: "output failed: lines", exit: commandspec.ExitOutputFailed, setup: func(e *env) { e.fake.on("order", sentinelOrder) }, args: []string{"order", "get", s, "-o", "emails", "--jq", ".customer.email"}},
		{name: "output failed: jq run", exit: commandspec.ExitOutputFailed, setup: func(e *env) { e.fake.on("order", sentinelOrder) }, args: []string{"order", "get", s, "--jq", ".customer.name | tonumber"}},
		{name: "app code mapped", exit: errLineExit, setup: func(e *env) { echoed(e, "order", 200, "card_expired", "") }, args: []string{"order", "get", s}},
		{name: "app code Exit", exit: errLineExit, handler: func(c *Ctx) error { return Exit(errLineExit, "card_expired", "card "+c.Args[0]+" expired") }, args: []string{"probe", s}},
		{name: "interrupted Exit", exit: commandspec.ExitInterrupted, stdin: s, handler: func(c *Ctx) error {
			text, err := c.ReadSecret("Secret:", "b")
			if err != nil {
				return err
			}
			return Exit(commandspec.ExitInterrupted, commandspec.CodeInterrupted, "stopped reading "+text)
		}, args: []string{"probe", "--b"}},
		{name: "wrapped Exit", exit: commandspec.ExitNotFound, handler: func(c *Ctx) error {
			return fmt.Errorf("probe %s: %w", c.Args[0], Exit(commandspec.ExitNotFound, commandspec.CodeNotFound, "no "+c.Args[0]))
		}, args: []string{"probe", s}},
		{name: "Call's error", exit: commandspec.ExitAPIError, setup: func(e *env) { echoed(e, "order", 200, "MOCK_FAILURE", "") }, handler: func(c *Ctx) error {
			_, err := c.Call("order get", map[string]any{"id": c.Args[0]})
			return errors.Join(err)
		}, args: []string{"probe", s}},
	}
	exits := map[int]bool{}
	for _, r := range runs {
		e := errLineEnv(t, r.handler)
		if r.setup != nil {
			r.setup(e)
		}
		got := e.run(r.stdin, r.args...)
		exits[got.code] = true
		if got.code != r.exit {
			t.Errorf("%s %q: exit %d, want %d: %s", r.name, r.args, got.code, r.exit, got.stderr)
		}
		if r.name == "usage: command" && commandWordShape.MatchString(s) {
			continue // the one word that may be named back
		}
		if strings.Contains(got.stderr, s) || strings.Contains(got.stderr, s[1:]) {
			t.Errorf("%s %q: stderr repeats a value: %s", r.name, r.args, got.stderr)
		}
		if r.exit != commandspec.ExitOK && r.exit != commandspec.ExitPartial && strings.Contains(got.stdout, s) {
			t.Errorf("%s %q: a failed run printed a value: %s", r.name, r.args, got.stdout)
		}
	}
	for code := range commandspec.ExitNames {
		if !exits[code] {
			t.Errorf("no run ends with exit %d (%s)", code, commandspec.ExitNames[code])
		}
	}
	for _, code := range []int{errLineExit, commandspec.ExitInterrupted} {
		if !exits[code] {
			t.Errorf("no run ends with exit %d", code)
		}
	}
}

// The scrub of an app's or the server's text: a value the run saw is
// replaced where it stands as a word, whatever its shape (command-shaped
// ones too), the command path's words and flag names stay, a value inside
// a longer word does not cut it, a secret goes wherever it stands, and a
// value's JSON-escaped and URL-encoded forms go too.
func TestScrubReplacesSeenValues(t *testing.T) {
	t.Parallel()
	root := &cobra.Command{Use: "acme"}
	group := &cobra.Command{Use: "order"}
	get := &cobra.Command{Use: "get"}
	root.AddCommand(group)
	group.AddCommand(get)
	sn := seen{
		words:   []string{"order", "get", "o_1", "--note=Hunter_2", "--title", "a b", "--status", "paid-late", "-o", "shell"},
		texts:   []string{`{"pw":"Pass_Word9"}`},
		secrets: []string{"sk-live-abc", "acmek_ü€"},
		answers: []any{map[string]any{"name": "Zq9Sentinel_x", "n": 73195731, "short": "ab", "apiKey": "trk-secret-one"}},
		path:    []*cobra.Command{root, group, get},
	}
	known := func(text string) known {
		return sn.known(text, map[string]bool{"apiKey": true}, map[string]bool{"shell": true}, nil)
	}
	for msg, want := range map[string]string{
		"order o_1 not found":                 "order (not shown) not found",
		`got "Hunter_2" for note`:             `got "(not shown)" for note`,
		"pw Pass_Word9 refused":               "pw (not shown) refused",
		"name Zq9Sentinel_x, n 73195731":      "name (not shown), n (not shown)",
		"order get failed":                    "order get failed",
		"--note and --status refused":         "--note and --status refused",
		"status paid-late refused":            "status (not shown) refused",
		"xo_1y and o_1z stay":                 "xo_1y and o_1z stay",
		"title a b is taken":                  "title (not shown) is taken",
		"ab is short, so it stays inside abc": "(not shown) is short, so it stays inside abc",
		"key xsk-live-abcx glued":             "key x(not shown)x glued",
		`{"k":"acmek_\u00fc\u20ac"}`:          `{"k":"(not shown)"}`,
		"k=acmek_%C3%BC%E2%82%AC":             "k=(not shown)",
		"bad trk-secret-one here":             "bad (not shown) here",
		"the shell style cannot":              "the shell style cannot",
	} {
		if got := known(msg).scrub(msg); got != want {
			t.Errorf("scrub(%q) = %q, want %q", msg, got, want)
		}
	}
	// The runner's own words and names stay, a foreign part between them
	// is cleaned.
	said := own("order get ").then(text{format: "%s says ", parts: []part{specText("paid-late")}}).then(theirs("sk-live-abc and o_1"))
	if got := known(said.notOwn()).say(said); got != "order get paid-late says (not shown) and (not shown)" {
		t.Errorf("a message in parts: %q", got)
	}
}
