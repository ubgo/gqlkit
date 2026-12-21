package commandspec

import (
	"maps"
	"slices"
	"strconv"
)

// ExitCodes lists the base and app exit codes as [code, name] pairs.
func ExitCodes(l *List) [][2]string {
	codes := slices.Sorted(maps.Keys(ExitNames))
	var out [][2]string
	for _, c := range codes {
		out = append(out, [2]string{strconv.Itoa(c), ExitNames[c]})
	}
	for _, c := range slices.Sorted(maps.Keys(l.Errors.Exits)) {
		out = append(out, [2]string{c, l.Errors.Exits[c]})
	}
	return out
}
