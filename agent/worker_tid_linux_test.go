//go:build linux

package agent

import "syscall"

func currentOSThreadID() int {
	return syscall.Gettid()
}
