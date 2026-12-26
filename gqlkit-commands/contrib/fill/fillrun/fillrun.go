// Package fillrun checks the filled values of a command with contrib/fill.
package fillrun

import (
	"encoding/json"
	"strings"
	"unicode/utf8"

	commands "github.com/ubgo/gqlkit/gqlkit-commands"
)

// Check refuses JSON that is none, and text that is not UTF-8, as a flag
// does: JSON cannot carry it, and another text would be sent in its place. name is the
// argument's.
func Check(name string, value any) error {
	text := ""
	switch v := value.(type) {
	case string:
		text = v
	case []string:
		text = strings.Join(v, " ")
	case json.RawMessage:
		if text = string(v); v != nil && !json.Valid(v) { // nil is null
			return commands.Usage("the value of %s is not valid JSON", name)
		}
	}
	if !utf8.ValidString(text) {
		return commands.Usage("the value of %s is not UTF-8 text, and JSON holds no other", name)
	}
	return nil
}
