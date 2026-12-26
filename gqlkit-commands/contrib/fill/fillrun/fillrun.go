// Package fillrun checks the filled values of a command with contrib/fill.
package fillrun

import (
	"unicode/utf8"

	commands "github.com/ubgo/gqlkit/gqlkit-commands"
)

// Check refuses text that is not UTF-8, as a flag does: JSON cannot carry it,
// and another text would be sent in its place. name is the argument's.
func Check(name string, texts ...string) error {
	for _, text := range texts {
		if !utf8.ValidString(text) {
			return commands.Usage("the value of %s is not UTF-8 text, and JSON holds no other", name)
		}
	}
	return nil
}
