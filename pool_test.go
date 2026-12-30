package main

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestAcquireTimesOutWhenFull(t *testing.T) {
	p := NewPool(2)
	for range 2 {
		if _, err := p.Acquire(context.Background()); err != nil {
			t.Fatal(err)
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := p.Acquire(ctx); !errors.Is(err, ErrExhausted) {
		t.Fatalf("got %v, want ErrExhausted", err)
	}
}

// After a release, a waiting Acquire succeeds.
func TestReleaseUnblocksWaiter(t *testing.T) {
	p := NewPool(1)
	release, err := p.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)
	// other go routine waits to acquire the slot
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_, err := p.Acquire(ctx)
		done <- err
	}()

	time.Sleep(20 * time.Millisecond)
	// release the older acquired slot, so new one can get it
	release()

	if err := <-done; err != nil {
		t.Fatalf("waiter got %v, want a slot", err)
	}
}

// Calling release twice frees only one slot.
func TestReleaseTwiceFreesOneSlot(t *testing.T) {
	p := NewPool(2)
	// fill two slots
	r1, err1 := p.Acquire(context.Background())
	if err1 != nil {
		t.Fatal(err1)
	}

	_, err2 := p.Acquire(context.Background())
	if err2 != nil {
		t.Fatal(err2)
	}
	// release one
	r1()
	// release again
	r1()

	// assert if slot len is 1
	if p.InUse() != 1 {
		t.Fatalf("InUse = %d, want 1", p.InUse())
	}
}

// A release from before a resize doesn't free a slot in the new channel.
func TestOldReleaseAfterResize(t *testing.T) {
	p := NewPool(2)

	rold, err := p.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	// assign the pool a new slot of size 1
	p.Resize(1)

	// take one slot again
	_, err = p.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	// release older slot
	rold()

	// pool should still show currently one occupied
	if p.InUse() != 1 {
		t.Fatalf("InUse = %d, want 1", p.InUse())
	}
}

// An order that is waiting during a resize still gets a slot.
func TestWaiterSurvivesResize(t *testing.T) {
	p := NewPool(1)
	release, err := p.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)
	// other go routine waits to acquire the slot
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_, err := p.Acquire(ctx)
		done <- err
	}()

	time.Sleep(20 * time.Millisecond)
	// resize the slots
	p.Resize(5)
	release()

	if err := <-done; err != nil {
		t.Fatalf("waiter got %v, want a slot", err)
	}
}
