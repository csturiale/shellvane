package app

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestOutputHubHandsOverBetweenStreams(t *testing.T) {
	var h outputHub
	var first, second []string
	started := make(chan struct{})
	h.deliver([]byte("before any window "))
	id := h.attach(func(b []byte) error { first = append(first, string(b)); return nil }, false, func() { close(started) })
	<-started
	h.deliver([]byte("one "))
	h.release(id) // the window closes while the terminal moves

	h.deliver([]byte("two "))
	// The old window's stream may still fail a send: the frame is kept.
	h.sink = func([]byte) error { return errors.New("closed") }
	h.deliver([]byte("three "))

	h.attach(func(b []byte) error { second = append(second, string(b)); return nil }, true, func() { t.Fatal("pump started twice") })
	h.deliver([]byte("four"))
	if strings.Join(first, "") != "before any window one " {
		t.Errorf("first window got %q", first)
	}
	if got := strings.Join(second, ""); got != "before any window one two three four" {
		t.Errorf("second window got %q (replay plus new output)", got)
	}

	// Without replay, a reconnecting stream gets only what it missed.
	var third []string
	h.sink = nil
	h.deliver([]byte("five"))
	h.attach(func(b []byte) error { third = append(third, string(b)); return nil }, false, nil)
	if strings.Join(third, "") != "five" {
		t.Errorf("reattach got %q", third)
	}

	h.finish()
	h.finish() // twice is fine
	select {
	case <-h.doneCh():
	case <-time.After(time.Second):
		t.Fatal("done not closed")
	}
}

func TestOutputHubBoundsKeptOutput(t *testing.T) {
	var h outputHub
	chunk := make([]byte, 1<<20)
	for i := 0; i < 10; i++ {
		h.deliver(chunk)
	}
	if h.pendingBytes > pendingMax || len(h.ring) != replaySize {
		t.Fatalf("pending %d bytes, ring %d", h.pendingBytes, len(h.ring))
	}
}

func TestOutputHubAttachedSince(t *testing.T) {
	var h outputHub
	id := h.attach(func([]byte) error { return nil }, false, func() {})
	if h.attachedSince(id) {
		t.Fatal("the same stream is not a new one")
	}
	h.release(id)
	if h.attachedSince(id) {
		t.Fatal("nothing attached")
	}
	h.attach(func([]byte) error { return nil }, false, nil)
	if !h.attachedSince(id) {
		t.Fatal("a new stream is attached")
	}
}

// A window that takes no output for a while keeps its stream: the output
// waits, in order, and goes out when the window takes it again.
func TestOutputHubBusyStreamKeepsOutput(t *testing.T) {
	var h outputHub
	busy := true
	var got []string
	send := func(b []byte) error {
		if busy {
			return errSinkBusy
		}
		got = append(got, string(b))
		return nil
	}
	id := h.attach(send, false, func() {})
	h.deliver([]byte("a"))
	h.deliver([]byte("b"))
	if h.sink == nil || len(got) != 0 {
		t.Fatalf("a busy stream stays attached and gets nothing yet (got %q)", got)
	}
	busy = false
	h.deliver([]byte("c")) // waits behind a and b
	h.mu.Lock()
	h.flushLocked()
	h.mu.Unlock()
	h.deliver([]byte("d"))
	if strings.Join(got, "") != "abcd" {
		t.Fatalf("got %q, want the output in order", got)
	}
	if h.attachedSince(id) || h.sinkID != id {
		t.Fatal("the same stream must still be attached")
	}
}

// The reader waits for a window that falls behind, but not for long: a
// window the system paused must not stop the command on the server.
func TestOutputHubReaderWaitsBriefly(t *testing.T) {
	old := backlogStall
	backlogStall = 50 * time.Millisecond
	defer func() { backlogStall = old }()
	var h outputHub
	h.attach(func([]byte) error { return errSinkBusy }, false, func() {})
	h.deliver(make([]byte, backlogHigh))
	start := time.Now()
	h.waitRoom(context.Background())
	if d := time.Since(start); d < 40*time.Millisecond || d > time.Second {
		t.Fatalf("waited %v", d)
	}
	start = time.Now()
	h.deliver(make([]byte, 1024))
	h.waitRoom(context.Background()) // stalled: no more waiting
	if time.Since(start) > 20*time.Millisecond {
		t.Fatal("the reader must not wait again for a stalled window")
	}
	if h.sink == nil {
		t.Fatal("the stream stays open")
	}
}

// The reader stops waiting as soon as the window takes the output.
func TestOutputHubReaderResumesWithRoom(t *testing.T) {
	var h outputHub
	busy := true
	var mu sync.Mutex
	h.attach(func([]byte) error {
		mu.Lock()
		defer mu.Unlock()
		if busy {
			return errSinkBusy
		}
		return nil
	}, false, func() {})
	h.deliver(make([]byte, backlogHigh))
	stop := make(chan struct{})
	defer close(stop)
	go h.flush(h.sinkID, stop)
	go func() {
		time.Sleep(30 * time.Millisecond)
		mu.Lock()
		busy = false
		mu.Unlock()
	}()
	start := time.Now()
	h.waitRoom(context.Background())
	if time.Since(start) > time.Second {
		t.Fatal("the reader waited past the flush")
	}
}
