//go:build unix

package secretrun

import (
	"os"

	"golang.org/x/sys/unix"
)

// more reports whether the terminal holds more than the line that was read,
// which nobody types so fast, and takes it: it would answer the next question,
// or end in the shell.
func more(f *os.File) (found bool) {
	fd := int(f.Fd())
	rest := make([]byte, 4096)
	for {
		n, err := unix.Poll([]unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}, 50)
		if err == unix.EINTR {
			continue
		}
		if n < 1 || err != nil {
			return found
		}
		if n, err = unix.Read(fd, rest); n < 1 || err != nil {
			return found
		}
		found = true
	}
}
