package app

import (
	"time"

	"github.com/csturiale/shellvane/core/guard"
)

// awakeEvery is how often the open sessions are counted.
const awakeEvery = 15 * time.Second

// KeepAwakeWhileOpen keeps the computer from sleeping when idle while terminals
// are open, so a download or a long command goes on with the app in the
// background; with none open it may sleep again.
func (s *SessionService) KeepAwakeWhileOpen() {
	guard.Go("keep awake", func() {
		awake := false
		t := time.NewTicker(awakeEvery)
		defer t.Stop()
		for range t.C {
			s.mu.Lock()
			open := len(s.sessions) > 0
			s.mu.Unlock()
			if open != awake {
				awake = open
				keepAwake(open)
			}
		}
	})
}
