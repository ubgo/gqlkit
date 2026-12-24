package repro_test

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/fake"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
)

// Resolve is the made-up server, whose list of rows has seven, or
// as many as the mode "rows N" says, the second of them hidden.
func Resolve() func(c *harness.Call) any {
	made := fake.Answer(nil)
	return func(c *harness.Call) any {
		total, small := 7, strings.HasPrefix(c.Mode, "rows ")
		if small {
			_, _ = fmt.Sscanf(c.Mode, "rows %d", &total)
		}
		if c.Mode == "quote" {
			b, _ := json.Marshal(c.Args)
			return harness.Err("refused: "+string(b), "REFUSED")
		}
		if c.Field != "rows" || c.Mode != "" && !small {
			return made(c)
		}
		all := make([]any, total)
		for i := range all {
			all[i] = harness.Obj{"id": i, "hidden": i == 1}
		}
		return fake.Window(all, fake.Int(c.Args, "offset", 0), fake.Int(c.Args, "limit", 2))
	}
}
