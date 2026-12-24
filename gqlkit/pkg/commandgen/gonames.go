package commandgen

import (
	"fmt"
	"go/token"
	"slices"
	"strings"
	"unicode"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Names in the generated code. Every one ends with a fixed word (nameFlag,
// inputObject, widgetGetCommand), so none can be a Go keyword, a builtin or a
// name of the code around it.

// initialisms are written in capitals, as Go does.
var initialisms = []string{"api", "html", "http", "https", "id", "ip", "json", "sql", "url", "uuid"}

// goName is a name in Go's spelling: "environment-id" is EnvironmentID. One
// that starts with a digit gets an X.
func goName(name string) string {
	var b strings.Builder
	for _, w := range commandspec.CamelWords(name) {
		w = strings.Map(func(r rune) rune {
			if r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) {
				return r
			}
			return -1
		}, w)
		switch {
		case w == "":
		case slices.Contains(initialisms, w):
			b.WriteString(strings.ToUpper(w))
		default:
			b.WriteString(strings.ToUpper(w[:1]) + w[1:])
		}
	}
	s := b.String()
	if s == "" || unicode.IsDigit(rune(s[0])) {
		return "X" + s
	}
	return s
}

// lowerName is goName with a small first word: "environment-id" is
// environmentID, "id" is id.
func lowerName(name string) string {
	s := goName(name)
	if words := commandspec.CamelWords(name); len(words) > 0 && slices.Contains(initialisms, words[0]) {
		return words[0] + s[len(words[0]):]
	}
	return strings.ToLower(s[:1]) + s[1:]
}

// nameSet gives each thing in one Go scope a name of its own.
type nameSet map[string]bool

// pick is base+suffix, with a number between them where that is taken.
func (n nameSet) pick(base, suffix string) string {
	name := base + suffix
	for i := 2; n[name]; i++ {
		name = fmt.Sprintf("%s%d%s", base, i, suffix)
	}
	n[name] = true
	return name
}

// isCodeName is whether a name can be a field of the generated Code struct.
func isCodeName(name string) bool { return token.IsIdentifier(name) && token.IsExported(name) }
