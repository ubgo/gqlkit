package commandgen

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Blind test 7, I16: `{spec.ports}` in Confirm.Message, a field with no flag
// of its own, was refused with "names no argument, input field or value",
// although Confirm.When reads the same field. For every depth of a field,
// by its path with and without the argument, the refusal says what it is
// and what to write instead, and doing so generates; a name that is nothing
// is not called a field.
func TestConfirmMessageSaysWhyAFieldCannotShow(t *testing.T) {
	const sdl = `input Check { interval: Int! deep: Check } input Port { n: Int! }
input S { name: String! ports: [Port!] check: Check } type Query { a: Int } type Mutation { create(spec: S!): Int }`
	schema := filepath.Join(t.TempDir(), "schema.graphqls")
	if err := os.WriteFile(schema, []byte(sdl), 0o600); err != nil {
		t.Fatal(err)
	}
	gen := func(edit func(c *commandspec.Command)) error {
		_, err := Build(Config{Schema: []string{schema}, Output: t.TempDir(), Package: "cmdlist"}, Hook(func(m *Model) error {
			edit(m.Field("create"))
			return nil
		}))
		return err
	}
	for name, field := range map[string]string{
		"name": "", "spec.name": "", "spec": "",
		"ports": "ports", "spec.ports": "ports", "spec.ports.n": "ports.n",
		"check": "check", "spec.check": "check", "spec.check.interval": "check.interval", "check.deep.interval": "check.deep.interval",
		"spec.nope": "nope", "idd": "idd", "spec.check.nope": "check.nope",
	} {
		message := gen(func(c *commandspec.Command) { c.Confirm = &commandspec.Confirm{Message: "Create {" + name + "}?"} })
		match := gen(func(c *commandspec.Command) { c.Confirm = &commandspec.Confirm{Match: name} })
		if field == "" {
			if message != nil {
				t.Errorf("{%s}: %v", name, message)
			}
			continue
		}
		isField := !strings.Contains(name, "nope") && name != "idd"
		for setting, err := range map[string]error{"Message": message, "Match": match} {
			if err == nil {
				t.Errorf("Confirm.%s %s passed generation", setting, name)
				continue
			}
			if says := strings.Contains(err.Error(), "spec."+field+" is an input field with no flag of its own"); says != isField {
				t.Errorf("Confirm.%s %s: %v; a field: %v", setting, name, err, isField)
			}
			if isField && setting == "Message" && !strings.Contains(err.Error(), "{spec}") {
				t.Errorf("Confirm.Message {%s}: %v; want it to say that {spec} shows it", name, err)
			}
		}
	}
}
