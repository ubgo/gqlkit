package commands

import (
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// runOnTerminal needs a pseudo-terminal, which these tests do not have on
// Windows.
func (sc *scenario) runOnTerminal(t *testing.T, _ *scenServer, _ *commandspec.List, _ []string, _ string) (result, []scenLogged) {
	t.Helper()
	t.Skip("no pseudo-terminal on Windows")
	return result{}, nil
}
