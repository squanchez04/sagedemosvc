package main

import (
	"context"
	"sync"
	"time"
)

// Traffic is the fake shoppers. They place orders for a while after a visitor
// does something, then stop so the service can sleep.
type Traffic struct {
	order  func(ctx context.Context) error // places one order
	every  time.Duration                   // time between orders
	runFor time.Duration                   // how long to run after the last Touch

	mu      sync.Mutex // protects until and running
	until   time.Time
	running bool
}

// Touch starts the shoppers, or keeps them running for another runFor.
func (t *Traffic) Touch() {
	t.mu.Lock()
	defer t.mu.Unlock()

	t.until = time.Now().Add(t.runFor)
	if !t.running {
		t.running = true
		go t.run()
	}
}

// run places orders until the time is up.
func (t *Traffic) run() {
	ticker := time.NewTicker(t.every)
	defer ticker.Stop()

	for range ticker.C {
		if t.stopIfDone() {
			return
		}
		// each order gets its own goroutine, so a slow order doesn't delay the next
		go t.order(context.Background())
	}
}

// stopIfDone marks the shoppers as stopped once the time is up. The check and
// the change share one lock, so a Touch can't slip in between them.
func (t *Traffic) stopIfDone() bool {
	t.mu.Lock()
	defer t.mu.Unlock()

	if time.Now().After(t.until) {
		t.running = false
		return true
	}
	return false
}
