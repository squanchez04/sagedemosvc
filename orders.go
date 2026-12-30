package main

import (
	"context"
	"net/http"
	"time"
)

type Orders struct {
	pool *Pool
	wait time.Duration // how long an order waits for a connection
	work time.Duration // how long it holds the connection
}

// Process runs one order. It returns ErrExhausted if no connection came free in time.
func (o *Orders) Process(ctx context.Context) error {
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
