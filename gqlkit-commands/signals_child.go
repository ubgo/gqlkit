//go:build linux || darwin

package commands

import (
	"runtime"
	"syscall"
	"unsafe"
)

// childRuns is whether the process has a child. waitid(P_ALL, WNOHANG|WEXITED)
// says so, and WNOWAIT leaves the end of the child to os/exec, which waits for
// it.
func childRuns() bool {
	options := map[string]uintptr{"linux": 0x01000005, "darwin": 0x25}[runtime.GOOS]
	var info [16]uint64 // a siginfo_t
	_, _, no := syscall.Syscall6(syscall.SYS_WAITID, 0, 0, uintptr(unsafe.Pointer(&info)), options, 0, 0)
	return no == 0
}
