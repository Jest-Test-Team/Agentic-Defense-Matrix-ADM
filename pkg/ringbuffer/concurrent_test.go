package ringbuffer

import (
	"runtime"
	"strconv"
	"sync"
	"testing"
)

// Every event that Push accepts must be popped exactly once, even with several
// producers. Small capacities force wrap-around and full-buffer contention.
func TestConcurrentProducers(t *testing.T) {
	const producers, perProducer = 8, 500

	for _, capacity := range []int{1, 2, 7, 64} {
		t.Run(strconv.Itoa(capacity), func(t *testing.T) {
			rb := New(capacity)

			var wg sync.WaitGroup
			for p := 0; p < producers; p++ {
				wg.Add(1)
				go func(p int) {
					defer wg.Done()
					for i := 0; i < perProducer; i++ {
						ev := &Event{ID: strconv.Itoa(p) + "-" + strconv.Itoa(i)}
						for !rb.Push(ev) {
							runtime.Gosched()
						}
					}
				}(p)
			}
			done := make(chan struct{})
			go func() {
				wg.Wait()
				close(done)
			}()

			seen := make(map[string]bool, producers*perProducer)
			receive := func(ev *Event) {
				if seen[ev.ID] {
					t.Errorf("event %s popped twice", ev.ID)
				}
				seen[ev.ID] = true
			}
			for finished := false; !finished; {
				select {
				case <-done:
					finished = true
				default:
				}
				for ev := rb.Pop(); ev != nil; ev = rb.Pop() {
					receive(ev)
				}
				runtime.Gosched()
			}

			if len(seen) != producers*perProducer {
				t.Errorf("popped %d events, want %d", len(seen), producers*perProducer)
			}
			if rb.Len() != 0 {
				t.Errorf("Len() = %d after draining, want 0", rb.Len())
			}
		})
	}
}
