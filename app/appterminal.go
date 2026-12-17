package app

import (
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/csturiale/shellvane/core/errs"
	"github.com/csturiale/shellvane/core/localshell"
)

// Error codes of the terminals other apps open (a file manager's).
const (
	// ErrTerminalNotOpen: the app's pane was closed (or never opened).
	ErrTerminalNotOpen errs.Code = "terminal.notOpen"
	// ErrTerminalBadFolder: not a folder of this computer.
	ErrTerminalBadFolder errs.Code = "terminal.badFolder"
)

// CheckFolder accepts an existing folder of this computer, by its absolute
// path with no control characters (it is typed into a shell).
func CheckFolder(dir string) (string, error) {
	bad := errs.New(ErrTerminalBadFolder, errs.Params{"path": dir})
	if dir == "" || strings.ContainsFunc(dir, unicode.IsControl) || !filepath.IsAbs(dir) {
		return "", bad
	}
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		return "", bad
	}
	return filepath.Clean(dir), nil
}

// LocalTerminals gives the control channel the panes other apps open; a
// package function, so the UI gets no binding.
func LocalTerminals(s *SessionService) AppTerminals { return appTerminals{s} }

type appTerminals struct{ s *SessionService }

func (t appTerminals) AppTerminal(app string) (string, bool) { return t.s.appTerminal(app) }

func (t appTerminals) FollowFolder(app, dir string) (bool, error) { return t.s.followFolder(app, dir) }

// appTerminal is the open local pane app asked for, if any.
func (s *SessionService) appTerminal(app string) (string, bool) {
	if app == "" {
		return "", false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	id, ok := s.appTerminals[app]
	return id, ok
}

// followFolder moves app's pane to dir when its shell waits at the prompt;
// it reports whether it did. A program running in the pane (an editor, a
// build) is never typed into.
func (s *SessionService) followFolder(app, dir string) (bool, error) {
	id, ok := s.appTerminal(app)
	if !ok {
		return false, errs.New(ErrTerminalNotOpen, errs.Params{"app": app})
	}
	sess, err := s.get(id)
	if err != nil {
		return false, errs.New(ErrTerminalNotOpen, errs.Params{"app": app})
	}
	select {
	case <-sess.ready:
	default:
		return false, nil // still starting: it opens in the folder asked first
	}
	shell, ok := sess.shell.(*localshell.Shell)
	if sess.err != nil || !ok {
		return false, errs.New(ErrTerminalNotOpen, errs.Params{"app": app})
	}
	if !shell.Idle() {
		return false, nil
	}
	if _, err := shell.Write([]byte(localshell.CdCommand(sess.program, dir))); err != nil {
		return false, err
	}
	return true, nil
}
