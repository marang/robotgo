//go:build !linux

package agent

func currentOSThreadID() int {
	return 0
}
