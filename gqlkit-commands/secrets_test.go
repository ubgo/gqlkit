package commands

import (
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

const safeSDL = `
scalar JSON
interface Item { id: ID! value: String! }
type Vault implements Item { id: ID! value: String! note: String locked: Boolean! hidden: Boolean! keys: JSON owner: Owner }
type Owner { id: ID! vaults: [Vault!]! token: String }
input Login { user: String! password: String! }
type Query { vault: Vault! owner: Owner! item: Item! vaults(limit: Int, offset: Int): [Vault!]! }
type Mutation { signIn(input: Login!): Vault! rollToken: String! rollAll: [String!]! }
`

// secretText is every secret value the fake server gives; none may print.
const secretText = "hunter2"

// safeEnv is an app whose vault values, key sets, owner tokens and rolled
// tokens are secret; edit changes the model after those settings.
func safeEnv(t *testing.T, edit func(m *commandgen.Model) error) *env {
	t.Helper()
	e := newEnv(t, genList(t, safeSDL, commandgen.Hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Secrets.Fields = []string{"Vault.value", "Vault.keys", "Owner.token", "Mutation.rollToken", "Mutation.rollAll"}
		m.Secrets.Mask = "****"
		for field, name := range map[string]string{"vault": "vault", "owner": "owner", "item": "item", "vaults": "vaults", "signIn": "sign-in", "rollToken": "roll", "rollAll": "roll-all"} {
			if err := m.Rename(field, name); err != nil {
				return err
			}
		}
		if err := m.Page(m.Field("vaults"), commandspec.PagingSpec{Style: commandspec.PagingOffset}); err != nil {
			return err
		}
		if edit != nil {
			return edit(m)
		}
		return nil
	})))
	v := `{"id":"1","value":"hunter2","note":"n","keys":{"a":"hunter2"},"locked":true}`
	e.fake.on("vault", v)
	e.fake.on("signIn", v)
	e.fake.on("item", `{"__typename":"Vault","id":"1","value":"hunter2"}`)
	e.fake.on("vaults", "["+v+"]")
	e.fake.on("owner", `{"id":"o1","token":"hunter2"}`)
	e.fake.on("rollToken", `"hunter2"`)
	e.fake.on("rollAll", `["hunter2","hunter2"]`)
	return e
}

// masked runs a command and fails when it prints a secret or no mask.
func masked(t *testing.T, e *env, args ...string) {
	t.Helper()
	r := e.run("", args...)
	if r.code != 0 {
		t.Fatalf("%v: exit %d %s", args, r.code, r.stderr)
	}
	if strings.Contains(r.stdout, secretText) || !strings.Contains(r.stdout, "****") {
		t.Errorf("%v: not masked:\n%s", args, r.stdout)
	}
}

// TestSecretsStayMasked: every way to ask for a secret field prints the
// mask, and --show-secrets prints the value.
func TestSecretsStayMasked(t *testing.T) {
	t.Parallel()
	for _, format := range []string{"json", "yaml", "table"} {
		for _, args := range [][]string{{"vault"}, {"vaults"}, {"vaults", "--all"}, {"owner"}, {"item"}, {"roll"}, {"roll-all"}} {
			args = append(args, "-o", format)
			e := safeEnv(t, nil)
			masked(t, e, args...)
			if r := e.run("", append(args, "--show-secrets")...); !strings.Contains(r.stdout, secretText) {
				t.Errorf("%v --show-secrets: exit %d\n%s%s", args, r.code, r.stdout, r.stderr)
			}
		}
	}
	// --jq reads the masked answer.
	masked(t, safeEnv(t, nil), "vault", "--jq", ".value")
}

