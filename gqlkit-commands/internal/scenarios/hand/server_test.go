package hand_test

import (
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/fake"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
)

// What the hosting API hides: a stored variable and the session's token.
const (
	Variable = "amber-finch"
	Session  = "granite-otter"
)

// Resolve is the made-up server, but for three things: a slug
// "nowhere" is no project, only a variable that is secret holds a secret,
// and usage has 130 rows.
func Resolve() func(c *harness.Call) any {
	made := fake.Answer(map[string]string{"Whoami.token": Session})
	return func(c *harness.Call) any {
		switch {
		case c.Mode != "":
		case c.Field == "projectBySlug" && fake.Str(c.Args, "slug") == "nowhere":
			return nil
		case c.Field == "variables":
			return []any{
				harness.Obj{"key": "HOST", "value": "h.example.com", "secret": false, "env": "PROD"},
				harness.Obj{"key": "DOOR", "value": Variable, "secret": true, "env": "PROD"},
			}
		case c.Field == "variable":
			return harness.Obj{"key": "DOOR", "value": Variable, "secret": true, "env": "PROD"}
		case c.Field == "usage":
			size, page := fake.Int(c.Args, "perPage", 50), fake.Int(c.Args, "page", 1)
			all := make([]any, 130)
			for i := range all {
				all[i] = harness.Obj{"project": "web", "cpuHours": i + 1, "cost": "1.00", "day": "2026-12-01"}
			}
			return harness.Obj{"rows": fake.Window(all, (page-1)*size, size), "pages": (len(all) + size - 1) / size, "total": "130.00"}
		}
		return made(c)
	}
}
