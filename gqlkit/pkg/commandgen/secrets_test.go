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
