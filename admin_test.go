package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// newAdmin starts healthy with 50 connections, and breaks to 5.
func newAdmin(repairAfter time.Duration) *Admin {
	return &Admin{
		pool:        NewPool(50),
		traffic:     &Traffic{every: 40 * time.Millisecond, spikeEvery: 10 * time.Millisecond},
		orderTime:   400 * time.Millisecond,
		normalSize:  50,
		brokenSize:  5,
		repairAfter: repairAfter,
		settleAfter: 40 * time.Second,
	}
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

// A break and its repair are both recorded, and a second click isn't.
func TestChangesAreRecorded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var changes []string
		a := newAdmin(15 * time.Minute)
		a.onChange = func(change string) { changes = append(changes, change) }

		call(t, a.Break)
		call(t, a.Break)
		time.Sleep(16 * time.Minute)
		synctest.Wait()

		want := []string{
			"Copy staging config to production: DB_POOL_SIZE changed from 50 to 5",
			"Demo reset: DB_POOL_SIZE changed from 5 to 50",
		}
		if !slices.Equal(changes, want) {
			t.Fatalf("changes = %q, want %q", changes, want)
		}
	})
}

// putConfig sends one PUT /config with the given key and returns the status code.
func putConfig(a *Admin, key, body string) int {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/config", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+key)
	requireKey("secret", a.SetConfig)(rec, req)
	return rec.Code
}

func TestSetConfigRefusesBadRequests(t *testing.T) {
	tests := []struct {
		name, key, body string
		want            int
	}{
		{"wrong key", "wrong", `{"DB_POOL_SIZE": 30}`, http.StatusUnauthorized},
		{"no key", "", `{"DB_POOL_SIZE": 30}`, http.StatusUnauthorized},
		{"not JSON", "secret", `hello`, http.StatusBadRequest},
		{"no size", "secret", `{}`, http.StatusUnprocessableEntity},
		{"too big", "secret", `{"DB_POOL_SIZE": 81}`, http.StatusUnprocessableEntity},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := newAdmin(time.Minute)
			if got := putConfig(a, tt.key, tt.body); got != tt.want {
				t.Fatalf("status code = %d, want %d", got, tt.want)
			}
			if got := a.pool.Size(); got != 50 {
				t.Fatalf("Size = %d, want it unchanged at 50", got)
			}
		})
	}
}

// A spike breaks a pool of 20 without a deploy. 30 connections are still too few, 50 are enough.
// Soon after a fix that works, the pool is 20 again, so the next spike breaks it too.
func TestSpikeNeedsBiggerPool(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var changes []string
		a := newAdmin(15 * time.Minute)
		a.pool, a.normalSize = NewPool(20), 20
		a.onChange = func(change string) { changes = append(changes, change) }

		check := func(step string, want Status) {
			t.Helper()
			if got := call(t, a.Status); got != want {
				t.Fatalf("%s: got %+v, want %+v", step, got, want)
			}
		}

		check("before", Status{Size: 20})
		call(t, a.Spike)
		check("spike", Status{Size: 20, Broken: true})
		if len(changes) != 0 {
			t.Fatalf("changes = %q, want none", changes)
		}
		call(t, a.Break)
		check("a break during a spike changes nothing", Status{Size: 20, Broken: true})

		putConfig(a, "secret", `{"DB_POOL_SIZE": 30}`)
		check("fix that is too small", Status{Size: 30, Broken: true})
		putConfig(a, "secret", `{"DB_POOL_SIZE": 50}`)
		check("fix", Status{Size: 50})

		call(t, a.Spike)
		check("another spike right after the fix", Status{Size: 50})
		time.Sleep(41 * time.Second)
		check("back to normal", Status{Size: 20})

		call(t, a.Spike)
		time.Sleep(time.Minute)
		check("the next spike", Status{Size: 20, Broken: true})
		time.Sleep(15 * time.Minute)
		check("after the spike", Status{Size: 20})
	})
}

// Break, fix after 2 minutes, break again after 10. The first break's timer
// ends at 15 minutes, and must not repair the second break.
func TestOldTimerDoesntUndoNewBreak(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := newAdmin(15 * time.Minute)

		call(t, a.Break)
		time.Sleep(2 * time.Minute)
		if got := putConfig(a, "secret", `{"DB_POOL_SIZE": 50}`); got != http.StatusOK {
			t.Fatalf("status code = %d, want 200", got)
		}
		if got, want := call(t, a.Status), (Status{Size: 50}); got != want {
			t.Fatalf("after fix: got %+v, want %+v", got, want)
		}

		time.Sleep(8 * time.Minute)
		call(t, a.Break)
		time.Sleep(6 * time.Minute) // 16 minutes after the first break
		if got, want := call(t, a.Status), (Status{Size: 5, Broken: true}); got != want {
			t.Fatalf("after second break: got %+v, want %+v", got, want)
		}

		time.Sleep(10 * time.Minute) // 16 minutes after the second break
		if got, want := call(t, a.Status), (Status{Size: 50}); got != want {
			t.Fatalf("after repair: got %+v, want %+v", got, want)
		}
	})
}