// TestSelectCannotUnmask (regression): --select replaced the selection the
// secret paths were made for, so an alias, a field the default selection
// does not have, or a secret that is an object printed in the clear.
func TestSelectCannotUnmask(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, command, selection, answer string }{
		{"alias", "vault", "v: value", `{"v":"hunter2"}`},
		{"alias in a fragment", "item", "... on Vault { v: value }", `{"v":"hunter2"}`},
		{"field the default has not", "vault", "owner { token }", `{"owner":{"token":"hunter2"}}`},
		{"deep alias", "vault", "owner { vaults { x: value } }", `{"owner":{"vaults":[{"x":"hunter2"}]}}`},
		{"object value", "vault", "keys", `{"keys":{"a":"hunter2"}}`},
		{"no secret in the default", "owner", "vaults { value }", `{"vaults":[{"value":"hunter2"}]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			e := safeEnv(t, nil)
			e.fake.on(tc.command, tc.answer)
			masked(t, e, tc.command, "--select", tc.selection)
			if r := e.run("", tc.command, "--select", tc.selection, "--show-secrets"); r.code != 0 || !strings.Contains(r.stdout, secretText) {
				t.Errorf("--show-secrets: exit %d\n%s%s", r.code, r.stdout, r.stderr)
			}
		})
	}
	e := safeEnv(t, nil)
	if r := e.run("", "vault", "--select", "value }{"); r.code != 2 || e.sent != 0 || !strings.Contains(r.stderr, "--select is not a GraphQL selection") {
		t.Errorf("broken --select: exit %d, sent %d, %s", r.code, e.sent, r.stderr)
	}
}

// TestConditionCannotBeFaked: Secrets.When unmasks a row by its own Boolean
// field, not by another one an alias puts under that name.
func TestConditionCannotBeFaked(t *testing.T) {
	t.Parallel()
	conditional := func(m *commandgen.Model) error {
		m.Secrets.When = map[string]string{"Vault.value": "locked"}
		return nil
	}
	e := safeEnv(t, conditional)
	e.fake.on("vault", `{"value":"hunter2","locked":false}`)
	if r := e.run("", "vault", "--select", "value locked"); !strings.Contains(r.stdout, secretText) {
		t.Errorf("a row that is not locked is masked: %s%s", r.stdout, r.stderr)
	}
	masked(t, e, "vault", "--select", "value locked: hidden")
	e.maskSecrets = func() bool { return true }
	masked(t, e, "api", "graphql", "--query", "{ vault { value locked: hidden } }")
}

// TestTwoSecretsOfOneName: Vault.value is secret where locked, Safe.value
// always. A hand-written selection is masked by name, so the condition
// counts only when Safe has no locked field to confuse it with.
func TestTwoSecretsOfOneName(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		safe  string
		shown bool
	}{
		"told apart":     {"type Safe { value: String! }", true},
		"not told apart": {"type Safe { value: String! locked: Boolean! }", false},
	} {
		sdl := tc.safe + ` type Vault { value: String! locked: Boolean! } type Query { vault: Vault! safe: Safe! }`
		e := newEnv(t, genList(t, sdl, commandgen.Hook(func(m *commandgen.Model) error {
			m.App.Name, m.Secrets.Mask = "acme", "****"
			m.Secrets.Fields = []string{"Vault.value", "Safe.value"}
			m.Secrets.When = map[string]string{"Vault.value": "locked"}
			return nil
		})))
		e.maskSecrets = func() bool { return true }
		e.fake.on("vault", `{"value":"plain","locked":false}`)
		if r := e.run("", "api", "graphql", "--query", "{ vault { value locked } }"); strings.Contains(r.stdout, "plain") != tc.shown {
			t.Errorf("%s: %s%s", name, r.stdout, r.stderr)
		}
		e.fake.on("safe", map[bool]string{true: `{"value":"hunter2"}`, false: `{"value":"hunter2","locked":false}`}[tc.shown])
		if r := e.run("", "api", "graphql", "--query", "{ safe { value } }"); strings.Contains(r.stdout, "hunter2") {
			t.Errorf("%s: %s", name, r.stdout)
		}
	}
}

// TestMaskModeFollowsAliases (regression): in the app's mask mode, api
// graphql masked by field name only, so an alias printed the secret.
func TestMaskModeFollowsAliases(t *testing.T) {
	t.Parallel()
	for _, tc := range [][2]string{
		{`{ vault { v: value } }`, `{"v":"hunter2"}`},
		{`query { vault { ...F } } fragment F on Vault { v: value }`, `{"v":"hunter2"}`},
		{`{ vault { ... on Vault { value: note v: value } } }`, `{"v":"hunter2"}`},
	} {
		e := safeEnv(t, nil)
		e.maskSecrets = func() bool { return true }
		e.fake.on("vault", tc[1])
		masked(t, e, "api", "graphql", "--query", tc[0])
	}
}

// TestUnwrapOffKeepsMasks (regression): with Output.Unwrap off the secret
// paths were read from {"vault": {...}} and matched nothing; paging found
// no items there either.
func TestUnwrapOffKeepsMasks(t *testing.T) {
	t.Parallel()
	off := func(m *commandgen.Model) error { m.Output.Unwrap = commandspec.Ptr(false); return nil }
	e := safeEnv(t, off)
	r := e.run("", "vault")
	if want := `{"vault":{"id":"1","value":"****"`; !strings.HasPrefix(r.stdout, want) {
		t.Errorf("got %s%s, want %s...", r.stdout, r.stderr, want)
	}
	masked(t, e, "vault", "-o", "table")
	masked(t, e, "vaults", "--all")
	if r := e.run("", "vaults", "--all"); !strings.HasPrefix(r.stdout, `{"id":"1"`) {
		t.Errorf("--all printed no items: %s", r.stdout)
	}
}

// TestHookKeepsHiddenSecret (regression): a before hook sees a secret
// inside an input object as [redacted], and that text was sent in place
// of the password.
func TestHookKeepsHiddenSecret(t *testing.T) {
	t.Parallel()
	setup := func(m *commandgen.Model) error {
		m.Field("signIn").Arg("input.password").Secret = true
		m.Hooks.Before = []commandspec.HookRef{{Hook: "audit", Commands: []string{"*"}}}
		return nil
	}
	for _, sees := range []bool{false, true} {
		e := safeEnv(t, setup)
		var saw any
		var opts []HookOption
		if sees {
			opts = append(opts, NeedsSecrets)
		}
		e.setup = func(a *App) {
			a.Hook("audit", func(h *HookCtx) error {
				in := h.Variables["input"].(map[string]any)
				saw = in["password"]
				in["user"] = "bob"
				return nil
			}, opts...)
		}
		if r := e.run("pa55\n", "sign-in", "--user", "alice", "--password-stdin"); r.code != 0 {
			t.Fatalf("exit %d %s", r.code, r.stderr)
		}
		in := e.fake.requests()[0].Variables["input"].(map[string]any)
		if in["password"] != "pa55" || in["user"] != "bob" {
			t.Errorf("sent %v, want the real password and the hook's user", in)
		}
		if want := map[bool]any{false: redacted, true: "pa55"}[sees]; saw != want {
			t.Errorf("the hook saw %v, want %v", saw, want)
		}
	}
}

// TestPromptKeepsSecretAsTyped: a secret typed at the prompt is sent as it
// is, spaces included; only the line end goes.
func TestPromptKeepsSecretAsTyped(t *testing.T) {
	t.Parallel()
	e := safeEnv(t, func(m *commandgen.Model) error { m.Field("signIn").Arg("input.password").Secret = true; return nil })
	e.tty = [3]bool{true, false, true}
	if r := e.run(" pa55 \n", "sign-in", "--user", "alice"); r.code != 0 {
		t.Fatalf("exit %d %s", r.code, r.stderr)
	}
	if got := e.fake.requests()[0].Variables["input"].(map[string]any)["password"]; got != " pa55 " {
		t.Errorf("sent %q", got)
	}
}

// TestReplacedCommandTakesSelect (regression): a command whose handler
// replaces a generated one had --select in its help and ignored it. It has
// the flag only where the list says the handler takes part (Select).
func TestReplacedCommandTakesSelect(t *testing.T) {
	t.Parallel()
	e := safeEnv(t, func(m *commandgen.Model) error {
		m.Field("vault").Custom = &commandspec.CustomSpec{Mode: commandspec.ModeReplace, Select: true}
		return nil
	})
	e.setup = func(a *App) {
		a.Handle("vault", func(c *Ctx) error {
			res, err := c.Call("vault", nil)
			if err != nil {
				return err
			}
			return c.Print(res)
		})
	}
	e.fake.on("vault", `{"v":"hunter2"}`)
	masked(t, e, "vault", "--select", "v: value")
	if q := e.fake.requests()[0].Query; !strings.Contains(q, "{ v: value }") {
		t.Errorf("sent %s", q)
	}
}
