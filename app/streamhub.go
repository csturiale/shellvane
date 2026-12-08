package app

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/csturiale/shellvane/core/guard"
)

// errSinkBusy is what a stream's send returns when its window takes no
// output for now (its queue is full): the frame waits in the hub and the
// stream stays open.
var errSinkBusy = errors.New("stream busy")

// backlogHigh is how much output may wait for an attached window before
// the reader waits for it (backpressure, so a fast command does not run
// past the screen); backlogStall is how long it waits at most: a window
// the system paused may take no output for minutes, and the command on
// the server must not stop meanwhile.
const backlogHigh = 256 << 10

var backlogStall = 2 * time.Second

// flushEvery is how often waiting output is offered to a busy stream.
const flushEvery = 25 * time.Millisecond

// replaySize is how much recent output a session keeps, so a terminal
// moved to another window shows its screen and scrollback again.
const replaySize = 512 << 10

// pendingMax bounds the output kept while no window shows the session.
const pendingMax = 4 << 20

// outputHub delivers a session's output to the stream currently attached,
// one at a time. A single pump reads the shell for the session's whole
// life, so a terminal can move between windows without losing output.
type outputHub struct {
	mu           sync.Mutex
	sink         func([]byte) error
	sinkID       int
	nextID       int
	pending      [][]byte // output no stream received
	pendingBytes int
	ring         []byte // the last replaySize bytes of output
	started      bool
	stalled      bool          // the reader gave up waiting for this window
	room         chan struct{} // closed when waiting output went out
	done         chan struct{} // closed when the shell's output ends
}

func (h *outputHub) doneCh() chan struct{} {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.done == nil {
		h.done = make(chan struct{})
	}
	return h.done
}

// deliver sends a frame to the attached stream or keeps it for later.
// It never blocks: a busy stream gets the frame from flush.
func (h *outputHub) deliver(frame []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.ring = append(h.ring, frame...)
	if over := len(h.ring) - replaySize; over > 0 {
		h.ring = append([]byte(nil), h.ring[over:]...)
	}
	if h.sink != nil && len(h.pending) == 0 {
		err := h.sink(frame)
		if err == nil {
			return
		}
		if !errors.Is(err, errSinkBusy) {
			h.sink = nil // the window went away: keep the output for the next one
		}
	}
	h.pending = append(h.pending, frame)
	h.pendingBytes += len(frame)
	for h.pendingBytes > pendingMax && len(h.pending) > 1 {
		h.pendingBytes -= len(h.pending[0])
		h.pending = h.pending[1:]
	}
}

// flushLocked offers the waiting output to the attached stream, in order,
// until it is busy again. h.mu is held.
func (h *outputHub) flushLocked() {
	for h.sink != nil && len(h.pending) > 0 {
		err := h.sink(h.pending[0])
		if errors.Is(err, errSinkBusy) {
			return
		}
		if err != nil {
			h.sink = nil
			return
		}
		h.pendingBytes -= len(h.pending[0])
		h.pending[0] = nil
		h.pending = h.pending[1:]
	}
	if len(h.pending) == 0 {
		h.pending, h.pendingBytes = nil, 0
		h.stalled = false
		if h.room != nil {
			close(h.room)
			h.room = nil
		}
	}
}

// flush offers the waiting output to the stream id until it is detached.
func (h *outputHub) flush(id int, stop <-chan struct{}) {
	t := time.NewTicker(flushEvery)
	defer t.Stop()
	for {
		select {
		case <-t.C:
		case <-stop:
			return
		}
		h.mu.Lock()
		if h.sinkID != id || h.sink == nil {
			h.mu.Unlock()
			return
		}
		h.flushLocked()
		h.mu.Unlock()
	}
}

// waitRoom holds the reader while much output waits for the attached
// window, for backlogStall at most: then the reader goes on (the output is
// kept, bounded) until the window has taken it all.
func (h *outputHub) waitRoom(ctx context.Context) {
	h.mu.Lock()
	if h.sink == nil || h.stalled || h.pendingBytes < backlogHigh {
		h.mu.Unlock()
		return
	}
	if h.room == nil {
		h.room = make(chan struct{})
	}
	room := h.room
	h.mu.Unlock()
	t := time.NewTimer(backlogStall)
	defer t.Stop()
	select {
	case <-room:
	case <-ctx.Done():
	case <-t.C:
		h.mu.Lock()
		h.stalled = true
		h.mu.Unlock()
	}
}

// attach makes send the output's destination, first sending what it
// missed: the recent output when replay is set (a terminal opened in a new
// window), else only the output no stream received. start runs once, to
// launch the pump. It returns the attachment's id, or -1 if send failed.
func (h *outputHub) attach(send func([]byte) error, replay bool, start func()) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	var backlog [][]byte
	if replay {
		if len(h.ring) > 0 {
			backlog = [][]byte{append([]byte(nil), h.ring...)}
		}
	} else {
		backlog = h.pending
	}
	h.pending, h.pendingBytes = nil, 0
	h.nextID++
	h.sink, h.sinkID = send, h.nextID
	h.stalled = false
	// The backlog goes first, then new output, all through pending: a
	// stream whose queue fills meanwhile takes the rest from flush.
	h.pending = backlog
	for _, f := range backlog {
		h.pendingBytes += len(f)
	}
	h.flushLocked()
	if h.sink == nil {
		return -1
	}
	if !h.started {
		h.started = true
		guard.Go("stream hub", start)
	}
	return h.sinkID
}

// release detaches the stream id, if it is still the current one.
func (h *outputHub) release(id int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.sinkID == id {
		h.sink = nil
		h.stalled = false
		if h.room != nil {
			close(h.room) // the reader does not wait for a window gone
			h.room = nil
		}
	}
}

// attachedSince reports whether a stream other than id is attached now.
func (h *outputHub) attachedSince(id int) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.sink != nil && h.sinkID != id
}

// finish marks the end of the output.
func (h *outputHub) finish() {
	ch := h.doneCh()
	h.mu.Lock()
	defer h.mu.Unlock()
	select {
	case <-ch:
	default:
		close(ch)
	}
}
