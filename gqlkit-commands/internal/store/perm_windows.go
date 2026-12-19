//go:build windows

package store

import "os"

// CheckPrivate refuses a symlink. Windows has no 0600 mode in the same
// form; the files are written under the user's profile folder only.
func CheckPrivate(path string, fi os.FileInfo) error {
	if fi.Mode()&os.ModeSymlink != 0 {
		return &UnsafeError{Path: path, Reason: "is a symlink", Fix: "replace it with a regular file"}
	}
	return nil
}
