package commandgen

import "testing"

// TestACodePathReadsAnError (blind test 8, J64): Errors.CodePath is a path
// into one GraphQL error (message, path, locations, extensions, and what
// the server puts beside them); one that finds no code in any error fails
// generation, where it left every code unmapped without a word.
func TestACodePathReadsAnError(t *testing.T) {
	t.Parallel()
	var cases []fitCase
	for path, want := range map[string]string{
		"": "", ".extensions.code": "", ".code": "", ".code // .extensions.code": "", ".extensions.gate.code": "",
		".extensions[\"error-code\"]": "", ".extensions.codes[0]": "", ".error.type": "", ".path[0]": "", ".message": "",
		".extensions.code | ascii_upcase": "", ".extensions | .code // .reason": "", ".message | split(\":\") | .[0]": "",

		".message.code":                  ".message is text",
		".path.code":                     ".path is a list",
		".locations.code":                ".locations is a list",
		".locations[0].code":             `no field "code"`,
		".message.code // .path.code":    ".message is text",
		".extensions":                    ".extensions is an object, not one plain value",
		".path":                          ".path is a list, not one plain value",
		".code // .extensions.code.nope": "", ".message.code // .code": "",
		"empty":                "finds nothing in any error",
		"null":                 "finds nothing in any error",
		".[0].extensions.code": "an error is an object",
	} {
		cases = append(cases, fitCase{name: path, want: want, set: func(m *Model) error { m.Errors.CodePath = path; return nil }})
	}
	runFits(t, fitsSDL, cases)
}
