package hwinput

import (
	"log"
	"sync"
)

// EventBuffer is the capacity of the Events channel of every source.
const EventBuffer = 1024

// eventQueue is the Events channel of a source with its overflow policy:
// when the channel is full, the oldest queued Axis event is dropped (or the
// incoming one when it is an Axis and none is queued). Button, Hat, Connect
// and Disconnect events are never dropped: when the channel holds nothing
// else, push waits for the reader or for stop.
type eventQueue struct {
	mu      sync.Mutex
	ch      chan Event
	done    chan struct{}
	stopped sync.Once
	closed  bool
	dropped uint64
}

func newEventQueue(size int) *eventQueue {
	return &eventQueue{ch: make(chan Event, size), done: make(chan struct{})}
}

// push queues e (single logical producer; safe from several goroutines).
func (q *eventQueue) push(e Event) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return
	}
	select {
	case q.ch <- e:
		return
	default:
	}
	// Full: take everything out (the reader may take some meanwhile, which
	// only frees room), drop one axis event, put the rest back in order.
	pending := make([]Event, 0, cap(q.ch))
drain:
	for {
		select {
		case x := <-q.ch:
			pending = append(pending, x)
		default:
			break drain
		}
	}
	drop := -1
	for i, p := range pending {
		if p.Kind == Axis {
			drop = i
			break
		}
	}
	switch {
	case drop >= 0:
		pending = append(pending[:drop], pending[drop+1:]...)
		q.countDrop()
	case e.Kind == Axis && len(pending) >= cap(q.ch):
		q.countDrop()
		for _, p := range pending {
			q.ch <- p
		}
		return
	}
	for _, p := range pending {
		q.ch <- p // room guaranteed: we are the only sender and drained it
	}
	select {
	case q.ch <- e:
	default:
		// Only events we never drop are queued: wait for the reader.
		select {
		case q.ch <- e:
		case <-q.done:
		}
	}
}

func (q *eventQueue) countDrop() {
	q.dropped++
	if q.dropped == 1 || q.dropped%1000 == 0 {
		log.Printf("input: event queue full, %d axis events dropped so far", q.dropped)
	}
}

// droppedCount returns the number of axis events dropped so far.
func (q *eventQueue) droppedCount() uint64 {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.dropped
}

// stop releases a push waiting for the reader; later pushes are not blocked
// for long since close follows.
func (q *eventQueue) stop() {
	q.stopped.Do(func() { close(q.done) })
}

// close stops the queue and closes the channel (idempotent).
func (q *eventQueue) close() {
	q.stop()
	q.mu.Lock()
	defer q.mu.Unlock()
	if !q.closed {
		q.closed = true
		close(q.ch)
	}
}
