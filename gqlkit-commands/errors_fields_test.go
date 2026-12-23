package commands

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// leakWay is a way a secret comes into a run: the command line that reads
// it and what stdin gives.
type leakWay struct {
	name  string
	args  []string
	stdin func(secret string) string
	tty   bool
	// field is the root field the server answers with the secret.
	field string
}

func piped(secret string) string { return secret + "\n" }

// leakWays are every way a secret comes into a run.
var leakWays = []leakWay{
	{name: "a secret argument on stdin", args: []string{"var", "set", "K", "--value-stdin"}, stdin: piped, field: "setVariable"},
	{name: "a secret argument at a prompt", args: []string{"seal"}, stdin: piped, tty: true, field: "seal"},
	{name: "Ctx.ReadSecret", args: []string{"probe", "--secret-stdin"}, stdin: piped, field: "setVariable"},
	{name: "Ctx.ReadSecret at a prompt", args: []string{"probe"}, stdin: piped, tty: true, field: "setVariable"},
	{name: "a secret field of JSON on stdin", args: []string{"connect", "--input-json", "-"}, stdin: func(s string) string {
		b, _ := json.Marshal(map[string]any{"name": "n", "creds": map[string]any{"token": s}})
		return string(b)
	}, field: "connect"},
	{name: "a whole secret object on stdin", args: []string{"link", "--input-json-stdin"}, stdin: func(s string) string {
		b, _ := json.Marshal(map[string]any{"name": s, "creds": map[string]any{"token": "t-1"}})
		return string(b)
	}, field: "link"},
	{name: "a variable of a raw document", args: []string{"api", "graphql", "--query", "mutation($v: String) { setVariable(value: $v) { id } }", "--var-stdin", "v"}, stdin: piped, field: "setVariable"},
	{name: "a secret field of the answer", args: []string{"var", "list"}, field: "variables"},
}

// leakFieldsSDL is the shop with input objects that hold a secret.
const leakFieldsSDL = shopSDL + `
input Creds { user: String token: String }
input ConnectInput { name: String! creds: Creds }
extend type Mutation { connect(input: ConnectInput!): Env link(input: ConnectInput!): Env seal(token: String!): Env }
`

// leakFieldsEnv is that shop with a probe command that reads a secret and
// then calls var set. fail, when set, is what the probe returns instead.
func leakFieldsEnv(t *testing.T, list []byte, fail func(secret string) error) *env {
	t.Helper()
	e := newEnv(t, list)
	e.appValues = map[string]string{"workspaceId": "ws_7", "project": "shop-api"}
	e.fake.on("project", `{"slug":"shop-api","environments":[{"id":"env_11","slug":"dev"}]}`)
	e.setup = func(a *App) {
		a.Handle("probe", func(c *Ctx) error {
			s, err := c.ReadSecret("Secret:", "secret-stdin")
			if err != nil {
				return err
			}
			if fail != nil {
				return fail(s)
			}
			_, err = c.Call("var set", map[string]any{"key": "K", "value": s})
			return err
		})
	}
	return e
}

func leakFieldsList(t *testing.T) []byte {
	t.Helper()
	two := 2
	cfg := commandgen.Config{Naming: commandgen.Naming{Command: commandgen.GroupVerb()}, InputObjects: commandgen.InputObjects{Flatten: &two}}
	return genListWith(t, leakFieldsSDL, cfg, with(func(m *commandgen.Model) error {
		m.Field("connect").Arg("input.creds.token").Secret = true
		m.Field("seal").Arg("token").Secret = true
		m.Field("link").Whole("input").Secret = true
		stdin := &commandspec.CustomFlag{Type: commandspec.CustomFlagBool, Doc: "read the secret from stdin"}
		m.Add(&commandspec.Command{Name: "probe", Kind: commandspec.KindCustom, Summary: "Probe", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Flags: map[string]*commandspec.CustomFlag{"secret-stdin": stdin}}})
		return do(m.Rename("connect", "connect"), m.Rename("link", "link"), m.Rename("seal", "seal"))
	})...)
}

// errField is a place of an error line a server or the app's code can put
// a text in: answer is the HTTP answer that puts said there.
type errField struct {
	name   string
	answer func(said, data string) (status int, body string, header map[string]string)
	// rest marks a body that is no GraphQL answer: it has no data.
	rest bool
}

// gqlFailure is a GraphQL answer with one error, and data when given.
func gqlFailure(e map[string]any, data string) string {
	b, _ := json.Marshal(map[string]any{"errors": []any{e}})
	if data == "" {
		return string(b)
	}
	return strings.TrimSuffix(string(b), "}") + `,"data":` + data + "}"
}

