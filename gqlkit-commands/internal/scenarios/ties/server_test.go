package ties_test

import (
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/fake"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
)

// Vault is the word a lookup finds.
const (
	Vault = "birch-hollow"
)

// Resolve is the made-up server: the key's workspace is ws_1, and
// a project's id is named after its workspace and slug.
func Resolve() func(c *harness.Call) any {
	made := fake.Answer(nil)
	return func(c *harness.Call) any {
		switch {
		case c.Mode != "":
		case c.Field == "currentKey":
			return harness.Obj{"workspaceId": "ws_1"}
		case c.Field == "facts":
			return harness.Obj{"text": "12", "code": "42", "num": 7, "frac": 1.5, "yes": true, "word": Vault, "path": "notes.txt"}
		case c.Field == "project" && fake.Str(c.Args, "slug") == "nowhere":
			return nil
		case c.Field == "project":
			return harness.Obj{"id": fake.Str(c.Args, "workspaceId") + "-" + fake.Str(c.Args, "slug")}
		case c.Field == "tasks" && fake.Int(c.Args, "offset", 0) > 0:
			return []any{}
		case c.Field == "count":
			return c.Args["n"]
		}
		return made(c)
	}
}
