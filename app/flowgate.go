package app

import (
	"context"
	"sync"
	"time"
)

// pauseMax is how long a pause holds without the frontend opening it
// again. A window that is not in front can stop running its page, which
// then never asks to resume: the session would stop on the server (a
// download waiting to print its progress). Past this, output goes on to
// the stream and the hub (bounded), and the frontend pauses again if it
// is still behind.
var pauseMax = 5 * time.Second

// flowGate pauses the reader of a terminal while the frontend catches up.
// It is opened and closed by the frontend from its own buffer watermarks.
type flowGate struct {
	mu     sync.Mutex
	paused bool
	resume chan struct{} // closed when the gate reopens
}

func newFlowGate() *flowGate {
	return &flowGate{resume: make(chan struct{})}
}

func (g *flowGate) pause() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.paused {
		g.paused = true
		g.resume = make(chan struct{})
	}
}

func (g *flowGate) open() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.paused {
		g.paused = false
		close(g.resume)
	}
}

// wait blocks while the gate is paused. It returns false if ctx ended.
func (g *flowGate) wait(ctx context.Context) bool {
	g.mu.Lock()
	paused, ch := g.paused, g.resume
	g.mu.Unlock()
	if !paused {
		return true
	}
	t := time.NewTimer(pauseMax)
	defer t.Stop()
	select {
	case <-ch:
		return true
	case <-t.C:
		g.open() // the frontend did not answer: go on
		return true
	case <-ctx.Done():
		return false
	}
}
