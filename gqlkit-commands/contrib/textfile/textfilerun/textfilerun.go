// Package textfilerun reads the text of a flag with contrib/textfile, and of
// a command written by hand.
package textfilerun

import (
	"io"
	"os"
	"strings"
	"unicode/utf8"

	commands "github.com/ubgo/gqlkit/gqlkit-commands"
)

// Read is the text a flag was given:
//
//   - "-", "@-" or "@/dev/stdin": all of the App's stdin
//   - "@path": the text of the file
//   - "@@text": the text "@text" (one @ less)
//   - anything else: the text itself
//
// A file or stdin is taken byte for byte, its last line end too. Empty stdin
// is refused, since the program before the pipe may have failed: an empty
// text is written as --flag "". A file that cannot be read and a text that is
// not UTF-8 are wrong use (exit 2), and nothing is sent.
func Read(app *commands.App, flag, value string) (string, error) {
	switch file, isFile := strings.CutPrefix(value, "@"); {
	case value == "-" || value == "@-" || value == "@/dev/stdin":
		text, err := io.ReadAll(app.In())
		if err != nil {
			return "", commands.Usage("--%s: stdin: %v", flag, err)
		}
		if len(text) == 0 {
			return "", commands.Usage("--%s: stdin is empty: nothing was sent (stdin holds one value a run; write an empty text as --%s \"\")", flag, flag)
		}
		return checked(flag, text)
	case !isFile:
		return value, nil
	case strings.HasPrefix(file, "@"):
		return file, nil
	case file == "":
		return "", commands.Usage("--%s @ names no file: write @path, - for stdin, or @@ for a text that begins with @", flag)
	default:
		text, err := os.ReadFile(file) //nolint:gosec // the person names the file to send
		if err != nil {
			return "", commands.Usage("--%s: %v", flag, err)
		}
		return checked(flag, text)
	}
}

// checked refuses a text JSON cannot carry.
func checked(flag string, text []byte) (string, error) {
	if !utf8.Valid(text) {
		return "", commands.Usage("--%s: the text is not UTF-8, and JSON holds no other: nothing was sent", flag)
	}
	return string(text), nil
}
