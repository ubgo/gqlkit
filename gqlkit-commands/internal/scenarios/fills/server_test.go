package fills_test

import (
	"fmt"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/fake"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
)

// Resolve is the made-up server: the key's org is o1, and an id
// is named after what it was asked by.
func Resolve() func(c *harness.Call) any {
	made := fake.Answer(nil)
	return func(c *harness.Call) any {
		named := func(parts ...string) any { return harness.Obj{"id": strings.Join(parts, "-")} }
		switch c.Field {
		case "me":
			return named("o1")
		case "teamOf":
			return named("t", fake.Str(c.Args, "org"))
		case "crewOf":
			return named("c", fake.Str(c.Args, "org"))
		case "projectOf":
			return named("p", fake.Str(c.Args, "team"), fake.Str(c.Args, "slug"))
		case "stationBySlug":
			return named("st", fake.Str(c.Args, "slug"))
		case "ownerOf":
			return named("u", fmt.Sprint(len(fake.Str(c.Args, "text"))))
		}
		return made(c)
	}
}
