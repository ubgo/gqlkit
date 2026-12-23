package commandspec

import (
	"testing"
	"time"
)

// Clone is a deep copy: equal to the list, sharing no map, slice or
// pointer with it (a change to the copy leaves the list alone), keeping
// Go functions and a pointer held twice.
func TestClone(t *testing.T) {
	t.Parallel()
	shared := &Arg{Name: "id", Default: map[string]any{"a": []any{int64(1)}}}
	l := &List{
		App:    App{Name: "acme"},
		Values: map[string]*Value{"workspaceId": {Flag: Ptr("ws")}},
		Commands: []*Command{
			{Name: "x", Args: []*Arg{shared, shared}, Output: &CommandOutput{Columns: []Column{ColumnFromFunc("T", cellA)}}},
		},
	}
	when := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	l.Commands[0].Args = append(l.Commands[0].Args, &Arg{Name: "at", Default: when})
	c := Clone(l)
	if got, _ := c.Commands[0].Args[2].Default.(time.Time); !got.Equal(when) {
		t.Errorf("a time.Time default is %v after Clone, want %v", got, when)
	}
	if !Equal(l, c) {
		t.Fatal("Clone is not Equal to the list")
	}
	if c.Commands[0].Args[0] != c.Commands[0].Args[1] {
		t.Error("a pointer held twice is held twice by the copy")
	}
	c.App.Name = "other"
	*c.Values["workspaceId"].Flag = "other"
	c.Commands[0].Args[0].Name = "other"
	c.Commands[0].Args[0].Default.(map[string]any)["a"].([]any)[0] = int64(2)
	c.Commands[0].Output.Columns[0].Title = "other"
	c.Values["new"] = &Value{}
	if l.App.Name != "acme" || *l.Values["workspaceId"].Flag != "ws" || shared.Name != "id" || shared.Default.(map[string]any)["a"].([]any)[0] != int64(1) || l.Commands[0].Output.Columns[0].Title != "T" || len(l.Values) != 1 {
		t.Error("changing the copy changed the list")
	}
	if Clone(nil) != nil {
		t.Error("Clone(nil) is nil")
	}
}
