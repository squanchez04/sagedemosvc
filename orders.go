package main

import (
	"context"
	"net/http"
	"sync"
	"time"
)

type Orders struct {
	pool *Pool
	wait time.Duration // how long an order waits for a connection
	work time.Duration // how long it holds the connection

	mu     sync.Mutex // protects counts
	counts orderCounts
}

// Process runs one order and counts the result.
// It returns ErrExhausted if no connection came free in time.
func (o *Orders) Process(ctx context.Context) error {
	err := o.process(ctx)
	if ctx.Err() != nil {
		return err // the shopper left, so this says nothing about the pool
	}
	o.count(err)
	return err
}

func (o *Orders) process(ctx context.Context) error {
	// this timeout is only for the wait, not for the work
	waitCtx, cancel := context.WithTimeout(ctx, o.wait)
	defer cancel()

	release, err := o.pool.Acquire(waitCtx)
	if err != nil {
		return err
	}
	defer release()

	time.Sleep(o.work)
	return nil
}

// Create returns 201 if the order worked, or 503 if no connection came free in time.
func (o *Orders) Create(w http.ResponseWriter, r *http.Request) {
	if err := o.Process(r.Context()); err != nil {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	w.WriteHeader(http.StatusCreated)
}
