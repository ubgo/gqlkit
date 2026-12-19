//go:build !windows

package store

import (
	"fmt"
	"os"
	"syscall"
)

// CheckPrivate refuses a symlink, a mode wider than 0600 and a file owned
// by another user.
func CheckPrivate(path string, fi os.FileInfo) error {
	if fi.Mode()&os.ModeSymlink != 0 {
		return &UnsafeError{Path: path, Reason: "is a symlink", Fix: "replace it with a regular file"}
	}
	if fi.Mode().Perm()&0o077 != 0 {
		return &UnsafeError{Path: path, Reason: fmt.Sprintf("has mode %04o", fi.Mode().Perm()), Fix: "chmod 600 " + path}
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok && int(st.Uid) != os.Getuid() {
		return &UnsafeError{Path: path, Reason: "is owned by another user", Fix: "chown it to yourself or remove it"}
	}
	return nil
}
