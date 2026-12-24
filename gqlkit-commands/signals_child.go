//go:build linux || darwin

package commands

import (
	"runtime"
	"syscall"
	"unsafe"
)

// childRuns is whether the process has a child. waitid says so without taking
// the end of the child from os/exec, which waits for it.
func childRuns() bool {
	const all, noHang, exited = 0, 1, 4
	leave := uintptr(0x01000000) // WNOWAIT
	if runtime.GOOS == "darwin" {
		leave = 0x20
	}
	var info [16]uint64 // a siginfo_t
	_, _, no := syscall.Syscall6(syscall.SYS_WAITID, all, 0, uintptr(unsafe.Pointer(&info)), noHang|exited|leave, 0, 0)
	return no == 0
}