// errFields are every field of the error line, by every way a server
// fills it.
var errFields = []errField{
	{name: "message", answer: func(said, data string) (int, string, map[string]string) {
		return 200, gqlFailure(map[string]any{"message": "refused: " + said + "."}, data), nil
	}},
	{name: "code", answer: func(said, data string) (int, string, map[string]string) {
		return 200, gqlFailure(map[string]any{"message": "no", "extensions": map[string]any{"code": said}}, data), nil
	}},
	{name: "a path name", answer: func(said, data string) (int, string, map[string]string) {
		return 200, gqlFailure(map[string]any{"message": "no", "path": []any{"x", 3, said}}, data), nil
	}},
	{name: "a path object", answer: func(said, data string) (int, string, map[string]string) {
		return 200, gqlFailure(map[string]any{"message": "no", "path": []any{map[string]any{"key": []any{said}}}}, data), nil
	}},
	{name: "requestId of the error", answer: func(said, data string) (int, string, map[string]string) {
		return 200, gqlFailure(map[string]any{"message": "no", "extensions": map[string]any{"requestId": said}}, data), nil
	}},
	{name: "requestId of a header", answer: func(said, data string) (int, string, map[string]string) {
		return 200, gqlFailure(map[string]any{"message": "no"}, data), map[string]string{"X-Request-Id": said}
	}},
	{name: "a REST body's code", answer: func(said, _ string) (int, string, map[string]string) {
		b, _ := json.Marshal(map[string]any{"error": map[string]any{"code": said, "message": "no"}})
		return 409, string(b), nil
	}, rest: true},
	{name: "a REST body's message", answer: func(said, _ string) (int, string, map[string]string) {
		b, _ := json.Marshal(map[string]any{"code": "x", "message": "refused: " + said + "."})
		return 409, string(b), nil
	}, rest: true},
}

// leakSecret is the secret of the field guard: quotes, a space, markup,
// a backslash and a letter outside ASCII, so every encoding changes it.
// Its parts are each long enough to be a secret's piece.
const leakSecret = `Zq9" x'<Sen&tin>el\Çk7-Vault55`

// leakShows are the pieces of leakSecret that may not show, whatever the
// encoding wrote around them.
var leakShows = []string{"Zq9", "Sen", "tin", "Vault55", "ault5"}

// F3: only the message was cleaned, so a server that put a value in the
// code, the path or the request id (a map key in a path is the likely
// one), or the app in commands.Exit's code, printed a secret on stderr.
// Every way a secret comes in is crossed with every field of the error
// line, by every way the server fills it, and with the app's own errors;
// stderr is a pipe and a terminal.
func TestNoSecretInAnyFieldOfTheErrorLine(t *testing.T) {
	matrix(t)
	t.Parallel()
	list := leakFieldsList(t)
	check := func(what, said string, r result) {
		t.Helper()
		if r.code == 0 || r.code == commandspec.ExitUsage {
			t.Errorf("%s: exit %d, want a failure past the command line: %s", what, r.code, r.stderr)
		}
		plain := r.stderr
		var line any
		if json.Unmarshal([]byte(lastLine(r.stderr)), &line) == nil {
			plain += fmt.Sprint(line) // unescaped too
		}
		for _, s := range append([]string{said}, leakShows...) {
			if strings.Contains(plain, s) {
				t.Errorf("%s: stderr shows %q: %s", what, s, r.stderr)
				return
			}
		}
	}
	for form, write := range leakForms {
		said := write(leakSecret)
		for _, way := range leakWays {
			for _, field := range errFields {
				if way.stdin == nil && field.rest {
					continue // no data beside a REST error, so no secret came
				}
				for _, human := range []bool{false, true} {
					e := leakFieldsEnv(t, list, nil)
					e.tty = [3]bool{way.tty, false, human}
					e.fake.handlers[way.field] = func(gqlReq) (int, string, map[string]string) {
						data := ""
						if way.stdin == nil {
							v, _ := json.Marshal(leakSecret)
							data = `{"variables":[{"id":"v1","key":"K","secret":true,"value":` + string(v) + `}]}`
						}
						return field.answer(said, data)
					}
					in := ""
					if way.stdin != nil {
						in = way.stdin(leakSecret)
					}
					check(form+" / "+way.name+" / "+field.name, said, e.run(in, way.args...))
				}
			}
		}
		for name, fail := range map[string]error{
			"Exit's code":      Exit(commandspec.ExitConflict, said, "no"),
			"Exit's message":   Exit(commandspec.ExitConflict, "taken", "no "+said),
			"Error.Path":       &Error{Code: "taken", Message: "no", Exit: 6, Path: []any{said, map[string]string{"k": said}}},
			"Error.RequestID":  &Error{Code: "taken", Message: "no", Exit: 6, RequestID: said},
			"a plain error":    errors.New("no " + said),
			"a wrapped *Error": fmt.Errorf("x %s: %w", said, Exit(6, said, said)),
		} {
			e := leakFieldsEnv(t, list, func(string) error { return fail })
			check(form+" / "+name, said, e.run(piped(leakSecret), "probe", "--secret-stdin"))
		}
	}
}

