package app

import (
	"bytes"
	"context"
	"errors"

	"golang.org/x/crypto/ssh"

	"github.com/csturiale/shellvane/core/errs"
)

// errCommandCancelled marks a command stopped by its context.
const errCommandCancelled errs.Code = "command.cancelled"

// commandResult is what a command run without a terminal did.
type commandResult struct {
	ExitCode  int
	Output    string
	Truncated bool
	// Error is a code or message when the command could not run or
	// finish (ExitCode is then -1).
	Error string
}

// limitedBuffer keeps the first n bytes.
type limitedBuffer struct {
	bytes.Buffer
	n    int
	over bool
}

// Write takes all of p (a short count would stop the copy from the server).
func (b *limitedBuffer) Write(p []byte) (int, error) {
	keep := p
	if room := b.n - b.Len(); len(p) > room {
		b.over = true
		keep = p[:max(room, 0)]
	}
	b.Buffer.Write(keep)
	return len(p), nil
}

// runCommand runs command on its own exec channel of the host's pooled
// connection (owner names the user of the connection), keeping the first
// limit bytes of stdout and stderr.
func (s *SessionService) runCommand(ctx context.Context, hostID, owner, command string, limit int) commandResult {
	fail := func(err error) commandResult {
		if code := errs.CodeOf(err); code != "" {
			return commandResult{ExitCode: -1, Error: string(code)}
		}
		return commandResult{ExitCode: -1, Error: err.Error()}
	}
	ht, err := s.hostTarget(ctx, hostID)
	if err != nil {
		return fail(err)
	}
	client, release, err := s.connect(ctx, ht, owner)
	if err != nil {
		return fail(err)
	}
	defer release()
	sess, err := client.NewSession()
	if err != nil {
		return fail(err)
	}
	defer sess.Close()
	out := &limitedBuffer{n: limit}
	sess.Stdout, sess.Stderr = out, out
	done := make(chan error, 1)
	go func() { done <- sess.Run(command) }()
	select {
	case err = <-done:
	case <-ctx.Done():
		sess.Signal(ssh.SIGTERM)
		sess.Close()
		return commandResult{ExitCode: -1, Output: out.String(), Truncated: out.over, Error: string(errCommandCancelled)}
	}
	res := commandResult{Output: out.String(), Truncated: out.over}
	var exit *ssh.ExitError
	switch {
	case err == nil:
	case errors.As(err, &exit):
		res.ExitCode = exit.ExitStatus()
	default:
		res.ExitCode, res.Error = -1, err.Error()
	}
	return res
}
