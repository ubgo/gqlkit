package output

import (
	"slices"
	"strings"
)

// KeysNamed are the keys of obj that are name in any letter case, sorted: a
// Go struct with no json tag gives Password for the field password, which
// the server refuses, and a dry run or an error line would show what is in
// it.
func KeysNamed(obj map[string]any, name string) []string {
	var keys []string
	for k := range obj {
		if strings.EqualFold(k, name) {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	return keys
}
