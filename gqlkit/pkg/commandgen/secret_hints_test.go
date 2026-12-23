package commandgen

import (
	"slices"
	"strings"
	"testing"
)

const secretHintSDL = `
input Creds { token: String! }
input Connect { name: String! creds: Creds! }
input SecretInput { name: String! value: String! }
input Login { user: String! password: String! }
type Session { id: ID! }
type Query { session: Session }
type Mutation { connect(input: Connect!): Session! store(input: SecretInput!): Session! signIn(input: Login!): Session! }
`

// TestSecretInputFieldHints (G1): an input object whose fields look
// secret (password, token, secret, a value of a secret-named type) and
// have no flag of their own is pointed out: its whole-object flag would
// carry them on the command line. A hook that marks it secret ends the
// hint.
func TestSecretInputFieldHints(t *testing.T) {
	t.Parallel()
	texts := func(res *Result) string {
		var b strings.Builder
		for _, h := range res.Summary.Hints {
			b.WriteString(h.Text + "\n")
		}
		return b.String()
	}
	for levels, want := range map[int][]string{
		1: {
			`connect: --input-json can carry input.creds.token, which may be secret; mark the whole object secret in a hook: c.Whole("input").Secret = true`,
			`store: argument input.value may be secret; read it only from stdin or a prompt in a hook: c.Arg("input.value").Secret = true`,
		},
		0: {
			`connect: --input-json can carry input.creds.token, which may be secret; mark the whole object secret in a hook: c.Whole("input").Secret = true`,
			`sign-in: --input-json can carry input.password, which may be secret; mark the whole object secret in a hook: c.Whole("input").Secret = true`,
			`store: --input-json can carry input.value, which may be secret; mark the whole object secret in a hook: c.Whole("input").Secret = true`,
		},
	} {
		res, err := genWith(t, secretHintSDL, Config{InputObjects: InputObjects{Flatten: &levels}})
		if err != nil {
			t.Fatal(err)
		}
		got := texts(res)
		for _, w := range want {
			if !strings.Contains(got, w) {
				t.Errorf("flatten %d: hints lack %q:\n%s", levels, w, got)
			}
		}
	}
	res, err := genWith(t, secretHintSDL, Config{}, Hook(func(m *Model) error {
		m.Field("connect").Whole("input").Secret = true
		return nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	if got := texts(res); strings.Contains(got, "connect:") {
		t.Errorf("a secret object is still hinted:\n%s", got)
	}
	// Its field flags would put its fields on the command line: dropped,
	// and its required fields are what its JSON must hold.
	note := "command connect: input is secret: its field flags --name are dropped; it is read only from --input-json-stdin"
	if !slices.Contains(res.Summary.Notes, note) {
		t.Errorf("notes %q lack %q", res.Summary.Notes, note)
	}
	whole := res.Model.Field("connect").Whole("input")
	if !slices.Equal(whole.Needs, []string{"creds", "creds.token", "name"}) || !whole.Required {
		t.Errorf("the secret object needs %v, required %v", whole.Needs, whole.Required)
	}
}

const describedSecretSDL = `
"""One field's value as a person filled it in. A secret field's value is write-only."""
input FieldValue { name: String! value: String! }
input SaveAccess { name: String! values: [FieldValue!]! }
input Setting { name: String! on: Boolean }
input Hook {
  """The hook whose secret is replaced; null adds one."""
  id: ID
  """Its settings. A secret one is write-only."""
  settings: [Setting!]
  url: String!
  """The signing key the platform sends back; a secret, write-only."""
  signing: String!
}
"""The values of its fields that are not secret, to fill a form again. Never a secret."""
input Plain { name: String! value: String! }
"""A label; never a token."""
input Label { name: String! value: String! note: String }
type Session { id: ID! }
type Query { session: Session }
type Mutation { saveAccess(input: SaveAccess!): Session! addHook(input: Hook!): Session! fill(input: Plain!): Session! label(input: Label!): Session! }
`

// TestSecretHintsFromDescriptions (G1): a schema that says a value is
// secret only in words (the field's description, or for a value field
// its type's) is hinted like a secret-named field. A sentence that says
// "not secret" or "never a secret" is not a hint.
func TestSecretHintsFromDescriptions(t *testing.T) {
	t.Parallel()
	res, err := genWith(t, describedSecretSDL, Config{})
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, h := range res.Summary.Hints {
		b.WriteString(h.Text + "\n")
	}
	got := b.String()
	for _, w := range []string{
		`save-access: --input-json can carry input.values.value, which may be secret; mark the whole object secret in a hook: c.Whole("input").Secret = true`,
		`add-hook: argument input.signing may be secret; read it only from stdin or a prompt in a hook: c.Arg("input.signing").Secret = true`,
	} {
		if !strings.Contains(got, w) {
			t.Errorf("hints lack %q:\n%s", w, got)
		}
	}
	// An id that names what holds a secret, and an object list described
	// so, are not secrets themselves.
	for _, not := range []string{"fill:", "label:", "input.id", "input.settings,", "input.settings "} {
		if strings.Contains(got, not) {
			t.Errorf("a description that says the value is not secret is hinted (%s):\n%s", not, got)
		}
	}
}
