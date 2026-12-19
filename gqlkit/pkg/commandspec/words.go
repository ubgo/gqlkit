package commandspec

import (
	"strings"
	"unicode"
)

// CamelWords splits a camelCase or PascalCase name into lower-case words:
// "setVariable" gives [set variable], "userID" gives [user id], "HTTPCode"
// gives [http code]. Dashes and underscores also split.
func CamelWords(s string) []string {
	var words []string
	var cur []rune
	rs := []rune(s)
	flush := func() {
		if len(cur) > 0 {
			words = append(words, strings.ToLower(string(cur)))
			cur = cur[:0]
		}
	}
	for i, r := range rs {
		switch {
		case r == '-' || r == '_' || r == ' ' || r == '.':
			flush()
			continue
		case unicode.IsUpper(r):
			prevLower := i > 0 && (unicode.IsLower(rs[i-1]) || unicode.IsDigit(rs[i-1]))
			nextLower := i+1 < len(rs) && unicode.IsLower(rs[i+1])
			prevUpper := i > 0 && unicode.IsUpper(rs[i-1])
			if prevLower || (prevUpper && nextLower) {
				flush()
			}
		}
		cur = append(cur, r)
	}
	flush()
	return words
}

// Kebab turns "environmentId" into "environment-id".
func Kebab(s string) string { return strings.Join(CamelWords(s), "-") }

// LowerCamel turns "environment-id" or "EnvironmentID" into "environmentId".
func LowerCamel(s string) string {
	words := CamelWords(s)
	for i := 1; i < len(words); i++ {
		words[i] = strings.ToUpper(words[i][:1]) + words[i][1:]
	}
	return strings.Join(words, "")
}

// EnvName turns "workspaceId" into "WORKSPACE_ID" and "acme-shop" into
// "ACME_SHOP".
func EnvName(s string) string { return strings.ToUpper(strings.Join(CamelWords(s), "_")) }

// FlagName renders a name in the configured flag case.
func FlagName(name, flagCase string) string {
	if flagCase == CaseCamel {
		return LowerCamel(name)
	}
	return Kebab(name)
}
