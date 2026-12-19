package commands

import (
	"os"
	"testing"
)

// TestMain removes the testapp binary the catalog and robustness suites
// built, pass or fail.
func TestMain(m *testing.M) {
	code := m.Run()
	if testappDir != "" {
		_ = os.RemoveAll(testappDir)
	}
	os.Exit(code)
}
