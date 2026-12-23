package commandgen

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// noteLeftovers notes each file of the output folder that this package
// wrote and no longer writes: llms.txt once App.Name is gone or the page
// has another name, a file of Templates whose block is gone. It would go
// stale beside the new code, and a freshness test, which compares the
// files a generation gives, stays green. The file is left alone. Known as
// ours are a file that starts with GeneratedHeader and the agent page; a
// template's file without the header cannot be told from one of the app's.
func noteLeftovers(dir string, files map[string][]byte) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil // no folder yet, or one the write reports
	}
	var notes []string
	for _, e := range entries {
		if _, now := files[e.Name()]; now || !e.Type().IsRegular() {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil || !bytes.HasPrefix(b, []byte(GeneratedHeader)) && !commandspec.IsLlms(string(b)) {
			continue
		}
		notes = append(notes, fmt.Sprintf("%s is no longer generated and was left as it is; delete it from Config.Output if nothing uses it", e.Name()))
	}
	return notes
}
