package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// postOrder sends one order to the handler and returns the status code.
func postOrder(o *Orders) int {
	rec := httptest.NewRecorder()
	o.Create(rec, httptest.NewRequest(http.MethodPost, "/orders", nil))
	return rec.Code
}

func TestOrderSucceedsAndReleases(t *testing.T) {
	o := &Orders{pool: NewPool(1), wait: 50 * time.Millisecond, work: 10 * time.Millisecond}
	if got := postOrder(o); got != http.StatusCreated {
		t.Fatalf("status = %d, want 201", got)
	}
	if got := o.pool.InUse(); got != 0 {
		t.Fatalf("InUse = %d, want 0", got)
	}
}

// With the only slot already taken, an order gets 503.
func TestOrderFailsWhenPoolIsFull(t *testing.T) {
	o := &Orders{pool: NewPool(1), wait: 50 * time.Millisecond, work: 10 * time.Millisecond}

	if _, err := o.pool.Acquire(context.Background()); err != nil {
		t.Fatal(err)
	}

	// create one more order
	if got := postOrder(o); got != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", got)
	}
}

// Pool of 1, wait 50ms, work 300ms. Start one order in a goroutine, sleep 50ms,
// then send a second. The second gets 503, and the first still gets 201.
func TestOrderHoldsSlotWhileWorking(t *testing.T) {
	o := &Orders{pool: NewPool(1), wait: 50 * time.Millisecond, work: 300 * time.Millisecond}
	first := make(chan int, 1)
	go func() {
		first <- postOrder(o)
	}()

	time.Sleep(50 * time.Millisecond)

	if got := postOrder(o); got != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", got)
	}

	got := <-first
	if got != http.StatusCreated {
		t.Fatalf("status = %d, want 201", got)
	}
}
