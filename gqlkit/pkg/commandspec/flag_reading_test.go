package commandspec

import (
	"strings"
	"testing"
)

// Bool, Invert and File each say how an argument's flag is read, so an
// argument has one of them at most. Two were taken without a word and one of
// them did nothing (the runner looks at Bool first).
func TestAFlagIsReadInOneWay(t *testing.T) {
	t.Parallel()
	ways := []struct {
		name string
		set  func(a *Arg)
	}{
		{"Bool", func(a *Arg) { a.Bool = &BoolMap{True: "on", False: "off"} }},
		{"Invert", func(a *Arg) { a.Invert = &Invert{} }},
		{"File", func(a *Arg) { a.File = true }},
	}
	for picked := range 1 << len(ways) {
		var names []string
		a := &Arg{Name: "v", Var: "v", Flag: "v", Type: "Any", Kind: ArgString}
		for i, w := range ways {
			if picked&(1<<i) != 0 {
				w.set(a)
				names = append(names, w.name)
			}
		}
		l := &List{Commands: []*Command{{Name: "get", Kind: KindQuery, Field: "get", Document: "query($v: Any) { get(v: $v) }", Args: []*Arg{a}}}}
		FillList(l)
		err := ValidateList(l)
		says := strings.Join(names, " and ") + ": each says how the flag is read"
		if got := err != nil && strings.Contains(err.Error(), says); got != (len(names) > 1) {
			t.Errorf("%v: %v", names, err)
		}
	}
}
