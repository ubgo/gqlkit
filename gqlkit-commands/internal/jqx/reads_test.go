package jqx

import "testing"

// TestMayRead: what an expression may read of .i.org, by a path, around it,
// or in a way that is not followed; false is only for one that cannot.
func TestMayRead(t *testing.T) {
	t.Parallel()
	for expr, want := range map[string]bool{
		`.i.org == "x"`: true, `.i["org"] == "x"`: true, `."i".org`: true, `.i | .org == "x"`: true, `.i.org.id`: true,
		`.i == null`: true, `.i | length > 2`: true, `. == {}`: true, `length > 1`: true, `.[]`: true, `.i[] == 1`: true, `to_entries`: true,
		`.n > 3 and .i.org == "x"`: true, `.n // .i.org`: true, `if .i.org then 1 else 2 end`: true, `[.i.org]`: true, `{a: .i}`: true,
		`.n as $x | $x`: true, `def f: .i; f`: true, `"\(.i.org)"`: true, `getpath(["i","org"])`: true, `.i | has("org")`: true, `any(.i; .org)`: true, `.[("i")]`: true, `-(.i.org)`: true,
		`.n > 3`: false, `.i.n == 1`: false, `.i | .n == 1`: false, `(.n > 3) and (.i.name != "org")`: false, `true`: false, `.n | not`: false, `.name | length > 3`: false, `.list[] == "a"`: false, `.n == null or .m`: false, `.i.org2`: false,
	} {
		if got := MayRead(expr, [][]string{{"i", "org"}}); got != want {
			t.Errorf("%s: %v, want %v", expr, got, want)
		}
	}
	if MayRead(`. == 1`, nil) {
		t.Error("no path to read, and one is read")
	}
}
