package commandspec

import (
	"fmt"
	"strings"
	"testing"
)

// Values whose fallbacks need each other can never be looked up: a circle
// of any length is refused, naming it. A fallback that only offers a place
// for another value (a nullable variable), and one that is never sent
// because a default stands before it, make none.
func TestFallbackCircleIsRefused(t *testing.T) {
	t.Parallel()
	name := func(i int) string { return fmt.Sprintf("v%d", i) }
	for size := 1; size <= 6; size++ {
		for _, kind := range []string{"circle", "chain", "nullable", "default"} {
			l := &List{Values: map[string]*Value{}}
			for i := range size {
				next, typ := name((i+1)%size), "ID!"
				v := &Value{}
				if i == size-1 && kind == "chain" {
					next = "other"
				}
				if i == size-1 && kind == "nullable" {
					typ = "ID"
				}
				if i == size-1 && kind == "default" {
					v.Default = Ptr("d")
				}
				v.Fallback = &Fallback{Query: "query($" + next + ": " + typ + ") { me(by: $" + next + ") { id } }", Pick: ".me.id"}
				l.Values[name(i)] = v
			}
			// Values and a resolver that lead to the circle are not in it.
			l.Values["before"] = &Value{Fallback: &Fallback{Query: "query($v0: ID!) { me(by: $v0) { id } }", Pick: ".me.id"}}
			l.Arguments = map[string]*ListBinding{"zone": {Resolve: &Resolve{Query: "query($before: ID!) { me(by: $before) { id } }", Pick: ".me.id", Uses: []string{"before"}}}}
			FillList(l)
			err := ValidateList(l)
			if kind != "circle" {
				if err != nil && strings.Contains(err.Error(), "circle") {
					t.Errorf("%s of %d: %v", kind, size, err)
				}
				continue
			}
			var names []string
			for i := range size + 1 {
				names = append(names, name(i%size))
			}
			if want := strings.Join(names, " > "); err == nil || strings.Count(err.Error(), "circle") != 1 || !strings.Contains(err.Error(), want+";") {
				t.Errorf("circle of %d: %v, want one error with %q", size, err, want)
			}
		}
	}
}
