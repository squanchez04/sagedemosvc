package main

import (
	"context"
	"sync"
	"time"
)

// Traffic is the fake shoppers. They place orders for a while after a visitor
// does something, then stop so the service can sleep.
type Traffic struct {
	order      func(ctx context.Context) error // places one order
	every      time.Duration                   // time between orders
	spikeEvery time.Duration                   // the same during a spike
	runFor     time.Duration                   // how long to run after the last Touch

	onStop func() // called when the shoppers have left, can be nil

	mu     sync.Mutex // protects the fields below
	until  time.Time
	spike  bool
	ticker *time.Ticker // nil while the shoppers are stopped
}

// Every returns the current time between orders.
func (t *Traffic) Every() time.Duration {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.currentEvery()
}

func (t *Traffic) currentEvery() time.Duration {
	if t.spike {
		return t.spikeEvery
	}
	return t.every
}

// Spike turns the spike on or off, also while the shoppers are ordering.
func (t *Traffic) Spike(on bool) {
	t.mu.Lock()
	defer t.mu.Unlock()

	t.spike = on
	if t.ticker != nil {
		t.ticker.Reset(t.currentEvery())
	}
}

// Touch starts the shoppers, or keeps them running for another runFor.
func (t *Traffic) Touch() {
	t.mu.Lock()
	defer t.mu.Unlock()

	t.until = time.Now().Add(t.runFor)
	if t.ticker == nil {
		t.ticker = time.NewTicker(t.currentEvery())
		go t.run(t.ticker)
	}
}

// run places orders until the time is up.
func (t *Traffic) run(ticker *time.Ticker) {
	for range ticker.C {
		if t.stopIfDone() {
			if t.onStop != nil {
				t.onStop()
			}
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
		t.ticker.Stop()
		t.ticker = nil
		return true
	}
	return false
}
