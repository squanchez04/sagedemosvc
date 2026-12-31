package main

import (
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"
)

type Admin struct {
	pool        *Pool
	traffic     *Traffic
	orderTime   time.Duration // how long one order holds a connection
	normalSize  int
	brokenSize  int
	repairAfter time.Duration
	settleAfter time.Duration       // how long a fix that works stays, before everything is back to normal
	onChange    func(change string) // told about every new pool size, can be nil

	mu      sync.Mutex // held while changing the pool or the traffic, protects changes
	changes int        // goes up with every change, so an old reset can tell it's too late
}

type Status struct {
	InUse  int  `json:"in_use"`
	Size   int  `json:"size"`
	Broken bool `json:"broken"`
}

// Break is a bad deploy: it shrinks the pool, plans the repair, and replies with
// the status. If checkout is already broken, it changes nothing.
func (a *Admin) Break(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	if !a.broken() {
		a.traffic.Spike(false)
		a.resize(a.brokenSize, "Copy staging config to production")
		a.planReset(a.repairAfter, "Demo reset")
	}
	a.mu.Unlock()

	a.Status(w, r)
}

// Spike sends more orders than the normal pool can take. Nothing is deployed.
// If checkout is already broken, it changes nothing. Right after a fix the pool can
// still be big enough, and then no orders fail.
func (a *Admin) Spike(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	if !a.broken() {
		a.traffic.Spike(true)
		if a.broken() {
			a.planReset(a.repairAfter, "Demo reset")
		}
	}
	a.mu.Unlock()

	a.Status(w, r)
}

// broken reports whether the pool is too small for the orders coming in. For
// example, 100 orders a second that take 0.4 seconds each need 40 connections.
func (a *Admin) broken() bool {
	return a.pool.Size() < int(a.orderTime/a.traffic.Every())
}

// SetConfig applies a fix that a person approved: PUT /config {"DB_POOL_SIZE": 50}
// If it works, everything is soon back to normal, so a visitor can cause the next problem.
func (a *Admin) SetConfig(w http.ResponseWriter, r *http.Request) {
	var body struct {
		PoolSize int `json:"DB_POOL_SIZE"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&body); err != nil {
		http.Error(w, "the body must be JSON, such as {\"DB_POOL_SIZE\": 50}", http.StatusBadRequest)
		return
	}
	if body.PoolSize < 1 || body.PoolSize > maxPoolSize {
		http.Error(w, fmt.Sprintf("DB_POOL_SIZE must be from 1 to %d", maxPoolSize), http.StatusUnprocessableEntity)
		return
	}

	a.mu.Lock()
	a.resize(body.PoolSize, "Approved fix")
	if a.broken() {
		a.planReset(a.repairAfter, "Demo reset")
	} else {
		a.planReset(a.settleAfter, "Traffic is back to normal")
	}
	a.mu.Unlock()

	a.Status(w, r)
}

// repair goes back to the normal pool and traffic, broken or not.
func (a *Admin) repair() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.reset("Demo reset")
}

// reset does the work of repair. The caller must hold the lock.
func (a *Admin) reset(reason string) {
	a.changes++ // planned resets have nothing left to do
	a.traffic.Spike(false)
	a.resize(a.normalSize, reason)
}

// resize changes the pool size and reports it. The caller must hold the lock.
func (a *Admin) resize(size int, reason string) {
	old := a.pool.Size()
	if size == old {
		return // a new channel would lose track of the connections in use
	}
	a.pool.Resize(size)
	if a.onChange != nil {
		a.onChange(fmt.Sprintf("%s: DB_POOL_SIZE changed from %d to %d", reason, old, size))
	}
}

// planReset brings back the normal pool and traffic later, unless something
// changes before then. Otherwise the timer of an old break would undo a newer
// one too early. The caller must hold the lock.
func (a *Admin) planReset(after time.Duration, reason string) {
	a.changes++
	change := a.changes
	time.AfterFunc(after, func() {
		a.mu.Lock()
		defer a.mu.Unlock()
		if change == a.changes {
			a.reset(reason)
		}
	})
}

// Status replies with the pool's state as JSON.
func (a *Admin) Status(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(Status{
		InUse:  a.pool.InUse(),
		Size:   a.pool.Size(),
		Broken: a.broken(),
	})
}

// requireKey lets a request through only if it has "Authorization: Bearer <key>".
func requireKey(key string, next http.HandlerFunc) http.HandlerFunc {
	want := []byte("Bearer " + key)
	return func(w http.ResponseWriter, r *http.Request) {
		got := []byte(r.Header.Get("Authorization"))
		// takes the same time wherever the first difference is, so it can't be guessed step by step
		if subtle.ConstantTimeCompare(got, want) != 1 {
			http.Error(w, "invalid API key", http.StatusUnauthorized)
			return
		}
		next(w, r)
	}
}
