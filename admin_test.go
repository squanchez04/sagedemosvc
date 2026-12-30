package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// newAdmin starts healthy with 50 connections, and breaks to 5.
func newAdmin(repairAfter time.Duration) *Admin {
	return &Admin{pool: NewPool(50), normalSize: 50, brokenSize: 5, repairAfter: repairAfter}
}

// call runs one handler and returns the status it sent back.
func call(t *testing.T, h http.HandlerFunc) Status {
	t.Helper()
	rec := httptest.NewRecorder()
	h(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status code = %d, want 200", rec.Code)
	}
	var s Status
	if err := json.NewDecoder(rec.Body).Decode(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestStatusShowsPool(t *testing.T) {
	a := newAdmin(time.Minute)
	if _, err := a.pool.Acquire(context.Background()); err != nil {
		t.Fatal(err)
	}
	want := Status{InUse: 1, Size: 50, Broken: false}
	if got := call(t, a.Status); got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

// Repair after 50ms. Right after Break: size 5, broken. 100ms later: size 50, not broken.
func TestBreakRepairsItself(t *testing.T) {
	a := newAdmin(50 * time.Millisecond)

	if got := call(t, a.Break); got.Size != 5 {
		t.Fatalf("got size %v, want 5", got.Size)
	}

	want := Status{Size: 5, Broken: true}
	if got := call(t, a.Break); got != want {
		t.Fatalf("after break: got %+v, want %+v", got, want)
	}

	time.Sleep(100 * time.Millisecond)

	want = Status{Size: 50, Broken: false}
	if got := call(t, a.Status); got != want {
		t.Fatalf("after repair: got %+v, want %+v", got, want)
	}
}

// Break, take a slot, Break again. InUse is still 1.
func TestBreakTwiceKeepsSlots(t *testing.T) {

	a := newAdmin(time.Minute)

	// break reduces it to 5 slots
	call(t, a.Break)

	// take a slot
	a.pool.Acquire(context.Background())

	// break again
	call(t, a.Break)

	if got := call(t, a.Status); got.InUse != 1 {
		t.Fatalf("got InUse = %v, want 1", got.InUse)
	}
}
