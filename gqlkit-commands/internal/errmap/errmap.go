// Package errmap maps an API error code or an HTTP status to an exit code,
// following List.Errors of the command list: exact, segment,
// longest prefix, HTTP status, then 1.
package errmap

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// ValidationFailed is the code servers give a document the schema does not
// accept: the binary and the server disagree on the schema.
const ValidationFailed = "GRAPHQL_VALIDATION_FAILED"

// Code maps an error code (may be empty) and an HTTP status (0 when the
// answer was GraphQL) to an exit code.
func Code(e commandspec.Errors, code string, status int) int {
	if code != "" {
		if x, ok := e.Exact[code]; ok {
			return x
		}
		for _, seg := range strings.Split(code, ".") {
			if x, ok := e.Segment[seg]; ok {
				return x
			}
		}
		best, bestLen := 0, -1
		for p, x := range e.Prefix {
			if strings.HasPrefix(code, p) && len(p) > bestLen {
				best, bestLen = x, len(p)
			}
		}
		if bestLen >= 0 {
			return best
		}
		if code == ValidationFailed {
			return commandspec.ExitSchemaMismatch
		}
	}
	if status != 0 {
		if x, ok := e.HTTP[strconv.Itoa(status)]; ok {
			return x
		}
		if status >= http.StatusInternalServerError {
			if x, ok := e.HTTP[commandspec.HTTP5xx]; ok {
				return x
			}
		}
	}
	return commandspec.ExitAPIError
}

// Message is the text of an error with this code: List.Errors.Messages[code]
// when the list has one, with {message} standing for the server's text;
// else the server's text.
func Message(e commandspec.Errors, code, msg string) string {
	if m, ok := e.Messages[code]; ok {
		return strings.ReplaceAll(m, "{message}", msg)
	}
	return msg
}
