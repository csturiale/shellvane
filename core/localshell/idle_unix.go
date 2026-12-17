//go:build !windows

package localshell

import (
	pty "github.com/aymanbagabas/go-pty"
	"golang.org/x/sys/unix"
)

// Idle reports whether the shell waits at its prompt: no program it
// started holds the terminal (the terminal's foreground process group is
// the shell's own), read on the controlling end.
func (s *Shell) Idle() bool {
	select {
	case <-s.done:
		return false
	default:
	}
	u, ok := s.pty.(pty.UnixPty)
	if !ok || s.cmd.Process == nil {
		return false
	}
	pgrp, err := unix.IoctlGetInt(int(u.Fd()), unix.TIOCGPGRP)
	return err == nil && pgrp == s.cmd.Process.Pid
}
