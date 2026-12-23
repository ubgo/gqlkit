package commands

import (
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestObjectJSONGetsTheRightReason (B15): an input object's JSON that is
// not an object (`[1]`, a string, a number) is exit 2 "takes a JSON
// object" from argv, stdin or a secret flag, never sent; JSON that does
// not parse is "takes JSON"; the secret-field refusal comes only when the
// inline JSON holds the secret field. The blind test got "holds the
// secret input.password" for `--input-json '[1]'` with --password-stdin,
// and `[1]` from stdin was sent as the input.
func TestObjectJSONGetsTheRightReason(t *testing.T) {
	t.Parallel()
	e := stdinEnv(t)
	const object, secret, broken = "takes a JSON object", "holds the secret input.password", "takes JSON;"
	for _, c := range []struct {
		stdin, want string
		args        []string
	}{
		{"", object, []string{"--input-json", "[1]"}},
		{"hunter2\n", object, []string{"--input-json", "[1]", "--password-stdin"}},
		{"", object, []string{"--input-json", `"x"`}},
		{"", object, []string{"--input-json", "5"}},
		{"", object, []string{"--input-json", "true"}},
		{"", object, []string{"--user", "bob", "--input-json", "[1]"}},
		{"[1]", object, []string{"--input-json", "-"}},
		{`"hunter2"`, object, []string{"--input-json", "-"}},
		{"", broken, []string{"--input-json", `{"user":"alice"`}},
		{"", broken, []string{"--input-json", `[{"user":"alice"`}},
		{"", secret, []string{"--input-json", `{"user":"alice","password":"hunter2"`}},
		{"", secret, []string{"--input-json", `{"password":null}`}},
		{"", secret, []string{"--input-json", `{"user":"alice","password":"hunter2"}`}},
	} {
		args := append(append([]string{"put"}, c.args...), "--dry-run")
		r := e.run(c.stdin, args...)
		el := r.errLine(t)
		if r.code != commandspec.ExitUsage || !strings.Contains(el.Message, c.want) {
			t.Errorf("%q: want %q, got exit %d %s", c.args, c.want, r.code, r.stderr)
		}
		if strings.Contains(r.stderr, "hunter2") || strings.Contains(r.stderr, "alice") {
			t.Errorf("%q: the error quotes the value: %s", c.args, r.stderr)
		}
	}
	for _, c := range []struct {
		stdin string
		args  []string
	}{
		{"hunter2\n", []string{"--input-json", `{"user":"alice"}`, "--password-stdin"}},
		{"", []string{"--input-json", "null"}},
		{`{"user":"alice","password":"hunter2"}`, []string{"--input-json", "-"}},
	} {
		if r := e.run(c.stdin, append(append([]string{"put"}, c.args...), "--dry-run")...); r.code != 0 {
			t.Errorf("%q: exit %d %s", c.args, r.code, r.stderr)
		}
	}

	// A secret whole object read from its --<flag>-stdin takes an object too.
	k := keysEnv(t, func(m *commandgen.Model) error { m.Field("signIn").Whole("input").Secret = true; return nil })
	k.setup = func(a *App) { a.Hook("audit", func(*HookCtx) error { return nil }) }
	r := k.run("[1]", "sign-in", "--input-json-stdin", "--dry-run")
	if el := r.errLine(t); r.code != commandspec.ExitUsage || !strings.Contains(el.Message, object) {
		t.Errorf("secret whole object: exit %d %s", r.code, r.stderr)
	}
}
