package commandgen

import (
	"errors"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// The pages the generated code embeds.
const (
	describeFile = "describe.json"
	llmsFile     = commandspec.LlmsFile
)

// render writes the package: every file by name.
func (g *generator) render(*Model) (map[string][]byte, error) {
	return nil, errors.New("the code writer waits for contract v3")
}
