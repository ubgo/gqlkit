package commands

import (
	"regexp"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// The input stage's way in for api graphql (see instage.go for the
// contract): its --var values.

// graphQLName is a GraphQL variable's name.
var graphQLName = regexp.MustCompile(`^[_A-Za-z][_0-9A-Za-z]*$`)

// admitVars reads api graphql's --var NAME=VALUE pairs by the documented
// rule: NAME is a GraphQL variable name, given once; a VALUE that is JSON
// is sent as that JSON value, any other as text. The raw document has no
// argument list, so a value is not checked against a kind: the server
// checks it against the document's variable types.
func admitVars(raw []string) (map[string]any, error) {
	vars := map[string]any{}
	for _, kv := range raw {
		k, v, ok := strings.Cut(kv, "=")
		switch {
		case !ok:
			return nil, usage("--%s takes NAME=VALUE (a JSON value, or text)", specText(commandspec.APIFlagVar))
		case !graphQLName.MatchString(k):
			return nil, usage("--%s takes NAME=VALUE, NAME a GraphQL variable name (letters, digits and _, not starting with a digit)", specText(commandspec.APIFlagVar))
		}
		if _, twice := vars[k]; twice {
			return nil, usage("--%s gives the variable%s twice; give it once", specText(commandspec.APIFlagVar), userWord(k))
		}
		if x, err := decodeJSON([]byte(v)); err == nil {
			vars[k] = x
		} else {
			vars[k] = v
		}
	}
	return vars, nil
}