// lastLine is the last line of s.
func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return lines[len(lines)-1]
}

// The other half of F3: what a script reads in those fields stays. A code
// (the server's own, one the list maps, a base one), the names of the
// path (fields and aliases of the document sent, input fields), its list
// indexes and a request id are readable although values of the run are
// the same words, or parts of them; a value that is no name still goes.
func TestErrorFieldsStayReadable(t *testing.T) {
	t.Parallel()
	list := leakFieldsList(t)
	path := func(items ...any) []any { return items }
	for _, tc := range []struct {
		name string
		args []string
		err  map[string]any
		want Error
	}{
		{"a code with a value in it", []string{"order", "get", "locked"},
			map[string]any{"message": "no", "extensions": map[string]any{"code": "order.locked"}},
			Error{Code: "order.locked"}},
		{"a code the list maps is a value too", []string{"order", "get", "ORDER_ALREADY_SHIPPED"},
			map[string]any{"message": "no", "extensions": map[string]any{"code": "ORDER_ALREADY_SHIPPED"}},
			Error{Code: "ORDER_ALREADY_SHIPPED"}},
		{"a base code is a value too", []string{"order", "get", "not_found"},
			map[string]any{"message": "no", "extensions": map[string]any{"code": "not_found"}},
			Error{Code: "not_found"}},
		{"any code is a value too", []string{"order", "get", "LOCKED"},
			map[string]any{"message": "no", "extensions": map[string]any{"code": "LOCKED"}},
			Error{Code: "LOCKED"}},
		{"path names and indexes are values too", []string{"api", "graphql", "--query", "query($a: ID!) { first: order(id: $a) { customer { email } } }", "--var", "a=3", "--profile", "customer"},
			map[string]any{"message": "no", "path": path("first", "customer", 3, 0, "email"), "extensions": map[string]any{"code": "x"}},
			Error{Code: "x", Path: path("first", "customer", 3.0, 0.0, "email")}},
		{"a value in the path", []string{"order", "get", "alice@example.com", "--profile", "alice"},
			map[string]any{"message": "no", "path": path("order", "alice@example.com", "alice", "alice2"), "extensions": map[string]any{"code": "alice@example.com", "requestId": "req-42"}},
			Error{Code: notShown, Path: path("order", notShown, notShown, "alice2"), RequestID: "req-42"}},
	} {
		e := leakFieldsEnv(t, list, nil)
		e.fake.handlers["order"] = func(gqlReq) (int, string, map[string]string) { return 200, gqlFailure(tc.err, ""), nil }
		e.fake.handlers["first"] = e.fake.handlers["order"]
		got := e.run("", tc.args...).errLine(t)
		if got.Code != tc.want.Code || got.RequestID != tc.want.RequestID || !reflect.DeepEqual(got.Path, tc.want.Path) {
			t.Errorf("%s: code %q, path %v, requestId %q, want %q, %v, %q", tc.name, got.Code, got.Path, got.RequestID, tc.want.Code, tc.want.Path, tc.want.RequestID)
		}
	}
}

// The dry run is the other way out of a run: the request it prints shows
// no secret, whatever way it came in.
func TestNoSecretInADryRun(t *testing.T) {
	t.Parallel()
	list := leakFieldsList(t)
	for _, way := range leakWays {
		if way.stdin == nil {
			continue // a dry run gets no answer
		}
		e := leakFieldsEnv(t, list, nil)
		e.tty = [3]bool{way.tty, false, false}
		r := e.run(way.stdin(leakSecret), append(slices.Clone(way.args), "--dry-run")...)
		if r.code != 0 || !strings.Contains(r.stdout, redacted) {
			t.Errorf("%s: exit %d, want a request with [redacted]: %s%s", way.name, r.code, r.stdout, r.stderr)
		}
		for _, s := range leakShows {
			if strings.Contains(r.stdout+r.stderr, s) {
				t.Errorf("%s: the dry run shows %q: %s%s", way.name, s, r.stdout, r.stderr)
			}
		}
	}
}
