package output

import (
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// A column's Go function that takes an object gets the mask in its place
// when the object is a secret: the cell is the mask, and a function that
// fails over a row with no mask still fails.
func TestFuncColumnOverAMask(t *testing.T) {
	const mask = "••••"
	mail := func(row map[string]any) string { return row["owner"].(map[string]any)["mail"].(string) }
	draw := func(row string) (out string, panicked bool) {
		defer func() { panicked = recover() != nil }()
		data, err := Decode([]byte(row))
		if err != nil {
			t.Fatal(err)
		}
		var b strings.Builder
		o := Options{Mask: mask, Format: commandspec.Format{Kind: commandspec.FormatTable, Columns: []commandspec.Column{commandspec.ColumnFromFunc("MAIL", mail)}}}
		if err := Write(&b, data, o); err != nil {
			t.Errorf("%s: %v", row, err)
		}
		return b.String(), false
	}
	if out, panicked := draw(`[{"owner":"` + mask + `"},{"owner":{"mail":"a@example.com"}}]`); panicked || !strings.Contains(out, mask) || !strings.Contains(out, "a@example.com") {
		t.Errorf("over a mask: panicked %v, %q", panicked, out)
	}
	if _, panicked := draw(`[{"owner":"plain"}]`); !panicked {
		t.Error("a function's own fault is hidden")
	}
}
