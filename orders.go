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

// Create returns 201 if the order worked, or 503 if no connection came free in time.
func (o *Orders) Create(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), o.wait)
	defer cancel()
	// successful order creation
	release, err := o.pool.Acquire(ctx)
	if err != nil {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	defer release()
	time.Sleep(o.work)
	w.WriteHeader(http.StatusCreated)
}
