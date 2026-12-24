package jqx

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestRun(t *testing.T) {
	t.Parallel()
	v := map[string]any{"id": json.Number("98765432109876543210"), "l": []any{"a", "b"}}
	for expr, want := range map[string]string{".id": "[98765432109876543210]", ".l[]": "[a b]", "empty": "[]", ".l|length": "[2]", ".l[0], halt, 1": "[a]"} {
		if got, err := Run(t.Context(), expr, v); err != nil || fmt.Sprint(got) != want {
			t.Errorf("%s: %v, %v; want %s", expr, got, err, want)
		}
	}
	for _, expr := range []string{".l.a", ".l + .id", "error(.l[0])", ".l[0] | tonumber"} {
		_, err := Run(t.Context(), expr, map[string]any{"id": 1, "l": []any{"sentinel"}})
		if err == nil || strings.Contains(err.Error(), "sentinel") {
			t.Errorf("%s: %v", expr, err)
		}
	}
	for _, expr := range []string{".[", "nosuch", "@nosuch", ". | @base65"} {
		if Check(expr) == nil {
			t.Errorf("%s is taken", expr)
		}
	}
}
