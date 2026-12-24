package commandgen

import (
	"strings"
	"testing"
)

const secretsSDL = `
	interface Item { id: ID! value: String! }
	type Vault implements Item { id: ID! value: String! locked: Boolean! owner: Owner }
	type Plain implements Item { id: ID! value: String! }
	type Owner { id: ID! token: String deep: Deep }
	type Deep { id: ID! deeper: Deeper }
	type Deeper { id: ID! vault: Vault }
	union Any = Vault | Plain
	type Query { vault: Vault item: Item items: [Item!]! any: Any owner: Owner plain: Plain }
	type Mutation { roll: String! rollAll: [String!]! }`

// TestSecretPaths: where the secret fields of each answer are, and which
// ones --select could ask for.
func TestSecretPaths(t *testing.T) {
	t.Parallel()
	out, err := gen(t, secretsSDL, Hook(func(m *Model) error {
		m.Secrets.Fields = []string{"Vault.value", "Owner.token", "Mutation.roll", "Mutation.rollAll"}
		m.Secrets.When = map[string]string{"Vault.value": "locked"}
		return nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	for field, want := range map[string][2]string{
		"vault":   {".value .owner.token", "Owner.token Vault.value"},
		"item":    {".value", "Owner.token Vault.value"}, // a Vault behind the interface
		"items":   {".[].value", "Owner.token Vault.value"},
		"any":     {".value", "Owner.token Vault.value"},
		"owner":   {".token", "Owner.token Vault.value"},
		"plain":   {"", ""},
		"roll":    {".", ""},
		"rollAll": {".[]", ""},
	} {
		c := out.Model.Field(field)
		if got := strings.Join(c.SecretPaths, " "); got != want[0] {
			t.Errorf("%s: SecretPaths %q, want %q", field, got, want[0])
		}
		if got := strings.Join(c.SelectSecrets, " "); got != want[1] {
			t.Errorf("%s: SelectSecrets %q, want %q", field, got, want[1])
		}
	}
	if w := out.Model.Field("items").SecretWhen[".[].value"]; w != "locked" {
		t.Errorf("items: condition %q, want locked", w)
	}
}

// TestSecretsMustExist: a misspelt secret field masked nothing and said
// nothing.
func TestSecretsMustExist(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ field, when, want string }{
		{"Vault.valeu", "", `no output field "Vault.valeu"`},
		{"Valt.value", "", `no output field "Valt.value"`},
		{"value", "", `no output field "value"`},
		{"Vault.value", "lockd", `Vault has no Boolean field "lockd"`},
		{"Vault.value", "id", `Vault has no Boolean field "id"`},
	} {
		_, err := gen(t, secretsSDL, Hook(func(m *Model) error {
			m.Secrets.Fields = []string{tc.field}
			if tc.when != "" {
				m.Secrets.When = map[string]string{tc.field: tc.when}
			}
			return nil
		}))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s when %q: err = %v, want %q", tc.field, tc.when, err, tc.want)
		}
	}
}

// TestSecretPathsOfEveryFragment (class guard, blind test 8, J43): a
// command's own selection found no secret in a fragment without a type
// ("... @include(if: true)"), in a named one, and through an interface of
// which only another interface of the object's type is named; and it took the
// condition of the first entry, or of another field under the condition's
// name, for a value that is secret always.
func TestSecretPathsOfEveryFragment(t *testing.T) {
	t.Parallel()
	const sdl = `
		interface Named { value: String! locked: Boolean! }
		interface Item { value: String! locked: Boolean! }
		type Vault implements Item & Named { value: String! locked: Boolean! open: Boolean! }
		type Safe implements Item & Named { value: String! locked: Boolean! open: Boolean! }
		type Query { vault: Vault item: Item named: [Named!]! }`
	for _, tc := range []struct{ field, doc, secrets, paths, when string }{
		{"vault", "{ vault { ... @include(if: true) { value } } }", "Vault.value", ".value", ""},
		{"vault", "{ vault { ...F } } fragment F on Vault { v: value }", "Vault.value", ".v", ""},
		{"vault", "{ vault { ...F } } fragment F on Item { ... on Vault { value } }", "Vault.value", ".value", ""},
		{"vault", "{ vault { ... on Item { value } } }", "Safe.value", "", ""},
		{"named", "{ named { value } }", "Item.value", ".[].value", ""},
		{"named", "{ named { ... on Safe { value } } }", "Vault.value", "", ""},
		{"vault", "{ vault { value locked } }", "Vault.value?locked", ".value", "locked"},
		{"vault", "{ vault { value locked: open } }", "Vault.value?locked", ".value", ""},
		{"vault", "{ vault { value locked } }", "Vault.value?locked Item.value", ".value", "locked"},
		{"item", "{ item { value locked } }", "Vault.value?locked Safe.value", ".value", ""},
		{"item", "{ item { value locked } }", "Safe.value Vault.value?locked", ".value", ""},
		{"item", "{ item { value locked } }", "Vault.value?locked Safe.value?locked", ".value", "locked"},
	} {
		out, err := gen(t, sdl, Hook(func(m *Model) error {
			c := m.Field(tc.field)
			c.Document, c.SelectPlaceholder = tc.doc, ""
			m.Secrets.When = map[string]string{}
			for _, s := range strings.Fields(tc.secrets) {
				key, when, ok := strings.Cut(s, "?")
				m.Secrets.Fields = append(m.Secrets.Fields, key)
				if ok {
					m.Secrets.When[key] = when
				}
			}
			return nil
		}))
		if err != nil {
			t.Fatal(tc.doc, err)
		}
		c := out.Model.Field(tc.field)
		if paths, when := strings.Join(c.SecretPaths, " "), c.SecretWhen[tc.paths]; paths != tc.paths || when != tc.when {
			t.Errorf("%s, secret %s: at %q when %q, want %q when %q", tc.doc, tc.secrets, paths, when, tc.paths, tc.when)
		}
	}
}
