package app

import (
	"context"
	"testing"
	"time"
)

func TestFlowGate(t *testing.T) {
	g := newFlowGate()
	if !g.wait(context.Background()) {
		t.Fatal("an open gate must not block")
	}

	g.pause()
	g.pause() // idempotent
	passed := make(chan bool)
	go func() { passed <- g.wait(context.Background()) }()
	select {
	case <-passed:
		t.Fatal("a paused gate must block")
	case <-time.After(50 * time.Millisecond):
	}

	g.open()
	g.open() // idempotent
	if !<-passed {
		t.Fatal("wait should succeed after open")
	}

	g.pause()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if g.wait(ctx) {
		t.Fatal("wait must give up when the context ends")
	}
}

// A pause the frontend never lifts (its window stopped running) ends by
// itself, so the session goes on on the server.
func TestFlowGatePauseEnds(t *testing.T) {
	old := pauseMax
	pauseMax = 50 * time.Millisecond
	defer func() { pauseMax = old }()
	g := newFlowGate()
	g.pause()
	began := time.Now()
	if !g.wait(context.Background()) || time.Since(began) < 40*time.Millisecond {
		t.Fatal("a pause must hold for a while, then end")
	}
	if !g.wait(context.Background()) || time.Since(began) > time.Second {
		t.Fatal("once ended, the gate is open")
	}
	g.pause()
	go func() { time.Sleep(10 * time.Millisecond); g.open() }()
	began = time.Now()
	if !g.wait(context.Background()) || time.Since(began) > 40*time.Millisecond {
		t.Fatal("opened by the frontend, the gate opens at once")
	}
}
