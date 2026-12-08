//go:build windows

package app

import (
	"runtime"
	"sync"
	"syscall"
)

const (
	esContinuous     = 0x80000000
	esSystemRequired = 0x00000001
)

var (
	awakeOnce sync.Once
	awakeCh   chan bool
)

// keepAwake keeps the computer from sleeping when idle, or lets it sleep.
// SetThreadExecutionState holds for the thread that called it: one locked
// thread makes every call.
func keepAwake(on bool) {
	awakeOnce.Do(func() {
		awakeCh = make(chan bool, 1)
		go func() {
			runtime.LockOSThread()
			proc := syscall.NewLazyDLL("kernel32.dll").NewProc("SetThreadExecutionState")
			for on := range awakeCh {
				flags := uintptr(esContinuous)
				if on {
					flags |= esSystemRequired
				}
				proc.Call(flags) //nolint:errcheck // best effort
			}
		}()
	})
	awakeCh <- on
}
