package ringbuffer

import (
	"sync/atomic"
	"time"
)

// Event represents a security event in the ring buffer.
type Event struct {
	ID        string
	SessionID string
	Source    string
	EventType string
	Severity  int
	Timestamp time.Time
	Labels    map[string]string
	Payload   []byte
}

// RingBuffer is a lock-free bounded FIFO, safe for any number of producers and
// consumers.
//
// head and tail count every push and pop and only ever grow. The event at
// position pos lives in slot pos%limit, and the slot's seq says who owns it:
// 2*pos means free for the producer of pos, 2*pos+1 means it holds the event
// for the consumer of pos. Doubling keeps the two states distinct even when
// the capacity is 1.
type RingBuffer struct {
	limit   int64
	head    atomic.Int64 // next position to write
	tail    atomic.Int64 // next position to read
	dropped atomic.Int64
	slots   []slot
}

type slot struct {
	seq   atomic.Int64
	event atomic.Pointer[Event]
}

// New creates a ring buffer with the given capacity.
func New(capacity int) *RingBuffer {
	if capacity < 1 {
		capacity = 1
	}

	rb := &RingBuffer{
		limit: int64(capacity),
		slots: make([]slot, capacity),
	}
	for i := range rb.slots {
		rb.slots[i].seq.Store(2 * int64(i))
	}
	return rb
}

// NewRingBuffer creates a ring buffer with the given capacity.
func NewRingBuffer(capacity int) *RingBuffer {
	return New(capacity)
}

// Push adds an event to the buffer. Returns false if buffer is full (event dropped).
func (rb *RingBuffer) Push(event *Event) bool {
	for {
		pos := rb.head.Load()
		s := &rb.slots[pos%rb.limit]
		seq := s.seq.Load()

		switch {
		case seq == 2*pos:
			if rb.head.CompareAndSwap(pos, pos+1) {
				s.event.Store(event)
				s.seq.Store(2*pos + 1) // publish only after the event is stored
				return true
			}
		case seq < 2*pos: // the previous lap's event has not been popped yet
			rb.dropped.Add(1)
			return false
		}
		// Another producer claimed pos first; retry.
	}
}

// Pop removes and returns an event from the buffer. Returns nil if empty.
func (rb *RingBuffer) Pop() *Event {
	for {
		pos := rb.tail.Load()
		s := &rb.slots[pos%rb.limit]
		seq := s.seq.Load()

		switch {
		case seq == 2*pos+1:
			if rb.tail.CompareAndSwap(pos, pos+1) {
				event := s.event.Swap(nil) // help GC
				s.seq.Store(2 * (pos + rb.limit))
				return event
			}
		case seq < 2*pos+1: // nothing published at pos
			return nil
		}
		// Another consumer claimed pos first; retry.
	}
}

// Peek returns the next event without removing it.
func (rb *RingBuffer) Peek() *Event {
	for {
		pos := rb.tail.Load()
		s := &rb.slots[pos%rb.limit]
		if s.seq.Load() < 2*pos+1 {
			return nil
		}

		event := s.event.Load()
		// If tail has not moved, no consumer had claimed the slot.
		if rb.tail.Load() == pos {
			return event
		}
	}
}

// Len returns the number of events in the buffer. While other goroutines are
// pushing or popping the value is approximate.
func (rb *RingBuffer) Len() int64 {
	tail := rb.tail.Load() // read first, so head-tail cannot be negative
	head := rb.head.Load()

	return min(head-tail, rb.limit)
}

// Cap returns the buffer capacity.
func (rb *RingBuffer) Cap() int64 {
	return rb.limit
}

// IsEmpty returns true when the buffer has no events.
func (rb *RingBuffer) IsEmpty() bool {
	return rb.Len() == 0
}

// IsFull returns true when the buffer cannot accept another event.
func (rb *RingBuffer) IsFull() bool {
	return rb.Len() == rb.Cap()
}

// Dropped returns the total number of dropped events.
func (rb *RingBuffer) Dropped() int64 {
	return rb.dropped.Load()
}

// Drain reads up to n events from the buffer.
func (rb *RingBuffer) Drain(n int) []*Event {
	events := make([]*Event, 0, n)
	for i := 0; i < n; i++ {
		event := rb.Pop()
		if event == nil {
			break
		}
		events = append(events, event)
	}
	return events
}

// Stats returns buffer statistics.
type Stats struct {
	Capacity int64
	Length   int64
	Dropped  int64
	Head     int64
	Tail     int64
}

// GetStats returns current buffer statistics.
func (rb *RingBuffer) GetStats() Stats {
	return Stats{
		Capacity: rb.Cap(),
		Length:   rb.Len(),
		Dropped:  rb.Dropped(),
		Head:     rb.head.Load() % rb.limit,
		Tail:     rb.tail.Load() % rb.limit,
	}
}
