package two_test

import (
	"encoding/json"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
)

// Resolve answers clash and ts, of which the server sends only
// the fields a document selects.
func Resolve(c *harness.Call) any {
	switch c.Field {
	case "clash":
		return harness.Obj{"id": "1", "name": "a"}
	case "ts":
		return []any{harness.Obj{"id": "1", "n": 3, "big": json.Number("99999999999999999999999"), "f": json.Number("0.1234567890123456789"), "parts": []any{harness.Obj{"sku": "s1", "qty": 1}},
			"owner": harness.Obj{"id": "9", "name": "Ow"}, "at": "2026-12-20T10:00:00Z", "name": "abcdefghijkl"}}
	}
	return nil
}
