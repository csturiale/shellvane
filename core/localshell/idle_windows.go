package localshell

// Idle reports whether the shell waits at its prompt. Windows does not
// tell which program holds a console, so it never says so: nothing is
// typed into a program the user runs.
func (s *Shell) Idle() bool { return false }
