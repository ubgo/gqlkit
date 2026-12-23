package commands

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Blind test 7 (I8): a list of input objects that carries a secret could
// not be marked secret, though the summary's hint said to. It comes from
// stdin as one JSON value, a list or its one item, and is checked, sent
// and hidden as an input object is: required or not, in one list or two.
func TestSecretListOfObjects(t *testing.T) {
	t.Parallel()
	const sdl = `
enum Role { ADMIN GUEST }
input Login { user: String! password: String! role: Role }
type Session { id: ID! }
type Query { session: Session }
type Mutation { add(logins: %): Session! }`
	login := map[string]any{"user": "alice", "password": secretText, "role": "ADMIN"}
	for typ, depth := range map[string]int{"[Login!]!": 1, "[Login!]": 1, "[[Login!]!]!": 2} {
		t.Run(typ, func(t *testing.T) {
			t.Parallel()
			e := newEnv(t, genListWith(t, strings.Replace(sdl, "%", typ, 1), commandgen.Config{}, commandgen.Hook(func(m *commandgen.Model) error {
				m.App.Name = "acme"
				m.Field("add").Arg("logins").Secret = true
				return nil
			})))
			e.fake.on("add", `{"id":"s1"}`)
			var list any = login
			for range depth {
				list = []any{list}
			}
			whole, _ := json.Marshal(list)
			one, _ := json.Marshal(login)
			refusedQuietly(t, e, "", "add", "--logins", string(whole))
			refusedQuietly(t, e, string(whole)[1:], "add", "--logins-stdin")
			for _, bad := range []string{`[{"user":"hunter2"}]`, `[{"user":"a","password":"b","hunter2":1}]`, `[{"user":"a","password":"hunter2","role":"hunter2"}]`, `[{"user":"a","password":["hunter2"]}]`, `"hunter2"`, `[7]`} {
				if depth == 2 {
					bad = "[" + bad + "]"
				}
				if r := refusedQuietly(t, e, bad, "add", "--logins-stdin"); !strings.Contains(r.stderr, "logins") {
					t.Errorf("%s: the refusal does not name logins: %s", bad, r.stderr)
				}
			}
			r := e.run(string(whole), "add", "--logins-stdin", "--dry-run")
			if r.code != 0 || strings.Contains(r.stdout+r.stderr, secretText) || !strings.Contains(r.stdout, `"logins":"[redacted]"`) {
				t.Errorf("dry run: exit %d\n%s%s", r.code, r.stdout, r.stderr)
			}
			for _, stdin := range []string{string(whole), string(one)} { // GraphQL takes one value as a list of it
				if r := e.run(stdin, "add", "--logins-stdin"); r.code != 0 {
					t.Fatalf("exit %d %s", r.code, r.stderr)
				}
				reqs := e.fake.requests()
				if got := reqs[len(reqs)-1].Variables["logins"]; !reflect.DeepEqual(got, list) && !reflect.DeepEqual(got, any(login)) {
					t.Errorf("sent %v, want %v", got, list)
				}
			}
			r = e.run("", "add")
			if want := map[bool]int{true: commandspec.ExitUsage, false: 0}[strings.HasSuffix(typ, "!")]; r.code != want {
				t.Errorf("without it: exit %d, want %d: %s", r.code, want, r.stderr)
			}
			for name, text := range map[string]string{"help": e.run("", "add", "--help").stdout, "describe": e.run("", "describe", "--json").stdout, "llms.txt": e.run("", "describe", "--llms").stdout} {
				if !strings.Contains(text, "logins-stdin") {
					t.Errorf("%s does not give --logins-stdin:\n%s", name, text)
				}
			}
		})
	}
}
