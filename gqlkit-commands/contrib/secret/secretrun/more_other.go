//go:build !unix

package secretrun

import "os"

// more cannot be told here.
func more(*os.File) bool { return false }
