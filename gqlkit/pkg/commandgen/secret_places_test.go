package commandgen

import (
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

const twiceSDL = `type Query { login(user: String!, pin: String!): String! owner(token: String!, in: Key, n: Int): String }
input Key { token: String name: String }`

// P19: an argument one command marks secret is secret in each of its field's.
func TestACopyKeepsASecret(t *testing.T) {
	t.Parallel()
	mark := func(m *Model) error { m.Field("login").Arg("pin").Secret = true; return nil }
	second := func(change func(m *Model, c *commandspec.Command) error) func(*Model) error {
		return func(m *Model) error {
			c, err := m.Copy(m.Field("login"), "login two")
			if err != nil {
				return err
			}
			return change(m, c)
		}
	}
	nothing := func(*Model, *commandspec.Command) error { return nil }
	for name, hook := range map[string]func(*Model) error{
		"marked before": both(mark, second(nothing)), "marked after": both(second(nothing), mark),
		"on the copy": second(func(_ *Model, c *commandspec.Command) error { c.Arg("pin").Secret = true; return nil }),
	} {
		m, err := front(t, twiceSDL, Config{Naming: Naming{Command: func(op *Operation) string { return op.Name + " one" }}}, Hook(hook))
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range []string{"login one", "login two"} {
			if !m.Command(c).Arg("pin").Secret {
				t.Errorf("%s: %s takes the secret on the command line", name, c)
			}
		}
	}
	one := Config{Naming: Naming{Command: func(op *Operation) string { return op.Name + " one" }}}
	_, err := front(t, twiceSDL, one, Hook(both(mark, second(func(m *Model, c *commandspec.Command) error { return m.Set(c, "pin", "1234") }))))
	if err == nil || !strings.Contains(err.Error(), "command login two: argument pin: Set gives pin, which is secret") || strings.Contains(err.Error(), "1234") {
		t.Errorf("a fixed value for it: %v", err)
	}
	m, err := front(t, twiceSDL, one, Hook(both(mark, second(func(m *Model, c *commandspec.Command) error { return m.Fill(c, "pin", "Pin") }))))
	if err != nil {
		t.Fatal(err)
	}
	if got := m.g.settled.fillType(m.Command("login two"), m.Command("login two").Arg("pin")); got != "commands.Secret" {
		t.Errorf("the app gives it as a %s", got)
	}
}

// P18: a variable of a document that fills a secret place is a secret.
func TestADocumentsVariableIsSecret(t *testing.T) {
	t.Parallel()
	res := built(t, "scalar X\n"+twiceSDL, "X", commandspec.ArgString, func(m *Model) error {
		m.App.Name = "acme"
		m.Field("owner").Arg("token").Secret, m.Field("owner").Arg("in.token").Secret = true, true
		return m.Document("Own", "query($t: String!, $k: String, $n: Int, $whole: Key) { owner(token: $t, in: {token: $k}, n: $n) b: owner(token: $t, in: $whole) }")
	})
	text := strings.Join(strings.Fields(string(res.Files["types_gen.go"])), " ")
	for _, want := range []string{"T commands.Secret `json:\"t\"`", "K *commands.Secret", "N *int"} {
		if !strings.Contains(text, want) {
			t.Errorf("nothing says %s", want)
		}
	}
}
