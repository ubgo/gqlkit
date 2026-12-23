package commandspec

import (
	"cmp"
	"maps"
	"slices"
	"strconv"
)

// ExitCodes lists the base and app exit codes as [code, name] pairs, in
// numeric order (an app code such as 70 before 130).
func ExitCodes(l *List) [][2]string {
	var out [][2]string
	for c, name := range ExitNames {
		out = append(out, [2]string{strconv.Itoa(c), name})
	}
	for _, c := range slices.Sorted(maps.Keys(l.Errors.Exits)) {
		out = append(out, [2]string{c, l.Errors.Exits[c]})
	}
	slices.SortStableFunc(out, func(a, b [2]string) int {
		x, errA := strconv.Atoi(a[0])
		y, errB := strconv.Atoi(b[0])
		if errA != nil || errB != nil {
			return cmp.Compare(a[0], b[0])
		}
		return cmp.Compare(x, y)
	})
	return out
}
