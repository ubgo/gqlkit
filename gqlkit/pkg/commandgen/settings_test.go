package commandgen

import (
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

const inputSchema = `
input Address { city: String! zip: String }
input NewUser { name: String! address: Address }
input Box { width: Int depth: Int }
input Both { box: Box lid: Box }
type User { id: ID! name: String }
type Query { users: [User!]! }
type Mutation { addUser(input: NewUser!): User pack(input: Both!, depth: Int): User }`

// TestInputObjectSettings: every Config.InputObjects setting changes the flags.
// A nested field's is its own name, and the whole path only on a clash.
func TestInputObjectSettings(t *testing.T) {
	t.Parallel()
	two := commandspec.Ptr(2)
	for name, tc := range map[string]struct {
		in          InputObjects
		field, want string
	}{
		"default":    {InputObjects{}, "addUser", "input-json name address-json"},
		"two levels": {InputObjects{Flatten: two}, "addUser", "input-json name address-json city zip"},
		"a clash":    {InputObjects{Flatten: two}, "pack", "input-json box-json input-box-width input-box-depth lid-json input-lid-width input-lid-depth depth"},
		"whole only": {InputObjects{Flatten: commandspec.Ptr(0)}, "addUser", "input-json"},
		"prefix":     {InputObjects{Flatten: two, Prefix: true}, "addUser", "input-json input-name input-address-json input-address-city input-address-zip"},
		"whole flag": {InputObjects{WholeFlag: "json-<arg>"}, "addUser", "json-input name json-address"},
	} {
		m, err := front(t, inputSchema, Config{InputObjects: tc.in}, Hook(named))
		if err != nil {
			t.Fatal(err)
		}
		var flags []string
		for _, a := range m.Field(tc.field).Args {
			flags = append(flags, a.Flag)
		}
		if got := strings.Join(flags, " "); got != tc.want {
			t.Errorf("%s: flags = %s, want %s", name, got, tc.want)
		}
	}
	for want, in := range map[string]InputObjects{"Flatten is -1": {Flatten: commandspec.Ptr(-1)}, `WholeFlag "--<arg> json"`: {WholeFlag: "--<arg> json"}} {
		if err := in.check(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("err = %v, want %q", err, want)
		}
	}
}
