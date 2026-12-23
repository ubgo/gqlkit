//go:build !windows

package commands

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// runOnTerminal runs a step's line in the testapp binary on a real
// terminal (runOnPty) and types keys once it asks. stdout is what the
// terminal showed. The list may name no Go code: testapp has none.
func (sc *scenario) runOnTerminal(t *testing.T, srv *scenServer, list *commandspec.List, args []string, keys string) (result, []scenLogged) {
	t.Helper()
	b, err := json.Marshal(list)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "list.json")
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	r := runOnPty(t, path, srv.srv.URL+"/graphql", ptySetting{}, args, keys)
	if r.waited {
		t.Errorf("%s %s still waited after %s", sc.app, strings.Join(args, " "), ptyWait)
	}
	return result{code: r.code, stdout: strings.ReplaceAll(r.transcript, "\r", "")}, srv.reset()
}
